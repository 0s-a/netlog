# System Requirements Specification: `netlog` (Phase 1 - CLI)

## 1. Overview & Scope
`netlog` is a lightweight per-application network traffic accounting tool for Linux, split into two decoupled components:
- **`netlogd`**: Background daemon using eBPF (CO-RE) to collect kernel socket statistics and persist them to SQLite.
- **`netlog`**: CLI tool for querying and exporting historical and live usage reports.

---

## 2. Functional Requirements

### 2.1 Data Collection (`netlogd`)
- **FR-01 (Protocol Tracking):** Track TCP and UDP RX/TX bytes in kernel-space.
- **FR-02 (App Attribution):** Attribute traffic to application names via `/proc/<pid>/exe` with kernel-captured `comm` fallback for ephemeral processes.
- **FR-03 (Local Traffic Filtering):** Exclude loopback (`127.0.0.0/8`, `::1`) and provide configurable filtering for IPv4 LAN (RFC 1918) and IPv6 LAN (`fc00::/7`, `fe80::/10`).
- **FR-04 (Periodic Batching):** Aggregate in eBPF maps / memory and flush to SQLite on a configurable interval (default: 60s).
- **FR-05 (Graceful Shutdown):** Flush remaining in-memory stats on `SIGTERM` / `SIGINT` before exiting.

### 2.2 Storage
- **FR-06 (Hourly Aggregation):** Store per-hour, per-app `rx_bytes` and `tx_bytes` in SQLite.
- **FR-07 (Retention Policy):** Automatically prune records older than a configurable retention period.

### 2.3 CLI & Reporting (`netlog`)
- **FR-08 (`netlog today`):** Display today's usage sorted descending by total bytes.
- **FR-09 (`netlog report`):** Support `--days N`, `--month YYYY-MM`, and custom `--from`/`--to` ranges.
- **FR-10 (`netlog app <name>`):** Show hourly or daily timeline for a specific application.
- **FR-11 (Export):** Support `JSON` and `CSV` formatting for scripting.
- **FR-12 (Unit Formatting):** Human-readable units (`B`, `KB`, `MB`, `GB`) plus `--bytes` for raw counts.

### 2.4 Configuration
- **FR-13 (Config File):** Read `/etc/netlog/config.toml` for DB path, flush interval, LAN/loopback filters, interface filter (`all` or specific interface), and `excluded_apps`.

---

## 3. Non-Functional Requirements

### 3.1 Performance
- **NFR-01:** `netlogd` CPU <= 1–2% and RAM < 20 MB.
- **NFR-02 (SSD-Friendly):** Batch writes in memory; never write per packet.
- **NFR-03:** Report queries complete in < 200ms even across a full year of data.

### 3.2 Security & Least Privilege
- **NFR-04:** Run `netlogd` with minimal Linux Capabilities (`CAP_BPF`, `CAP_PERFMON`, `CAP_DAC_READ_SEARCH`) rather than full root.
- **NFR-05:** Non-root read access via the `netlog` group.
- **NFR-06:** `systemd` hardening (`ProtectSystem=strict`, `NoNewPrivileges=true`, write access restricted to `/var/lib/netlog`).

### 3.3 Reliability & Accuracy
- **NFR-07 (Concurrency):** SQLite `WAL` mode prevents reader/writer blocking.
- **NFR-08 (Accuracy):** Within 5% of interface sysfs counters (accounting for protocol headers).
- **NFR-09 (Resilience):** `Restart=on-failure` in `systemd`.

### 3.4 Portability & Maintainability
- **NFR-10:** Linux kernel 5.8+ with BTF and eBPF CO-RE (no runtime kernel header compilation).
- **NFR-11:** Single CGO-free Go binaries (`modernc.org/sqlite`).
- **NFR-12:** Clean separation between collection/storage and presentation.
- **NFR-13:** Built-in automatic SQLite schema migrations.

---

## 4. Out of Scope (Phase 1)
- Desktop GUI / Web Dashboard.
- Firewalling or per-app bandwidth throttling.
- Deep Packet Inspection (DPI) or URL tracking.
