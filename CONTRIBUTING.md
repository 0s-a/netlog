# Contributing to `netlog`

Thank you for your interest in contributing to `netlog`!

## Prerequisites

- **Go** `1.24+`
- **Clang / LLVM** (`clang`, `llvm-strip`) for eBPF compilation
- **Linux kernel** `5.8+` with `CONFIG_DEBUG_INFO_BTF=y` (`/sys/kernel/btf/vmlinux`) and `libbpf-dev` headers
- `bpftool` (only needed when regenerating `bpf/vmlinux.h`)

## Development Workflow

1. Regenerate eBPF bindings if you modified `bpf/netlog.bpf.c`:
   ```bash
   make generate
   ```
2. Build binaries:
   ```bash
   make build
   ```
3. Run static analysis and unit/race tests:
   ```bash
   make vet
   make test
   make test-race
   ```
4. Run kernel integration tests (requires root):
   ```bash
   sudo make test-integration
   ```

## Guidelines

- Keep `netlogd` lightweight: avoid heavy external dependencies and unnecessary heap allocations in hot paths.
- Preserve backwards-compatible SQLite migrations in `internal/storage/migrations.go`.
- Update `docs/en/` and `docs/ar/` when changing CLI flags, config keys, or database schemas.
