#!/usr/bin/env python3
"""Self-contained Bluetooth helper for adapter/scan/GATT and bounded workloads."""
import argparse
import asyncio
import json
import logging
import os
import re
import signal
import socket
import struct
import sys
import time
from datetime import datetime, timezone
from pathlib import Path

TRANSACTION_TIMEOUT = 3.0
PROBE_UUID = "00002a00-0000-1000-8000-00805f9b34fb"
PROBE_TIMEOUT = 1.0
PROBE_SLOW_MS = 250.0
PROBE_INTERVAL = 1.0

TEST_SERVICE_UUID = "9fbb0001-6284-4e2e-9c8e-3b7a2d546f10"
TEST_WRITE_UUID = "9fbb0002-6284-4e2e-9c8e-3b7a2d546f10"
GAP_SERVICE_UUID = "00001800-0000-1000-8000-00805f9b34fb"
GAP_APPEARANCE_UUID = "00002a01-0000-1000-8000-00805f9b34fb"
DIS_SERVICE_UUID = "0000180a-0000-1000-8000-00805f9b34fb"
DIS_MANUFACTURER_UUID = "00002a29-0000-1000-8000-00805f9b34fb"
DIS_MODEL_UUID = "00002a24-0000-1000-8000-00805f9b34fb"
DIS_FIRMWARE_UUID = "00002a26-0000-1000-8000-00805f9b34fb"
FIXTURE_DEFAULT_NAME = "BTFixture"
FIXTURE_MAX_NAME_BYTES = 20
FIXTURE_APP_PATH = "/org/bt/testtool/fixture"
FIXTURE_ADV_PATH = "/org/bt/testtool/fixture/advertisement"

MAX_SCAN_DEVICES = 500
MAX_GENERIC_WRITE_BYTES = 512
# Initial BR/EDR paging can take slightly over 3 seconds on CSR-class
# controllers; allow enough budget for ACL establishment before giving up.
SDP_CONNECT_TIMEOUT = 8.0
BLE_CONNECT_TIMEOUT = 10.0
BLE_SCAN_TIMEOUT = 10.0
BLE_DISCONNECT_TIMEOUT = 5.0


class IncompleteSDP(Exception):
    """Normal SDP pagination; this first-page-only sample stops here."""


class StopRequested(KeyboardInterrupt):
    """Raised when the stop file is observed or a termination signal arrives."""


# ---------------------------------------------------------------------------
# Output and process helpers
# ---------------------------------------------------------------------------


def _emit_json(value):
    print(json.dumps(value, ensure_ascii=False), flush=True)


def _eprint(message):
    print(message, file=sys.stderr, flush=True)


def _format_error(exc):
    text = str(exc).strip()
    if isinstance(exc, (RuntimeError, ValueError, TimeoutError)) and text:
        return text
    return text if text else repr(exc)


def _configure_logging():
    """Keep third-party library logs on stderr so stdout stays protocol-only."""
    logger = logging.getLogger("bleak")
    logger.setLevel(logging.WARNING)
    logger.propagate = False
    for handler in logger.handlers:
        if getattr(handler, "stream", None) is sys.stderr:
            return
    handler = logging.StreamHandler(sys.stderr)
    handler.setFormatter(logging.Formatter("%(levelname)s:%(name)s:%(message)s"))
    logger.addHandler(handler)


def log(event, **data):
    print(json.dumps(dict(utc=datetime.now(timezone.utc).isoformat(),
                          monotonic_ns=time.monotonic_ns(), event=event, **data),
                     ensure_ascii=False), flush=True)


def _install_signal_handlers():
    def _handler(signum, frame):
        raise KeyboardInterrupt()

    for sig in (signal.SIGINT, signal.SIGTERM):
        try:
            signal.signal(sig, _handler)
        except (ValueError, OSError):
            pass


def stopped(args):
    parent_pid = getattr(args, "parent_pid", None)
    if parent_pid is not None and os.getppid() != parent_pid:
        raise RuntimeError("supervisor exited")
    stop_file = getattr(args, "stop_file", None)
    if stop_file:
        try:
            exists = Path(stop_file).exists()
        except OSError:
            exists = False
        if exists:
            raise StopRequested("STOP file detected")


def pause(seconds, args):
    end = time.monotonic() + max(0.0, seconds)
    while True:
        stopped(args)
        remaining = end - time.monotonic()
        if remaining <= 0:
            break
        time.sleep(min(0.1, remaining))


async def async_pause(seconds, args):
    end = time.monotonic() + max(0.0, seconds)
    while True:
        stopped(args)
        remaining = end - time.monotonic()
        if remaining <= 0:
            break
        await asyncio.sleep(min(0.1, remaining))


async def _interruptible_wait(awaitable, timeout, args):
    """Await a coroutine with a total timeout while polling the stop file."""
    task = asyncio.ensure_future(awaitable)
    deadline = time.monotonic() + timeout
    try:
        while True:
            stopped(args)
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                task.cancel()
                try:
                    await task
                except BaseException:
                    pass
                raise asyncio.TimeoutError()
            done, _ = await asyncio.wait({task}, timeout=min(0.1, remaining))
            if task in done:
                return task.result()
    finally:
        if not task.done():
            task.cancel()
            try:
                await task
            except BaseException:
                pass
        elif not task.cancelled():
            try:
                task.exception()
            except BaseException:
                pass


# ---------------------------------------------------------------------------
# D-Bus / BlueZ helpers
# ---------------------------------------------------------------------------


def _dbus_native(value, dbus_mod):
    if isinstance(value, dbus_mod.Boolean):
        return bool(value)
    if isinstance(value, (dbus_mod.Byte, dbus_mod.Int16, dbus_mod.UInt16,
                          dbus_mod.Int32, dbus_mod.UInt32, dbus_mod.Int64,
                          dbus_mod.UInt64)):
        return int(value)
    if isinstance(value, dbus_mod.Double):
        return float(value)
    if isinstance(value, (dbus_mod.String, dbus_mod.ObjectPath, dbus_mod.Signature)):
        return str(value)
    if isinstance(value, dbus_mod.Dictionary):
        return {_dbus_native(k, dbus_mod): _dbus_native(v, dbus_mod)
                for k, v in value.items()}
    if isinstance(value, (dbus_mod.Array, dbus_mod.Struct)):
        return [_dbus_native(item, dbus_mod) for item in value]
    if isinstance(value, (bytes, bytearray)):
        return bytes(value)
    if isinstance(value, dict):
        return {_dbus_native(k, dbus_mod): _dbus_native(v, dbus_mod)
                for k, v in value.items()}
    if isinstance(value, (list, tuple)):
        return [_dbus_native(item, dbus_mod) for item in value]
    if isinstance(value, bool):
        return value
    if isinstance(value, int):
        return int(value)
    if isinstance(value, float):
        return float(value)
    if isinstance(value, str):
        return str(value)
    return value


def _native_dict(raw, dbus_mod):
    return {str(k): _dbus_native(v, dbus_mod) for k, v in raw.items()}


def _str_prop(props, key, default=""):
    value = props.get(key)
    if value is None:
        return default
    try:
        return str(value)
    except Exception:
        return default


def _int_prop(props, key, default=0):
    value = props.get(key)
    if value is None:
        return default
    try:
        return int(value)
    except (TypeError, ValueError):
        return default


def _optional_int_prop(props, key):
    value = props.get(key)
    if value is None:
        return None
    try:
        return int(value)
    except (TypeError, ValueError):
        return None


def _str_list(value):
    if value is None:
        return []
    if isinstance(value, str):
        return [value] if value else []
    try:
        return [str(item) for item in value if item is not None and str(item) != ""]
    except Exception:
        return []


def _hex_bytes(value):
    if value is None:
        return ""
    if isinstance(value, (bytes, bytearray)):
        return bytes(value).hex()
    if isinstance(value, str):
        try:
            return bytes.fromhex(value).hex()
        except ValueError:
            return ""
    try:
        return bytes(int(item) & 0xFF for item in value).hex()
    except Exception:
        return ""


def _manufacturer_key(key):
    if isinstance(key, str):
        text = key.strip()
        try:
            if text.lower().startswith("0x"):
                value = int(text, 16)
            else:
                try:
                    value = int(text, 10)
                except ValueError:
                    value = int(text, 16)
            return "0x%04x" % value
        except ValueError:
            return text
    try:
        return "0x%04x" % int(key)
    except (TypeError, ValueError):
        return str(key)


def _manufacturer_data(value):
    if not isinstance(value, dict):
        return {}
    result = {}
    for key, raw in value.items():
        result[_manufacturer_key(key)] = _hex_bytes(raw)
    return dict(sorted(result.items()))


def _service_data(value):
    if not isinstance(value, dict):
        return {}
    result = {str(key): _hex_bytes(raw) for key, raw in value.items()}
    return dict(sorted(result.items()))


def _normalize_uuid(value):
    text = str(value).strip().lower()
    if text.startswith("0x"):
        text = text[2:]
    if len(text) == 4 and re.fullmatch(r"[0-9a-f]{4}", text):
        text = "0000" + text + "-0000-1000-8000-00805f9b34fb"
    elif len(text) == 8 and re.fullmatch(r"[0-9a-f]{8}", text):
        text = text + "-0000-1000-8000-00805f9b34fb"
    return text


_STD_UUID_RE = re.compile(r"^([0-9a-f]{8})-0000-1000-8000-00805f9b34fb$")


def _is_classic_uuid(value):
    match = _STD_UUID_RE.match(_normalize_uuid(value))
    if not match:
        return False
    assigned = int(match.group(1), 16)
    return 0x1101 <= assigned <= 0x1135


def _is_le_gatt_uuid(value):
    match = _STD_UUID_RE.match(_normalize_uuid(value))
    if not match:
        return False
    assigned = int(match.group(1), 16)
    if assigned > 0xFFFF:
        return False
    # Classic profile UUIDs are BR/EDR evidence, not LE GATT evidence.
    return not (0x1101 <= assigned <= 0x1135)


def _display_name(address, name, alias):
    if name:
        return name
    if not alias:
        return ""
    normalized = address.strip().lower()
    alias_lower = alias.strip().lower()
    if normalized and alias_lower == normalized.replace(":", "-"):
        return ""
    return alias


def _device_from_props(props):
    address = _str_prop(props, "Address")
    name = _str_prop(props, "Name")
    alias = _str_prop(props, "Alias")
    display_name = _display_name(address, name, alias)

    address_type = _str_prop(props, "AddressType").lower()
    if address_type not in ("public", "random"):
        address_type = ""

    rssi = _optional_int_prop(props, "RSSI")
    has_rssi = rssi is not None
    tx_power = _optional_int_prop(props, "TxPower")

    class_number = _optional_int_prop(props, "Class")
    class_hex = ("0x%08x" % (class_number & 0xFFFFFFFF)
                 if class_number is not None and class_number != 0 else "")

    icon = _str_prop(props, "Icon")
    uuids = _str_list(props.get("UUIDs"))
    manufacturer_data = _manufacturer_data(props.get("ManufacturerData"))
    service_data = _service_data(props.get("ServiceData"))
    advertising_flags = _hex_bytes(props.get("AdvertisingFlags"))
    appearance = _optional_int_prop(props, "Appearance")

    le_evidence = (
        rssi is not None
        or tx_power is not None
        or bool(manufacturer_data)
        or bool(service_data)
        or bool(advertising_flags)
        or any(_is_le_gatt_uuid(item) for item in uuids)
    )
    bredr_evidence = (
        bool(class_hex)
        or bool(icon)
        or any(_is_classic_uuid(item) for item in uuids)
    )

    if le_evidence and bredr_evidence:
        transport = "dual"
    elif le_evidence:
        transport = "le"
    elif bredr_evidence:
        transport = "bredr"
    else:
        transport = "unknown"

    return {
        "address": address,
        "name": name,
        "alias": alias,
        "display_name": display_name,
        "address_type": address_type,
        "transport": transport,
        "rssi": rssi,
        "has_rssi": has_rssi,
        "tx_power": tx_power,
        "class": class_hex,
        "icon": icon,
        "paired": bool(props.get("Paired", False)),
        "bonded": bool(props.get("Bonded", False)),
        "trusted": bool(props.get("Trusted", False)),
        "blocked": bool(props.get("Blocked", False)),
        "connected": bool(props.get("Connected", False)),
        "legacy_pairing": bool(props.get("LegacyPairing", False)),
        "services_resolved": bool(props.get("ServicesResolved", False)),
        "uuids": uuids,
        "manufacturer_data": manufacturer_data,
        "service_data": service_data,
        "advertising_flags": advertising_flags,
        "appearance": appearance,
    }


def _device_sort_key(device):
    named_rank = 0 if device["display_name"] else 1
    rssi = device["rssi"]
    rssi_rank = 0 if rssi is not None else 1
    rssi_value = -(rssi if rssi is not None else 0)
    return (named_rank, rssi_rank, rssi_value, device["address"].lower())


def _natural_key(value):
    return [int(part) if part.isdigit() else part.lower()
            for part in re.split(r"(\d+)", str(value))]


def _interface_value(interfaces, name):
    for key, value in interfaces.items():
        if str(key) == name:
            return value
    return None


def _adapter_path(adapter):
    text = str(adapter).strip()
    if text.startswith("/"):
        return text.rstrip("/") or "/"
    return "/org/bluez/" + text.strip("/")


def _cmd_adapters():
    try:
        import dbus

        bus = dbus.SystemBus()
        manager = dbus.Interface(
            bus.get_object("org.bluez", "/"),
            "org.freedesktop.DBus.ObjectManager",
        )
        managed = manager.GetManagedObjects()
        adapters = []
        for raw_path, raw_interfaces in managed.items():
            adapter_iface = _interface_value(raw_interfaces, "org.bluez.Adapter1")
            if adapter_iface is None:
                continue
            props = _native_dict(adapter_iface, dbus)
            path = str(raw_path)
            adapter_id = path.rstrip("/").rsplit("/", 1)[-1]
            class_number = _int_prop(props, "Class", 0)
            adapters.append({
                "id": adapter_id,
                "path": path,
                "address": _str_prop(props, "Address"),
                "name": _str_prop(props, "Name"),
                "alias": _str_prop(props, "Alias"),
                "class": "0x%08x" % (class_number & 0xFFFFFFFF),
                "powered": bool(props.get("Powered", False)),
                "discoverable": bool(props.get("Discoverable", False)),
                "pairable": bool(props.get("Pairable", False)),
                "discovering": bool(props.get("Discovering", False)),
                "discoverable_timeout": _int_prop(props, "DiscoverableTimeout", 0),
                "pairable_timeout": _int_prop(props, "PairableTimeout", 0),
                "modalias": _str_prop(props, "Modalias"),
                "version": _int_prop(props, "Version", 0),
                "manufacturer": _int_prop(props, "Manufacturer", 0),
                "uuids": _str_list(props.get("UUIDs")),
                "roles": _str_list(props.get("Roles")),
            })
        adapters.sort(key=lambda item: _natural_key(item["id"]))
        _emit_json({"ok": True, "adapters": adapters})
        return 0
    except Exception as exc:
        _emit_json({"ok": False, "error": _format_error(exc)})
        return 1


def _scan_devices(managed, adapter_path, dbus_mod):
    prefix = adapter_path.rstrip("/") + "/"
    devices = []
    for raw_path, raw_interfaces in managed.items():
        path = str(raw_path)
        if not path.startswith(prefix):
            continue
        raw_props = _interface_value(raw_interfaces, "org.bluez.Device1")
        if raw_props is None:
            continue
        props = _native_dict(raw_props, dbus_mod)
        devices.append(_device_from_props(props))
    devices.sort(key=_device_sort_key)
    return devices[:MAX_SCAN_DEVICES]


def _cmd_scan(args):
    try:
        if args.duration < 0:
            raise ValueError("duration must be >= 0")
        import dbus

        bus = dbus.SystemBus()
        adapter_path = _adapter_path(args.adapter)
        manager = dbus.Interface(
            bus.get_object("org.bluez", "/"),
            "org.freedesktop.DBus.ObjectManager",
        )
        adapter_obj = bus.get_object("org.bluez", adapter_path)
        adapter_iface = dbus.Interface(adapter_obj, "org.bluez.Adapter1")
        props_iface = dbus.Interface(adapter_obj, "org.freedesktop.DBus.Properties")

        transport_map = {"both": "auto", "le": "le", "bredr": "bredr"}
        powered_on = False
        discovery_attempted = False
        managed = None
        duration_ms = 0

        try:
            if not bool(props_iface.Get("org.bluez.Adapter1", "Powered")):
                props_iface.Set("org.bluez.Adapter1", "Powered", dbus.Boolean(True))
                powered_on = True

            filter_value = dbus.Dictionary({
                "Transport": dbus.String(transport_map[args.transport]),
                "DuplicateData": dbus.Boolean(True),
            }, signature="sv")
            adapter_iface.SetDiscoveryFilter(filter_value)

            started = time.monotonic()
            adapter_iface.StartDiscovery()
            discovery_attempted = True
            time.sleep(args.duration)
            # Snapshot before stopping so discovery is still active.
            managed = manager.GetManagedObjects()
            duration_ms = int(round((time.monotonic() - started) * 1000))
        finally:
            if discovery_attempted:
                try:
                    adapter_iface.StopDiscovery()
                except Exception as exc:
                    _eprint("StopDiscovery failed: %r" % (exc,))

        devices = _scan_devices(managed, adapter_path, dbus)
        _emit_json({
            "ok": True,
            "adapter": args.adapter,
            "transport": args.transport,
            "duration_ms": duration_ms,
            "powered_on": powered_on,
            "devices": devices,
        })
        return 0
    except Exception as exc:
        _emit_json({"ok": False, "error": _format_error(exc)})
        return 1


# ---------------------------------------------------------------------------
# GATT inspection (Bleak)
# ---------------------------------------------------------------------------


def _safe_attr(obj, name, default=None):
    try:
        return getattr(obj, name, default)
    except Exception:
        return default


def _property_list(value):
    if value is None:
        return []
    if isinstance(value, str):
        return [value]
    try:
        return [str(item) for item in value]
    except Exception:
        return []


def _serialize_gatt_services(client):
    collection = getattr(client, "services", None)
    if collection is None:
        raise RuntimeError("GATT services unavailable")

    services = []
    audit_targets = []
    for service in collection:
        service_uuid = str(_safe_attr(service, "uuid", "") or "")
        service_description = str(_safe_attr(service, "description", "") or "")
        service_handle = _safe_attr(service, "handle", None)

        characteristics = []
        raw_chars = _safe_attr(service, "characteristics", []) or []
        for char in raw_chars:
            char_uuid = str(_safe_attr(char, "uuid", "") or "")
            char_description = str(_safe_attr(char, "description", "") or "")
            char_handle = _safe_attr(char, "handle", None)
            properties = _property_list(_safe_attr(char, "properties", []))
            max_write = _safe_attr(char, "max_write_without_response_size", None)
            if max_write is not None:
                try:
                    max_write = int(max_write)
                except (TypeError, ValueError):
                    pass

            descriptors = []
            raw_descriptors = _safe_attr(char, "descriptors", []) or []
            for descriptor in raw_descriptors:
                descriptors.append({
                    "uuid": str(_safe_attr(descriptor, "uuid", "") or ""),
                    "handle": _safe_attr(descriptor, "handle", None),
                    "description": str(_safe_attr(descriptor, "description", "") or ""),
                })

            characteristics.append({
                "uuid": char_uuid,
                "description": char_description,
                "handle": char_handle,
                "properties": properties,
                "max_write_without_response_size": max_write,
                "descriptors": descriptors,
            })
            if "read" in properties:
                audit_targets.append((service_uuid, char, char_uuid, char_handle))

        services.append({
            "uuid": service_uuid,
            "description": service_description,
            "handle": service_handle,
            "characteristics": characteristics,
        })
    return services, audit_targets


async def _audit_gatt_reads(client, targets, max_reads):
    results = []
    limit = max(0, int(max_reads))
    for service_uuid, char_obj, char_uuid, handle in targets:
        if len(results) >= limit:
            break
        try:
            value = await asyncio.wait_for(
                client.read_gatt_char(char_obj, use_cached=False), timeout=1.0)
            results.append({
                "uuid": char_uuid,
                "handle": handle,
                "service_uuid": service_uuid,
                "ok": True,
                "value_hex": bytes(value).hex(),
                "error": "",
            })
        except Exception as exc:
            results.append({
                "uuid": char_uuid,
                "handle": handle,
                "service_uuid": service_uuid,
                "ok": False,
                "value_hex": "",
                "error": _format_error(exc),
            })
    return results


async def _gatt_inspect_impl(args):
    stage = "scan"
    client = None
    try:
        if args.timeout <= 0:
            raise ValueError("timeout must be > 0")
        from bleak import BleakClient, BleakScanner

        device = await BleakScanner.find_device_by_address(
            args.address,
            timeout=args.timeout,
            bluez={"adapter": args.adapter},
            scanning_mode="active",
        )
        if device is None:
            raise RuntimeError("target not found on selected LE adapter")
        name = str(_safe_attr(device, "name", "") or "")

        stage = "connect"
        client = BleakClient(device, bluez={"adapter": args.adapter}, timeout=10.0)
        await asyncio.wait_for(client.connect(), timeout=10.0)
        if not getattr(client, "is_connected", False):
            raise RuntimeError("BLE client not connected")

        stage = "enumerate"
        services, audit_targets = _serialize_gatt_services(client)

        read_audit = []
        if args.audit:
            stage = "read"
            read_audit = await _audit_gatt_reads(client, audit_targets, args.max_reads)

        return {
            "ok": True,
            "address": args.address,
            "adapter": args.adapter,
            "name": name,
            "services": services,
            "read_audit": read_audit,
            "audit": bool(args.audit),
        }
    except Exception as exc:
        return {"ok": False, "error": _format_error(exc), "stage": stage}
    finally:
        if client is not None:
            try:
                await asyncio.wait_for(client.disconnect(), timeout=5.0)
            except Exception as exc:
                _eprint("disconnect error: %r" % (exc,))


def _cmd_gatt_inspect(args):
    try:
        result = asyncio.run(_gatt_inspect_impl(args))
    except Exception as exc:
        result = {"ok": False, "error": _format_error(exc), "stage": "scan"}
    _emit_json(result)
    return 0 if result.get("ok") else 1


# ---------------------------------------------------------------------------
# Bounded protocol workloads
# ---------------------------------------------------------------------------


def _validate_load_args(args):
    if args.rate <= 0:
        raise ValueError("rate must be > 0")
    if args.seconds < 0:
        raise ValueError("duration must be >= 0")
    if args.max_ops < 0:
        raise ValueError("max_ops must be >= 0")


def load_window(args):
    """Bound new API operations; already-started transactions may drain."""
    started = time.monotonic()
    deadline = started + args.seconds
    log("load_start", configured_rate=args.rate, submission_window_s=args.seconds,
        started_monotonic_s=started, submission_deadline_monotonic_s=deadline,
        transaction_timeout_s=TRANSACTION_TIMEOUT, max_ops=args.max_ops)
    return started, deadline


def load_summary(args, started, attempted, completed, completed_in_window, last_completed_at):
    elapsed = time.monotonic() - started
    log("summary", attempted=attempted, completed=completed,
        completed_in_window=completed_in_window, drained=completed - completed_in_window,
        configured_rate=args.rate, submission_window_s=args.seconds,
        elapsed_s=elapsed,
        drain_elapsed_s=max(0.0, last_completed_at - started - args.seconds),
        end_reason="max_ops" if attempted >= args.max_ops else "submission_window_elapsed")


# --- BR/EDR SDP and L2CAP channel workloads --------------------------------


def make_sdp_request(tid, uuid16):
    # Data Element Sequence, one UUID16; max 16 records; no continuation.
    params = b"\x35\x03\x19" + struct.pack(">H", uuid16) + b"\x00\x10\x00"
    return struct.pack(">BHH", 0x02, tid, len(params)) + params


def parse_sdp_response(data, tid):
    if len(data) < 5:
        raise ValueError("truncated SDP header")
    pdu, reply_tid, length = struct.unpack(">BHH", data[:5])
    if reply_tid != tid or len(data) != 5 + length:
        raise ValueError("SDP transaction or length mismatch")
    if pdu == 0x01:
        if length != 2:
            raise ValueError("invalid SDP ErrorResponse")
        return dict(pdu=pdu, error_code=int.from_bytes(data[5:7], "big"))
    if pdu != 0x03 or length < 5:
        raise ValueError("unexpected SDP response")
    total, current = struct.unpack(">HH", data[5:9])
    if total > 16 or current > total:
        raise ValueError("invalid SDP record count")
    pos = 9 + 4 * current
    if pos >= len(data):
        raise ValueError("truncated SDP records")
    continuation_length = data[pos]
    if continuation_length > 16 or len(data) != pos + 1 + continuation_length:
        raise ValueError("invalid SDP continuation")
    if not continuation_length and current != total:
        raise ValueError("inconsistent first SDP response record count")
    return dict(pdu=pdu, total_records=total, returned_records=current,
                complete=not bool(continuation_length),
                continuation_hex=data[pos + 1:].hex())


def br_socket(args):
    started = time.monotonic()
    details = dict(target=args.target, local=args.local, psm=1,
                   timeout_s=SDP_CONNECT_TIMEOUT)
    log("br_connect_attempt", **details, elapsed_s=0.0, connect_elapsed_s=None)
    s = None
    connect_started = None
    connected_at = None
    stage = "socket_create"
    try:
        s = socket.socket(socket.AF_BLUETOOTH, socket.SOCK_SEQPACKET,
                          socket.BTPROTO_L2CAP)
        stage = "settimeout"
        s.settimeout(SDP_CONNECT_TIMEOUT)
        stage = "bind"
        s.bind((args.local, 0))
        stage = "connect"
        connect_started = time.monotonic()
        s.connect((args.target, 0x0001))
        connected_at = time.monotonic()
        stage = "connected_log"
        log("br_connect_succeeded", **details, elapsed_s=connected_at - started,
            connect_elapsed_s=connected_at - connect_started)
        return s
    except BaseException as exc:
        try:
            failed_at = time.monotonic()
            log("br_connect_failed", **details, failure_stage=stage,
                elapsed_s=failed_at - started,
                connect_elapsed_s=((connected_at if connected_at is not None else failed_at)
                                   - connect_started) if connect_started is not None else None,
                error=repr(exc), error_type=type(exc).__name__,
                errno=getattr(exc, "errno", None))
        except BaseException:
            # A broken event sink must not mask the socket failure or skip cleanup.
            pass
        finally:
            if s is not None:
                try:
                    s.close()
                except BaseException:
                    pass
        raise


def _recv_sdp(sock, args, timeout):
    deadline = time.monotonic() + timeout
    while True:
        stopped(args)
        remaining = deadline - time.monotonic()
        if remaining <= 0:
            raise TimeoutError("SDP transaction timeout after submission")
        sock.settimeout(min(0.1, remaining))
        try:
            return sock.recv(4096)
        except (socket.timeout, TimeoutError):
            continue


def br_sdp(args):
    args.seconds = args.duration
    stopped(args)
    _validate_load_args(args)
    with br_socket(args) as s:
        log("br_sdp_connected", peer=s.getpeername(), local=s.getsockname())
        started, deadline = load_window(args)
        completed = attempted = completed_in_window = 0
        last_completed_at = started
        while completed < args.max_ops and time.monotonic() < deadline:
            stopped(args)
            t0 = time.monotonic()
            if t0 >= deadline:
                break
            tid = completed + 1
            req = make_sdp_request(tid, args.uuid16)
            log("sdp_attempt", tid=tid, request_hex=req.hex())
            # Share one transaction budget across send/receive. The load window
            # gates starts, not the response to a request already submitted.
            transaction_started = time.monotonic()
            if transaction_started >= deadline:
                log("sdp_attempt_skipped", tid=tid, reason="submission_deadline",
                    submitted=False)
                break
            transaction_deadline = transaction_started + TRANSACTION_TIMEOUT
            attempted += 1
            s.settimeout(TRANSACTION_TIMEOUT)
            sent = s.send(req)
            if sent != len(req):
                raise RuntimeError("short sequenced-packet send")
            log("sdp_submitted", tid=tid)
            stopped(args)
            remaining = transaction_deadline - time.monotonic()
            if remaining <= 0:
                raise TimeoutError("SDP transaction timeout after submission")
            rsp = _recv_sdp(s, args, remaining)
            received_at = time.monotonic()
            log("sdp_received", tid=tid, response_hex=rsp.hex())
            parsed = parse_sdp_response(rsp, tid)
            completed += 1
            last_completed_at = received_at
            completed_in_window += received_at <= deadline
            log("sdp_response", tid=tid, latency_ms=(received_at - t0) * 1000,
                **parsed)
            stopped(args)
            if parsed["pdu"] == 0x01:
                raise RuntimeError("peer returned SDP error; stop this level")
            if not parsed["complete"]:
                raise IncompleteSDP("normal SDP pagination; follow-up implementation required")
            pause(max(0.0, min(1 / args.rate - (time.monotonic() - t0),
                                deadline - time.monotonic())), args)
        load_summary(args, started, attempted, completed,
                     completed_in_window, last_completed_at)


def br_channel(args):
    stopped(args)
    if args.cycles < 0:
        raise ValueError("cycles must be >= 0")
    if args.hold < 0 or args.gap < 0:
        raise ValueError("hold and gap must be >= 0")
    # PSM deliberately fixed to SDP. This cycles a channel, NOT necessarily ACL.
    for index in range(1, args.cycles + 1):
        stopped(args)
        log("channel_attempt", cycle=index, psm=1)
        with br_socket(args) as s:
            log("channel_connected", cycle=index, peer=s.getpeername())
            pause(args.hold, args)
            stopped(args)
        log("channel_local_closed", cycle=index)
        pause(args.gap, args)


# --- BLE workloads ----------------------------------------------------------


async def find_ble(args):
    from bleak import BleakScanner

    stopped(args)
    # Discovery is setup traffic, not part of the intentional ATT load count.
    device = await _interruptible_wait(
        BleakScanner.find_device_by_address(
            args.target, timeout=BLE_SCAN_TIMEOUT, bluez={"adapter": args.adapter},
            scanning_mode="active"),
        BLE_SCAN_TIMEOUT + 1.0, args)
    if device is None:
        raise RuntimeError("target not found on selected LE adapter")
    stopped(args)
    address = str(getattr(device, "address", args.target) or args.target)
    log("le_discovered", address=address, adapter=args.adapter)
    return device


async def ble_connection(args, body):
    from bleak import BleakClient

    device = await find_ble(args)
    address = str(getattr(device, "address", args.target) or args.target)
    client = BleakClient(device, bluez={"adapter": args.adapter}, timeout=10.0)
    try:
        stopped(args)
        log("le_connect_attempt", address=address)
        await _interruptible_wait(client.connect(), BLE_CONNECT_TIMEOUT, args)
        if not getattr(client, "is_connected", False):
            raise RuntimeError("BLE client not connected")
        log("le_connected", address=address)
        stopped(args)
        await body(client)
    finally:
        try:
            await asyncio.wait_for(client.disconnect(), timeout=BLE_DISCONNECT_TIMEOUT)
            log("le_disconnect_call_finished")
        except Exception as exc:
            log("le_disconnect_error", error=repr(exc))
            raise


async def ble_read(args):
    args.seconds = args.duration
    stopped(args)
    _validate_load_args(args)

    async def body(client):
        spec = int(args.char, 16) if args.char.lower().startswith("0x") else args.char
        char = client.services.get_characteristic(spec)
        props = list(getattr(char, "properties", []) or []) if char is not None else []
        if char is None or "read" not in props:
            raise ValueError("characteristic missing or not readable")
        char_uuid = str(getattr(char, "uuid", "") or "")
        handle = getattr(char, "handle", None)
        log("le_characteristic", uuid=char_uuid, handle=handle,
            properties=props)
        started, deadline = load_window(args)
        completed = attempted = completed_in_window = 0
        last_completed_at = started
        while completed < args.max_ops and time.monotonic() < deadline:
            stopped(args)
            t0 = time.monotonic()
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                break
            log("att_read_attempt", sequence=completed + 1, handle=handle)
            # BlueZ may queue the ATT transaction: this is the API start cutoff,
            # not a guarantee that no controller traffic occurs after it.
            if time.monotonic() >= deadline:
                log("att_read_attempt_skipped", sequence=completed + 1,
                    reason="submission_deadline", submitted=False)
                break
            attempted += 1
            data = await _interruptible_wait(
                client.read_gatt_char(char, use_cached=False),
                TRANSACTION_TIMEOUT, args)
            returned_at = time.monotonic()
            completed += 1
            last_completed_at = returned_at
            completed_in_window += returned_at <= deadline
            log("att_read_returned", sequence=completed, handle=handle,
                length=len(data), latency_ms=(returned_at - t0) * 1000)
            stopped(args)
            await async_pause(max(0.0, min(1 / args.rate - (time.monotonic() - t0),
                                           deadline - time.monotonic())), args)
        load_summary(args, started, attempted, completed,
                     completed_in_window, last_completed_at)

    await ble_connection(args, body)


async def observe_service(client, char, args, phase, seconds, stop_load=None, sink=None):
    """A same-link communication probe, not independent target business data."""
    end = time.monotonic() + seconds
    observations = sink if sink is not None else []
    consecutive_slow = 0
    log("probe_phase", phase=phase, seconds=seconds, interval_s=PROBE_INTERVAL,
        timeout_s=PROBE_TIMEOUT, slow_threshold_ms=PROBE_SLOW_MS,
        scope="same_link_communication_only")
    while time.monotonic() < end and not (stop_load and stop_load.is_set()):
        stopped(args)
        before = time.monotonic()
        try:
            value = await _interruptible_wait(
                client.read_gatt_char(char, use_cached=False),
                PROBE_TIMEOUT, args)
            elapsed_ms = (time.monotonic() - before) * 1000
            slow = elapsed_ms > PROBE_SLOW_MS
            observation = dict(phase=phase, status="slow" if slow else "ok",
                               latency_ms=elapsed_ms, length=len(value),
                               scope="same_link_communication_only")
            consecutive_slow = consecutive_slow + 1 if slow else 0
        except Exception as exc:
            observation = dict(phase=phase, status="error", error=repr(exc),
                               latency_ms=(time.monotonic() - before) * 1000,
                               scope="same_link_communication_only")
            consecutive_slow = 0
        observations.append(observation)
        log("service_probe", **observation)
        stopped(args)
        if observation["status"] == "error" or consecutive_slow >= 2:
            if stop_load is not None:
                stop_load.set()
                log("load_stop_requested", reason="same_link_probe_error_or_slowdown")
            if phase != "recovery":
                break
        await async_pause(max(0.0, min(PROBE_INTERVAL - (time.monotonic() - before),
                                       end - time.monotonic())), args)
    return observations


async def write_command_load(client, char, probe, args, observations=None):
    """One paced producer. Commands are API submissions, not target ACKs."""
    stop_load = asyncio.Event()
    started, deadline = load_window(args)
    observations = observations if observations is not None else []
    probe_task = asyncio.create_task(
        observe_service(client, probe, args, "load", args.seconds,
                        stop_load, sink=observations))
    accepted = attempted = accepted_in_window = 0
    last_accepted_at = started
    last_payload = None
    try:
        while (attempted < args.max_ops and time.monotonic() < deadline
               and not stop_load.is_set()):
            stopped(args)
            t0 = time.monotonic()
            payload = b"BTDS" + struct.pack("<I", attempted + 1)
            log("write_command_attempt", sequence=attempted + 1, bytes=len(payload))
            if time.monotonic() >= deadline:
                log("write_command_attempt_skipped", sequence=attempted + 1,
                    reason="submission_deadline", submitted=False)
                break
            attempted += 1
            await _interruptible_wait(
                client.write_gatt_char(char, payload, response=False),
                TRANSACTION_TIMEOUT, args)
            last_accepted_at = time.monotonic()
            accepted += 1
            accepted_in_window += last_accepted_at <= deadline
            last_payload = payload
            log("write_command_accepted", sequence=attempted, bytes=len(payload),
                latency_ms=(last_accepted_at - t0) * 1000, target_acknowledged=False)
            stopped(args)
            # No catch-up bursts after slow submissions. No response RTT gate.
            await async_pause(max(0.0, min(1 / args.rate - (time.monotonic() - t0),
                                           deadline - time.monotonic())), args)
    finally:
        probe_stopped = stop_load.is_set()
        stop_load.set()
        await probe_task
    log("write_command_summary", attempted=attempted, api_accepted=accepted,
        accepted_in_window=accepted_in_window, drained=accepted - accepted_in_window,
        accepted_payload_bytes=accepted * 8, configured_rate=args.rate,
        submission_window_s=args.seconds, elapsed_s=time.monotonic() - started,
        drain_elapsed_s=max(0, last_accepted_at - deadline),
        target_received="not_verified", target_processed="not_verified",
        end_reason="probe_stop" if probe_stopped else
                   "max_ops" if attempted >= args.max_ops else "submission_window_elapsed")
    return observations, last_payload


async def ble_write_command(args):
    args.seconds = args.duration
    stopped(args)
    _validate_load_args(args)
    if args.baseline < 0 or args.recovery < 0:
        raise ValueError("baseline and recovery must be >= 0")

    async def body(client):
        service = client.services.get_service(TEST_SERVICE_UUID)
        if service is None:
            raise ValueError("test service missing")
        char = service.get_characteristic(TEST_WRITE_UUID)
        if (char is None or str(getattr(char, "service_uuid", "")).lower() != TEST_SERVICE_UUID
                or "write-without-response" not in char.properties
                or "read" not in char.properties):
            raise ValueError("test characteristic must support command writes and readback")
        max_write = getattr(char, "max_write_without_response_size", 20)
        if max_write is None:
            max_write = 20
        if int(max_write) < 8:
            raise ValueError("test payload exceeds negotiated command size")
        probe = client.services.get_characteristic(PROBE_UUID)
        if probe is None or "read" not in probe.properties:
            raise ValueError("same-link communication probe characteristic missing")
        log("write_fixture", service_uuid=TEST_SERVICE_UUID, characteristic=TEST_WRITE_UUID,
            handle=char.handle, properties=list(char.properties),
            payload_format="BTDS+uint32le", payload_size=8,
            target_acknowledged=False)
        # Links and OS stacks can complete the first ATT transaction after a
        # new connection noticeably slower while discovery/scheduling settles.
        # Perform one untimed probe read before the measured baseline so that
        # single first-read delay is not misread as an unhealthy link; the
        # baseline gate itself stays strict (every sample must be ok).
        stopped(args)
        warm_started = time.monotonic()
        try:
            warm_value = await _interruptible_wait(
                client.read_gatt_char(probe, use_cached=False),
                PROBE_TIMEOUT, args)
            log("probe_warmup", status="ok",
                latency_ms=(time.monotonic() - warm_started) * 1000,
                length=len(warm_value), scope="same_link_communication_only")
        except Exception as exc:
            log("probe_warmup", status="error", error=repr(exc),
                latency_ms=(time.monotonic() - warm_started) * 1000,
                scope="same_link_communication_only")
        stopped(args)
        if args.baseline > 0:
            baseline = await observe_service(client, probe, args, "baseline", args.baseline)
            if not baseline or any(item["status"] != "ok" for item in baseline):
                raise RuntimeError("communication baseline not healthy; command load not started")
        else:
            log("baseline_skipped", reason="baseline=0", scope="same_link_communication_only")
        failure = None
        observations, last_payload = [], None
        try:
            observations, last_payload = await write_command_load(
                client, char, probe, args, observations)
        except Exception as exc:
            failure = exc
            log("write_load_error", error=repr(exc))
        recovery = await observe_service(client, probe, args, "recovery", args.recovery)
        if last_payload is not None:
            try:
                value = await _interruptible_wait(
                    client.read_gatt_char(char, use_cached=False),
                    PROBE_TIMEOUT, args)
                log("write_fixture_readback", matches_last_payload=bytes(value) == last_payload,
                    value_hex=bytes(value).hex(), expected_hex=last_payload.hex(),
                    note="Last-value observation is not a cumulative receive counter")
            except Exception as exc:
                log("write_fixture_readback_error", error=repr(exc))
        log("communication_probe_summary", baseline_samples=len(baseline),
            load_samples=len(observations), recovery_samples=len(recovery),
            load_slow=sum(item["status"] == "slow" for item in observations),
            load_errors=sum(item["status"] == "error" for item in observations),
            recovery_errors=sum(item["status"] == "error" for item in recovery),
            scope="same_link_communication_only", whole_device_dos="not_determined")
        if failure is not None:
            raise failure

    await ble_connection(args, body)


async def ble_cycle(args):
    stopped(args)
    if args.cycles < 0:
        raise ValueError("cycles must be >= 0")
    if args.hold < 0 or args.gap < 0:
        raise ValueError("hold and gap must be >= 0")
    for index in range(1, args.cycles + 1):
        stopped(args)
        log("le_cycle_start", cycle=index)

        async def hold(client):
            await async_pause(args.hold, args)
            stopped(args)
            if not getattr(client, "is_connected", False):
                raise RuntimeError("unexpected LE disconnection during hold")

        await ble_connection(args, hold)
        log("le_cycle_end", cycle=index)
        await async_pause(args.gap, args)


def _parse_payload_hex(text):
    compact = "".join(str(text).split())
    if not compact:
        raise ValueError("payload must not be empty")
    if len(compact) % 2 != 0:
        raise ValueError("payload hex must have an even number of digits")
    try:
        payload = bytes.fromhex(compact)
    except ValueError as exc:
        raise ValueError("payload must be valid hexadecimal") from exc
    if not 1 <= len(payload) <= MAX_GENERIC_WRITE_BYTES:
        raise ValueError("payload must be 1..512 bytes")
    return payload


async def ble_write(args):
    stopped(args)
    if not args.confirm:
        raise ValueError("explicit --confirm is required for generic writes")
    payload = _parse_payload_hex(args.payload_hex)
    args.seconds = args.duration
    _validate_load_args(args)

    async def body(client):
        spec = int(args.char, 16) if args.char.lower().startswith("0x") else args.char
        char = client.services.get_characteristic(spec)
        if char is None:
            raise ValueError("characteristic not found")
        props = list(getattr(char, "properties", []) or [])
        if args.mode == "with":
            if "write" not in props:
                raise ValueError("characteristic does not support write with response")
        else:
            if "write-without-response" not in props:
                raise ValueError("characteristic does not support write without response")
            max_size = getattr(char, "max_write_without_response_size", None)
            if max_size is not None:
                try:
                    max_size_int = int(max_size)
                except (TypeError, ValueError):
                    max_size_int = None
                if max_size_int is not None and max_size_int < len(payload):
                    raise ValueError("payload exceeds max_write_without_response_size")

        char_uuid = str(getattr(char, "uuid", "") or "")
        handle = getattr(char, "handle", None)
        log("write_characteristic", uuid=char_uuid, handle=handle,
            properties=props, mode=args.mode, payload_bytes=len(payload))

        started = time.monotonic()
        deadline = started + args.seconds
        attempted = completed = bytes_sent = errors = 0
        while attempted < args.max_ops and time.monotonic() < deadline:
            stopped(args)
            t0 = time.monotonic()
            if t0 >= deadline:
                break
            sequence = attempted + 1
            log("write_attempt", sequence=sequence, bytes=len(payload),
                payload_hex=payload.hex(), mode=args.mode,
                response=(args.mode == "with"))
            attempted += 1
            accepted = False
            error = None
            try:
                await _interruptible_wait(
                    client.write_gatt_char(char, payload,
                                           response=(args.mode == "with")),
                    TRANSACTION_TIMEOUT, args)
                accepted = True
                completed += 1
                bytes_sent += len(payload)
            except Exception as exc:
                errors += 1
                error = repr(exc)
            latency_ms = (time.monotonic() - t0) * 1000
            result = dict(sequence=sequence, latency_ms=latency_ms, accepted=accepted)
            if error is not None:
                result["error"] = error
            log("write_result", **result)
            stopped(args)
            await async_pause(max(0.0, min(1 / args.rate - (time.monotonic() - t0),
                                           deadline - time.monotonic())), args)

        log("summary", attempted=attempted, completed=completed,
            bytes_sent=bytes_sent, errors=errors,
            target_acknowledged=(args.mode == "with"), mode=args.mode,
            configured_rate=args.rate, duration_s=args.seconds,
            elapsed_s=time.monotonic() - started)

    await ble_connection(args, body)


# ---------------------------------------------------------------------------
# Built-in BLE Fixture (BlueZ GATT Application + Advertisement)
# ---------------------------------------------------------------------------


def _cmd_fixture(args):
    """Run a fixed BLE GATT fixture until SIGINT/SIGTERM.

    This is intentionally a controller-side fixture: the host BlueZ runs the
    GATT server and advertisement on the selected adapter, while test traffic
    connects from another adapter. JSONL events go to stdout for the Go
    manager; BlueZ/GLib diagnostics stay on stderr.
    """
    name = str(args.name or "").strip() or FIXTURE_DEFAULT_NAME
    if not name or len(name.encode("utf-8")) > FIXTURE_MAX_NAME_BYTES:
        log("fixture_error", stage="validate", error="fixture name must be 1-20 bytes")
        return 2
    if args.adapter is None or not str(args.adapter).strip():
        log("fixture_error", stage="validate", error="adapter is required")
        return 2

    try:
        import dbus
        import dbus.service
        from dbus.mainloop.glib import DBusGMainLoop
        from gi.repository import GLib
    except Exception as exc:
        log("fixture_error", stage="import", error=_format_error(exc))
        return 1

    DBusGMainLoop(set_as_default=True)
    loop = GLib.MainLoop()
    exit_code = 0
    startup_done = False
    stop_reason = []
    keep_alive = []

    try:
        bus = dbus.SystemBus()
        adapter_path = _adapter_path(args.adapter)
        adapter_obj = bus.get_object("org.bluez", adapter_path)
        adapter_props = dbus.Interface(adapter_obj, "org.freedesktop.DBus.Properties")
        if not bool(adapter_props.Get("org.bluez.Adapter1", "Powered")):
            adapter_props.Set("org.bluez.Adapter1", "Powered", dbus.Boolean(True))
        adapter_address = str(adapter_props.Get("org.bluez.Adapter1", "Address") or "")
    except Exception as exc:
        log("fixture_error", stage="adapter", error=_format_error(exc))
        return 1

    log("fixture_start", adapter=args.adapter, adapter_path=adapter_path,
        address=adapter_address, name=name, service_uuid=TEST_SERVICE_UUID,
        characteristic_uuid=TEST_WRITE_UUID, probe_uuid=PROBE_UUID)

    write_count = 0
    initial_write_value = bytes(8)

    class FixtureCharacteristic(dbus.service.Object):
        def __init__(self, bus_mod, path, uuid, service_path, flags, value,
                     on_write=None):
            super().__init__(bus_mod, path)
            self.path = path
            self.uuid = uuid
            self.service_path = service_path
            self.flags = list(flags)
            self._value = bytearray(value)
            self.on_write = on_write

        def _value_array(self):
            return dbus.Array([dbus.Byte(b) for b in bytes(self._value)],
                              signature="y")

        def get_properties(self):
            return {
                "UUID": self.uuid,
                "Service": dbus.ObjectPath(self.service_path),
                "Value": self._value_array(),
                "Flags": dbus.Array(self.flags, signature="s"),
            }

        @dbus.service.method("org.bluez.GattCharacteristic1",
                             in_signature="a{sv}", out_signature="ay")
        def ReadValue(self, options):
            offset = 0
            try:
                offset = int(options.get("offset", 0))
            except Exception:
                offset = 0
            if offset < 0 or offset > len(self._value):
                return dbus.Array([], signature="y")
            return dbus.Array([dbus.Byte(b) for b in bytes(self._value[offset:])],
                              signature="y")

        @dbus.service.method("org.bluez.GattCharacteristic1",
                             in_signature="aya{sv}", out_signature="")
        def WriteValue(self, value, options):
            data = bytes(int(b) & 0xFF for b in value)
            offset = 0
            try:
                offset = int(options.get("offset", 0))
            except Exception:
                offset = 0
            if offset <= 0 or offset > len(self._value):
                self._value = bytearray(data)
            else:
                end = offset + len(data)
                if end > len(self._value):
                    self._value.extend(b"\x00" * (end - len(self._value)))
                self._value[offset:end] = data
            if self.on_write is not None:
                self.on_write(data, offset)

    class FixtureService(dbus.service.Object):
        def __init__(self, bus_mod, path, uuid, primary=True):
            super().__init__(bus_mod, path)
            self.path = path
            self.uuid = uuid
            self.primary = primary
            self.characteristic_paths = []

        def get_properties(self):
            return {
                "UUID": self.uuid,
                "Primary": bool(self.primary),
                "Characteristics": dbus.Array(self.characteristic_paths,
                                               signature="o"),
            }

        def add_characteristic(self, char):
            if char.path not in self.characteristic_paths:
                self.characteristic_paths.append(dbus.ObjectPath(char.path))

    class FixtureApplication(dbus.service.Object):
        def __init__(self, bus_mod, path, services):
            super().__init__(bus_mod, path)
            self.path = path
            self.services = services

        @dbus.service.method("org.freedesktop.DBus.ObjectManager",
                             in_signature="", out_signature="a{oa{sa{sv}}}")
        def GetManagedObjects(self):
            objects = {}
            for service in self.services:
                objects[dbus.ObjectPath(service.path)] = {
                    "org.bluez.GattService1": service.get_properties(),
                }
                for char in service.characteristics:
                    objects[dbus.ObjectPath(char.path)] = {
                        "org.bluez.GattCharacteristic1": char.get_properties(),
                    }
            return objects

    class FixtureAdvertisement(dbus.service.Object):
        def __init__(self, bus_mod, path, local_name, service_uuid):
            super().__init__(bus_mod, path)
            self.path = path
            self.local_name = local_name
            self.service_uuid = service_uuid
            self.released = False

        def _props(self):
            return {
                "Type": dbus.String("peripheral"),
                "ServiceUUIDs": dbus.Array([dbus.String(self.service_uuid)],
                                           signature="s"),
                "LocalName": dbus.String(self.local_name),
                "Includes": dbus.Array([dbus.String("tx-power")],
                                       signature="s"),
            }

        @dbus.service.method("org.freedesktop.DBus.Properties",
                             in_signature="ss", out_signature="v")
        def Get(self, interface, prop):
            props = self._props()
            if interface != "org.bluez.LEAdvertisement1":
                raise dbus.exceptions.DBusException(
                    "org.freedesktop.DBus.Error.InvalidArgs",
                    "unknown interface %s" % interface)
            if prop not in props:
                raise dbus.exceptions.DBusException(
                    "org.freedesktop.DBus.Error.InvalidArgs",
                    "unknown property %s" % prop)
            return props[prop]

        @dbus.service.method("org.freedesktop.DBus.Properties",
                             in_signature="s", out_signature="a{sv}")
        def GetAll(self, interface):
            if interface != "org.bluez.LEAdvertisement1":
                return dbus.Dictionary({}, signature="sv")
            return dbus.Dictionary(self._props(), signature="sv")

        @dbus.service.method("org.bluez.LEAdvertisement1",
                             in_signature="", out_signature="")
        def Release(self):
            self.released = True
            log("fixture_advertisement_released")

    def _on_write(data, offset):
        nonlocal write_count
        write_count += 1
        seq = None
        fixture_format = len(data) >= 8 and data[:4] == b"BTDS"
        if fixture_format:
            seq = struct.unpack("<I", data[4:8])[0]
        log("fixture_write", count=write_count, offset=offset,
            length=len(data), value_hex=data.hex(), fixture_format=fixture_format,
            sequence=seq)

    try:
        app_path = FIXTURE_APP_PATH
        adv_path = FIXTURE_ADV_PATH
        # BlueZ's GATT server exposes Generic Access/Generic Attribute itself;
        # registering another 0x1800 service conflicts with its built-in entry.
        test = FixtureService(bus, app_path + "/service0", TEST_SERVICE_UUID)
        dis = FixtureService(bus, app_path + "/service1", DIS_SERVICE_UUID)

        test.characteristics = [
            FixtureCharacteristic(bus, test.path + "/char0", TEST_WRITE_UUID,
                                  test.path,
                                  ["read", "write", "write-without-response"],
                                  initial_write_value, _on_write),
            FixtureCharacteristic(bus, test.path + "/char1", PROBE_UUID,
                                  test.path, ["read"], name.encode("utf-8")[:29]),
        ]
        dis.characteristics = [
            FixtureCharacteristic(bus, dis.path + "/char0", DIS_MANUFACTURER_UUID,
                                  dis.path, ["read"], b"Bluetooth Test Tool"),
            FixtureCharacteristic(bus, dis.path + "/char1", DIS_MODEL_UUID,
                                  dis.path, ["read"], b"NRF52840-BLE-Fixture"),
            FixtureCharacteristic(bus, dis.path + "/char2", DIS_FIRMWARE_UUID,
                                  dis.path, ["read"], b"1.0.0"),
        ]
        for svc in (test, dis):
            for char in svc.characteristics:
                svc.add_characteristic(char)
        application = FixtureApplication(bus, app_path, [test, dis])
        advertisement = FixtureAdvertisement(bus, adv_path, name, TEST_SERVICE_UUID)
        keep_alive.extend([application, advertisement, test, dis]
                          + test.characteristics + dis.characteristics)
    except Exception as exc:
        log("fixture_error", stage="objects", error=_format_error(exc))
        return 1

    def finish_startup_error(stage, error):
        nonlocal exit_code, startup_done
        if startup_done:
            return
        exit_code = 1
        log("fixture_error", stage=stage, error=error)
        GLib.idle_add(loop.quit)

    def on_ready():
        nonlocal startup_done
        if startup_done:
            return
        startup_done = True
        log("fixture_ready", adapter=args.adapter, adapter_path=adapter_path,
            address=adapter_address, name=name, service_uuid=TEST_SERVICE_UUID,
            characteristic_uuid=TEST_WRITE_UUID, probe_uuid=PROBE_UUID,
            services=2, characteristics=5)

    def register_advertisement():
        try:
            adv_mgr = dbus.Interface(adapter_obj,
                                     "org.bluez.LEAdvertisingManager1")
            adv_mgr.RegisterAdvertisement(
                dbus.ObjectPath(adv_path),
                dbus.Dictionary({}, signature="sv"),
                reply_handler=on_ready,
                error_handler=lambda exc: finish_startup_error(
                    "advertisement", _format_error(exc)))
        except Exception as exc:
            finish_startup_error("advertisement", _format_error(exc))

    def on_gatt_registered():
        log("fixture_gatt_registered", adapter=args.adapter)
        register_advertisement()

    def on_gatt_error(exc):
        finish_startup_error("gatt", _format_error(exc))

    def on_timeout():
        if not startup_done:
            finish_startup_error("timeout", "fixture registration timed out")
            return False
        parent_pid = getattr(args, "parent_pid", None)
        if parent_pid is not None and os.getppid() != parent_pid:
            if not stop_reason:
                stop_reason.append("parent_exited")
            loop.quit()
            return False
        return True

    def _signal_handler(signum, frame):
        if not stop_reason:
            stop_reason.append("SIGINT" if signum == signal.SIGINT else "SIGTERM")
        GLib.idle_add(loop.quit)

    try:
        signal.signal(signal.SIGINT, _signal_handler)
        signal.signal(signal.SIGTERM, _signal_handler)
    except Exception:
        pass

    GLib.timeout_add_seconds(15, on_timeout)
    try:
        gatt_mgr = dbus.Interface(adapter_obj, "org.bluez.GattManager1")
        gatt_mgr.RegisterApplication(
            dbus.ObjectPath(app_path),
            dbus.Dictionary({}, signature="sv"),
            reply_handler=on_gatt_registered,
            error_handler=on_gatt_error)
    except Exception as exc:
        finish_startup_error("gatt", _format_error(exc))

    try:
        loop.run()
    except Exception as exc:
        log("fixture_error", stage="mainloop", error=_format_error(exc))
        exit_code = 1

    if stop_reason:
        log("fixture_stopped", reason=stop_reason[0])
    else:
        log("fixture_stopped", reason="exit", exit_code=exit_code)
    return exit_code


# ---------------------------------------------------------------------------
# CLI
# ---------------------------------------------------------------------------


def _add_workload_common(parser):
    parser.add_argument("--stop-file", required=True, help="stop file path")
    parser.add_argument("--parent-pid", type=int, default=None,
                        help=argparse.SUPPRESS)


def _parse_int_auto(text):
    try:
        return int(str(text), 0)
    except ValueError as exc:
        raise argparse.ArgumentTypeError("invalid integer: %r" % (text,)) from exc


def _build_parser():
    parser = argparse.ArgumentParser(
        prog="bt_helper.py",
        description="Bluetooth adapter/scan/GATT helper and bounded protocol workloads.",
    )
    sub = parser.add_subparsers(dest="command", required=True)

    sub.add_parser("adapters", help="List BlueZ adapters")

    scan = sub.add_parser("scan", help="Scan for devices on an adapter")
    scan.add_argument("--adapter", default="hci0")
    scan.add_argument("--transport", choices=("both", "le", "bredr"), default="both")
    scan.add_argument("--duration", type=float, default=8.0)

    gatt = sub.add_parser("gatt-inspect", help="Inspect GATT services over BLE")
    gatt.add_argument("--adapter", default="hci0")
    gatt.add_argument("--address", required=True)
    gatt.add_argument("--audit", action="store_true")
    gatt.add_argument("--max-reads", type=int, default=64)
    gatt.add_argument("--timeout", type=float, default=8.0)

    br_sdp_parser = sub.add_parser("br-sdp", help="Bounded BR/EDR SDP workload")
    br_sdp_parser.add_argument("--adapter", default="hci0")
    br_sdp_parser.add_argument("--local", required=True)
    br_sdp_parser.add_argument("--target", required=True)
    br_sdp_parser.add_argument("--rate", type=float, default=10.0)
    br_sdp_parser.add_argument("--duration", type=float, default=10.0)
    br_sdp_parser.add_argument("--max-ops", type=int, default=100)
    br_sdp_parser.add_argument("--uuid16", type=_parse_int_auto, default=0x110B)
    _add_workload_common(br_sdp_parser)

    br_channel_parser = sub.add_parser("br-channel", help="Bounded BR/EDR L2CAP channel cycle")
    br_channel_parser.add_argument("--adapter", default="hci0")
    br_channel_parser.add_argument("--local", required=True)
    br_channel_parser.add_argument("--target", required=True)
    br_channel_parser.add_argument("--cycles", type=int, default=5)
    br_channel_parser.add_argument("--hold", type=float, default=2.0)
    br_channel_parser.add_argument("--gap", type=float, default=3.0)
    _add_workload_common(br_channel_parser)

    ble_read_parser = sub.add_parser("ble-read", help="Bounded BLE GATT read workload")
    ble_read_parser.add_argument("--adapter", default="hci0")
    ble_read_parser.add_argument("--target", required=True)
    ble_read_parser.add_argument("--characteristic", dest="char", required=True)
    ble_read_parser.add_argument("--rate", type=float, default=10.0)
    ble_read_parser.add_argument("--duration", type=float, default=10.0)
    ble_read_parser.add_argument("--max-ops", type=int, default=100)
    _add_workload_common(ble_read_parser)

    ble_cycle_parser = sub.add_parser("ble-cycle", help="Bounded BLE connect/disconnect cycles")
    ble_cycle_parser.add_argument("--adapter", default="hci0")
    ble_cycle_parser.add_argument("--target", required=True)
    ble_cycle_parser.add_argument("--cycles", type=int, default=5)
    ble_cycle_parser.add_argument("--hold", type=float, default=2.0)
    ble_cycle_parser.add_argument("--gap", type=float, default=3.0)
    _add_workload_common(ble_cycle_parser)

    fixture = sub.add_parser("fixture", help="Run built-in BlueZ BLE GATT fixture")
    fixture.add_argument("--adapter", default="hci0")
    fixture.add_argument("--name", default=FIXTURE_DEFAULT_NAME)
    fixture.add_argument("--parent-pid", type=int, default=None,
                         help=argparse.SUPPRESS)

    sniffer = sub.add_parser("sniffer", help="Capture OTA BLE packets via Nordic nRF Sniffer")
    sniffer.add_argument("--port", default="")
    sniffer.add_argument("--ports", default="")
    sniffer.add_argument("--baud", type=int, default=1000000)
    sniffer.add_argument("--output", required=True)
    sniffer.add_argument("--target", default="")
    sniffer.add_argument("--addr-type", choices=("public", "random"), default="public")
    sniffer.add_argument("--duration", type=int, default=30)
    sniffer.add_argument("--stop-file", default="")
    sniffer.add_argument("--parent-pid", type=int, default=None,
                         help=argparse.SUPPRESS)

    write_cmd = sub.add_parser("ble-write-command",
                               help="Bounded BLE fixture write-command workload")
    write_cmd.add_argument("--adapter", default="hci0")
    write_cmd.add_argument("--target", required=True)
    write_cmd.add_argument("--rate", type=float, default=100.0)
    write_cmd.add_argument("--duration", type=float, default=10.0)
    write_cmd.add_argument("--max-ops", type=int, default=1000)
    write_cmd.add_argument("--baseline", type=float, default=5.0)
    write_cmd.add_argument("--recovery", type=float, default=10.0)
    _add_workload_common(write_cmd)

    write = sub.add_parser("ble-write", help="Bounded generic BLE GATT write")
    write.add_argument("--adapter", default="hci0")
    write.add_argument("--target", required=True)
    write.add_argument("--characteristic", dest="char", required=True)
    write.add_argument("--payload-hex", required=True)
    write.add_argument("--mode", choices=("with", "without"), required=True)
    write.add_argument("--rate", type=float, default=5.0)
    write.add_argument("--duration", type=float, default=5.0)
    write.add_argument("--max-ops", type=int, default=25)
    write.add_argument("--confirm", action="store_true")
    _add_workload_common(write)

    return parser


_SYNC_WORKLOADS = {
    "br-sdp": br_sdp,
    "br-channel": br_channel,
}
_ASYNC_WORKLOADS = {
    "ble-read": ble_read,
    "ble-cycle": ble_cycle,
    "ble-write-command": ble_write_command,
    "ble-write": ble_write,
}


def _run_workload(case, args):
    _install_signal_handlers()
    start_fields = {"case": case}
    parent_pid = getattr(args, "parent_pid", None)
    if parent_pid is not None:
        start_fields["parent_pid"] = parent_pid
    log("worker_start", **start_fields)
    try:
        if case in _ASYNC_WORKLOADS:
            async def _runner():
                # asyncio.run installs its own SIGINT handler; restore ours.
                _install_signal_handlers()
                await _ASYNC_WORKLOADS[case](args)

            asyncio.run(_runner())
        else:
            _SYNC_WORKLOADS[case](args)
        log("worker_end", status="completed")
        return 0
    except IncompleteSDP as exc:
        log("worker_end", status="needs_continuation", detail=str(exc))
        return 2
    except KeyboardInterrupt:
        log("worker_end", status="interrupted")
        return 130
    except Exception as exc:
        log("worker_end", status="error_stop", error=_format_error(exc))
        return 1


def _slip_encode(frame: bytes) -> bytes:
    out = bytearray([0xAB])
    for b in frame:
        if b == 0xAB:
            out.extend((0xCD, 0xCE))
        elif b == 0xBC:
            out.extend((0xCD, 0xCF))
        elif b == 0xCD:
            out.extend((0xCD, 0xD0))
        else:
            out.append(b)
    out.append(0xBC)
    return bytes(out)


def _nrf_make_cmd(pkt_id: int, payload: bytes, counter: int) -> bytes:
    header = struct.pack("<HBHB", len(payload), 3, counter & 0xFFFF, pkt_id & 0xFF)
    return _slip_encode(header + payload)


def _nrf_feed_slip(state, data: bytes):
    """Incremental SLIP decoder for Nordic nRF Sniffer UART frames."""
    frames = []
    cur = state["cur"]
    esc = state["esc"]
    for b in data:
        if b == 0xAB:
            cur = bytearray()
            esc = False
        elif b == 0xBC and cur is not None:
            if len(cur) >= 6:
                expected = 6 + int.from_bytes(cur[0:2], "little")
                if len(cur) == expected:
                    frames.append(bytes(cur))
            cur = None
            esc = False
        elif cur is not None:
            if esc:
                if b == 0xCE:
                    cur.append(0xAB)
                elif b == 0xCF:
                    cur.append(0xBC)
                elif b == 0xD0:
                    cur.append(0xCD)
                else:
                    cur.append(b)
                esc = False
            elif b == 0xCD:
                esc = True
            else:
                cur.append(b)
                if len(cur) > 512:
                    cur = None
                    esc = False
    state["cur"] = cur
    state["esc"] = esc
    return frames


_BLE_COMPANY_IDS = {
    0x0002: "Intel",
    0x0006: "Microsoft",
    0x000A: "CSR/Qualcomm",
    0x000D: "TI",
    0x000F: "Broadcom",
    0x001D: "Qualcomm",
    0x004C: "Apple",
    0x0059: "Nordic",
    0x005D: "Realtek",
    0x0075: "Samsung",
    0x00D2: "Dialog",
    0x00E0: "Google",
    0x0157: "Huami/Amazfit",
    0x027D: "Huawei",
    0x0310: "OPPO/OnePlus",
    0x038F: "Xiaomi",
    0x0822: "Goodix",
}

_BLE_ADV_PDU_NAMES = {
    0: "ADV_IND",
    1: "ADV_DIRECT_IND",
    2: "ADV_NONCONN_IND",
    3: "SCAN_REQ",
    4: "SCAN_RSP",
    5: "CONNECT_IND",
    6: "ADV_SCAN_IND",
    7: "ADV_EXT_IND",
}

_BLE_ATT_OP_NAMES = {
    0x01: "Error Response",
    0x02: "Exchange MTU Request",
    0x03: "Exchange MTU Response",
    0x04: "Find Information Request",
    0x05: "Find Information Response",
    0x06: "Find By Type Value Request",
    0x08: "Read By Type Request",
    0x09: "Read By Type Response",
    0x0A: "Read Request",
    0x0B: "Read Response",
    0x0C: "Read Blob Request",
    0x0D: "Read Blob Response",
    0x10: "Read By Group Type Request",
    0x11: "Read By Group Type Response",
    0x12: "Write Request",
    0x13: "Write Response",
    0x1B: "Handle Value Notification",
    0x1D: "Handle Value Indication",
    0x1E: "Handle Value Confirmation",
    0x52: "Write Command",
    0xD2: "Signed Write Command",
}

_BLE_SMP_OP_NAMES = {
    0x01: "Pairing Request",
    0x02: "Pairing Response",
    0x03: "Pairing Confirm",
    0x04: "Pairing Random",
    0x05: "Pairing Failed",
    0x06: "Encryption Information",
    0x07: "Master Identification",
    0x08: "Identity Information",
    0x09: "Identity Address Information",
    0x0A: "Signing Information",
    0x0B: "Security Request",
    0x0C: "Pairing Public Key",
    0x0D: "Pairing DHKey Check",
}

_BLE_LL_CTRL_NAMES = {
    0x00: "LL_CONNECTION_UPDATE_IND",
    0x01: "LL_CHANNEL_MAP_IND",
    0x02: "LL_TERMINATE_IND",
    0x03: "LL_ENC_REQ",
    0x04: "LL_ENC_RSP",
    0x05: "LL_START_ENC_REQ",
    0x06: "LL_START_ENC_RSP",
    0x07: "LL_UNKNOWN_RSP",
    0x08: "LL_FEATURE_REQ",
    0x09: "LL_FEATURE_RSP",
    0x0C: "LL_VERSION_IND",
    0x0D: "LL_REJECT_IND",
    0x0E: "LL_SLAVE_FEATURE_REQ",
    0x0F: "LL_CONNECTION_PARAM_REQ",
    0x10: "LL_CONNECTION_PARAM_RSP",
    0x14: "LL_LENGTH_REQ",
    0x15: "LL_LENGTH_RSP",
}

_BLE_PHY_NAMES = {0: "1M", 1: "2M", 2: "Coded"}


def _ascii_preview(data: bytes, limit: int = 32) -> str:
    if not data:
        return ""
    sample = data[:limit]
    return "".join(chr(b) if 32 <= b < 127 else "." for b in sample)


def _nrf_parse_ad_structures(ad_bytes: bytes):
    """Parse BLE advertising TLV AD structures safely without throwing."""
    name = ""
    vendor = ""
    company_id = None
    uuids = []
    idx = 0
    total = len(ad_bytes)
    while idx < total:
        length = ad_bytes[idx]
        if length == 0:
            break
        end = idx + 1 + length
        if end > total:
            break
        ad_type = ad_bytes[idx + 1]
        val = ad_bytes[idx + 2:end]
        if ad_type in (0x08, 0x09) and val and not name:
            try:
                decoded = val.decode("utf-8", errors="ignore").strip("\x00 ").strip()
                if decoded:
                    name = decoded[:40]
            except Exception:
                pass
        elif ad_type == 0xFF and len(val) >= 2 and company_id is None:
            cid = int.from_bytes(val[0:2], "little")
            company_id = cid
            vendor = _BLE_COMPANY_IDS.get(cid, f"0x{cid:04X}")
        elif ad_type in (0x02, 0x03) and len(val) >= 2:
            for j in range(0, len(val) - 1, 2):
                u16 = int.from_bytes(val[j:j + 2], "little")
                uuids.append(f"0x{u16:04X}")
                if len(uuids) >= 4:
                    break
        idx = end
    return name, vendor, uuids


def _nrf_strip_s1(frame: bytes) -> bytes:
    """Remove Nordic nRF52 RADIO 1-byte S1 padding when present on proto v3 frames."""
    if len(frame) >= 23 and frame[2] == 3 and frame[5] in (0x02, 0x06):
        header_len = frame[6]
        pdu_hdr_end = 6 + header_len + 6  # AA(4) + PDU0(1) + PDU1(1)
        if header_len == 10 and pdu_hdr_end < len(frame):
            p_len = frame[6 + header_len + 5]
            if frame[pdu_hdr_end] == 0x00 and len(frame) in (pdu_hdr_end + 1 + p_len, pdu_hdr_end + 1 + p_len + 3):
                plen = int.from_bytes(frame[0:2], "little")
                if plen > 0:
                    return struct.pack("<H", plen - 1) + frame[2:pdu_hdr_end] + frame[pdu_hdr_end + 1:]
    return frame


def _nrf_decode_frame(frame: bytes, ts_iso: str):
    """Decode Nordic nRF Sniffer UART frame into counters + structured live view."""
    frame = _nrf_strip_s1(frame)
    if len(frame) < 16:
        return None
    pkt_id = frame[5]
    if pkt_id not in (0x02, 0x06):
        return None
    header_len = frame[6]
    if header_len < 10 or 6 + header_len > len(frame):
        return None

    flags = frame[7]
    crc_ok = bool(flags & 0x01)
    encrypted = bool(flags & 0x04)
    phy_code = (flags >> 4) & 0x07
    phy = _BLE_PHY_NAMES.get(phy_code, "1M")
    channel = frame[8]
    rssi = -int(frame[9])
    pdu_start = 6 + header_len
    pdu = frame[pdu_start:]
    is_data = pkt_id == 0x06

    base = {
        "ts": ts_iso,
        "channel": channel,
        "rssi": rssi,
        "crc_ok": crc_ok,
        "phy": phy,
        "is_data": is_data,
        "protocol": "LE LL",
        "category": "data" if is_data else "adv",
        "pdu": "",
        "address": "",
        "peer_address": "",
        "name": "",
        "vendor": "",
        "summary": "",
        "payload_hex": "",
        "payload_ascii": "",
        "repeat": 1,
        "highlight": False,
        "priority": 10,
        "skip_live": False,
        "connectable": False,
    }

    if len(pdu) < 6:
        base["skip_live"] = True
        return base

    access_addr = int.from_bytes(pdu[0:4], "little")
    p_hdr0 = pdu[4]
    p_len = pdu[5]
    body = pdu[6:6 + p_len] if len(pdu) >= 6 + p_len else pdu[6:]

    if not is_data and access_addr == 0x8E89BED6:
        pdu_type = p_hdr0 & 0x0F
        pdu_name = _BLE_ADV_PDU_NAMES.get(pdu_type, f"ADV_{pdu_type}")
        base["pdu"] = pdu_name
        base["payload_hex"] = body[:48].hex()
        base["payload_ascii"] = _ascii_preview(body, 40)

        if pdu_type == 5 and len(body) >= 12:
            # CONNECT_IND: InitA(6B) + AdvA(6B) + LLData(22B)
            init_a = ":".join(f"{b:02X}" for b in reversed(body[0:6]))
            adv_a = ":".join(f"{b:02X}" for b in reversed(body[6:12]))
            conn_aa = f"0x{int.from_bytes(body[12:16], 'little'):08X}" if len(body) >= 16 else ""
            base["address"] = adv_a
            base["peer_address"] = init_a
            base["protocol"] = "LE LL"
            base["category"] = "conn"
            base["highlight"] = True
            base["priority"] = 90
            base["summary"] = f"CONNECT_IND {init_a} -> {adv_a}" + (f" (AA {conn_aa})" if conn_aa else "")
            return base

        if pdu_type == 3 and len(body) >= 12:
            # SCAN_REQ: ScanA(6B) + AdvA(6B)
            scan_a = ":".join(f"{b:02X}" for b in reversed(body[0:6]))
            adv_a = ":".join(f"{b:02X}" for b in reversed(body[6:12]))
            base["address"] = adv_a
            base["peer_address"] = scan_a
            base["priority"] = 15
            base["summary"] = f"SCAN_REQ {scan_a} -> {adv_a}"
            return base

        if pdu_type in (0, 1, 2, 4, 6) and len(body) >= 6:
            adv_a = ":".join(f"{b:02X}" for b in reversed(body[0:6]))
            base["address"] = adv_a
            base["connectable"] = pdu_type in (0, 1)
            ad_data = body[6:] if pdu_type != 1 else b""
            name, vendor, uuids = _nrf_parse_ad_structures(ad_data)
            base["name"] = name
            base["vendor"] = vendor
            base["priority"] = 50 if (pdu_type in (0, 4) or name) else 20
            parts = [pdu_name]
            if name:
                parts.append(f'"{name}"')
            if vendor:
                parts.append(f"[{vendor}]")
            if uuids:
                parts.append("UUID " + ",".join(uuids[:3]))
            if len(parts) == 1:
                parts.append(f"{len(ad_data)}B")
            base["summary"] = " ".join(parts)
            return base

        base["summary"] = f"{pdu_name} ({len(body)}B)"
        return base

    # Data-channel PDU
    base["is_data"] = True
    base["category"] = "data"
    llid = p_hdr0 & 0x03
    if p_len == 0:
        # LL Empty keepalive: keep in .pcap & data_packets count, hide from live stream.
        base["skip_live"] = True
        return base

    base["payload_hex"] = body[:48].hex()
    base["payload_ascii"] = _ascii_preview(body, 40)
    if encrypted:
        base["protocol"] = "LE-ENC"
        base["pdu"] = "ENC_DATA"
        base["priority"] = 55
        base["summary"] = f"Encrypted data ({len(body)}B) AA=0x{access_addr:08X}"
        return base

    if llid == 3 and len(body) >= 1:
        op = body[0]
        op_name = _BLE_LL_CTRL_NAMES.get(op, f"LL_CTRL_0x{op:02X}")
        base["protocol"] = "LL-CTRL"
        base["category"] = "ctrl"
        base["pdu"] = op_name
        base["highlight"] = True
        base["priority"] = 85
        base["summary"] = f"{op_name} ({len(body)}B)"
        return base

    if llid == 2 and len(body) >= 4:
        cid = int.from_bytes(body[2:4], "little")
        l2_payload = body[4:]
        if cid == 0x0004 and len(l2_payload) >= 1:
            op = l2_payload[0]
            op_name = _BLE_ATT_OP_NAMES.get(op, f"ATT_0x{op:02X}")
            handle_str = ""
            if len(l2_payload) >= 3 and op in (0x0A, 0x0C, 0x12, 0x1B, 0x1D, 0x52, 0xD2):
                h = int.from_bytes(l2_payload[1:3], "little")
                handle_str = f" h=0x{h:04X}"
                val = l2_payload[3:]
                val_txt = val[:12].hex() if val else ""
            else:
                val_txt = l2_payload[1:13].hex()
            base["protocol"] = "ATT"
            base["category"] = "att"
            base["pdu"] = op_name
            base["highlight"] = True
            base["priority"] = 95
            base["payload_hex"] = l2_payload[:48].hex()
            base["payload_ascii"] = _ascii_preview(l2_payload, 40)
            base["summary"] = f"{op_name}{handle_str}" + (f" val={val_txt}" if val_txt else "")
            return base
        if cid == 0x0006 and len(l2_payload) >= 1:
            op = l2_payload[0]
            op_name = _BLE_SMP_OP_NAMES.get(op, f"SMP_0x{op:02X}")
            base["protocol"] = "SMP"
            base["category"] = "smp"
            base["pdu"] = op_name
            base["highlight"] = True
            base["priority"] = 100
            base["payload_hex"] = l2_payload[:48].hex()
            base["payload_ascii"] = _ascii_preview(l2_payload, 40)
            base["summary"] = f"SMP {op_name} ({len(l2_payload)}B)"
            return base
        base["protocol"] = "L2CAP"
        base["pdu"] = f"CID_0x{cid:04X}"
        base["priority"] = 60
        base["summary"] = f"L2CAP CID=0x{cid:04X} ({len(l2_payload)}B)"
        return base

    base["protocol"] = "LE-DATA"
    base["pdu"] = f"LLID_{llid}"
    base["priority"] = 40
    base["summary"] = f"Data PDU LLID={llid} ({len(body)}B)"
    return base


def _nrf_parse_pkt_info(frame: bytes):
    """Compatibility wrapper for lightweight pkt info."""
    d = _nrf_decode_frame(frame, "")
    if d is None:
        return None
    return {
        "crc_ok": d["crc_ok"],
        "channel": d["channel"],
        "is_data": d["is_data"],
        "adv_addr": d["address"] or None,
    }


def _safe_close_serial(ser):
    if ser is None:
        return
    try:
        ser.reset_output_buffer()
    except Exception:
        pass
    try:
        ser.reset_input_buffer()
    except Exception:
        pass
    try:
        ser.close()
    except Exception:
        pass


def _probe_nrf_port(serial_mod, candidates, preferred_baud):
    bauds = [preferred_baud]
    if 460800 not in bauds:
        bauds.append(460800)
    errors = []

    # Pass 1: passive listen (zero writes) so idle/unresponsive CDC ports
    # never trigger kernel tcdrain() hangs during close().
    for port in candidates:
        for baud in bauds:
            ser = None
            try:
                ser = serial_mod.Serial(
                    port,
                    baudrate=baud,
                    timeout=0.2,
                    write_timeout=0.5,
                    rtscts=False,
                    dsrdtr=False,
                )
                try:
                    ser.dtr = True
                    ser.rts = True
                except OSError:
                    pass
                state = {"cur": None, "esc": False}
                valid_frames = []
                deadline = time.monotonic() + 0.4
                while time.monotonic() < deadline:
                    chunk = ser.read(1024)
                    if chunk:
                        for f in _nrf_feed_slip(state, chunk):
                            if f[5] in (0x02, 0x06):
                                valid_frames.append(f)
                        if valid_frames:
                            return ser, port, baud, valid_frames
                _safe_close_serial(ser)
            except Exception as exc:
                _safe_close_serial(ser)
                errors.append(f"{port}@{baud} (passive): {exc}")

    # Pass 2: active wake via REQ_SCAN_CONT if no port was already streaming.
    for port in candidates:
        for baud in bauds:
            ser = None
            try:
                ser = serial_mod.Serial(
                    port,
                    baudrate=baud,
                    timeout=0.25,
                    write_timeout=0.35,
                    rtscts=False,
                    dsrdtr=False,
                )
                try:
                    ser.dtr = True
                    ser.rts = True
                except OSError:
                    pass
                try:
                    ser.write(_nrf_make_cmd(0x07, b"", 0))
                except Exception:
                    pass
                state = {"cur": None, "esc": False}
                valid_frames = []
                deadline = time.monotonic() + 0.7
                while time.monotonic() < deadline:
                    chunk = ser.read(1024)
                    if chunk:
                        for f in _nrf_feed_slip(state, chunk):
                            if f[5] in (0x02, 0x06):
                                valid_frames.append(f)
                        if valid_frames:
                            return ser, port, baud, valid_frames
                _safe_close_serial(ser)
                errors.append(f"{port}@{baud}: no valid nRF Sniffer frames")
            except Exception as exc:
                _safe_close_serial(ser)
                errors.append(f"{port}@{baud}: {exc}")
    raise RuntimeError("No responsive Nordic nRF Sniffer UART found (" + "; ".join(errors) + ")")


def _cmd_sniffer(args):
    import glob as _glob
    _install_signal_handlers()
    try:
        import serial as serial_mod
    except ImportError as exc:
        log("sniffer_error", error=f"pyserial not available: {exc}")
        return 1

    candidates = []
    if args.port:
        candidates.append(args.port.strip())
    if args.ports:
        for item in args.ports.split(","):
            p = item.strip()
            if p and p not in candidates:
                candidates.append(p)
    if not candidates:
        candidates = sorted(_glob.glob("/dev/ttyACM*")) + sorted(_glob.glob("/dev/ttyUSB*"))
    if not candidates:
        log("sniffer_error", error="No /dev/ttyACM* or /dev/ttyUSB* serial ports found")
        return 1

    target = (args.target or "").strip().upper()
    addr_type = args.addr_type or "public"
    duration = max(5, min(600, int(args.duration or 30)))
    out_path = Path(args.output)
    out_path.parent.mkdir(parents=True, exist_ok=True)

    ser = None
    fp = None
    counter = 1
    try:
        ser, port, baud, initial_frames = _probe_nrf_port(serial_mod, candidates, int(args.baud or 1000000))
        if target:
            mac_bytes = bytes(int(part, 16) for part in target.split(":"))
            atype_byte = 1 if addr_type == "random" else 0
            # REQ_FOLLOW (0x00): 6-byte address MSB-first + addr_type + follow_only_adv(0)
            payload = mac_bytes + bytes([atype_byte, 0x00])
            try:
                ser.write(_nrf_make_cmd(0x00, payload, counter))
                counter += 1
            except Exception as exc:
                log("sniffer_warn", warning=f"REQ_FOLLOW write warning: {exc}")
            initial_frames = []
        else:
            try:
                ser.write(_nrf_make_cmd(0x07, b"", counter))
                counter += 1
            except Exception:
                pass

        fp = open(out_path, "wb")
        # PCAP global header: LINKTYPE_NORDIC_BLE = 272
        pcap_hdr = struct.pack("<IHHiIII", 0xA1B2C3D4, 2, 4, 0, 0, 65535, 272)
        fp.write(pcap_hdr)
        fp.flush()

        packets = 0
        adv_packets = 0
        data_packets = 0
        crc_ok_cnt = 0
        crc_err_cnt = 0
        collapsed_dups = 0
        unique_devs = set()
        total_bytes = len(pcap_hdr)
        window_frames = {}
        window_key_seq = 0
        live_devices = {}
        pps_window_start = time.monotonic()
        pps_window_count = 0
        current_pps = 0

        def _strip_internal_fields(d):
            return {
                "ts": d["ts"],
                "channel": d["channel"],
                "rssi": d["rssi"],
                "crc_ok": d["crc_ok"],
                "phy": d["phy"],
                "protocol": d["protocol"],
                "category": d["category"],
                "pdu": d["pdu"],
                "address": d["address"],
                "peer_address": d["peer_address"],
                "name": d["name"],
                "vendor": d["vendor"],
                "summary": d["summary"],
                "payload_hex": d["payload_hex"],
                "payload_ascii": d["payload_ascii"],
                "repeat": d["repeat"],
                "highlight": d["highlight"],
            }

        def emit_batch():
            nonlocal collapsed_dups, current_pps, pps_window_start, pps_window_count
            now_m = time.monotonic()
            elapsed = now_m - pps_window_start
            if elapsed >= 1.0:
                current_pps = int(round(pps_window_count / elapsed))
                pps_window_start = now_m
                pps_window_count = 0

            items = list(window_frames.values())
            window_frames.clear()
            items.sort(key=lambda x: (x["priority"], x["ts"]), reverse=True)
            if len(items) > 40:
                collapsed_dups += len(items) - 40
                items = items[:40]
            # Present chronologically within the batch (oldest -> newest)
            items.reverse()
            out_frames = [_strip_internal_fields(d) for d in items]

            devs = list(live_devices.values())
            devs.sort(key=lambda d: (1 if d["name"] else 0, 1 if d["connectable"] else 0, d["packets"], d["last_rssi"]), reverse=True)
            out_devs = []
            for d in devs[:40]:
                out_devs.append({
                    "address": d["address"],
                    "name": d["name"],
                    "vendor": d["vendor"],
                    "last_rssi": d["last_rssi"],
                    "min_rssi": d["min_rssi"],
                    "max_rssi": d["max_rssi"],
                    "packets": d["packets"],
                    "connectable": d["connectable"],
                    "last_pdu": d["last_pdu"],
                    "channels": sorted(d["channels"]),
                    "last_seen": d["last_seen"],
                })

            log("sniffer_batch",
                packets=packets, adv_packets=adv_packets, data_packets=data_packets,
                crc_ok=crc_ok_cnt, crc_err=crc_err_cnt,
                unique_devices=len(unique_devs), bytes=total_bytes,
                pps=current_pps, collapsed_dups=collapsed_dups,
                frames=out_frames, devices=out_devs)

        def write_frame(frame: bytes):
            nonlocal packets, adv_packets, data_packets, crc_ok_cnt, crc_err_cnt
            nonlocal total_bytes, collapsed_dups, window_key_seq, pps_window_count
            frame = _nrf_strip_s1(frame)
            ts_iso = datetime.now(timezone.utc).isoformat()
            info = _nrf_decode_frame(frame, ts_iso)
            if info is None:
                return
            rec = b"\x00" + frame
            now_ns = time.time_ns()
            sec = now_ns // 1_000_000_000
            usec = (now_ns % 1_000_000_000) // 1000
            hdr = struct.pack("<IIII", sec, usec, len(rec), len(rec))
            fp.write(hdr)
            fp.write(rec)
            packets += 1
            pps_window_count += 1
            total_bytes += len(hdr) + len(rec)
            if info["is_data"]:
                data_packets += 1
            else:
                adv_packets += 1
            if info["crc_ok"]:
                crc_ok_cnt += 1
            else:
                crc_err_cnt += 1

            addr = info["address"]
            if addr:
                if len(unique_devs) < 2000:
                    unique_devs.add(addr)
                if info["crc_ok"]:
                    dev = live_devices.get(addr)
                    if dev is None:
                        if len(live_devices) >= 500:
                            # Evict lowest-packet oldest entry
                            oldest_k = min(live_devices.keys(), key=lambda k: live_devices[k]["last_seen"])
                            live_devices.pop(oldest_k, None)
                        dev = {
                            "address": addr,
                            "name": info["name"],
                            "vendor": info["vendor"],
                            "last_rssi": info["rssi"],
                            "min_rssi": info["rssi"],
                            "max_rssi": info["rssi"],
                            "packets": 1,
                            "connectable": info["connectable"],
                            "last_pdu": info["pdu"],
                            "channels": {info["channel"]},
                            "last_seen": ts_iso,
                        }
                        live_devices[addr] = dev
                    else:
                        dev["packets"] += 1
                        dev["last_rssi"] = info["rssi"]
                        if info["rssi"] < dev["min_rssi"]:
                            dev["min_rssi"] = info["rssi"]
                        if info["rssi"] > dev["max_rssi"]:
                            dev["max_rssi"] = info["rssi"]
                        if info["name"] and not dev["name"]:
                            dev["name"] = info["name"]
                        if info["vendor"] and not dev["vendor"]:
                            dev["vendor"] = info["vendor"]
                        if info["connectable"]:
                            dev["connectable"] = True
                        if info["pdu"]:
                            dev["last_pdu"] = info["pdu"]
                        dev["channels"].add(info["channel"])
                        dev["last_seen"] = ts_iso

            if info["skip_live"]:
                return

            if info["highlight"]:
                # Never collapse security-critical frames (SMP / ATT / CONNECT_IND / LL-CTRL)
                window_key_seq += 1
                key = ("crit", window_key_seq)
                window_frames[key] = info
            else:
                key = (info["protocol"], info["pdu"], addr, info["channel"], info["crc_ok"], info["summary"])
                existing = window_frames.get(key)
                if existing is not None:
                    existing["repeat"] += 1
                    existing["ts"] = ts_iso
                    existing["rssi"] = info["rssi"]
                    collapsed_dups += 1
                else:
                    window_frames[key] = info

        for f in initial_frames:
            write_frame(f)

        log("sniffer_ready", port=port, baud=baud, output=str(out_path),
            target=target, addr_type=addr_type, duration=duration)

        state = {"cur": None, "esc": False}
        deadline = time.monotonic() + duration
        last_batch = time.monotonic()
        last_flush = time.monotonic()
        reason = "duration_elapsed"

        while time.monotonic() < deadline:
            try:
                stopped(args)
            except (StopRequested, RuntimeError):
                reason = "stopped"
                break
            chunk = ser.read(2048)
            if chunk:
                for f in _nrf_feed_slip(state, chunk):
                    write_frame(f)
            now_mono = time.monotonic()
            if now_mono - last_batch >= 0.25:
                emit_batch()
                last_batch = now_mono
            if now_mono - last_flush >= 1.0:
                fp.flush()
                last_flush = now_mono

        fp.flush()
        emit_batch()
        log("sniffer_stopped", reason=reason, packets=packets, bytes=total_bytes, output=str(out_path))
        return 0
    except KeyboardInterrupt:
        if fp is not None:
            try:
                fp.flush()
            except Exception:
                pass
        log("sniffer_stopped", reason="interrupted", output=str(out_path))
        return 0
    except Exception as exc:
        log("sniffer_error", error=_format_error(exc))
        return 1
    finally:
        if fp is not None:
            try:
                fp.close()
            except Exception:
                pass
        if ser is not None:
            _safe_close_serial(ser)


def main(argv=None):
    _configure_logging()
    parser = _build_parser()
    args = parser.parse_args(argv)

    if args.command == "adapters":
        return _cmd_adapters()
    if args.command == "scan":
        return _cmd_scan(args)
    if args.command == "gatt-inspect":
        return _cmd_gatt_inspect(args)
    if args.command == "fixture":
        return _cmd_fixture(args)
    if args.command == "sniffer":
        return _cmd_sniffer(args)
    if args.command in _SYNC_WORKLOADS or args.command in _ASYNC_WORKLOADS:
        return _run_workload(args.command, args)

    parser.error("unknown command: %s" % (args.command,))
    return 2


if __name__ == "__main__":
    raise SystemExit(main())
