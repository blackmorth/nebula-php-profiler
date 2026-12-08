#!/bin/sh
# Reload units so that "systemctl enable --now nebula-agent" works right after installation.
if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
    systemctl daemon-reload || true
fi
