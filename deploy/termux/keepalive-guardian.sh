#!/usr/bin/env bash
# Keep-alive guardian for AI Gateway Hub on Android Termux.
# Uses pure bash /dev/tcp probes for Android 10+ compatibility (avoids ss/netstat/procfs restrictions).
set -uo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
BASE_DIR="${AI_GATEWAY_DIR:-$HOME/ai-gateway-hub}"
RUN_DIR="$BASE_DIR/run"
LOG_DIR="$BASE_DIR/logs"
PID_FILE="$RUN_DIR/guardian.pid"
LOG_FILE="$LOG_DIR/guardian.log"

POOL_PORT="${AI_POOL_PORT:-2049}"
PANEL_PORT="${AI_PANEL_PORT:-2080}"
CHECK_INTERVAL="${GUARDIAN_INTERVAL:-15}"
MAX_LOG_BYTES=1048576

mkdir -p "$RUN_DIR" "$LOG_DIR"

# Single-instance guard
if [[ -f "$PID_FILE" ]]; then
  existing_pid="$(cat "$PID_FILE" 2>/dev/null || true)"
  if [[ -n "$existing_pid" ]] && [[ "$existing_pid" != "$$" ]] && kill -0 "$existing_pid" 2>/dev/null; then
    exit 0
  fi
fi
echo "$$" >"$PID_FILE"
trap 'rm -f "$PID_FILE"' EXIT

log_msg() {
  local ts
  ts="$(date '+%Y-%m-%d %H:%M:%S')"
  echo "[$ts] $*" >>"$LOG_FILE"
}

trim_log() {
  if [[ -f "$LOG_FILE" ]]; then
    local size
    size="$(wc -c <"$LOG_FILE" 2>/dev/null || echo 0)"
    if [[ "$size" -gt "$MAX_LOG_BYTES" ]]; then
      tail -n 200 "$LOG_FILE" >"${LOG_FILE}.tmp" && mv "${LOG_FILE}.tmp" "$LOG_FILE"
    fi
  fi
}

# Pure bash TCP probe (works on Android 10+ without netlink/procfs permissions)
probe_tcp() {
  local host="$1"
  local port="$2"
  timeout 3 bash -c "exec 3<>/dev/tcp/${host}/${port}" 2>/dev/null
}

log_msg "guardian started (pid=$$, pool_port=$POOL_PORT, panel_port=$PANEL_PORT)"

while true; do
  if ! probe_tcp "127.0.0.1" "$POOL_PORT"; then
    log_msg "ai-pool port $POOL_PORT unreachable, restarting..."
    bash "$SCRIPT_DIR/start-pool.sh" >>"$LOG_FILE" 2>&1 || log_msg "failed to restart ai-pool"
  fi

  if ! probe_tcp "127.0.0.1" "$PANEL_PORT"; then
    log_msg "ai-panel port $PANEL_PORT unreachable, restarting..."
    bash "$SCRIPT_DIR/start-panel.sh" >>"$LOG_FILE" 2>&1 || log_msg "failed to restart ai-panel"
  fi

  trim_log
  sleep "$CHECK_INTERVAL"
done
