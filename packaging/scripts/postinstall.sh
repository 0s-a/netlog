#!/bin/sh
set -e

if command -v systemd-sysusers >/dev/null 2>&1; then
    systemd-sysusers || true
fi
if command -v systemd-tmpfiles >/dev/null 2>&1; then
    systemd-tmpfiles --create || true
fi
if command -v systemctl >/dev/null 2>&1; then
    systemctl daemon-reload || true
    systemctl enable netlogd.service || true
    if systemctl is-active --quiet netlogd.service; then
        systemctl restart netlogd.service || true
    else
        systemctl start netlogd.service || true
    fi
fi
