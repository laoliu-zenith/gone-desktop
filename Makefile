# Build and install the gone-desktop session.
#
# gone-desktop depends on the sibling lumen module through go.work; no cgo
# and no third-party Go modules are involved.

GO       ?= go
GOOS     ?= linux
GOARCH   ?= arm64
PREFIX   ?= /usr/local
DESTDIR  ?=
VERSION  ?= 0.1.1.8
BINARY   ?= gone-desktop
CMDPKG   := ./session/cmd/gone-desktop
LDFLAGS  := -X main.version=$(VERSION)

.PHONY: all build install clean test cross fmt vet help

all: build

## build: compile the session binary (cross-compiles to GOARCH by default).
build:
	GOOS=$(GOOS) GOARCH=$(GOARCH) $(GO) build -ldflags '$(LDFLAGS)' -o $(BINARY) $(CMDPKG)

## install: build, then stage the binary and support files into DESTDIR/PREFIX.
install: build
	DESTDIR='$(DESTDIR)' PREFIX='$(PREFIX)' sh install/install.sh ./$(BINARY)

## clean: remove build artefacts.
clean:
	rm -f $(BINARY) $(BINARY)-$(GOOS)-$(GOARCH)
	$(GO) clean ./... 2>/dev/null || true

## test: run the Go test suite for this module.
test:
	$(GO) test ./...

## cross: produce an explicitly named linux/arm64 binary.
cross:
	GOOS=linux GOARCH=arm64 $(GO) build -ldflags '$(LDFLAGS)' \
		-o $(BINARY)-linux-arm64 $(CMDPKG)

## fmt: format all Go sources.
fmt:
	$(GO) fmt ./...

## vet: run go vet over the module.
vet:
	$(GO) vet ./...

help:
	@grep -E '^## ' Makefile | sed 's/^## /  /'
