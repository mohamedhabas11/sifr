PROJECT_NAME=sifr-api
BINARIES_DIRECTORY=bin
FRONTEND_DIRECTORY=frontend
BACKEND_DIRECTORY=backend
LDFLAGS = "-w -s"

.PHONY: clean vet frontend_build frontend_sync build

clean:
	rm -rf ${BINARIES_DIRECTORY}

vet:
	go vet ./${BACKEND_DIRECTORY}/...

frontend_build:
	cd ${FRONTEND_DIRECTORY} && npm ci && npm run build

frontend_sync: frontend_build
	rm -rf ${BACKEND_DIRECTORY}/webbuild
	mkdir -p ${BACKEND_DIRECTORY}/webbuild
	cp -R ${FRONTEND_DIRECTORY}/build/. ${BACKEND_DIRECTORY}/webbuild/

build: clean frontend_sync
	mkdir -p ${BINARIES_DIRECTORY}
	GOCACHE=/tmp/go-cache go build -ldflags ${LDFLAGS} -o ${BINARIES_DIRECTORY}/${PROJECT_NAME} ./${BACKEND_DIRECTORY}
