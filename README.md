# netlog

[![CI](https://github.com/0s-a/netlog/actions/workflows/ci.yml/badge.svg)](https://github.com/0s-a/netlog/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/0s-a/netlog)](https://github.com/0s-a/netlog/releases/latest)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Linux eBPF CO-RE](https://img.shields.io/badge/Linux-5.8%2B%20eBPF%20CO--RE-orange)](https://ebpf.io/)

**Lightweight, eBPF-powered per-application network traffic accounting for Linux (`amd64` & `arm64`).**

`netlog` tracks historical TCP and UDP internet usage **per application** with minimal overhead. It consists of two decoupled components:
- **`netlogd`**: A background daemon using **eBPF CO-RE** (`fentry`/`fexit` on kernel socket hooks) and **SQLite (`WAL`)** to aggregate per-app traffic in memory and flush periodically to disk.
- **`netlog`**: A fast CLI tool for querying daily, historical, and per-application usage with `Table`, `JSON`, and `CSV` output.

> للمواصفات والوثائق باللغة العربية: [PRD.md](PRD.md) · [REQUIREMENTS.md](REQUIREMENTS.md) · [SPEC.md](SPEC.md)

```text
$ netlog today
APP              RX        TX       TOTAL
firefox-esr      42.18 MB  3.12 MB  45.30 MB
dockerd          12.40 MB  1.05 MB  13.45 MB
curl              6.11 KB  1.99 KB   8.10 KB
TOTAL            54.59 MB  4.17 MB  58.76 MB
```

---

## Why `netlog`?

| Feature | `netlog` | `vnstat` | `nethogs` |
|---|---|---|---|
| **Per-application breakdown** | Yes | No (interface only) | Yes |
| **Historical storage (days/months)** | Yes (SQLite WAL) | Yes | No (lost on exit) |
| **Catches short-lived commands (`curl`)** | Yes (kernel-space `comm`) | N/A | Often missed |
| **Excludes LAN / Loopback** | Yes (IPv4 & IPv6) | No | Partial |
| **JSON / CSV export** | Yes | Yes | No |
| **Non-root CLI queries** | Yes (`netlog` group) | Yes | No (`sudo` required) |

---

## Features

- **Per-Application Accounting:** Captures `tgid` and `comm` directly in kernel-space (catching ephemeral processes like `curl`) and resolves full executable names via `/proc/<tgid>/exe`.
- **Smart Local Filtering:** Excludes Loopback (`127.0.0.0/8`, `::1`), IPv4 LAN (`RFC 1918`, `169.254.0.0/16`), and IPv6 LAN (`fc00::/7`, `fe80::/10`) so only actual internet traffic is counted.
- **SSD-Friendly Batching:** Aggregates counters in `BPF_MAP_TYPE_PERCPU_HASH` and flushes to SQLite on a configurable interval (default: 60s), plus graceful flush on `SIGINT`/`SIGTERM`.
- **Fast Historical Queries:** Pre-aggregated `traffic_hourly` and `traffic_daily` (`WITHOUT ROWID`) tables serve 1-year summaries in **~25ms**.
- **Single CGO-Free Binaries:** Built with Go, `cilium/ebpf`, and `modernc.org/sqlite`.
- **Least-Privilege Security:** Runs as dedicated `netlog` user with `CAP_BPF`, `CAP_PERFMON`, and `CAP_DAC_READ_SEARCH`, `ProtectSystem=strict`, and `NoNewPrivileges=true`. Non-root users in group `netlog` can read reports without `sudo`.

---

## Requirements

- **Runtime:** Linux kernel **5.8+** with BTF (`/sys/kernel/btf/vmlinux`) enabled.
- **Build:** Go 1.24+, `clang`, `llvm` (`llvm-strip`), `bpftool`, `libbpf-dev`.

---

## Quick Install (Prebuilt Release)

```bash
curl -fsSL https://raw.githubusercontent.com/0s-a/netlog/main/packaging/install.sh | sudo bash
```

To uninstall (`--purge` also removes `/etc/netlog` and `/var/lib/netlog`):

```bash
curl -fsSL https://raw.githubusercontent.com/0s-a/netlog/main/packaging/install.sh | sudo bash -s -- --uninstall
```

---

## Build & Install from Source

```bash
# Regenerate vmlinux.h (optional, already included for x86_64) & eBPF Go bindings
make generate

# Build single CGO-free binaries: bin/netlogd and bin/netlog
make build

# Install binaries, systemd unit, and netlog group
make install

# Run unit tests & go vet
make test
make vet

# Run live kernel eBPF & accuracy integration tests (requires sudo)
make test-integration
```

Log out and back in (or run `newgrp netlog`) to query without `sudo`.

---

## CLI Usage

```bash
# Today's usage (all interfaces or filtered by interface)
netlog today
netlog today --limit 10
netlog today --iface wlan0
netlog today --scope all        # wan (default), lan, or all (when track_lan = true)

# Historical reports (default: last 7 days)
netlog report --days 30
netlog report --month 2026-12
netlog report --from 2026-12-01 --to 2026-12-08 --iface eth0

# Per-application timeline
netlog app firefox-esr --by day
netlog app curl --days 30 --by hour --iface wlan0

# Live throughput monitor (netlog top / netlog live) & daemon diagnostics
netlog top
netlog live --iface wlan0 --stream
netlog status
netlog doctor

# Shell completion (bash, zsh, fish)
netlog completion bash > /etc/bash_completion.d/netlog

# Export, chart & protocol flags
netlog today --chart
netlog today --proto tcp --scope all
netlog report --days 30 --csv > usage.csv
netlog today --json
netlog today --bytes
```

---

## Configuration (`/etc/netlog/config.toml`)

```toml
[storage]
db_path = "/var/lib/netlog/netlog.db"
flush_interval_sec = 60
retention_days = 180

[network]
interface = "all"          # "all" or interface name e.g. "enp2s0"
ignore_loopback = true
ignore_lan_ipv4 = true
ignore_lan_ipv6 = true
track_lan = false          # set true to record LAN traffic separately (--scope lan|all)

[filtering]
excluded_apps = []
group_apps = true          # group multi-process helpers (e.g. Firefox/Chrome) under one name

# Optional custom process grouping rules (suffix '*' matches prefix)
# [filtering.app_groups]
# "code*" = "vscode"
```

---

## Project Structure

```text
netlog/
├── bpf/              # eBPF C program (netlog.bpf.c), vmlinux.h, bpf2go & integration tests
├── cmd/
│   ├── netlog/       # CLI entrypoint and subcommands (today, report, app, live/top, status, doctor, completion)
│   └── netlogd/      # Daemon entrypoint, flush/retention loop, UDS IPC, graceful shutdown
├── internal/
│   ├── collector/    # eBPF loader, batch drain, /proc/<tgid>/exe & interface resolvers
│   ├── config/       # TOML config loader & validator
│   ├── filter/       # IPv4/IPv6 loopback & LAN prefix matching
│   ├── ipc/          # HTTP-over-UDS server & client (/status, /live)
│   ├── report/       # Period calculations, SQLite queries, Table/JSON/CSV formatters
│   └── storage/      # CGO-free SQLite WAL store, migrations, daily rollups, retention
├── packaging/        # systemd unit, sysusers, tmpfiles, example config
└── tasks/            # Implementation plan, task breakdown, and environment setup docs
```

---

## License

MIT License — see [LICENSE](LICENSE). eBPF kernel code in `bpf/netlog.bpf.c` is dual-licensed `MIT/GPL`.
