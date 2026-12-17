# Product Requirements Document (PRD)

**Product Name:** `netlog` (Per-Application Network Traffic Monitor)  
**Phase:** Version 1.0 (CLI Edition)  
**Status:** Working Draft

## 1. Vision & Problem

* **Problem:** Linux lacks a lightweight, integrated tool to track **per-application** historical internet usage. Existing tools either monitor whole interfaces (`vnstat`) or show live throughput only and lose all history on exit (`nethogs`).
* **Solution:** Build `netlog` using modern **eBPF CO-RE**, running as a minimal background daemon that silently aggregates traffic and a fast CLI tool for querying reports whenever needed.

## 2. Target Audience

* **SysAdmins & DevOps Engineers:** Monitoring Linux servers to identify which service or container consumes bandwidth.
* **Linux Power Users:** Users on metered connections who want to see which application (e.g., background updates or browsers) consumes data.

## 3. User Stories

* **As a user,** I want to run a simple command (`netlog today`) to see which app consumed my data plan today.
* **As a sysadmin,** I want the daemon to run under 1% CPU so it never degrades server performance.
* **As a script author,** I want `JSON` output to integrate with dashboards (Grafana) or alerting bots if an app exceeds a threshold.
* **As an SSD user,** I want batched disk writes rather than per-packet writes to protect drive lifespan.

## 4. Functional Requirements

### 4.1 Data Collector (`netlogd`)
* **Accurate eBPF Tracking:** Monitor TCP/UDP traffic inside the kernel with minimal overhead.
* **Smart App Discovery:** Capture `comm` in kernel-space so short-lived commands (like `curl`) are recorded even if they exit in milliseconds.
* **Smart Local Filtering:** Exclude loopback and IPv4/IPv6 LAN traffic so only actual internet traffic is counted.

### 4.2 Storage
* **SQLite Database:** Periodic in-memory batching flushed to disk once per minute.
* **Automatic Retention:** Default pruning of records older than 6 months (180 days) to bound database growth.

### 4.3 CLI (`netlog`)
* **Report Commands:** `netlog today`, `netlog report --days 7`, and `netlog app firefox`.
* **Export Support:** Machine-readable `JSON` and `CSV` output across commands.
* **Non-root Reads:** Permissions configured via the `netlog` group so normal users can query without `sudo`.

## 5. Non-Functional Requirements (NFRs)

* **Performance:** Daemon CPU <= 1–2%; RSS memory < 20MB.
* **Latency:** CLI report queries under 200ms.
* **Concurrency (`WAL`):** SQLite WAL mode enables concurrent reads while `netlogd` writes.
* **Portability:** Single CGO-free Go binary with eBPF CO-RE targeting Linux 5.8+.
* **Security:** Restricted Linux Capabilities instead of full `root`.

## 6. Success Metrics (KPIs)

1. **Kernel Stability:** 0% kernel panics from eBPF programs.
2. **Resource Efficiency:** `netlogd` stays under 20MB RAM and 2% CPU even under 1Gbps load.
3. **Accuracy:** Within 5% margin compared to `/sys/class/net/` interface counters.

## 7. Out of Scope for v1.0

* GUI, TUI, or Web UI dashboards.
* Firewalling or per-app rate limiting.
* Deep Packet Inspection (DPI) or URL logging.

## 8. Future Iterations (Phase 2)

* Fast interactive terminal UI (TUI).
* Quota thresholds and alerting.
