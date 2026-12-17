#!/usr/bin/env bash
set -euo pipefail

REPO="${NETLOG_REPO:-0s-a/netlog}"
VERSION="${NETLOG_VERSION:-latest}"
PREFIX="${NETLOG_PREFIX:-/usr/local/bin}"

ACTION="install"
PURGE=0

usage() {
    cat <<EOF
Usage: $(basename "$0") [--uninstall [--purge]] [--version vX.Y.Z]

Options:
  --version vX.Y.Z   Install a specific release tag (default: latest)
  --uninstall        Stop netlogd and remove binaries and systemd files
  --purge            With --uninstall, also remove /etc/netlog and /var/lib/netlog
  -h, --help         Show this help
EOF
}

while [ "$#" -gt 0 ]; do
    case "$1" in
        --uninstall)
            ACTION="uninstall"
            shift
            ;;
        --purge)
            PURGE=1
            shift
            ;;
        --version)
            VERSION="${2:?missing value for --version}"
            shift 2
            ;;
        -h|--help)
            usage
            exit 0
            ;;
        *)
            echo "Unknown option: $1" >&2
            usage >&2
            exit 2
            ;;
    esac
done

require_root() {
    if [ "$(id -u)" -ne 0 ]; then
        echo "Please run as root (e.g. with sudo)." >&2
        exit 1
    fi
}

check_kernel() {
    if [ ! -e /sys/kernel/btf/vmlinux ]; then
        echo "Error: /sys/kernel/btf/vmlinux not found. Linux kernel 5.8+ with BTF is required." >&2
        exit 1
    fi
}

do_uninstall() {
    require_root
    if command -v systemctl >/dev/null 2>&1; then
        systemctl disable --now netlogd 2>/dev/null || true
    fi
    rm -f /etc/systemd/system/netlogd.service \
          /etc/sysusers.d/netlog.conf \
          /etc/tmpfiles.d/netlog.conf \
          "${PREFIX}/netlogd" \
          "${PREFIX}/netlog"
    if command -v systemctl >/dev/null 2>&1; then
        systemctl daemon-reload || true
    fi
    if [ "$PURGE" -eq 1 ]; then
        rm -rf /etc/netlog /var/lib/netlog
        echo "Uninstalled netlog and purged /etc/netlog and /var/lib/netlog."
    else
        echo "Uninstalled netlog (kept /etc/netlog and /var/lib/netlog; pass --purge to remove)."
    fi
}

resolve_latest_tag() {
    curl -fsSL "https://api.github.com/repos/${REPO}/releases/latest" \
        | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' | head -n 1
}

install_from_dir() {
    local bin_dir="$1"
    local pkg_dir="$2"

    install -d -m 0755 "$PREFIX"
    install -m 0755 "${bin_dir}/netlogd" "${PREFIX}/netlogd"
    install -m 0755 "${bin_dir}/netlog" "${PREFIX}/netlog"

    install -Dm 0644 "${pkg_dir}/netlog.sysusers" /etc/sysusers.d/netlog.conf
    install -Dm 0644 "${pkg_dir}/netlog.tmpfiles" /etc/tmpfiles.d/netlog.conf
    systemd-sysusers
    systemd-tmpfiles --create

    install -d -m 0755 /etc/netlog
    if [ ! -f /etc/netlog/config.toml ]; then
        install -m 0644 "${pkg_dir}/config.toml.example" /etc/netlog/config.toml
    else
        echo "Preserving existing /etc/netlog/config.toml"
    fi

    sed "s|^ExecStart=/usr/local/bin/netlogd|ExecStart=${PREFIX}/netlogd|" "${pkg_dir}/netlogd.service" > /etc/systemd/system/netlogd.service
    chmod 0644 /etc/systemd/system/netlogd.service

    local target_user="${SUDO_USER:-}"
    if [ -n "$target_user" ] && [ "$target_user" != "root" ]; then
        usermod -aG netlog "$target_user"
        echo "Added user '${target_user}' to group 'netlog' (re-login or run 'newgrp netlog')."
    fi

    systemctl daemon-reload
    if systemctl is-active --quiet netlogd; then
        systemctl restart netlogd
    else
        systemctl enable --now netlogd
    fi

    echo "netlog installed and netlogd service is running."
}

do_install() {
    require_root
    check_kernel

    local arch raw_arch
    raw_arch="$(uname -m)"
    case "$raw_arch" in
        x86_64|amd64)
            arch="amd64"
            ;;
        aarch64|arm64)
            arch="arm64"
            ;;
        *)
            echo "Error: prebuilt releases support amd64 and arm64 (found ${raw_arch}); build from source instead." >&2
            exit 1
            ;;
    esac

    local script_dir
    script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

    # Case 1: Running inside extracted release tarball (./netlog, ./netlogd, ./packaging/)
    if [ -x "${script_dir}/netlog" ] && [ -x "${script_dir}/netlogd" ] && [ -d "${script_dir}/packaging" ]; then
        install_from_dir "$script_dir" "${script_dir}/packaging"
        return 0
    fi

    # Case 2: Running from repo packaging/install.sh with built binaries in ../bin/
    local repo_root
    repo_root="$(cd "${script_dir}/.." && pwd)"
    if [ -x "${repo_root}/bin/netlog" ] && [ -x "${repo_root}/bin/netlogd" ] && [ -f "${script_dir}/netlogd.service" ]; then
        install_from_dir "${repo_root}/bin" "$script_dir"
        return 0
    fi

    # Case 3: Remote/standalone download from GitHub Releases
    if [ "$VERSION" = "latest" ]; then
        VERSION="$(resolve_latest_tag)"
        if [ -z "$VERSION" ]; then
            echo "Error: could not resolve latest release tag for ${REPO}." >&2
            exit 1
        fi
    fi

    if ! printf '%s' "$VERSION" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+([-.][A-Za-z0-9.]+)?$'; then
        echo "Invalid release version tag: ${VERSION}" >&2
        exit 1
    fi

    local tmpdir
    tmpdir="$(mktemp -d)"
    trap 'rm -rf "$tmpdir"' EXIT

    local tarball="netlog-${VERSION}-linux-${arch}.tar.gz"
    local base_url="https://github.com/${REPO}/releases/download/${VERSION}"

    echo "Downloading netlog ${VERSION} (${arch})..."
    curl -fsSL "${base_url}/${tarball}" -o "${tmpdir}/${tarball}"
    curl -fsSL "${base_url}/SHA256SUMS" -o "${tmpdir}/SHA256SUMS"
    (cd "$tmpdir" && grep " ${tarball}\$" SHA256SUMS | sha256sum -c -)

    tar -xzf "${tmpdir}/${tarball}" -C "$tmpdir"
    local extracted="${tmpdir}/netlog-${VERSION}-linux-${arch}"
    install_from_dir "$extracted" "${extracted}/packaging"
}

case "$ACTION" in
    install)
        do_install
        ;;
    uninstall)
        do_uninstall
        ;;
esac
