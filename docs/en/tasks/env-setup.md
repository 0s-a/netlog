# Development & Testing Environment Setup Plan: `netlog`

> Reference: [SPEC.md](../SPEC.md) | [plan.md](plan.md) | [todo.md](todo.md)

---

## 1. Observed System Baseline

| Component | Currently Observed Status | Readiness |
|---|---|---|
| **Distro & Architecture** | `Debian GNU/Linux 13 (trixie)` (`13.6`) — `x86_64` | Ready |
| **Linux Kernel** | `6.12.107+deb13-amd64` (project requirement ≥ 5.8) | Ready |
| **BTF / CO-RE Support** | `/sys/kernel/btf/vmlinux` exists (`4,964,214` bytes) | Ready |
| **cgroup2** | Enabled on `/sys/fs/cgroup` | Ready |
| **Available Tools** | `git`, `gcc`, `make`, `sqlite3`, `docker`, `linux-libc-dev (6.12.107-1)` | Ready |
| **Missing Tools** | `golang-go`, `clang`, `llvm`, `bpftool`, `libbpf-dev` | **Needs installation** |

---

## 2. Recommended Setup Path (Option A: Direct Installation via APT)

### Phase 1: Install Go and eBPF Toolchain
Available candidate packages in `trixie/main` and `trixie-security` repositories:
* `golang-go` (candidate: `2:1.24~2` — or `2:1.27~1~bpo13+1` from `trixie-backports` if needed)
* `clang` (candidate: `1:19.0-63`) — to compile `netlog.bpf.c` into eBPF bytecode
* `llvm` (candidate: `1:19.0-63`) — provides `llvm-strip` required by `bpf2go`
* `bpftool` (candidate: `7.5.0+6.12.121-1`) — to generate `vmlinux.h` and inspect live eBPF programs and maps
* `libbpf-dev` (candidate: `1:1.5.0-3`) — provides `<bpf/bpf_helpers.h>`, `<bpf/bpf_core_read.h>`, and `<bpf/bpf_tracing.h>` headers

**Recommended command to run:**
```bash
sudo apt-get update && sudo apt-get install -y \
  golang-go \
  clang \
  llvm \
  bpftool \
  libbpf-dev
```

*(Optional for additional quality tools: `golangci-lint` or `go install honnef.co/go/tools/cmd/staticcheck@latest` can be installed later).*

---

### Phase 2: Configure Environment Variables & `bpf2go` Generation
1. Ensure Go's binary path (`$(go env GOPATH)/bin`) is added to `PATH` in `~/.bashrc` or `~/.profile` for easier execution of Go tools:
   ```bash
   export PATH="$PATH:$(go env GOPATH)/bin"
   ```
2. Install `bpf2go` (or invoke `go run github.com/cilium/ebpf/cmd/bpf2go` directly inside `bpf/gen.go` to guarantee version matching with `go.mod` — preferred so it does not depend on a global installation).

---

### Phase 3: Initialize Repository & Generate `vmlinux.h`
1. Initialize the Git repository and add a `.gitignore` for Go files and binaries (`bin/`, `*.db*`, temporary test files).
2. Create the initial directory structure (`cmd/`, `internal/`, `bpf/headers/`, `packaging/`).
3. Generate `bpf/headers/vmlinux.h` from the live system kernel:
   ```bash
   mkdir -p bpf/headers
   bpftool btf dump file /sys/kernel/btf/vmlinux format c > bpf/headers/vmlinux.h
   ```
4. Initialize the Go module and add core dependencies:
   * `go mod init github.com/husam/netlog` (or the module path specified by the user)
   * `github.com/cilium/ebpf`
   * `modernc.org/sqlite`
   * `github.com/BurntSushi/toml`
   * `github.com/spf13/cobra`

---

### Phase 4: Set Up Least-Privilege Runtime & Testing Environment (Sandbox / Dev)
For development and testing without touching production system paths (`/etc/netlog`, `/var/lib/netlog`) initially:
1. **Unit Tests:** Run without any special privileges (`go test ./...`).
2. **eBPF Integration Tests (`-tags=integration`):**
   * Either run the test directly via `sudo -E go test -v -tags=integration ./bpf/...`
   * Or temporarily grant specific capabilities to the test binary during development to verify `NFR-04` (not relying on full `root`):
     ```bash
     sudo setcap cap_bpf,cap_perfmon,cap_dac_read_search+ep ./bin/netlogd
     ```
   * **Kernel Note:** Check `sysctl kernel.unprivileged_bpf_disabled` (usually `2` on Debian 13, meaning eBPF is restricted to `CAP_BPF` + `CAP_PERFMON` or `root` — fully aligned with the `NFR-04` design).
3. **Local Development Database:** Use a temporary path inside the project directory or `/tmp/netlog-dev/` (excluded in `.gitignore`), deferring creation of the `netlog` system user/group and `/var/lib/netlog` path to **Task 10**.

---

## 3. Alternative: Isolated Container Path (Option B: Docker Builder)

`/usr/bin/docker` is available on the system. If you prefer not to install `clang`/`llvm`/`golang` on the host system:
* You can use a `golang:1.24-trixie` image with `clang llvm bpftool libbpf-dev` installed inside the container to produce `bin/netlogd` and `bin/netlog` with `CGO_ENABLED=0`.
* **Limitation:** Running and testing the actual eBPF program (`Task 2`, `Task 6`, and `Task 11`) must happen on the host kernel (or in a `--privileged` / `--cap-add=BPF --cap-add=PERFMON` container bound to `/sys/kernel/btf` and `/sys/kernel/debug`), so **Option A (direct host installation)** is much faster and simpler for the development and testing cycle.

---

## 4. Environment Verification Checklist

After completing the setup steps, all of the following commands must succeed without errors:

| Check | Command | Expected Result |
|---|---|---|
| Go version | `go version` | `go1.24.x` (or newer) |
| eBPF compilation via Clang | `clang --version` | `Debian clang version 19.x` |
| `llvm-strip` availability | `which llvm-strip` | `/usr/bin/llvm-strip` |
| `bpftool` utility | `bpftool version` | `bpftool v7.5.0` or newer |
| `libbpf` headers | `ls /usr/include/bpf/bpf_helpers.h` | File exists |
| `vmlinux.h` generation | `head -n 5 bpf/headers/vmlinux.h` | Contains `#ifndef __VMLINUX_H__` |
| CGO-free Go build | `CGO_ENABLED=0 go env CGO_ENABLED` | `0` |

---

## 5. Rollback Plan

If you wish to remove the development tools added via `apt` after finishing work:
```bash
sudo apt-get remove --purge -y golang-go clang llvm bpftool libbpf-dev && sudo apt-get autoremove -y
```
And if `setcap` was granted to a local binary, remove it via:
```bash
sudo setcap -r ./bin/netlogd
```
