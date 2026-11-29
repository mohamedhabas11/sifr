package main

import (
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"
)

func init() {
	// Ensure correct types even in minimal containers without /etc/mime.types.
	_ = mime.AddExtensionType(".webmanifest", "application/manifest+json")
	_ = mime.AddExtensionType(".woff2", "font/woff2")
	_ = mime.AddExtensionType(".woff", "font/woff")
	_ = mime.AddExtensionType(".ttf", "font/ttf")
	_ = mime.AddExtensionType(".otf", "font/otf")
	_ = mime.AddExtensionType(".eot", "application/vnd.ms-fontobject")
	_ = mime.AddExtensionType(".svg", "image/svg+xml")
}

func securityHeaders(w http.Header, r *http.Request) {
	w.Set("X-Frame-Options", "DENY")
	w.Set("X-Content-Type-Options", "nosniff")
	w.Set("Permissions-Policy", "accelerometer=(), camera=(), geolocation=(), gyroscope=(), magnetometer=(), microphone=(), payment=(), usb=()")
	w.Set("Content-Security-Policy", "default-src 'self'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'; object-src 'none'; connect-src 'self'; img-src 'self' data:; font-src 'self'; manifest-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'")

	// The secret and file view pages carry the decryption key in the URL
	// fragment. Never send a Referer from them.
	p := r.URL.Path
	if p == "/v/" || p == "/v" || strings.HasPrefix(p, "/v/") ||
		p == "/f/" || p == "/f" || strings.HasPrefix(p, "/f/") {
		w.Set("Referrer-Policy", "no-referrer")
	} else {
		w.Set("Referrer-Policy", "strict-origin-when-cross-origin")
	}
}

func cacheControlFor(name string) string {
	if strings.HasPrefix(name, "_astro/") {
		return "public, max-age=31536000, immutable"
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".woff2", ".woff", ".ttf", ".otf", ".eot":
		return "public, max-age=2592000"
	case ".png", ".jpg", ".jpeg", ".gif", ".ico", ".svg", ".webp", ".avif":
		return "public, max-age=86400"
	case ".css", ".js":
		// Non-_astro JS/CSS should be rare; keep short.
		return "public, max-age=3600"
	default:
		// HTML and unknown: revalidate.
		return "no-cache"
	}
}

func webHandler(fsys fs.FS) http.Handler {
	fileServer := http.FileServer(http.FS(fsys))
	_ = fileServer

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		securityHeaders(w.Header(), r)

		urlPath := path.Clean("/" + r.URL.Path)
		rel := strings.TrimPrefix(urlPath, "/")
		if rel == "" {
			rel = "."
		}

		// Try to resolve a static file. We emulate nginx try_files:
		// $uri $uri/ $uri/index.html =404
		name, ok := resolveStatic(fsys, rel)
		if !ok {
			serve404(w, r, fsys)
			return
		}

		serveNamedFile(w, r, fsys, name)
	})
}

func resolveStatic(fsys fs.FS, rel string) (string, bool) {
	rel = path.Clean(rel)
	if rel == "." || rel == "" {
		if fileExists(fsys, "index.html") {
			return "index.html", true
		}
		return "", false
	}

	// Exact file
	if info, err := fs.Stat(fsys, rel); err == nil && !info.IsDir() {
		return rel, true
	}

	// Directory index.html
	index := path.Join(rel, "index.html")
	if fileExists(fsys, index) {
		return index, true
	}

	// $uri/index.html for clean URLs when $uri is not a dir (already covered)
	// Also try rel.html for routes that may be built as files.
	if !strings.HasSuffix(rel, ".html") {
		html := rel + ".html"
		if fileExists(fsys, html) {
			return html, true
		}
	}

	return "", false
}

func fileExists(fsys fs.FS, name string) bool {
	info, err := fs.Stat(fsys, name)
	return err == nil && !info.IsDir()
}

func serveNamedFile(w http.ResponseWriter, r *http.Request, fsys fs.FS, name string) {
	f, err := fsys.Open(name)
	if err != nil {
		serve404(w, r, fsys)
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || info.IsDir() {
		serve404(w, r, fsys)
		return
	}

	if ctype := mime.TypeByExtension(path.Ext(name)); ctype != "" {
		w.Header().Set("Content-Type", ctype)
	}
	w.Header().Set("Cache-Control", cacheControlFor(name))

	rs, ok := f.(io.ReadSeeker)
	if !ok {
		// Fallback: read all (small files). Shouldn't happen for embed.FS.
		b, err := io.ReadAll(f)
		if err != nil {
			http.Error(w, "read error", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Length", strconvItoa(len(b)))
		if r.Method == http.MethodHead {
			return
		}
		_, _ = w.Write(b)
		return
	}

	http.ServeContent(w, r, path.Base(name), info.ModTime(), rs)
}

func serve404(w http.ResponseWriter, r *http.Request, fsys fs.FS) {
	securityHeaders(w.Header(), r)
	w.Header().Set("Cache-Control", "no-cache")
	for _, name := range []string{"404.html", "404/index.html"} {
		f, err := fsys.Open(name)
		if err != nil {
			continue
		}
		info, statErr := f.Stat()
		if statErr != nil {
			f.Close()
			continue
		}
		if rs, ok := f.(io.ReadSeeker); ok {
			if ctype := mime.TypeByExtension(path.Ext(name)); ctype != "" {
				w.Header().Set("Content-Type", ctype)
			}
			w.WriteHeader(http.StatusNotFound)
			if r.Method != http.MethodHead {
				http.ServeContent(w, r, path.Base(name), info.ModTime(), rs)
			}
			f.Close()
			return
		}
		f.Close()
	}
	http.Error(w, "404 page not found", http.StatusNotFound)
}

func strconvItoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// staticFileModTime returns a stable modtime for embedded files; embed.FS
// gives zero time which breaks caching heuristics in some clients.
var embeddedBuildTime = time.Now()

func init() {
	_ = embeddedBuildTime
}
