#!/usr/bin/env bash
# One-command Linux installer for Bluetooth Test Tool (single Docker container).
#
# Usage:
#   bash scripts/install.sh [options]
#
# Options:
#   --mirror cn|official   Configure Go/Node/npm/pip build mirrors (default: keep .env)
#   --port <port>          Override console listen port (writes BT_LISTEN=0.0.0.0:<port>)
#   --token <secret>       Configure optional BT_API_TOKEN in .env
#   --no-smoke             Skip post-start smoke test
#   --force-env            Overwrite existing .env from .env.example
#   -h, --help             Show this help
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
COMPOSE_FILE="$ROOT/deploy/docker/docker-compose.yml"
ENV_EXAMPLE="$ROOT/.env.example"
ENV_FILE="$ROOT/.env"

MIRROR=""
PORT=""
TOKEN=""
RUN_SMOKE=1
FORCE_ENV=0

usage() {
  cat <<'EOF'
Install and start Bluetooth Test Tool via Docker Compose.

Usage: bash scripts/install.sh [options]

Options:
  --mirror cn|official   Use domestic China mirrors (Aliyun/npmmirror/Tsinghua) or official sources
  --port <port>          Set host listen port (1-65535); writes BT_LISTEN=0.0.0.0:<port>
  --token <secret>       Set optional BT_API_TOKEN in .env (recommended on shared LANs)
  --no-smoke             Skip scripts/smoke.sh after container startup
  --force-env            Replace existing .env with a fresh copy of .env.example
  -h, --help             Show this help

Examples:
  bash scripts/install.sh
  bash scripts/install.sh --mirror cn --port 18081
  bash scripts/install.sh --mirror cn --port 18081 --token "change-me"
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    --mirror)
      [ $# -ge 2 ] || { echo "[!] --mirror requires cn or official" >&2; exit 2; }
      MIRROR="$2"
      shift
      ;;
    --port)
      [ $# -ge 2 ] || { echo "[!] --port requires a port number" >&2; exit 2; }
      PORT="$2"
      shift
      ;;
    --token)
      [ $# -ge 2 ] || { echo "[!] --token requires a non-empty value" >&2; exit 2; }
      TOKEN="$2"
      shift
      ;;
    --no-smoke) RUN_SMOKE=0 ;;
    --force-env) FORCE_ENV=1 ;;
    -h|--help) usage; exit 0 ;;
    *) echo "[!] unknown option: $1" >&2; usage >&2; exit 2 ;;
  esac
  shift
done

if [ -n "$MIRROR" ] && [ "$MIRROR" != "cn" ] && [ "$MIRROR" != "official" ]; then
  echo "[!] --mirror must be 'cn' or 'official', got '$MIRROR'" >&2
  exit 2
fi

if [ -n "$PORT" ]; then
  if ! printf '%s' "$PORT" | grep -Eq '^[0-9]+$' || [ "$PORT" -lt 1 ] || [ "$PORT" -gt 65535 ]; then
    echo "[!] --port must be an integer between 1 and 65535, got '$PORT'" >&2
    exit 2
  fi
fi

# Safely set or replace a KEY=VALUE line in .env without shell interpolation or sed escaping pitfalls.
set_env_kv() {
  local key="$1"
  local val="$2"
  local tmp
  tmp="$(mktemp)"
  awk -v k="$key" -v v="$val" '
    BEGIN { found = 0 }
    index($0, k "=") == 1 || index($0, "# " k "=") == 1 {
      if (!found) { print k "=" v; found = 1 }
      next
    }
    { print }
    END { if (!found) print k "=" v }
  ' "$ENV_FILE" > "$tmp"
  mv "$tmp" "$ENV_FILE"
  chmod 600 "$ENV_FILE" 2>/dev/null || true
}

read_env_val() {
  local key="$1"
  awk -v k="$key" '
    index($0, k "=") == 1 {
      val = substr($0, length(k) + 2)
      print val
      exit
    }
  ' "$ENV_FILE" 2>/dev/null || true
}

echo "[*] Checking prerequisites..."
if ! command -v docker >/dev/null 2>&1; then
  echo "[!] Docker is required. Install Docker Engine 24+ first: https://docs.docker.com/engine/install/" >&2
  exit 1
fi
if ! docker compose version >/dev/null 2>&1; then
  echo "[!] Docker Compose v2 plugin is required ('docker compose version' failed)." >&2
  exit 1
fi
if ! docker info >/dev/null 2>&1; then
  echo "[!] Cannot talk to Docker daemon. Ensure Docker is running and your user has permission (or run with sudo)." >&2
  exit 1
fi

echo "[*] Inspecting host Bluetooth adapters (best-effort)..."
if [ -d /sys/class/bluetooth ]; then
  adapters="$(ls /sys/class/bluetooth 2>/dev/null || true)"
  if [ -n "$adapters" ]; then
    printf '%s\n' "$adapters" | sed 's/^/    /'
  else
    echo "    (no Bluetooth adapter detected yet; plug in a USB adapter and ensure bluetoothd is running)"
  fi
else
  echo "    (/sys/class/bluetooth not available on this host)"
fi
if [ ! -S /run/dbus/system_bus_socket ]; then
  echo "    [warn] /run/dbus/system_bus_socket not found; host system D-Bus/bluetoothd may not be running"
fi

if [ ! -f "$ENV_FILE" ] || [ "$FORCE_ENV" -eq 1 ]; then
  if [ ! -f "$ENV_EXAMPLE" ]; then
    echo "[!] missing $ENV_EXAMPLE" >&2
    exit 1
  fi
  cp "$ENV_EXAMPLE" "$ENV_FILE"
  chmod 600 "$ENV_FILE" 2>/dev/null || true
  echo "[*] Created $ENV_FILE from .env.example"
else
  echo "[*] Keeping existing $ENV_FILE (use --force-env to reset)"
fi

if [ "$MIRROR" = "cn" ]; then
  echo "[*] Configuring China build mirrors in .env"
  set_env_kv "BT_GO_MIRROR" "https://mirrors.aliyun.com/golang"
  set_env_kv "BT_NODE_MIRROR" "https://npmmirror.com/mirrors/node"
  set_env_kv "BT_NPM_REGISTRY" "https://registry.npmmirror.com"
  set_env_kv "BT_PIP_INDEX_URL" "https://pypi.tuna.tsinghua.edu.cn/simple"
elif [ "$MIRROR" = "official" ]; then
  echo "[*] Configuring official build mirrors in .env"
  set_env_kv "BT_GO_MIRROR" "https://go.dev/dl"
  set_env_kv "BT_NODE_MIRROR" "https://nodejs.org/dist"
  set_env_kv "BT_NPM_REGISTRY" "https://registry.npmjs.org"
  set_env_kv "BT_PIP_INDEX_URL" "https://pypi.org/simple"
fi

if [ -n "$PORT" ]; then
  echo "[*] Setting BT_LISTEN=0.0.0.0:$PORT"
  set_env_kv "BT_LISTEN" "0.0.0.0:$PORT"
fi

if [ -n "$TOKEN" ]; then
  echo "[*] Setting BT_API_TOKEN in .env"
  set_env_kv "BT_API_TOKEN" "$TOKEN"
fi

LISTEN_VAL="$(read_env_val BT_LISTEN)"
LISTEN_VAL="${LISTEN_VAL:-0.0.0.0:18081}"
LISTEN_PORT="${LISTEN_VAL##*:}"
if ! printf '%s' "$LISTEN_PORT" | grep -Eq '^[0-9]+$' || [ "$LISTEN_PORT" -lt 1 ] || [ "$LISTEN_PORT" -gt 65535 ]; then
  LISTEN_PORT="18081"
fi
API_TOKEN="$(read_env_val BT_API_TOKEN)"

echo "[*] Building and starting Bluetooth Test Tool..."
cd "$ROOT"
docker compose -f "$COMPOSE_FILE" --env-file "$ENV_FILE" up -d --build

HEALTH_URL="http://127.0.0.1:${LISTEN_PORT}/api/v1/health"
echo "[*] Waiting for health endpoint: $HEALTH_URL"
healthy=0
for _ in $(seq 1 45); do
  if body="$(curl -fsS -m 3 "$HEALTH_URL" 2>/dev/null)" && printf '%s' "$body" | grep -q '"status":"ok"'; then
    echo "[ok] health: $body"
    healthy=1
    break
  fi
  sleep 2
done
if [ "$healthy" -ne 1 ]; then
  echo "[!] Service did not become healthy in time. Recent logs:" >&2
  docker compose -f "$COMPOSE_FILE" --env-file "$ENV_FILE" logs --tail 80 bluetooth-test-tool >&2 || true
  exit 1
fi

if [ "$RUN_SMOKE" -eq 1 ]; then
  echo "[*] Running smoke test..."
  if [ -n "$API_TOKEN" ]; then
    BT_API_TOKEN="$API_TOKEN" bash "$ROOT/scripts/smoke.sh" "http://127.0.0.1:${LISTEN_PORT}"
  else
    bash "$ROOT/scripts/smoke.sh" "http://127.0.0.1:${LISTEN_PORT}"
  fi
fi

HOST_IP="$(hostname -I 2>/dev/null | awk '{print $1}' || true)"
HOST_IP="${HOST_IP:-<host-ip>}"

echo ""
echo "[done] Bluetooth Test Tool is running."
echo "  Console URL : http://${HOST_IP}:${LISTEN_PORT}"
echo "  Local URL   : http://127.0.0.1:${LISTEN_PORT}"
if [ -n "$API_TOKEN" ]; then
  echo "  API Auth    : BT_API_TOKEN enabled (configured in .env)"
else
  echo "  API Auth    : disabled (use only on an isolated lab LAN, or set BT_API_TOKEN)"
fi
echo ""
echo "Useful commands:"
echo "  Logs   : docker compose -f deploy/docker/docker-compose.yml --env-file .env logs -f bluetooth-test-tool"
echo "  Status : docker compose -f deploy/docker/docker-compose.yml --env-file .env ps"
echo "  Stop   : docker compose -f deploy/docker/docker-compose.yml --env-file .env down"
echo "  Smoke  : bash scripts/smoke.sh http://127.0.0.1:${LISTEN_PORT}"
echo ""
echo "Reminder: Only test Bluetooth devices and networks you own or have written authorization to assess."
