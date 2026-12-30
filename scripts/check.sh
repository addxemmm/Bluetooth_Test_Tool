#!/usr/bin/env bash
# Unified local quality gate (no Bluetooth hardware required).
# Runs Go formatting/vet/tests, Python/shell syntax checks, and frontend build.
# Usage: bash scripts/check.sh [--skip-web]
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
SKIP_WEB=0

for arg in "$@"; do
  case "$arg" in
    --skip-web) SKIP_WEB=1 ;;
    -h|--help)
      echo "Usage: bash scripts/check.sh [--skip-web]"
      exit 0
      ;;
    *) echo "unknown option: $arg" >&2; exit 2 ;;
  esac
done

cd "$ROOT"

echo "[*] gofmt check"
UNFORMATTED="$(gofmt -l cmd internal version.go)"
if [ -n "$UNFORMATTED" ]; then
  echo "[!] gofmt required for:" >&2
  echo "$UNFORMATTED" >&2
  exit 1
fi

echo "[*] go vet"
go vet ./...

echo "[*] go test"
if go test -race -count=1 ./...; then
  :
else
  echo "[!] go test -race failed; re-check failures above" >&2
  exit 1
fi

echo "[*] Python syntax check"
PY_BIN="$(command -v python3 || command -v python)"
"$PY_BIN" -m py_compile deploy/helper/bt_helper.py scripts/deploy_to_remote.py

echo "[*] Shell syntax check"
bash -n scripts/*.sh deploy/docker/entrypoint.sh

if [ "$SKIP_WEB" -eq 0 ]; then
  echo "[*] Frontend build"
  cd "$ROOT/web"
  if [ ! -d node_modules ]; then
    if [ -f package-lock.json ]; then
      npm ci --no-audit --no-fund
    else
      npm install --no-audit --no-fund
    fi
  fi
  npm run build
fi

echo "[ok] all checks passed"
