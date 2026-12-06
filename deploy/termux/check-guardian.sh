#!/usr/bin/env bash
# 1-minute crond companion to ensure keepalive-guardian.sh stays alive.
# Example crontab entry (`crontab -e`):
#   * * * * * /data/data/com.termux/files/home/ai-gateway-hub/deploy/termux/check-guardian.sh
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
BASE_DIR="${AI_GATEWAY_DIR:-$HOME/ai-gateway-hub}"
PID_FILE="$BASE_DIR/run/guardian.pid"
LOG_DIR="$BASE_DIR/logs"

mkdir -p "$LOG_DIR" "$BASE_DIR/run"

if [[ -f "$PID_FILE" ]]; then
  pid="$(cat "$PID_FILE" 2>/dev/null || true)"
  if [[ -n "$pid" ]] && kill -0 "$pid" 2>/dev/null; then
    exit 0
  fi
fi

nohup bash "$SCRIPT_DIR/keepalive-guardian.sh" >>"$LOG_DIR/guardian.log" 2>&1 &
