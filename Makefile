MODULE   := github.com/retyc/retyc-desktop
BINARY   := retyc-desktop
# A tag name is input of anyone who can push one. VERSION is never expanded
# again ($(value), :=), for "$(shell ...)" would run, and only the characters of
# a version are accepted, for the recipes give it to the shell.
# An empty one, as an unrelated variable of the environment may be, is none.
VERSION_FROM := $(origin VERSION)
ifeq ($(value VERSION),)
override VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
endif
# Without the leading "v", as goreleaser's {{ .Version }}: v1.2.3 -> 1.2.3,
# also when VERSION is given on the command line.
override VERSION := $(patsubst v%,%,$(value VERSION))
# Only an explicit "ok" passes: a shell that fails answers nothing. make 3.81
# (macOS) drops a newline from what it gives to the shell: looked for apart.
define NEWLINE


endef
ifneq ($(if $(findstring $(NEWLINE),$(VERSION)),bad)$(shell LC_ALL=C; case '$(subst ','\'',$(VERSION))' in (''|[!0-9A-Za-z]*|*[!0-9A-Za-z.+-]*) echo bad;; (*) echo ok;; esac),ok)
$(error VERSION, from the $(VERSION_FROM), must be letters, digits, ".", "+" and "-", starting with a letter or a digit: correct it, or unset it to use the one of git)
endif
LDFLAGS  := -X $(MODULE)/internal/buildinfo.Version=$(VERSION)
# The Linux agent builds without cgo, and Wails then needs the tag purego there:
# for every Go command, or cgo asks for the headers of GTK. Lazy: only the
# targets that use them ask for the host.
HOST_GOOS  = $(shell go env GOOS)
HOST_TAGS  = $(if $(filter linux,$(HOST_GOOS)),-tags purego)
LINT_TAGS  = $(if $(filter linux,$(HOST_GOOS)),--build-tags=purego)
# The Windows agent: no cgo, GUI subsystem (no console window), Wails in
# production mode (no devtools, no debug log), stripped as the release.
WINDOWS_FLAGS := CGO_ENABLED=0 GOOS=windows GOARCH=amd64
WINDOWS_BUILD := -tags production -trimpath -ldflags "-s -w $(LDFLAGS) -H windowsgui"

.PHONY: all build packages-linux build-windows macos-app macos-dmg macos-snapshot msi build-windows-debug test test-coverage vet lint lint-all lint-fix icons winres clean goreleaser

## Default target
all: build

## Build for the host platform
build:
ifeq ($(shell go env GOOS),linux)
	CGO_ENABLED=0 go build -tags production,purego -trimpath -ldflags "-s -w $(LDFLAGS)" -o $(BINARY) .
else
	go build -ldflags "$(LDFLAGS)" -o $(BINARY) .
endif

## Build the .deb and .rpm (amd64 and arm64) in dist/, with goreleaser. A
## version must start with a digit there: a commit becomes 0.0.0+<commit>.
packages-linux:
	v="$(VERSION)"; case $$v in [0-9]*) ;; *) v=0.0.0+$$v ;; esac; \
	RETYC_LINUX_ONLY=true RETYC_SNAPSHOT_VERSION="$$v" goreleaser release --snapshot --clean --skip=sign; \
	status=$$?; go run ./scripts/winres -version 0.0.0 && exit $$status

## Build the agent for Windows (amd64), as released
build-windows:
	$(WINDOWS_FLAGS) go build $(WINDOWS_BUILD) -o $(BINARY).exe .

## Build the Windows installer (x64), unsigned; needs wixl (apt install wixl)
msi:
	mkdir -p dist
	go run ./scripts/winres -version "$(VERSION)"
	$(WINDOWS_FLAGS) go build $(WINDOWS_BUILD) -o dist/$(BINARY).exe .
	$(MAKE) winres
	scripts/make-msi.sh "$(VERSION)" amd64 dist/$(BINARY).exe dist/$(BINARY)-windows-amd64.msi

## Build the macOS application, dist/Retyc.app, for ARCH (amd64 or arm64);
## signed for this machine only on a Mac, unsigned elsewhere
macos-app: ARCH ?= amd64
macos-app:
	scripts/make-macos-app.sh "$(VERSION)" $(ARCH) dist/Retyc.app

## Build the macOS disk image, for Intel and Apple Silicon; on a Mac only
macos-dmg:
	scripts/make-macos-app.sh "$(VERSION)" universal dist/Retyc.app
	scripts/make-macos-dmg.sh dist/Retyc.app dist/retyc-desktop-macos-universal.dmg

## Build the agent for Windows with a console and the Wails debug mode
## (devtools in the window, Wails messages on the console)
build-windows-debug:
	$(WINDOWS_FLAGS) go build -ldflags "$(LDFLAGS)" -o $(BINARY)-debug.exe .

## Run tests with race detector
test:
	go test -race $(HOST_TAGS) ./...

## Run tests with coverage report and generate HTML report
test-coverage:
	go test -race $(HOST_TAGS) -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out | tail -1
	go tool cover -html=coverage.out -o coverage.html
	@echo "Coverage report: coverage.html"

## Run go vet for the host, Windows, macOS and Linux (where Wails needs the tag
## purego to build without cgo)
vet:
	go vet $(HOST_TAGS) ./...
ifneq ($(shell go env GOOS),linux)
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go vet -tags purego ./...
endif
	GOOS=windows GOARCH=amd64 go vet ./...
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go vet -tags purego ./...

## Run golangci-lint
lint:
	golangci-lint run $(LINT_TAGS) ./...

## Run golangci-lint for the host, Windows, macOS and Linux, as the CI does
lint-all: lint
ifneq ($(shell go env GOOS),linux)
	CGO_ENABLED=0 GOOS=linux golangci-lint run --build-tags=purego ./...
endif
	GOOS=windows golangci-lint run ./...
	CGO_ENABLED=0 GOOS=darwin golangci-lint run --build-tags=purego ./...

## Run golangci-lint --fix
lint-fix:
	golangci-lint run $(LINT_TAGS) ./... --fix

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

## Local snapshot release (every target, unsigned: signing is done in CI only).
## The macOS disk image can only be made on a Mac, by a job of the CI for the
## release: elsewhere the applications come as archives, one per architecture.
goreleaser:
	goreleaser release --snapshot --clean --skip=sign; status=$$?; \
	$(MAKE) winres && [ $$status = 0 ] && $(MAKE) macos-snapshot

macos-snapshot:
ifeq ($(shell uname -s),Darwin)
	$(MAKE) macos-dmg
else
	for arch in amd64 arm64; do \
		scripts/make-macos-app.sh "$(VERSION)" $$arch dist/macos-$$arch/Retyc.app && \
		tar -C dist/macos-$$arch -czf dist/retyc-desktop-macos-$$arch-unsigned.tar.gz Retyc.app || exit 1; \
	done
endif
