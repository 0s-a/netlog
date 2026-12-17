# Changelog

[العربية](CHANGELOG.ar.md) | **English**

All notable changes to `netlog` are documented in this file.

## [v2.0.0] - 2026-12-17

### Breaking Changes
- **CLI Flag `-b`:** Reassigned `-b` from `--bytes` to `--boot` (`--bytes` remains available as long flag).
- **CSV Summary Schema:** Added `proto` column to `today`/`report`/`boot` CSV output (`app,proto,rx_bytes,tx_bytes,total_bytes`).
- **Defaults:** `netlog report` now defaults to `today` (was `7d`); `--scope` defaults to `all` (was `wan`); `track_lan = true` is enabled by default in `config.go` and `config.toml.example`.
- **Systemd Service:** Switched `netlogd.service` from `Type=simple` to `Type=notify` (`sd_notify`).

### Added
- **Unified CLI & Shortcuts:** Added concise aliases `t` (`top`), `r` (`report`), `a` (`app`), `b` (`boot`/`sessions`), and `st` (`status`), positional `[when]` time specs, `--by h/d/w/m`, and `ValidArgsFunction` autocompletion (with legacy `--days`, `--month`, `--last`, `--period` preserved as hidden flags).
- **Boot Sessions (`Schema v7`):** Added `boot_sessions` table and `session_id` tracking in `traffic_hourly` + `netlogd` (`EnsureBootSession` / `UpdateBootSessionEnd`), `netlog boot [offset]` (`-l` to list), and `-b`/`--boot` on `top`, `report`, and `app`.
- **Timeline Aggregation & Start-of-Unit Queries:** Added `QueryTimeline` (`--by hour|day|week|month`), expanded `--last` (`h`, `d`, `w`, `mo`, `y` with `1h` minimum granularity enforcement), and added start-of-unit keywords (`hour`, `today`, `yesterday`, `week`, `month`, `year`, `boot`, `session`, `2026-W51`, `2026-12`, `2026-12-17 14`).
- **Interactive `netlog top` TUI:** Flicker-free ANSI/Unicode split dashboard with `PROTO` column, `/` live search, `↑`/`↓` + `Enter` detail breakdown, `t` (Live/Boot toggle), `i` (cycle iface), `u` (`B/s`↔`bps`), `z` (hide idle), `?` (help), sparkline scale, and `SIGWINCH` resize handling.
- **Charts, Tables & Protocol Column:** Added `PROTO` (`tcp`, `udp`, `tcp/udp`) to summaries, sub-character precision bars (`▏▎▍▌▋▊▉█`), right-aligned numeric columns, and ANSI colorized tables across all CLI commands.
- **IPC, Diagnostics & Guides:** Added `/run/netlog/netlogd.sock` (`netlog status`, `netlog doctor`, `completion`), kernel `diag_stats` (`map_full_drops`), and bilingual English/Arabic PDF user guides.

### Fixed & Hardened
- Switched eBPF map draining to atomic `BatchLookupAndDelete` and keyed `ProcResolver` cache by `(tgid, comm)` with multi-process app grouping (`group_apps`).
- Validated all CLI flags and time arguments before opening SQLite (`Fail-Fast`).
- Bounded `netlogd` pending buffer (`8192` entries), live IPC clients (`32`), and `ProcResolver` negative lookup TTL (`15s`).
- Fixed IPv4-mapped IPv6 (`::ffff:0:0/96`) double-counting in `udpv6_sendmsg` and unconnected UDP RX classification in `skb_consume_udp`.
- Hardened `packaging/netlogd.service`, `nfpm` scripts, and `install.sh`.

## [v1.0.1] - 2026-12-08

### Added
- Multi-arch release packaging (`.deb`, `.rpm`, `.tar.gz`, `SHA256SUMS`) for `amd64` and `arm64`.

## [v1.0.0] - 2026-12-08

### Added
- Initial release with eBPF CO-RE collector (`netlogd`), SQLite WAL storage, `netlog` CLI (`today`, `report`, `app`, `version`), and systemd packaging.
