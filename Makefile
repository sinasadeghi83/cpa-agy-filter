SHELL := /bin/sh

VERSION ?= 0.1.0
PLUGIN_ID := antigravity-prompt-filter
DIST := dist
GOOS ?= $(shell go env GOOS)
GOARCH ?= $(shell go env GOARCH)

ifeq ($(GOOS),windows)
PLUGIN_EXT := dll
else ifeq ($(GOOS),darwin)
PLUGIN_EXT := dylib
else
PLUGIN_EXT := so
endif

ARTIFACT := $(DIST)/$(PLUGIN_ID)-v$(VERSION).$(PLUGIN_EXT)
CPA_HOME ?= $(HOME)/cliproxyapi
INSTALL_DIR := $(CPA_HOME)/plugins/$(GOOS)/$(GOARCH)

.PHONY: test build install clean fixtures verify fmt

test:
	go test ./...

fmt:
	gofmt -w .

build:
	mkdir -p $(DIST)
	CGO_ENABLED=1 GOOS=$(GOOS) GOARCH=$(GOARCH) go build -trimpath -buildmode=c-shared -o $(ARTIFACT) .
	rm -f $(DIST)/$(PLUGIN_ID)-v$(VERSION).h

install: build
	mkdir -p $(INSTALL_DIR)
	cp $(ARTIFACT) $(INSTALL_DIR)/

fixtures:
	@test -n "$$NINE_ROUTER_REPO" || (echo "NINE_ROUTER_REPO must point at the 9router checkout" >&2; exit 1)
	node scripts/gen-parity-fixtures.mjs

verify: test build
	nm -D $(ARTIFACT) | grep -q cliproxy_plugin_init

clean:
	rm -rf $(DIST)
