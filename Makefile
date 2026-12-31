MODULE   := github.com/retyc/retyc-desktop
BINARY   := retyc-desktop
VERSION  ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
# Without the leading "v", as goreleaser's {{ .Version }}: v1.2.3 -> 1.2.3,
# also when VERSION is given on the command line.
override VERSION := $(patsubst v%,%,$(VERSION))
LDFLAGS  := -X $(MODULE)/internal/buildinfo.Version=$(VERSION)
# The Windows agent: no cgo, GUI subsystem (no console window), Wails in
# production mode (no devtools, no debug log), stripped as the release.
WINDOWS_FLAGS := CGO_ENABLED=0 GOOS=windows GOARCH=amd64
WINDOWS_BUILD := -tags production -trimpath -ldflags "-s -w $(LDFLAGS) -H windowsgui"

.PHONY: all build build-windows msi build-windows-debug test test-coverage vet lint lint-all lint-fix icons winres clean goreleaser

## Default target
all: build

## Build for the host platform
build:
	go build -ldflags "$(LDFLAGS)" -o $(BINARY) .

## Build the agent for Windows (amd64), as released
build-windows:
	$(WINDOWS_FLAGS) go build $(WINDOWS_BUILD) -o $(BINARY).exe .

## Build the Windows installer (x64), unsigned; needs wixl (apt install wixl)
msi:
	mkdir -p dist
	go run ./scripts/winres -version $(VERSION)
	$(WINDOWS_FLAGS) go build $(WINDOWS_BUILD) -o dist/$(BINARY).exe .
	$(MAKE) winres
	scripts/make-msi.sh $(VERSION) amd64 dist/$(BINARY).exe dist/$(BINARY)-windows-amd64.msi

## Build the agent for Windows with a console and the Wails debug mode
## (devtools in the window, Wails messages on the console)
build-windows-debug:
	$(WINDOWS_FLAGS) go build -ldflags "$(LDFLAGS)" -o $(BINARY)-debug.exe .

## Run tests with race detector
test:
	go test -race ./...

## Run tests with coverage report and generate HTML report
test-coverage:
	go test -race -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out | tail -1
	go tool cover -html=coverage.out -o coverage.html
	@echo "Coverage report: coverage.html"

## Run go vet for the host, Windows and macOS (where Wails needs the tag
## purego to build without cgo)
vet:
	go vet ./...
	GOOS=windows GOARCH=amd64 go vet ./...
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go vet -tags purego ./...

## Run golangci-lint
lint:
	golangci-lint run ./...

## Run golangci-lint for the host, Windows and macOS, as the CI does
lint-all: lint
	GOOS=windows golangci-lint run ./...
	CGO_ENABLED=0 GOOS=darwin golangci-lint run --build-tags=purego ./...

## Run golangci-lint --fix
lint-fix:
	golangci-lint run ./... --fix

## Regenerate the icons from .media/Retyc_Icon_Blue.svg (ImageMagick), then
## the Windows resources (exe icon, version 0.0.0, manifest)
icons:
	scripts/make-icons.sh
	$(MAKE) winres

## Regenerate the Windows resources (rsrc_windows_*.syso, committed with
## version 0.0.0; the release stamps its own version)
winres:
	go run ./scripts/winres -version 0.0.0

## Remove built binaries and artifacts
clean:
	rm -f $(BINARY) $(BINARY).exe $(BINARY)-debug.exe coverage.out coverage.html
	rm -fr ./dist

## Local snapshot release (every target, unsigned: signing is done in CI only)
goreleaser:
	goreleaser release --snapshot --clean --skip=sign; status=$$?; \
	$(MAKE) winres && exit $$status
