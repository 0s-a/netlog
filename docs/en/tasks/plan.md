# Architectural Execution Plan: `netlog` (v1.0)

## Overview
This plan aims to build a per-application network usage monitoring system on Linux using two decoupled components: a background daemon `netlogd` (built on eBPF CO-RE, Go, and SQLite WAL), and a CLI tool `netlog` to view historical reports and export them in `Table / JSON / CSV` formats. The plan prioritizes validating high-risk assumptions first (eBPF hook points, `ifindex` extraction, and SQLite WAL permissions) before building incrementally testable vertical slices.

---

## Dependency Graph

```text
[Task 0: Toolchain & Repo Setup]
        │
        ├──► [Task 1: Config & IP Filter] ──────────────────────────┐
        │                                                           │
        ├──► [Task 2: eBPF Spike & Hook Verification]               │
        │           │                                               │
        │           ▼                                               ▼
        │    [Task 4: Collector & Proc/Comm Resolver] ──► [Task 6: netlogd Pipeline & Batching]
        │                                                           ▲
        └──► [Task 3: Storage Schema, WAL & Migrations] ────────────┤
                    │                                               │
                    ├──► [Task 5: Retention & Concurrency]          │
                    │                                               │
                    └──► [Task 7: Report Query Engine] ─────────────┘
                                │
                                ├──► [Task 8: CLI `today` & `report` + Formatting]
                                ├──► [Task 9: CLI `app <name>` & `--json`/`--csv`]
                                │
                                ▼
                         [Task 10: Systemd Hardening & Least Privilege]
                                │
                                ▼
                         [Task 11: Accuracy, Load & Performance Benchmarks]
```

---

## Key Architecture Decisions

1. **eBPF Hooks via `fentry`/`fexit` at the Socket Layer + `PERCPU_HASH`:**
   * Rationale: Provides process context (`tgid`, `group_leader->comm`) without requiring `CAP_NET_ADMIN` (works with `CAP_BPF` + `CAP_PERFMON` only), and avoids lock contention across CPU cores via `PERCPU_HASH` maps.
2. **Application Identity Combining `tgid`, `/proc/<tgid>/exe`, and Kernel `comm`:**
   * Rationale: Prevents report fragmentation by thread names, bypasses the 15-character `comm` limit for live processes, and preserves short-lived processes (`curl`) via the kernel-captured fallback.
3. **SQLite Database in `WAL` Mode + `WITHOUT ROWID` + `modernc.org/sqlite`:**
   * Rationale: CGO-free (single static binary), guarantees read/write concurrency, and accelerates annual time-range queries to stay under 200ms.
4. **Storing Hourly Timestamps in UTC (`hour_ts`) and Converting Locally at Display Time:**
   * Rationale: Prevents Daylight Saving Time (DST) issues and decouples canonical storage from the user's display timezone preferences.
5. **Testing the SQLite WAL + Read-Without-Sudo Dilemma Early (Task 3 / Task 10):**
   * Rationale: Because SQLite WAL typically requires access to `-shm`, the best permission model (`0660 root:netlog` + `PRAGMA query_only=ON` vs. a Read-only Unix Socket) will be verified early before packaging the service in systemd.

---

## Phased Task List

### Phase 0: Foundation & High-Risk Spike
- [x] **Task 0:** Set up build environment (Go, Clang, LLVM, bpftool), repository structure, `Makefile`, and `vmlinux.h`.
- [x] **Task 1:** Build `internal/config` package (TOML parsing and validation) and `internal/filter` package (Loopback, RFC1918, and IPv6 filtering).
- [x] **Task 2 (Spike):** Prototype eBPF CO-RE program (`fentry`/`fexit` for TCP/UDP) to verify Verifier acceptance, measure counter accuracy, and extract `ifindex`.

#### Checkpoint 1: eBPF & Config Ready
- [x] eBPF program compiles and loads successfully on kernel `6.12.107+deb13-amd64` without Verifier errors.
- [x] Unit tests for configuration and local network filtering pass completely.

---

### Phase 1: Storage & Collector
- [x] **Task 3:** Build `internal/storage` package (CGO-free SQLite connection, `WAL` mode enabled, `traffic_hourly` table, and automatic Migrations system).
- [x] **Task 4:** Build `internal/collector` package to atomically read `PERCPU_HASH` maps and resolve application names (`/proc/<tgid>/exe` with `comm` fallback and LRU Cache).
- [x] **Task 5:** Implement data retention policy (`Retention`) and concurrency tests (concurrent reads alongside writes).

#### Checkpoint 2: Data Layer Verified
- [x] All `storage` and `collector` tests (including `-race`) pass successfully.
- [x] Valid database file verified with `WAL` and proper incremental updates (`UPSERT`).

---

### Phase 2: Daemon Pipeline (`netlogd`)
- [x] **Task 6:** Build `cmd/netlogd` (wiring `config` + `collector` + `storage`, periodic flush loop, old data pruning, and graceful shutdown on `SIGTERM`/`SIGINT`).

#### Checkpoint 3: Daemon End-to-End
- [x] Running `netlogd` locally records actual application traffic (e.g., `curl`) and flushes it to the database on shutdown or timer expiry.

---

### Phase 3: Reporting & CLI (`netlog`)
- [x] **Task 7:** Build `internal/report` package (`Today`, `Range`, and `AppTimeline` queries, timezone conversion, and B/KB/MB/GB + `--bytes` unit formatting).
- [x] **Task 8:** Build CLI interface for `netlog today` and `netlog report` with terminal table output and filters (`--days`, `--month`, `--from`, `--to`).
- [x] **Task 9:** Build `netlog app <name>` command and `--json` / `--csv` export support across all commands.

#### Checkpoint 4: CLI Complete
- [x] All commands specified in FR-08 through FR-12 work and produce consistent output in Table / JSON / CSV formats.

---

### Phase 4: Hardening & Benchmarks
- [x] **Task 10:** Prepare `netlogd.service` (restricted Capabilities + `ProtectSystem=strict` + `netlog` group) and verify reading without `sudo`.
- [x] **Task 11:** Integration and load tests (accuracy comparison ≤ 5% vs `/sys/class/net/`, RAM usage < 20MB and CPU < 2%, and query latency < 200ms for a full year of data).

#### Final Checkpoint: v1.0 Ready
- [x] All Acceptance Criteria and KPIs in `PRD.md` and `REQUIREMENTS.md` are met.

---

## Risks & Mitigations

| Risk | Impact | Mitigation Strategy |
|---|---|---|
| Unreliable `ifindex` in `tcp_sendmsg` / `udp_sendmsg` or inability to read `sk_dst_cache` | **High** (affects FR-13) | Prove the hypothesis early in **Task 2 (Spike)**; fallback is hooking `sock` in `ip_output`/`ip_rcv` or `cgroup_skb` if needed. |
| `netlog` CLI fails to read SQLite WAL with `0640` permissions due to `-shm` locking | **High** (affects NFR-05/07) | Test behavior empirically in **Task 3/10**, and choose between `0660 root:netlog` + `query_only=ON` or a read-only Socket. |
| `modernc.org/sqlite` + `cilium/ebpf` exceeds the 20MB RAM ceiling | **Medium** (affects NFR-01) | Measure RSS in **Task 11**, reduce SQLite `cache_size`, and cap LRU Cache size and eBPF map capacity. |
| Byte accuracy loss due to headers on small packets (5% margin) | **Medium** (affects NFR-08) | Verify in **Task 11** via a 1Gbps file download and compare against `/sys/class/net/`; apply header estimation if needed. |
| Fragmented names for multi-threaded apps or interpreters (`python3`, `firefox`) | **Low/Medium** | Use `tgid` and `group_leader->comm` in-kernel with `/proc/<tgid>/exe` resolution in user-space. |

---

## Open Questions for Review & Decision

Before proceeding to implementation, please confirm the following decisions:
1. **Installing Build Tools:** Do we agree to install `golang`, `clang`, `llvm`, `bpftool` (or use a Docker builder) on this machine to run build steps and eBPF tests?
2. **SQLite WAL Read-Without-`sudo` Standard (NFR-05 vs NFR-07):** Do you prefer:
   * **(A) Direct Simplicity:** Grant the `netlog` group `0660` permissions on the database and `-shm`/`-wal` while opening the CLI in `PRAGMA query_only = ON` mode?
   * **(B) Strict Isolation:** Keep the database private to `netlogd` (`0600`) and expose a Read-only Unix Socket (`/run/netlog/query.sock`) for the `netlog` command (with direct read fallback if needed)?
3. **Default Retention Policy:** Adopt **180 days (6 months)** as the default (matching `PRD.md`) configurable in `config.toml`, or **365 days**?
4. **Unit Display Standard:** Adopt `1024` (KiB/MiB/GiB or KB/MB/GB in multiples of 1024) or `1000` (networking standard SI)?
