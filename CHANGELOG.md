# Changelog

[العربية](CHANGELOG.ar.md) | **English**

All notable changes to `netlog` are documented in this file.

## [Unreleased]

### Added
- **Boot Sessions (`Schema v7`):** Added `boot_sessions` table and `session_id` tracking in `traffic_hourly` + `netlogd` (`EnsureBootSession` / `UpdateBootSessionEnd`), `netlog sessions [offset]`, and `--boot` / `-B` on `report` and `app`.
- **Timeline Aggregation & Time Units:** Added `QueryTimeline` (`--by hour|day|week|month` on `report`, `app`, `sessions <offset>`, and `--by hour` on `today`), expanded `--last` (`h`, `d`, `w`, `mo`, `y` with `1h` minimum granularity enforcement) and `--period` (`today`, `yesterday`, `week`, `last-week`, `month`, `last-month`, `year`, `all`, `boot`), and open-ended `--from`.
- **Interactive `netlog top` TUI:** Flicker-free ANSI/Unicode split dashboard with RX/TX sparklines, activity bars, and raw-mode keyboard shortcuts (`s`, `p`, `w`, `Space`, `r`, `q`).
- **IPC & Diagnostics:** Added `/run/netlog/netlogd.sock` (`netlog status`, `netlog doctor`, `completion`), `systemd` `Type=notify` (`sd_notify`), and kernel `diag_stats` (`map_full_drops`).
- **LAN, Protocol & App Grouping:** Enabled `track_lan = true` and `--scope all` by default, added TCP/UDP protocol breakdown (`-p`), interface tracking (`-i`), multi-process app grouping (`group_apps`), and ANSI colors across all CLI commands.

### Fixed & Hardened
- Switched eBPF map draining to atomic `BatchLookupAndDelete` and keyed `ProcResolver` cache by `(tgid, comm)`.
- Bounded `netlogd` pending buffer (`8192` entries), live IPC clients (`32`), and `ProcResolver` negative lookup TTL (`15s`).
- Fixed IPv4-mapped IPv6 (`::ffff:0:0/96`) double-counting in `udpv6_sendmsg` and unconnected UDP RX classification in `skb_consume_udp`.
- Hardened `packaging/netlogd.service`, `nfpm` scripts, and `install.sh`.

## [v1.0.0] - 2026-12-08

### Added
- Initial release with eBPF CO-RE collector (`netlogd`), SQLite WAL storage, `netlog` CLI (`today`, `report`, `app`, `version`), and systemd packaging.
