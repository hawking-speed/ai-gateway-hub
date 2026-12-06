#!/usr/bin/env bash
# Start ai-panel in background for Android Termux
set -euo pipefail

BASE_DIR="${AI_GATEWAY_DIR:-$HOME/ai-gateway-hub}"
BIN_PATH="${AI_PANEL_BIN:-$BASE_DIR/bin/ai-panel}"
CONF_PATH="${PANEL_CONFIG:-$BASE_DIR/configs/ai-panel.yaml}"
DATA_DIR="${AI_PANEL_DATA:-$BASE_DIR/data/panel}"
LOG_DIR="$BASE_DIR/logs"
PID_FILE="$BASE_DIR/run/ai-panel.pid"

mkdir -p "$DATA_DIR" "$LOG_DIR" "$(dirname "$PID_FILE")"

if [[ ! -x "$BIN_PATH" ]]; then
  echo "[start-panel] binary not found or not executable: $BIN_PATH" >&2
  exit 1
fi

if [[ ! -f "$CONF_PATH" ]]; then
  echo "[start-panel] config not found: $CONF_PATH" >&2
  exit 1
fi

if [[ -f "$PID_FILE" ]]; then
  old_pid="$(cat "$PID_FILE" 2>/dev/null || true)"
  if [[ -n "$old_pid" ]] && kill -0 "$old_pid" 2>/dev/null; then
    kill "$old_pid" 2>/dev/null || true
    sleep 1
    kill -9 "$old_pid" 2>/dev/null || true
  fi
  rm -f "$PID_FILE"
fi

cd "$DATA_DIR"
export PANEL_CONFIG="$CONF_PATH"
nohup "$BIN_PATH" >>"$LOG_DIR/ai-panel.log" 2>&1 &
new_pid=$!
echo "$new_pid" >"$PID_FILE"
echo "[start-panel] started ai-panel (pid=$new_pid)"
