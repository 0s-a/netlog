# Technical & Architectural Specification: `netlog` (v1.0 - CLI Edition)

This document is the unified engineering reference resulting from analyzing and reviewing both [PRD.md](PRD.md) and [REQUIREMENTS.md](REQUIREMENTS.md), and serves as the verification checkpoint before starting software implementation.

---

## 1. Requirements Review & Reconciliation

### 1.1 Observed Environment
* **OS & Kernel:** Linux kernel `6.12.107+deb13-amd64` (compatible with the ≥ 5.8 requirement).
* **BTF / CO-RE Support:** `/sys/kernel/btf/vmlinux` is available and enabled.
* **Current Network Interfaces:** `lo`, `enp2s0`, `wlp3s0`, `docker0`, several `br-*` bridges, `veth*` interfaces, and `pan1` — which underscores the importance of interface and container filtering in the design.
* **Currently Available Build Tools:** `git`, `gcc`, `make`, `sqlite3`.
* **Missing Build Tools (prerequisite before development):** `go`, `clang`, `llvm`, `bpftool` (to generate `vmlinux.h`, compile eBPF programs, and generate `bpf2go` files).

### 1.2 Discrepancies & Conflicts Found Between PRD and REQUIREMENTS
| Item | In `PRD.md` | In `REQUIREMENTS.md` | Proposed Implementation Decision |
|---|---|---|---|
| **Data Retention Policy** | Default 6 months (180 days) with automatic deletion (§4.2) | Example 365 days, with automatic or manual deletion (FR-07) | Set `retention_days = 180` by default in `config.toml` with periodic cleanup in `netlogd`, plus an optional `netlog prune --older-than <days>` or `--dry-run` command if needed. |
| **Live vs. Historical Reports** | v1.0 focuses on historical reports and CLI (§7 excludes TUI) | Introduction mentions "historical and live reports" (§1) without a `live`/`top` command in FR-08..12 | Rely on `today`, `report`, `app` commands in v1.0. To refresh `today` data near-real-time, consider supporting `SIGUSR1` or reducing the flush interval in configuration. |
| **SQLite WAL Read Permissions Without sudo** | Read without `sudo` (§4.3) | `netlog` group owns the database read-only + `WAL` (NFR-05, NFR-07) | **Critical Technical Note:** SQLite `WAL` mode requires writing/modifying the `-shm` file even when reading (`mode=ro`) unless the file is opened for writing or a Socket is used. (See §3.3 for architectural solutions). |
| **Network Interface Selection (`eth0` vs `all`)** | Monitor internet traffic and ignore LAN/Loopback (§4.1) | Option `interface = "all"` or a specific interface like `eth0` (FR-13) | Align the eBPF design decision so that it provides `ifindex` when filtering by a specific interface (see §3.1). |
| **Unit Calculation (1000 vs 1024)** | Unspecified | Display B, KB, MB, GB with `--bytes` option (FR-12) | Explicitly standardize on **SI (1000)** or **IEC (1024)**; **1024 (KiB/MiB/GiB or KB/MB/GB in multiples of 1024)** is recommended as default with clear documentation or adding `--si`. |

### 1.3 Assumptions to Confirm
1. The v1.0 target architecture is `x86_64` (with `arm64` support possible later via CO-RE).
2. `netlog` monitors `IPv4` and `IPv6` traffic for `TCP` and `UDP` protocols only (excluding ICMP/ARP/raw).
3. Aggregation in the database is performed at the **hourly level in local time converted from UTC Epoch** (`hour_ts` stored as a UTC Unix Timestamp rounded down to the start of the hour) to ensure accurate calculations across Daylight Saving Time (DST) transitions.
4. Docker/Container processes on the same host appear with their process names (`comm` / `exe`) when traversing the Host Network Namespace; if they run in a separate Network Namespace, kernel hooks must capture socket traffic regardless of namespace (with an option to filter the `docker0` interface/bridge when needed).

---

## 2. Tech Stack & Project Structure

### 2.1 Tech Stack
* **Programming Language:** Go 1.23+ (standalone CGO-free binaries).
* **eBPF Engine:** `github.com/cilium/ebpf` + `bpf2go` (with `clang`/`llvm` at build time only).
* **SQLite Library:** `modernc.org/sqlite` (Pure Go, CGO-free per NFR-11).
* **Configuration File:** `github.com/BurntSushi/toml` (lightweight and standard for TOML).
* **CLI Framework:** `github.com/spf13/cobra` or `stdlib flag` + simple subcommands (`cobra` or a lightweight router is preferred to keep memory usage and binary size small).

### 2.2 Project Structure
```text
netlog/
├── PRD.md
├── REQUIREMENTS.md
├── SPEC.md
├── tasks/
│   ├── plan.md
│   └── todo.md
├── Makefile                  # Build, eBPF generation, and test commands
├── go.mod
├── go.sum
├── bpf/
│   ├── headers/
│   │   └── vmlinux.h         # Generated via bpftool btf dump
│   ├── netlog.bpf.c          # eBPF CO-RE C code
│   └── gen.go                # //go:generate go run github.com/cilium/ebpf/cmd/bpf2go directive
├── cmd/
│   ├── netlogd/
│   │   └── main.go           # Background daemon entry point
│   └── netlog/
│       └── main.go           # CLI tool entry point
├── internal/
│   ├── config/               # Reading and validating /etc/netlog/config.toml
│   ├── collector/            # Loading eBPF programs, reading maps, and resolving app names
│   ├── storage/              # SQLite layer, WAL, Migrations, Batch Upsert, Retention
│   ├── report/               # Report queries, Today/Range aggregation, Table/JSON/CSV formatting
│   └── filter/               # IPv4/IPv6 Loopback & RFC1918/ULA/Link-Local matching
└── packaging/
    ├── netlogd.service       # Hardened systemd unit file
    ├── config.toml.example   # Default configuration template
    └── sysusers-tmpfiles/    # Definition for netlog group and /var/lib/netlog path
```

---

## 3. Critical Architectural Decisions (Deep Technical Analysis)

### 3.1 eBPF Hook Strategy
This decision represents the highest technical risk and must be resolved and verified early:

* **Why not `tc`, `xdp`, or `cgroup_skb` alone?**
  * `tc`/`xdp` operate at the packet layer (SoftIRQ) and do not have process context (`current` PID/comm); they also require `CAP_NET_ADMIN` (not listed in NFR-04).
  * `cgroup_skb` requires cgroup attachment privileges (`CAP_NET_ADMIN` on most kernels) and does not directly provide `comm` without a `sock_cookie -> pid/comm` mapping.
* **Recommended Approach: `fentry` / `fexit` (or `kprobe` as fallback) at the Socket layer:**
  * **TCP TX:** `fentry/tcp_sendmsg` (or `fexit/tcp_sendmsg` to read the actual sent byte count from the return value `ret > 0`).
  * **TCP RX:** `fentry/tcp_cleanup_rbuf(struct sock *sk, int copied)` where `copied > 0` represents the bytes read by the user application in its own context!
  * **UDP TX:** `fexit/udp_sendmsg` and `fexit/udpv6_sendmsg` (return value represents sent bytes).
  * **UDP RX:** `fexit/udp_recvmsg` and `fexit/udpv6_recvmsg` (return value > 0 represents received UDP payload in the receiving process context).
  * **Capabilities Note:** All `fentry`/`fexit`/`kprobe` hooks run with `CAP_BPF` + `CAP_PERFMON` only (100% compliant with NFR-04).
* **Accuracy & Interface Filtering Note (NFR-08 & FR-13):**
  1. **5% Margin (Headers Overhead):** Hooks at `tcp_sendmsg`/`tcp_cleanup_rbuf` measure **application payload**, whereas `/sys/class/net/<iface>/statistics/` counters measure **full Ethernet frames** (including IP/TCP/UDP headers and TCP retransmissions). For large packets (MTU 1500), the difference is ~3.5%–4.5% (within the 5% margin); for very small packets, the gap may be larger.
  2. **Determining `ifindex` in `fentry/tcp_sendmsg`:** From `sk->__sk_common.skc_bound_dev_if` or via `sk->sk_dst_cache->dev->ifindex`. The reliability of reading `sk_dst_cache->dev->ifindex` for standard connections and unconnected UDP must be tested in an early prototype (Spike) to ensure `interface = "eth0"` filtering works accurately.

### 3.2 Process & App Resolution
* Inside the kernel: use `(u32)(bpf_get_current_pid_tgid() >> 32)` to obtain the **TGID** (main process ID, not thread ID), along with `bpf_get_current_uid_gid()` and `bpf_get_current_comm()`.
* Why `tgid`? Because a browser like Firefox spawns dozens of threads with different names; using `tgid` together with reading `group_leader->comm` (via CO-RE: `task = bpf_get_current_task_btf(); task->group_leader->comm`) groups all threads of a single process under one consistent name!
* In `netlogd` (User-space): when a new `tgid` appears while reading the eBPF map, attempt to read `/proc/<tgid>/exe` (requires `CAP_DAC_READ_SEARCH` for protected processes) to get the full executable name (beyond the 15-character `comm` limit) and store it in an in-memory LRU/TTL Cache; if the process is short-lived and exited before reading, fall back directly to the kernel-captured `comm` (fulfilling FR-02).

### 3.3 Solving the SQLite WAL Read-Without-Sudo Dilemma (NFR-05 & NFR-07)
* **Problem:** In SQLite with `journal_mode=WAL`, when a client (`netlog` CLI) opens the database with read-only file permissions (`0640 root:netlog`) without write access to the `-shm` file, SQLite typically fails with `readonly database` because WAL shared memory (`-shm`) requires write permission (unless `immutable=1` is used, which breaks concurrency with the live writer `netlogd`!).
* **Available Options (one must be finalized before implementation):**
  1. **Option A (Recommended for security):** Run `netlogd` with its own database `0640 netlog:netlog`, and expose a read-only **Unix Domain Socket** (`/run/netlog/query.sock`) with `0660 root:netlog` permissions so the `netlog` tool queries the socket or reads the DB directly if the service is stopped. *(Note: verify compatibility with NFR-05, which mentions "assigning database ownership to the netlog group" vs. separating direct read access).*
  2. **Option B (Simpler and direct with NFR-05):** Set `/var/lib/netlog` directory permissions to `0750 netlog:netlog` and files to `0660 netlog:netlog` for users added to the `netlog` group (already authorized per NFR-05), opening the connection from `netlog` CLI with `PRAGMA query_only = ON;` while allowing SQLite to use `-shm` properly — or test `modernc.org/sqlite` behavior with `0640` and `WAL` empirically on this system early on!

### 3.4 eBPF Map Structure & Zero-Drop Batching
* **Kernel Map:** `BPF_MAP_TYPE_PERCPU_HASH` (or `BPF_MAP_TYPE_HASH` with an initial size of 8192 entries) keyed by:
  ```c
  struct traffic_key_t {
      u32 tgid;
      u32 ifindex;
      char comm[16];
  };
  struct traffic_val_t {
      u64 rx_bytes;
      u64 tx_bytes;
  };
  ```
* Using `PERCPU_HASH` avoids lock contention across CPU cores under high load (1Gbps+) and achieves < 1% CPU usage.
* Every 60 seconds (`flush_interval_sec`), `netlogd` reads the keys, deletes the read entries (using `BatchLookupAndDelete` or atomic `Lookup` + `Delete` per key), aggregates them by `app_name` (after applying the `excluded_apps` list), and writes them in a single SQLite transaction (`BEGIN IMMEDIATE ... COMMIT`).

### 3.5 SQLite Schema & Migrations
```sql
-- PRAGMA journal_mode = WAL;
-- PRAGMA synchronous = NORMAL;
-- PRAGMA busy_timeout = 5000;

CREATE TABLE IF NOT EXISTS schema_migrations (
    version     INTEGER PRIMARY KEY,
    applied_at  INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS traffic_hourly (
    hour_ts   INTEGER NOT NULL, -- UTC Unix timestamp rounded down to the hour (ts - ts%3600)
    app_name  TEXT    NOT NULL, -- Resolved application name
    rx_bytes  INTEGER NOT NULL DEFAULT 0 CHECK (rx_bytes >= 0),
    tx_bytes  INTEGER NOT NULL DEFAULT 0 CHECK (tx_bytes >= 0),
    PRIMARY KEY (hour_ts, app_name)
) WITHOUT ROWID;

CREATE INDEX IF NOT EXISTS idx_traffic_app_hour ON traffic_hourly (app_name, hour_ts);
```
* **Why `WITHOUT ROWID`?** Because the primary key `(hour_ts, app_name)` is composite and unique; using `WITHOUT ROWID` roughly halves the database size and speeds up `UPSERT` operations and time-range queries so any report executes in < ~10–50ms (well below the 200ms ceiling in NFR-03).
* **Cumulative Aggregation (`UPSERT`):**
  ```sql
  INSERT INTO traffic_hourly (hour_ts, app_name, rx_bytes, tx_bytes)
  VALUES (?, ?, ?, ?)
  ON CONFLICT (hour_ts, app_name) DO UPDATE SET
      rx_bytes = rx_bytes + excluded.rx_bytes,
      tx_bytes = tx_bytes + excluded.tx_bytes;
  ```

---

## 4. Config & CLI Contracts

### 4.1 Configuration File (`/etc/netlog/config.toml`)
```toml
[storage]
db_path = "/var/lib/netlog/netlog.db"
flush_interval_sec = 60
retention_days = 180

[network]
interface = "all"          # "all" or an interface name such as "enp2s0" or "wlp3s0"
ignore_loopback = true
ignore_lan_ipv4 = true     # 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16, 169.254.0.0/16
ignore_lan_ipv6 = true     # fc00::/7 (ULA), fe80::/10 (Link-Local)

[filtering]
excluded_apps = []         # Example: ["sshd", "avahi-daemon"]
```

### 4.2 CLI Interface (`netlog` CLI)
* **Commands:**
  * `netlog today [--json | --csv] [--bytes] [--limit N] [--config PATH]`
  * `netlog report [--days N | --month YYYY-MM | --from YYYY-MM-DD --to YYYY-MM-DD] [--json | --csv] [--bytes] [--limit N]`
  * `netlog app <name> [--days N | --from ... --to ...] [--by hour|day] [--json | --csv] [--bytes]`
  * `netlog version`
* **Unified JSON Format:**
  ```json
  {
    "period": { "from": "2026-12-08T00:00:00+03:00", "to": "2026-12-08T23:59:59+03:00" },
    "unit": "bytes",
    "total": { "rx_bytes": 1048576, "tx_bytes": 262144, "total_bytes": 1310720 },
    "apps": [
      { "app": "firefox", "rx_bytes": 1048576, "tx_bytes": 262144, "total_bytes": 1310720 }
    ]
  }
  ```
* **Unified CSV Format:**
  * For general commands (`today`, `report`): `app,rx_bytes,tx_bytes,total_bytes`
  * For `app <name>` command: `timestamp,rx_bytes,tx_bytes,total_bytes`

---

## 5. Commands, Boundaries, and Testing Strategy

### 5.1 Build & Test Commands
```bash
# Generate eBPF bindings + build binaries
make generate
make build            # Produces bin/netlogd and bin/netlog (CGO_ENABLED=0)

# Tests and verification
go test ./...
go test -race ./internal/...
sudo go test -tags=integration ./internal/collector/...   # Live kernel eBPF integration tests
golangci-lint run                                       # When available, or go vet ./...
```

### 5.2 Testing Strategy
1. **Unit Tests (no special privileges):**
   * IPv4/IPv6 filtering logic (Loopback, RFC1918, ULA, Link-Local, Public IPs).
   * Hour rounding and timezone calculations (`today`, `--days`, `--month`, `--from/--to`).
   * Unit formatting, `--json` / `--csv`, and input validation.
   * `storage` layer: Migrations, `UPSERT`, concurrency under `WAL`, and `Retention` policy.
2. **eBPF Integration Tests (`-tags=integration`):**
   * Load the eBPF program on the current kernel and verify it passes the **eBPF Verifier**.
   * Generate local traffic (`127.0.0.1`) and verify it is excluded when `ignore_loopback` is enabled.
   * Transfer a known volume over TCP/UDP and compare it against the recorded counter and official `/sys/class/net/<iface>/statistics/` counters to ensure error margin ≤ 5%.
3. **Performance & Resource Testing:**
   * Measure RSS Memory (< 20MB) and CPU usage (< 2%) of `netlogd` during high-speed data transfer, and measure `netlog report` query latency (< 200ms) on a database containing a full year of synthetically generated data (e.g., 50 apps × 8760 hours ≈ 438k rows).

### 5.3 Boundaries
* **Always:** Run `go vet ./...` and `go test ./...` after every change; close all SQLite and eBPF resources with `Close()` on shutdown; validate config values and boundary input dates.
* **Ask First:** Before installing system packages (`apt install`); before modifying the database schema once established; before choosing the final solution for `SQLite WAL -shm` permissions; before installing systemd files in `/etc/systemd/system/`.
* **Never:** Write data to disk per network packet; use `CGO_ENABLED=1`; bypass or disable input validation; require running `netlog` CLI as `root`.
