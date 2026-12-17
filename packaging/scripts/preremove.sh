#!/bin/sh
set -e

case "${1:-}" in
    upgrade|failed-upgrade|1)
        # Preserve running service across deb/rpm upgrades.
        exit 0
        ;;
esac

if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
    systemctl disable --now netlogd.service 2>/dev/null || true
fi
