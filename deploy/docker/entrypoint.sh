#!/bin/bash
# Entrypoint: prepare runtime directories, report visible Bluetooth adapters and
# host D-Bus availability, then hand PID 1 to the Go server so SIGTERM triggers
# graceful cleanup. No host adapter or bluetoothd state is modified here.
set -e

DATA_DIR="${BT_DATA_DIR:-/data}"
RUN_DIR="${BT_RUN_DIR:-/run/bluetooth-test-tool}"
CAPTURES_DIR="${BT_CAPTURES_DIR:-$DATA_DIR/captures}"
EVIDENCE_DIR="${BT_EVIDENCE_DIR:-$DATA_DIR/evidence}"

mkdir -p "$RUN_DIR" "$DATA_DIR" "$CAPTURES_DIR" "$EVIDENCE_DIR"

echo "[bluetooth-test-tool] listening on ${BT_LISTEN:-0.0.0.0:18081}"
if [ -d /sys/class/bluetooth ]; then
  adapters="$(ls -d /sys/class/bluetooth/hci* 2>/dev/null | xargs -r -n1 basename 2>/dev/null | tr '\n' ' ')"
  echo "[bluetooth-test-tool] host Bluetooth adapters (hci*): ${adapters:-none}"
else
  echo "[bluetooth-test-tool] /sys/class/bluetooth is unavailable (host sysfs not visible)"
fi

serial_devices="$(ls /dev/ttyACM* /dev/ttyUSB* 2>/dev/null | tr '\n' ' ')"
echo "[bluetooth-test-tool] serial OTA sniffer devices: ${serial_devices:-none}"

if command -v tshark >/dev/null 2>&1; then
  tshark_version="$(tshark --version 2>/dev/null | head -n 1)"
  echo "[bluetooth-test-tool] ${tshark_version:-tshark available}"
else
  echo "[bluetooth-test-tool] tshark is not installed"
fi

if [ -S /run/dbus/system_bus_socket ]; then
  echo "[bluetooth-test-tool] host D-Bus socket found: /run/dbus/system_bus_socket"
else
  echo "[bluetooth-test-tool] WARNING: /run/dbus/system_bus_socket not found; mount /run/dbus from the host for BlueZ/D-Bus access" >&2
fi

# Adapter power-on is performed by the backend during normal scan operations;
# do not rfkill-unblock or restart bluetoothd from inside the container.
exec /usr/local/bin/bluetooth-test-tool
