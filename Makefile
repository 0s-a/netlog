CGO_ENABLED ?= 0
GO ?= go
BPFTOOL ?= $(shell command -v bpftool 2>/dev/null || echo /usr/sbin/bpftool)
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo v1.0.0-dev)
LDFLAGS := -s -w -X main.Version=$(VERSION)

.PHONY: all vmlinux generate build man install uninstall test test-race test-integration vet clean

all: build

vmlinux:
	@mkdir -p bpf/headers
	$(BPFTOOL) btf dump file /sys/kernel/btf/vmlinux format c > bpf/headers/vmlinux.h

generate:
	$(GO) generate ./bpf/...

build:
	@mkdir -p bin
	CGO_ENABLED=$(CGO_ENABLED) $(GO) build -trimpath -ldflags="$(LDFLAGS)" -o bin/netlogd ./cmd/netlogd
	CGO_ENABLED=$(CGO_ENABLED) $(GO) build -trimpath -ldflags="$(LDFLAGS)" -o bin/netlog ./cmd/netlog

man: build
	./bin/netlog man --dir bin/man

install: build
	sudo bash packaging/install.sh

uninstall:
	sudo bash packaging/install.sh --uninstall

test:
	CGO_ENABLED=$(CGO_ENABLED) $(GO) test ./...

test-race:
	CGO_ENABLED=1 $(GO) test -race ./internal/... ./cmd/...

test-integration:
	sudo -E $(GO) test -v -tags=integration ./bpf/... ./internal/collector/...

vet:
	$(GO) vet ./...

clean:
	rm -rf bin/
