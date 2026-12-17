# `netlog` CLI Reference

[العربية](../ar/CLI_REFERENCE.md) | **English**

Running `netlog` with no subcommand is equivalent to `netlog today`.

---

## Command Groups

| Group | Command | Description |
|---|---|---|
| **MONITORING** | `top` (alias: `live`) | Interactive live per-second bandwidth monitor |
| **REPORTS** | `today` | Summary of today's network usage (`--by hour` supported) |
| **REPORTS** | `report` | Usage summary or timeline over custom periods |
| **REPORTS** | `app <name>` | Usage timeline for a single application |
| **REPORTS** | `sessions [offset]` | List boot sessions or inspect one session (`0`, `-1`, ...) |
| **SYSTEM** | `status` | Daemon health, uptime, BTF support, DB size, drop counters |
| **SYSTEM** | `doctor` | Environment diagnostics (BTF, socket, `netlog` group, DB) |
| **UTILITIES** | `completion` | Generate shell completions (`bash`, `zsh`, `fish`) |
| **UTILITIES** | `version` | Print binary version |

---

## Global Flags

| Flag | Short | Default | Description |
|---|---|---|---|
| `--format <fmt>` | `-f` | `table` | Output format: `table`, `json`, `csv` (`NETLOG_FORMAT`) |
| `--bytes` | `-b` | `false` | Print raw byte counts instead of human-readable units |
| `--config <path>` | `-C` | `/etc/netlog/config.toml` | Config file path (`NETLOG_CONFIG`) |
| `--db <path>` | — | from config | Override SQLite database path |
| `--no-color` | — | `false` | Disable ANSI colors (also respects `NO_COLOR`) |
| `--no-header` | — | `false` | Omit header row in `table` and `csv` output |

---

## Common Filter Flags (`top`, `today`, `report`, `app`, `sessions`)

| Flag | Short | Default | Description |
|---|---|---|---|
| `--iface <name>` | `-i` | `""` (all) | Filter by network interface (`wlan0`, `eth0`, `wg0`) |
| `--scope <scope>` | `-s` | `all` | Traffic scope: `all`, `wan`, `lan` |
| `--proto <proto>` | `-p` | `all` | Protocol: `all`, `tcp`, `udp` |
| `--limit <n>` | `-n` | `0` (`20` in `sessions`) | Limit number of rows shown |
| `--sort <field>` | `-S` | `total` | Sort order: `total`, `rx`, `tx`, `name` |

---

## Time-Unit & Session Flags (`report`, `app`, `today`, `sessions`)

### `--last <duration>` (`report`, `app`)
Relative lookback from `now`. Minimum granularity is `1h` (shorter durations such as `30m` return exit code `2` and recommend `netlog top`).
- Supported units: `h` (hours, e.g. `24h`), `d` (days, e.g. `7d`), `w` (weeks, e.g. `2w`), `mo` (calendar months, e.g. `1mo`, `3mo`), `y` (calendar years, e.g. `1y`).

### `--period <name>` (`report`, `app`)
Named calendar or system periods:
- `today`, `yesterday`, `week` (`this-week`), `last-week`, `month` (`this-month`), `last-month`, `year` (`this-year`), `all`, `boot`.

### `--from` / `--to` (`report`, `app`)
- Formats: `YYYY-MM-DD`, `YYYY-MM-DD HH:MM`, `YYYY-MM-DDTHH:MM`, `RFC3339`, `today`, `yesterday`.
- `--from` may be used alone; `--to` defaults to `now`.

### `--boot [offset]` / `-B` (`report`, `app`)
Filter by device boot session (`0` = current boot, `-1` = previous boot, etc.). Cannot be combined with `--days`, `--month`, `--last`, `--period`, or `--from`/`--to`.

### `--by <unit>` (`today`, `report`, `app`, `sessions <offset>`)
- `today`: `hour`
- `report`, `app`, `sessions <offset>`: `hour`, `day`, `week` (`YYYY-Www`), `month` (`YYYY-MM`)

---

## `netlog top` Interactive Keys

| Key | Action |
|---|---|
| `s` | Cycle sort (`total` → `rx` → `tx` → `name`) |
| `p` | Cycle protocol (`all` → `tcp` → `udp`) |
| `w` | Cycle scope (`all` → `wan` → `lan`) |
| `Space` | Pause / resume updates |
| `r` | Reset session counters and peak |
| `q` / `Esc` / `Ctrl+C` | Quit cleanly |

Additional flags for `top`: `--interval` (default `1s`), `--stream` (line-by-line output for pipes/logs), `--socket`.

---

## Exit Codes

| Code | Meaning |
|---|---|
| `0` | Success |
| `1` | Runtime, database, or failed `doctor` check |
| `2` | Invalid arguments, flags, or configuration |
| `3` | `netlogd` daemon is unreachable (`top` / `status`) |
