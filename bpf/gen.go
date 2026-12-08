package bpf

//go:generate go run github.com/cilium/ebpf/cmd/bpf2go -cc clang -cflags "-O2 -g -Wall -Werror -I./headers" -target amd64,arm64 Netlog netlog.bpf.c
