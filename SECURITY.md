# Security Policy

## Privilege Model

`netlog` separates privileged kernel collection from unprivileged user queries:

- **`netlogd` (System Service):**
  - Runs as dedicated system user/group `netlog:netlog` under `systemd` hardening (`ProtectSystem=strict`, `ProtectHome=true`, `NoNewPrivileges=true`, `PrivateTmp=true`, `MemoryDenyWriteExecute=true`).
  - Uses minimal Linux capabilities: `CAP_BPF`, `CAP_PERFMON`, and `CAP_DAC_READ_SEARCH` (to read `/proc/<tgid>/exe`).
  - Writes only to `/var/lib/netlog` (SQLite database) and `/run/netlog/netlogd.sock` (`0660`, owned by `netlog` group).
- **`netlog` (CLI/TUI):**
  - Runs unprivileged for any user in the `netlog` group.
  - Opens SQLite in read-only mode (`mode=ro`) and communicates with `netlogd.sock` over a read-only `/status` and `/live` HTTP-over-Unix-socket API.

## Reporting a Vulnerability

If you discover a security vulnerability in `netlog`, please report it privately via GitHub Security Advisories or contact the repository maintainers before opening a public issue.
