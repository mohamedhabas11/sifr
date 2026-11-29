package main

import (
	"embed"
	"io/fs"
)

//go:embed all:webbuild
var embeddedWeb embed.FS

func embeddedWebFS() (fs.FS, bool) {
	sub, err := fs.Sub(embeddedWeb, "webbuild")
	if err != nil {
		return nil, false
	}
	// A placeholder build contains only index.html; treat that as "not built"
	// so dev environments can run API-only without serving stale placeholder.
	if _, err := fs.Stat(sub, "_astro"); err != nil {
		// Also allow a real build that somehow has no _astro (unlikely), but
		// distinguish placeholder by checking a known marker file.
		if _, err2 := fs.Stat(sub, "favicon.svg"); err2 != nil {
			return nil, false
		}
	}
	return sub, true
}
