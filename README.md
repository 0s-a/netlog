# `netlog`

**English** | [العربية](README.ar.md)

[![CI](https://github.com/0s-a/netlog/actions/workflows/ci.yml/badge.svg)](https://github.com/0s-a/netlog/actions/workflows/ci.yml)

**`netlog`** is a lightweight, zero-dependency Linux per-application network bandwidth monitor powered by **eBPF** (`fentry`/`fexit` CO-RE), a minimal Go daemon (**`netlogd`**, `~8–10 MiB` RSS), **SQLite WAL** storage, and an interactive CLI/TUI (**`netlog`**).

---

## Features

- **Per-App Accuracy:** Attributes TCP & UDP RX/TX bytes directly to applications in the Linux kernel (`0.25%` delta vs sysfs).
- **Ultra-Lightweight:** `netlogd` runs with `GOGC=50`, `GOMEMLIMIT=32MiB`, zero-loss `BatchLookupAndDelete`, and lazy 1-second live sampling (only active when `netlog top` is open).
- **Interactive Live Monitor (`netlog top`):** Flicker-free ANSI/Unicode split dashboard with RX/TX sparklines, activity bars, and live keyboard controls (`s` sort, `p` proto, `w` scope, `Space` pause, `r` reset, `q` quit).
- **Boot Session Tracking (`netlog sessions` / `--boot`):** Tracks traffic per OS boot (`boot_id`) so you can inspect current or previous boot sessions (`netlog sessions -1`, `netlog report --boot`).
- **Flexible Time-Unit Queries:** Supports `--last` (`24h`, `7d`, `2w`, `1mo`, `1y`), `--period` (`today`, `yesterday`, `week`, `last-week`, `month`, `last-month`, `year`, `all`, `boot`), open-ended `--from`, and `--by hour|day|week|month` timelines.
- **LAN, WAN, Interface & Protocol Breakdown:** Tracks LAN and WAN separately (`track_lan = true`, `--scope all|wan|lan`), per-interface (`-i wlan0`), and per-protocol (`-p tcp|udp|all`).
- **Process Grouping & Colors:** Automatically groups multi-process apps (Chrome, Firefox, Electron) and colorizes terminal output (respects `--no-color`, `NO_COLOR`, and pipes).

---

## Quick Start

### Build & Install (Linux, Kernel 5.8+ with BTF)

```bash
git clone https://github.com/0s-a/netlog.git
cd netlog
make generate && make build
sudo make install
```

Add your user to the `netlog` group to query reports and `netlog top` without `sudo`:

```bash
sudo usermod -aG netlog $USER
newgrp netlog
```

---

## Usage Examples

```bash
# Interactive real-time monitor
netlog top

# Today's usage (summary or hourly timeline with chart)
netlog today -c
netlog today --by hour -c

# Boot sessions (list or inspect previous boot)
netlog sessions
netlog sessions -1
netlog report --boot -c

# Flexible periods & timelines
netlog report --last 2w --by day -c
netlog report --period month --by week -i wlan0 -s wan
netlog report --from yesterday -p tcp

# Single application history
netlog app firefox --by week --last 1mo -c

# System diagnostics & scripts
netlog status
netlog doctor
netlog today -f json
```

---

## Configuration

Default configuration lives at `/etc/netlog/config.toml` (see [`packaging/config.toml.example`](packaging/config.toml.example)):

```toml
[storage]
db_path = "/var/lib/netlog/netlog.db"
flush_interval_sec = 60
retention_days = 180

[network]
interface = "all"
ignore_loopback = true
ignore_lan_ipv4 = true
ignore_lan_ipv6 = true
track_lan = true

[filtering]
excluded_apps = []
group_apps = true
```

---

## Documentation

- [User Guide (PDF)](docs/en/netlog-user-guide.pdf)
- [Architecture](docs/en/ARCHITECTURE.md)
- [CLI Reference](docs/en/CLI_REFERENCE.md)
- [Changelog](CHANGELOG.md)
- [Contributing](CONTRIBUTING.md)
- [Security](SECURITY.md)

---

## License

Dual-licensed under MIT / GPL (see kernel eBPF license headers and repository files).
