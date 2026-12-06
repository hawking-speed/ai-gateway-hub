#!/usr/bin/env bash
# Start ai-pool in background for Android Termux
set -euo pipefail

BASE_DIR="${AI_GATEWAY_DIR:-$HOME/ai-gateway-hub}"
BIN_PATH="${AI_POOL_BIN:-$BASE_DIR/bin/ai-pool}"
CONF_PATH="${POOL_CONFIG:-$BASE_DIR/configs/ai-pool.yaml}"
DATA_DIR="${AI_POOL_DATA:-$BASE_DIR/data/pool}"
LOG_DIR="$BASE_DIR/logs"
PID_FILE="$BASE_DIR/run/ai-pool.pid"

mkdir -p "$DATA_DIR" "$LOG_DIR" "$(dirname "$PID_FILE")"

if [[ ! -x "$BIN_PATH" ]]; then
  echo "[start-pool] binary not found or not executable: $BIN_PATH" >&2
  exit 1
fi

if [[ ! -f "$CONF_PATH" ]]; then
  echo "[start-pool] config not found: $CONF_PATH" >&2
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
export POOL_CONFIG="$CONF_PATH"
nohup "$BIN_PATH" >>"$LOG_DIR/ai-pool.log" 2>&1 &
new_pid=$!
echo "$new_pid" >"$PID_FILE"
echo "[start-pool] started ai-pool (pid=$new_pid)"
