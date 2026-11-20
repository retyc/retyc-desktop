MODULE   := github.com/retyc/retyc-desktop
BINARY   := retyc-desktop
VERSION  ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
LDFLAGS  := -X $(MODULE)/internal/buildinfo.Version=$(VERSION)

.PHONY: all build build-windows test test-coverage vet lint lint-fix clean goreleaser

## Default target
all: build

## Build for the host platform
build:
	go build -ldflags "$(LDFLAGS)" -o $(BINARY) .

## Build for Windows (amd64)
build-windows:
	GOOS=windows GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o $(BINARY).exe .

## Run tests with race detector
test:
	go test -race ./...

## Run tests with coverage report and generate HTML report
test-coverage:
	go test -race -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out | tail -1
	go tool cover -html=coverage.out -o coverage.html
	@echo "Coverage report: coverage.html"

## Run go vet for the host, Windows and macOS
vet:
	go vet ./...
	GOOS=windows GOARCH=amd64 go vet ./...
	GOOS=darwin GOARCH=arm64 go vet ./...

## Run golangci-lint
lint:
	golangci-lint run ./...

## Run golangci-lint --fix
lint-fix:
	golangci-lint run ./... --fix

## Remove built binaries and artifacts
clean:
	rm -f $(BINARY) $(BINARY).exe coverage.out coverage.html
	rm -fr ./dist

## Local snapshot release (every target, signed as in CI)
goreleaser:
	goreleaser release --snapshot --clean
