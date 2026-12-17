# `netlog` Architecture

[العربية](../ar/ARCHITECTURE.md) | **English**

`netlog` is a lightweight Linux per-application network bandwidth monitor built around eBPF kernel probes, a minimal Go daemon (`netlogd`), an embedded SQLite WAL database, and a zero-dependency CLI/TUI (`netlog`).

```
Linux Kernel (eBPF kprobes)
   │  tcp_sendmsg, tcp_cleanup_rbuf, udp_sendmsg, udpv6_sendmsg, skb_consume_udp
   ▼
PERCPU_HASH (traffic_stats, 4096) + PERCPU_ARRAY (diag_stats)
   │  BatchLookupAndDelete (60s flush, or 1s while `netlog top` is connected)
   ▼
netlogd (Go daemon, ~8–10 MiB VmRSS)
   ├─► ProcResolver: (tgid, comm) cache + /proc/<tgid>/exe + App Grouping
   ├─► BootSessionManager: /proc/sys/kernel/random/boot_id + unix.Sysinfo
   ├─► SQLite WAL (v7): traffic_hourly, traffic_daily, boot_sessions
   └─► Unix Socket (/run/netlog/netlogd.sock, 0660 root:netlog)
          ▲
          │  /status, /live (NDJSON)
          ▼
netlog CLI & TUI (read-only SQLite + IPC)
```

---

## 1. Kernel Layer (`bpf/netlog.bpf.c`)

- **Hooks (CO-RE kprobes):**
  - `tcp_sendmsg`, `tcp_cleanup_rbuf` (TCP TX/RX)
  - `udp_sendmsg`, `udpv6_sendmsg`, `skb_consume_udp` (UDP TX/RX, including unconnected sockets and IPv4-mapped IPv6 `::ffff:0:0/96` deduplication)
- **Map & Key (`struct traffic_key_t`, 28 bytes):**
  - `tgid` (`__u32`), `ifindex` (`__u32`), `is_lan` (`__u8`), `proto` (`__u8`, `6`=TCP / `17`=UDP), `pad[2]`, `comm[16]`.
  - `traffic_stats` uses `BPF_MAP_TYPE_PERCPU_HASH` (`max_entries = 4096`).
  - `diag_stats` (`BPF_MAP_TYPE_PERCPU_ARRAY`) tracks `map_full_drops`.
- **Classification:** Loopback (`127.0.0.0/8`, `::1`) is ignored by default; RFC1918 / link-local / multicast / broadcast / IPv6 ULA are tagged `is_lan = 1` when `track_lan = true` (default).

---

## 2. Daemon (`cmd/netlogd`) & Collector (`internal/collector`)

- **Zero-Loss Batch Flush:** Uses `BatchLookupAndDelete` to atomically read and clear kernel map entries in a single syscall.
- **Process Resolution & Grouping:** `ProcResolver` keys its cache by `(tgid, comm)` (preventing TGID reuse misattribution), resolves `/proc/<tgid>/exe` with `comm` fallback, and normalizes multi-process apps (browsers, Electron) when `group_apps = true`.
- **Boot Sessions:** On startup, `netlogd` reads `/proc/sys/kernel/random/boot_id` and `unix.Sysinfo` uptime to call `EnsureBootSession`, attaches `session_id` to every hourly record, and updates `ended_at` after each flush and on `SIGTERM`/`SIGINT`.
- **Lazy Live Streaming:** The 1-second eBPF sampling ticker runs **only** while at least one client is connected to `/live` on `/run/netlog/netlogd.sock`.
- **Systemd Integration:** `Type=notify` (`sd_notify` `READY=1` / `STOPPING=1`), `CAP_BPF` + `CAP_PERFMON` + `CAP_DAC_READ_SEARCH`, `GOGC=50`, `GOMEMLIMIT=32MiB`.

---

## 3. Storage (`internal/storage`, Schema v7)

- **SQLite WAL Mode** (`modernc.org/sqlite`, `CGO_ENABLED=0`, `cache_size = -1000`):
  - `boot_sessions (id, boot_id, started_at, ended_at)`
  - `traffic_hourly (hour_ts, session_id, app_name, iface, is_lan, proto, rx_bytes, tx_bytes)` — `WITHOUT ROWID`, keyed by `(hour_ts, session_id, app_name, iface, is_lan, proto)`
  - `traffic_daily (day_ts, app_name, iface, is_lan, proto, rx_bytes, tx_bytes)` — pre-aggregated daily rollups for fast multi-month/year queries
- **Retention (`PruneOlderThanWithActive`):** Removes expired `traffic_hourly`, `traffic_daily`, and orphaned `boot_sessions` while preserving the currently active boot session.

---

## 4. Query Engine & CLI (`internal/report`, `cmd/netlog`)

- **Hybrid Summary Queries:** Uses `traffic_daily` for full UTC days and `traffic_hourly` for boundary hours; queries `traffic_hourly` directly when filtering by `session_id`.
- **Timeline Queries (`QueryTimeline`):** Aggregates traffic across `hour`, `day`, `week` (`YYYY-Www`), and `month` (`YYYY-MM`).
- **Terminal Intelligence:** Auto-detects TTY, respects `--no-color` and `NO_COLOR`, and provides flicker-free ANSI/Unicode rendering in `netlog top` using `golang.org/x/sys/unix` raw mode.
