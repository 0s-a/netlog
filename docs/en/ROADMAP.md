# `netlog` Development Roadmap

This document tracks proposed and completed features for `netlog` beyond `v1.0.1`, ordered by priority and impact:

---

## v1.1 — Quick Wins

- [x] **Status & Diagnostics (`netlog status` / `netlog doctor`)**
  Inspect `netlogd` status, kernel BTF support (`/sys/kernel/btf/vmlinux`), DB & WAL sizes, last flush time, and `netlog` group membership.
- [x] **Shell Completion (`netlog completion`)**
  Generate completion scripts for `bash`, `zsh`, and `fish`.
- [ ] **Billing Cycle & Data Plan**
  Configurable monthly billing start day in `config.toml` to show consumed and remaining quota percentages.
- [x] **Terminal Text Charts (`--chart`)**
  Unicode share bars and sparklines in `netlog today`, `netlog report`, and `netlog app`.

---

## v1.2 — Phase 2 Core

- [x] **Live Monitoring (`netlog top` / `netlog live`)**
  Interactive split-layout terminal UI displaying real-time RX/TX rates (`KB/s`, `MB/s`) and session totals over the `netlogd` Unix Domain Socket.
- [ ] **Quotas & Alerts**
  Daily/monthly usage thresholds (per-app or system-wide) with Webhook alerts (Telegram / Discord / ntfy / Slack).

---

## v1.3 — Server & Power Users

- [x] **Interface & Protocol Breakdown**
  Filter by interface (`--iface`) and protocol (`--proto tcp|udp|all`) in reports and live view.
- [ ] **Prometheus Exporter (`--metrics`)**
  Optional `/metrics` endpoint in `netlogd` (bound to `127.0.0.1`) for Grafana dashboards.
- [ ] **Lightweight Web Dashboard (`netlog web`)**
  Embedded local web server rendering interactive daily and hourly charts.
