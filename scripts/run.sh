#!/usr/bin/env bash
# Run Bluetooth Test Tool directly on a Linux host (outside Docker).
# Requires root (or CAP_NET_ADMIN/CAP_NET_RAW) for HCI scans, captures and
# btmon; read-only pages/APIs can run without them.
# Usage: sudo scripts/run.sh [--no-build]
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
NO_BUILD=0

usage() {
  cat <<'EOF'
Run Bluetooth Test Tool locally on Linux.

Usage: sudo scripts/run.sh [options]

Options:
  --no-build   Run bin/bluetooth-test-tool without rebuilding
  -h, --help   Show this help

Environment (defaults shown):
  BT_LISTEN=0.0.0.0:18081
  BT_DATA_DIR=<repo>/data
  BT_CAPTURES_DIR=<BT_DATA_DIR>/captures
  BT_EVIDENCE_DIR=<BT_DATA_DIR>/evidence
  BT_RUN_DIR=/run/bluetooth-test-tool
  BT_HELPER=<repo>/deploy/helper/bt_helper.py
  BT_HELPER_PYTHON=python3
  BT_ENABLE_CAPTURE=true

For a containerized deployment use docker compose (see docs/DEPLOY.md).
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    --no-build) NO_BUILD=1 ;;
    -h|--help) usage; exit 0 ;;
    *) echo "unknown option: $1" >&2; usage >&2; exit 2 ;;
  esac
  shift
done

if [ "$(uname -s)" != "Linux" ]; then
  echo "[!] scripts/run.sh requires Linux (Bluetooth adapters and HCI sockets live on the host)" >&2
  exit 1
fi

if [ "$NO_BUILD" -eq 0 ]; then
  bash "$ROOT/scripts/build.sh"
fi

BIN="$ROOT/bin/bluetooth-test-tool"
if [ ! -x "$BIN" ]; then
  echo "[!] $BIN not found; run scripts/build.sh first or omit --no-build" >&2
  exit 1
fi

export BT_LISTEN="${BT_LISTEN:-0.0.0.0:18081}"
export BT_DATA_DIR="${BT_DATA_DIR:-$ROOT/data}"
export BT_CAPTURES_DIR="${BT_CAPTURES_DIR:-$BT_DATA_DIR/captures}"
export BT_EVIDENCE_DIR="${BT_EVIDENCE_DIR:-$BT_DATA_DIR/evidence}"
export BT_RUN_DIR="${BT_RUN_DIR:-/run/bluetooth-test-tool}"
export BT_HELPER="${BT_HELPER:-$ROOT/deploy/helper/bt_helper.py}"
export BT_HELPER_PYTHON="${BT_HELPER_PYTHON:-python3}"
export BT_ENABLE_CAPTURE="${BT_ENABLE_CAPTURE:-true}"

mkdir -p "$BT_DATA_DIR" "$BT_RUN_DIR" "$BT_CAPTURES_DIR" "$BT_EVIDENCE_DIR" 2>/dev/null || {
  echo "[!] cannot create runtime directories; run with sudo or set BT_RUN_DIR/BT_DATA_DIR" >&2
  exit 1
}

if [ ! -f "$BT_HELPER" ]; then
  echo "[warn] helper script not found at $BT_HELPER; Bluetooth operations may fail" >&2
fi

if [ "$(id -u)" -ne 0 ]; then
  echo "[warn] not running as root: HCI scans, captures and btmon operations may fail" >&2
fi

echo "[*] starting Bluetooth Test Tool on http://$BT_LISTEN"
echo "[*] data=$BT_DATA_DIR run=$BT_RUN_DIR helper=$BT_HELPER"
exec "$BIN"
