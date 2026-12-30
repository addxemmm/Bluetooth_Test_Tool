#!/usr/bin/env bash
# Read-only Linux host pre-flight check for Bluetooth Test Tool.
# Usage: bash scripts/doctor.sh [port]   (default port: 18081)
set -uo pipefail

PORT="${1:-18081}"
FAILS=0
WARNS=0

ok()   { printf '  [OK]   %s\n' "$*"; }
warn() { printf '  [WARN] %s\n' "$*"; WARNS=$((WARNS + 1)); }
fail() { printf '  [FAIL] %s\n' "$*"; FAILS=$((FAILS + 1)); }

echo "=== Bluetooth Test Tool Host Doctor ==="
echo "[*] Host"
if [ "$(uname -s)" = "Linux" ]; then
  ok "OS: $(uname -s) $(uname -r) ($(uname -m))"
else
  warn "OS is $(uname -s); real Bluetooth / Docker USB passthrough requires Linux"
fi

echo "[*] Docker"
if command -v docker >/dev/null 2>&1; then
  ok "docker: $(docker --version 2>/dev/null || echo present)"
  if docker compose version >/dev/null 2>&1; then
    ok "compose: $(docker compose version 2>/dev/null || echo present)"
  else
    fail "Docker Compose v2 plugin not found ('docker compose version' failed)"
  fi
  if docker info >/dev/null 2>&1; then
    ok "Docker daemon reachable"
  else
    fail "Cannot reach Docker daemon (check service status / user group / sudo)"
  fi
else
  fail "docker binary not found (install Docker Engine 24+)"
fi

echo "[*] BlueZ & D-Bus"
if [ -S /run/dbus/system_bus_socket ]; then
  ok "D-Bus socket: /run/dbus/system_bus_socket"
else
  fail "Missing /run/dbus/system_bus_socket (is dbus/bluetoothd running?)"
fi
if command -v systemctl >/dev/null 2>&1; then
  if systemctl is-active --quiet bluetooth 2>/dev/null; then
    ok "bluetooth.service is active"
  else
    warn "bluetooth.service is not reported active"
  fi
fi
if command -v rfkill >/dev/null 2>&1; then
  if rfkill list bluetooth 2>/dev/null | grep -qi "Soft blocked: yes\|Hard blocked: yes"; then
    warn "Bluetooth appears rfkill-blocked (run: rfkill list bluetooth)"
  else
    ok "rfkill bluetooth not blocked"
  fi
fi

echo "[*] Bluetooth HCI Adapters"
if [ -d /sys/class/bluetooth ] && [ -n "$(ls -A /sys/class/bluetooth 2>/dev/null || true)" ]; then
  for p in /sys/class/bluetooth/hci*; do
    [ -e "$p" ] || continue
    ok "adapter: $(basename "$p")"
  done
else
  warn "No /sys/class/bluetooth/hci* adapters detected (plug in a USB Bluetooth dongle)"
fi

echo "[*] Serial OTA Sniffer Ports"
SERIAL_FOUND=0
for dev in /dev/ttyACM* /dev/ttyUSB*; do
  [ -e "$dev" ] || continue
  ok "serial device: $dev"
  SERIAL_FOUND=1
done
if [ "$SERIAL_FOUND" -eq 0 ]; then
  echo "  [INFO] No /dev/ttyACM* or /dev/ttyUSB* serial sniffers detected (optional)"
fi

echo "[*] USB Overview (best-effort)"
if command -v lsusb >/dev/null 2>&1; then
  USB_MATCH="$(lsusb 2>/dev/null | grep -Ei 'bluetooth|nordic|zephyr|sniffer|ubertooth|0a12:|0bda:|1915:|2fe3:' || true)"
  if [ -n "$USB_MATCH" ]; then
    printf '%s\n' "$USB_MATCH" | sed 's/^/  [INFO] /'
  else
    echo "  [INFO] No common Bluetooth/Nordic USB IDs matched in lsusb"
  fi
else
  echo "  [INFO] lsusb not installed (install usbutils for USB diagnostics)"
fi

echo "[*] Listen Port ($PORT)"
if command -v ss >/dev/null 2>&1; then
  if ss -lnt 2>/dev/null | grep -qE "[:.]${PORT}[[:space:]]"; then
    warn "Port $PORT is already listening (fine if Bluetooth Test Tool is already running)"
  else
    ok "Port $PORT is free"
  fi
else
  echo "  [INFO] ss not installed; skipping port check"
fi

echo ""
echo "Summary: ${FAILS} fail(s), ${WARNS} warning(s)"
if [ "$FAILS" -gt 0 ]; then
  echo "Resolve the [FAIL] items above before running scripts/install.sh."
  exit 1
fi
echo "Host looks ready. Next: bash scripts/install.sh"
