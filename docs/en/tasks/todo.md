# Implementation Task List: `netlog` (v1.0)

> Reference: [PRD.md](../PRD.md) | [REQUIREMENTS.md](../REQUIREMENTS.md) | [SPEC.md](../SPEC.md) | [plan.md](plan.md)

---

## Task 0: Build Environment Setup & Repository Structure

**Description:** Verify availability of Go and eBPF build tools (`go`, `clang`, `llvm-strip`, `bpftool`) and install/configure them, then initialize `go.mod`, `Makefile`, directory structure, and generate `bpf/headers/vmlinux.h` from `/sys/kernel/btf/vmlinux`.

**Acceptance criteria:**
- [x] `go version`, `clang --version`, `bpftool version` commands succeed.
- [x] `bpf/headers/vmlinux.h` exists and is generated from the current kernel.
- [x] `go.mod` and `Makefile` exist with `generate`, `build`, `test`, `clean` targets.

**Verification:**
- [x] Tests pass: `go test ./...`
- [x] Build succeeds: `make --dry-run build`
- [x] Manual check: Verify size and validity of `bpf/headers/vmlinux.h` via `head -n 20 bpf/headers/vmlinux.h`.

**Dependencies:** None

**Files likely touched:**
- `go.mod`
- `Makefile`
- `bpf/headers/vmlinux.h`
- `packaging/config.toml.example`

**Estimated scope:** Medium (3-4 files)

---

## Task 1: Configuration & Local Network Filtering (`config` & `filter`)

**Description:** Implement parsing and validation of `/etc/netlog/config.toml` with safe defaults, and build IP address filtering logic (Loopback, IPv4 RFC1918/Link-Local, and IPv6 ULA/Link-Local) to be used for verification and alignment with in-kernel eBPF filtering logic.

**Acceptance criteria:**
- [x] Load `config.toml` using defaults when optional fields are omitted (e.g., `flush_interval_sec = 60`, `retention_days = 180`).
- [x] Reject invalid values (e.g., `flush_interval_sec <= 0` or empty database path) with a clear error message.
- [x] `ShouldIgnoreIP(ip netip.Addr, cfg NetworkConfig) bool` accurately distinguishes between `127.0.0.0/8`, `::1`, `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `169.254.0.0/16`, `fc00::/7`, `fe80::/10`, and public internet addresses.

**Verification:**
- [x] Tests pass: `go test -v ./internal/config/... ./internal/filter/...`
- [x] Build succeeds: `go build ./internal/...`
- [x] Manual check: Verify edge-case IPv4/IPv6 test table (e.g., `172.15.255.255` vs. `172.16.0.1`).

**Dependencies:** Task 0

**Files likely touched:**
- `internal/config/config.go`
- `internal/config/config_test.go`
- `internal/filter/ip.go`
- `internal/filter/ip_test.go`

**Estimated scope:** Medium (4 files)

---

## Task 2 (Spike): eBPF CO-RE Prototype & Kernel Verification

**Description:** Write `bpf/netlog.bpf.c` and generate Go bindings via `bpf2go` to verify eBPF Verifier acceptance for TCP/UDP hooks (`fentry`/`fexit`), and verify extraction of `tgid`, `group_leader->comm`, IPv4/IPv6 filtering, and interface (`ifindex`) filtering in-kernel.

**Acceptance criteria:**
- [ ] Compile `bpf/netlog.bpf.c` and generate `bpf2go` files without warnings or errors.
- [ ] Successfully load and attach the program on the current kernel using a dedicated integration test.
- [ ] Empirically verify accurate `ifindex` extraction, `127.0.0.1` exclusion, and TCP/UDP byte counting.

**Verification:**
- [ ] Tests pass: `sudo go test -v -tags=integration ./bpf/...`
- [ ] Build succeeds: `make generate`
- [ ] Manual check: Run a `curl` request to `127.0.0.1` and an external request, observing only the latter appearing in the `PERCPU_HASH` map.

**Dependencies:** Task 0

**Files likely touched:**
- `bpf/netlog.bpf.c`
- `bpf/gen.go`
- `bpf/ebpf_integration_test.go`

**Estimated scope:** Medium (3 files)

---

## Checkpoint 1: After Tasks 0-2 (Foundation & Risk Verification)
- [ ] Build tools are ready and `make generate` succeeds.
- [ ] eBPF program passes the Verifier and accurately records TCP/UDP, `ifindex`, and `comm`.
- [ ] `config` and `filter` tests pass successfully.
- [ ] Review Spike results with the user before expanding into remaining layers.

---

## Task 3: SQLite Storage Layer, WAL & Migrations

**Description:** Build `internal/storage` package using CGO-free `modernc.org/sqlite`, configuring `WAL` mode, creating the `traffic_hourly` (`WITHOUT ROWID`) table, `schema_migrations` table, and cumulative insertion (`UpsertBatch`) functions.

**Acceptance criteria:**
- [ ] Opening the database enables `journal_mode=WAL`, `synchronous=NORMAL`, and `busy_timeout=5000`.
- [ ] Initial migration is applied automatically on a new database and skipped on an already-migrated database.
- [ ] Calling `UpsertBatch` twice for the same `(hour_ts, app_name)` accumulates `rx_bytes` and `tx_bytes` without overwriting them.

**Verification:**
- [ ] Tests pass: `go test -v ./internal/storage/...`
- [ ] Build succeeds: `CGO_ENABLED=0 go build ./internal/storage/...`
- [ ] Manual check: Inspect the resulting schema in a temporary database via `sqlite3 <db> ".schema"`.

**Dependencies:** Task 0

**Files likely touched:**
- `internal/storage/sqlite.go`
- `internal/storage/migrations.go`
- `internal/storage/sqlite_test.go`

**Estimated scope:** Medium (3 files)

---

## Task 4: eBPF Collector Engine & App Name Resolution (`internal/collector`)

**Description:** Build a Go layer over `bpf2go` bindings to periodically read and atomically clear `PERCPU_HASH` maps, inject filter settings (Loopback/LAN/Interface) into eBPF `.rodata` variables, and resolve app names via `/proc/<tgid>/exe` + LRU Cache with `comm` fallback for exited processes.

**Acceptance criteria:**
- [ ] Sum values across all CPU cores (`PERCPU`) per key and delete the key from the map without losing bytes between reads.
- [ ] Apply the `excluded_apps` list before returning the batch.
- [ ] Resolve executable name from `/proc/<tgid>/exe` when the process exists, falling back to `comm` when it has exited.

**Verification:**
- [ ] Tests pass: `go test -race -v ./internal/collector/...`
- [ ] Build succeeds: `go build ./internal/collector/...`
- [ ] Manual check: Unit test with a Mock Map + `/proc/self/exe` test on the current process.

**Dependencies:** Task 1, Task 2

**Files likely touched:**
- `internal/collector/collector.go`
- `internal/collector/proc_resolver.go`
- `internal/collector/proc_resolver_test.go`
- `internal/collector/collector_test.go`

**Estimated scope:** Medium (4 files)

---

## Task 5: Data Retention Policy & Concurrency Tests

**Description:** Add `PruneOlderThan(cutoff time.Time)` in `internal/storage` to delete records older than `retention_days`, and add concurrency tests simulating concurrent reads alongside continuous writes under `WAL`, verifying read-only database open mode.

**Acceptance criteria:**
- [x] Delete all rows with `hour_ts < cutoffUnix` while keeping newer records intact.
- [x] Run a concurrent reader (`OpenReadOnly`) while executing 100 consecutive `UpsertBatch` operations without `SQLITE_BUSY` or `database is locked` errors.
- [x] Accurately return the number of deleted rows for logging.

**Verification:**
- [x] Tests pass: `go test -race -v ./internal/storage/...`
- [x] Build succeeds: `go build ./internal/storage/...`
- [ ] Manual check: Verify read-only behavior under a non-owner user/group (if possible) to confirm the `-shm` solution.

**Dependencies:** Task 3

**Files likely touched:**
- `internal/storage/retention.go`
- `internal/storage/retention_test.go`

**Estimated scope:** Small (2 files)

---

## Checkpoint 2: After Tasks 3-5 (Data & Collector Layer Verified)
- [ ] All `storage` and `collector` tests pass with `-race`.
- [ ] `WAL`, `Retention`, and `Batch Upsert` mechanisms are fully verified.

---

## Task 6: Background Daemon (`cmd/netlogd`)

**Description:** Wire `config`, `collector`, and `storage` inside `cmd/netlogd/main.go` to run the periodic aggregation loop (`flush_interval_sec`), daily cleanup ticker (`retention_days`), and `SIGTERM`/`SIGINT` signal handling to safely flush the final batch before exiting.

**Acceptance criteria:**
- [ ] On startup: load config, initialize database, load eBPF programs, and start flush ticker.
- [ ] On receiving `SIGINT` or `SIGTERM`: flush remaining data in eBPF maps to SQLite before exiting with code `0`.
- [ ] Support `--config` flag to pass a custom config file path during development and testing.

**Verification:**
- [ ] Tests pass: `go test -race ./cmd/netlogd/...`
- [ ] Build succeeds: `CGO_ENABLED=0 go build -o bin/netlogd ./cmd/netlogd`
- [ ] Manual check: Run `sudo ./bin/netlogd --config ...` with `curl`, then send `SIGTERM` and verify data is saved in SQLite.

**Dependencies:** Task 1, Task 4, Task 5

**Files likely touched:**
- `cmd/netlogd/main.go`
- `cmd/netlogd/daemon.go`
- `cmd/netlogd/daemon_test.go`

**Estimated scope:** Medium (3 files)

---

## Checkpoint 3: After Task 6 (Daemon End-to-End)
- [ ] `netlogd` daemon runs stably, flushes real network traffic to SQLite, and shuts down gracefully.

---

## Task 7: Report Query Engine & Unit Formatting (`internal/report`)

**Description:** Build the query and presentation layer in `internal/report` to support `Today` reports, historical `Range` reports (by days/month/from-to), and `AppTimeline` (by hour or day), with automatic byte formatting (`B, KB, MB, GB` or raw `--bytes`).

**Acceptance criteria:**
- [ ] Calculate "today", `--month YYYY-MM`, and `--from`/`--to` boundaries in local time and convert them to UTC `hour_ts`.
- [ ] Sort results descending by `rx_bytes + tx_bytes`.
- [ ] `FormatBytes` converts values accurately with `--bytes` support, and `JSON` / `CSV` formatters produce consistent structures matching the `SPEC.md` contract.

**Verification:**
- [ ] Tests pass: `go test -v ./internal/report/...`
- [ ] Build succeeds: `go build ./internal/report/...`
- [ ] Manual check: Test midnight boundaries and local timezones using fixed test data.

**Dependencies:** Task 3

**Files likely touched:**
- `internal/report/query.go`
- `internal/report/format.go`
- `internal/report/query_test.go`
- `internal/report/format_test.go`

**Estimated scope:** Medium (4 files)

---

## Task 8: `netlog today` and `netlog report` CLI

**Description:** Create `cmd/netlog` and implement `today` and `report` subcommands supporting `--days`, `--month`, `--from`, `--to`, `--bytes`, `--limit`, `--config` flags and rendering a sorted, readable terminal table.

**Acceptance criteria:**
- [ ] `netlog today` displays today's usage sorted descending with a totals row.
- [ ] `netlog report` validates against conflicting flags (e.g., `--days` and `--month` together) and displays a clear error on invalid date formats.
- [ ] When no data exists for the specified period, exit with code `0` and display a clear message (or valid empty JSON/CSV).

**Verification:**
- [ ] Tests pass: `go test -v ./cmd/netlog/...`
- [ ] Build succeeds: `CGO_ENABLED=0 go build -o bin/netlog ./cmd/netlog`
- [ ] Manual check: Run `./bin/netlog today` and `./bin/netlog report --days 7` against the database generated in Checkpoint 3.

**Dependencies:** Task 1, Task 7

**Files likely touched:**
- `cmd/netlog/main.go`
- `cmd/netlog/cmd_report.go`
- `cmd/netlog/cmd_report_test.go`

**Estimated scope:** Medium (3 files)

---

## Task 9: `netlog app <name>` Command and `--json` / `--csv` Export

**Description:** Add the `netlog app <name>` subcommand to display the time breakdown of a specific application (`--by hour|day`) and add `--json`, `--csv`, and `version` support across all report commands.

**Acceptance criteria:**
- [ ] `netlog app firefox --by day` shows the daily log for the app, and `--by hour` shows the hourly log.
- [ ] Enabling `--json` or `--csv` in `today`, `report`, and `app` prints valid programmatic output free of any extra text or table decorations (valid for `jq`).
- [ ] Reject enabling both `--json` and `--csv` simultaneously with a clear error message and non-zero exit code.

**Verification:**
- [ ] Tests pass: `go test -v ./cmd/netlog/...`
- [ ] Build succeeds: `make build`
- [ ] Manual check: Pipe output to `jq .` to verify JSON validity, and inspect CSV columns.

**Dependencies:** Task 8

**Files likely touched:**
- `cmd/netlog/cmd_app.go`
- `cmd/netlog/cmd_app_test.go`
- `cmd/netlog/main.go`

**Estimated scope:** Medium (3 files)

---

## Checkpoint 4: After Tasks 7-9 (CLI Complete)
- [ ] All CLI commands (`today`, `report`, `app`, `version`) work with `--json`, `--csv`, `--bytes`.
- [ ] `make build` produces two standalone binaries (`bin/netlogd` and `bin/netlog`) with `CGO_ENABLED=0`.

---

## Task 10: Systemd Hardening & Least Privilege

**Description:** Create packaging and service files (`packaging/netlogd.service`, `packaging/netlog.sysusers`, `packaging/netlog.tmpfiles`) so `netlogd` runs with `CAP_BPF CAP_PERFMON CAP_DAC_READ_SEARCH`, `ProtectSystem=strict`, and `NoNewPrivileges=true`, and verify `netlog` reads without `sudo` via the `netlog` group.

**Acceptance criteria:**
- [ ] `systemd-analyze verify packaging/netlogd.service` passes without critical errors (when available).
- [ ] The service does not run as full `root`, but with restricted capabilities and write access limited to `/var/lib/netlog` only.
- [ ] A regular user in the `netlog` group can run `netlog today` without `sudo`.

**Verification:**
- [ ] Tests pass: `make test`
- [ ] Build succeeds: `make build`
- [ ] Manual check: Verify via `systemd-analyze security` or inspect service fields and permissions on the system.

**Dependencies:** Task 6, Task 9

**Files likely touched:**
- `packaging/netlogd.service`
- `packaging/netlog.sysusers`
- `packaging/netlog.tmpfiles`
- `Makefile`

**Estimated scope:** Medium (4 files)

---

## Task 11: Accuracy, Load & Performance Benchmarks (Benchmarks & KPIs)

**Description:** Implement the KPI verification test suite: accuracy comparison against `/sys/class/net/<iface>/statistics/` under real load (≤ 5% difference), measuring `netlogd` memory (< 20MB RSS) and CPU (< 2%), and CLI query latency (< 200ms) on a full-year database.

**Acceptance criteria:**
- [ ] `netlog report --days 365` execution time is under `200ms` on a database containing 50 apps × 8760 hours.
- [ ] Measured `netlogd` memory (RSS) is under `20 MB` and CPU usage is ≤ `2%` under load.
- [ ] Error margin between `netlog` total and the NIC counter is ≤ `5%` in the standard load test.

**Verification:**
- [ ] Tests pass: `go test -bench=. ./internal/report/... ./internal/storage/...`
- [ ] Build succeeds: `make build`
- [ ] Manual check: Document actual measured numbers (RSS, CPU%, Query Latency, Accuracy %) and update project status.

**Dependencies:** Task 10

**Files likely touched:**
- `internal/report/benchmark_test.go`
- `internal/collector/accuracy_integration_test.go`

**Estimated scope:** Small (2 files)

---

## Final Checkpoint: Project v1.0 Sign-off
- [ ] All tests (`go test ./...` and `go vet ./...`) pass successfully.
- [ ] All `PRD.md` and `REQUIREMENTS.md` requirements are met and documented with actual numbers.
- [ ] Final code and documentation review with the user.
