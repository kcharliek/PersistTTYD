#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TMP_DIR="${ROOT_DIR}/.tmp"
PID_FILE="${TMP_DIR}/persistttyd.pid"
LOG_FILE="${TMP_DIR}/persistttyd.log"
BIN_FILE="${TMP_DIR}/persistttyd"
HOST="${PERSISTTTYD_HOST:-0.0.0.0}"
PORT="${PERSISTTTYD_PORT:-8787}"
HEALTH_HOST="${HOST}"
if [[ "${HEALTH_HOST}" == "0.0.0.0" ]]; then
  HEALTH_HOST="127.0.0.1"
fi
HEALTH_URL="http://${HEALTH_HOST}:${PORT}/healthz"

mkdir -p "${TMP_DIR}"

if [[ -f "${PID_FILE}" ]]; then
  existing_pid="$(cat "${PID_FILE}")"
  if [[ -n "${existing_pid}" ]] && kill -0 "${existing_pid}" 2>/dev/null; then
    echo "PersistTTYD already running (PID ${existing_pid})"
    exit 0
  fi
  rm -f "${PID_FILE}"
fi

cd "${ROOT_DIR}"
go build -o "${BIN_FILE}" .
nohup "${BIN_FILE}" >>"${LOG_FILE}" 2>&1 &
pid=$!
echo "${pid}" >"${PID_FILE}"

for _ in $(seq 1 50); do
  if kill -0 "${pid}" 2>/dev/null && curl -fsS "${HEALTH_URL}" >/dev/null 2>&1; then
    echo "PersistTTYD started (PID ${pid})"
    echo "URL: http://${HOST}:${PORT}"
    echo "Log: ${LOG_FILE}"
    exit 0
  fi
  if ! kill -0 "${pid}" 2>/dev/null; then
    break
  fi
  sleep 0.2
done

if [[ -f "${PID_FILE}" ]] && [[ "$(cat "${PID_FILE}")" == "${pid}" ]]; then
  rm -f "${PID_FILE}"
fi

echo "Failed to start PersistTTYD. Check ${LOG_FILE}" >&2
exit 1
