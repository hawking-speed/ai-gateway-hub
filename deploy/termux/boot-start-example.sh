#!/usr/bin/env bash
# Termux:Boot startup template
# Copy to: ~/.termux/boot/start-ai-gateway.sh && chmod +x ~/.termux/boot/start-ai-gateway.sh
set -uo pipefail

# 1. Acquire Android partial wake-lock so CPU does not deep-sleep
if command -v termux-wake-lock >/dev/null 2>&1; then
  termux-wake-lock
fi

# 2. Dual-port OpenSSH for resilient remote management (8022 primary, 8023 backup)
if command -v sshd >/dev/null 2>&1; then
  pgrep -f "sshd.*8022" >/dev/null 2>&1 || sshd -p 8022
  pgrep -f "sshd.*8023" >/dev/null 2>&1 || sshd -p 8023
fi

# 3. Start crond for 1-minute guardian watchdog
if command -v crond >/dev/null 2>&1; then
  pgrep -x crond >/dev/null 2>&1 || crond
fi

# 4. Launch AI Gateway Hub guardian (starts & monitors ai-pool + ai-panel)
BASE_DIR="${AI_GATEWAY_DIR:-$HOME/ai-gateway-hub}"
GUARDIAN_SCRIPT="$BASE_DIR/deploy/termux/keepalive-guardian.sh"

if [[ -f "$GUARDIAN_SCRIPT" ]]; then
  mkdir -p "$BASE_DIR/logs"
  nohup bash "$GUARDIAN_SCRIPT" >>"$BASE_DIR/logs/guardian.log" 2>&1 &
fi
