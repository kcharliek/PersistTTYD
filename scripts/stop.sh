#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TMP_DIR="${ROOT_DIR}/.tmp"
PID_FILE="${TMP_DIR}/persistttyd.pid"
HOST="${PERSISTTTYD_HOST:-0.0.0.0}"
PORT="${PERSISTTTYD_PORT:-8787}"
HEALTH_HOST="${HOST}"
if [[ "${HEALTH_HOST}" == "0.0.0.0" ]]; then
  HEALTH_HOST="127.0.0.1"
fi
HEALTH_URL="http://${HEALTH_HOST}:${PORT}/healthz"

if [[ ! -f "${PID_FILE}" ]]; then
  echo "PersistTTYD is not running (no PID file)"
  exit 0
fi

pid="$(cat "${PID_FILE}")"
if [[ -z "${pid}" ]]; then
  rm -f "${PID_FILE}"
  echo "PersistTTYD is not running (empty PID file)"
  exit 0
fi

if ! kill -0 "${pid}" 2>/dev/null; then
  rm -f "${PID_FILE}"
  echo "PersistTTYD is not running (stale PID ${pid})"
  exit 0
fi

kill "${pid}"
for _ in $(seq 1 50); do
  if ! kill -0 "${pid}" 2>/dev/null; then
    rm -f "${PID_FILE}"
    echo "PersistTTYD stopped (PID ${pid})"
    exit 0
  fi
  sleep 0.2
done

kill -9 "${pid}" 2>/dev/null || true
rm -f "${PID_FILE}"
for _ in $(seq 1 25); do
  if ! curl -fsS "${HEALTH_URL}" >/dev/null 2>&1; then
    break
  fi
  sleep 0.2
done

echo "PersistTTYD force-stopped (PID ${pid})"
