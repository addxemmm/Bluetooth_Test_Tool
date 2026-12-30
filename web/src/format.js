import { L } from './i18n.js'

/* ------------------------------------------------------------------ */
/* Devices & transports                                                */
/* ------------------------------------------------------------------ */

export function deviceTransports(device) {
  if (!device) return { le: false, bredr: false }
  const t = String(device.transport || '').toLowerCase()
  let le = Boolean(device.le_evidence) || t === 'le' || t === 'ble' || t === 'both' || t === 'dual'
  let bredr = Boolean(device.bredr_evidence) || t === 'bredr' || t === 'br' || t === 'br/edr' || t === 'classic' || t === 'both' || t === 'dual'
  if (!le && !bredr && t && t !== 'unknown') {
    // Unknown explicit transport values fall back to LE when advertising data exists.
    const hasLeData = Boolean(device.address_type && String(device.address_type).toLowerCase() !== 'public') ||
      Boolean(device.manufacturer_data && Object.keys(device.manufacturer_data).length) ||
      Boolean(device.service_data && Object.keys(device.service_data).length)
    if (hasLeData) le = true
  }
  return { le, bredr }
}

export function transportLabel(device) {
  const { le, bredr } = deviceTransports(device)
  if (le && bredr) return L('双模', 'Dual')
  if (bredr) return 'BR/EDR'
  if (le) return 'BLE'
  const t = String((device && device.transport) || '').toLowerCase()
  if (t === 'le' || t === 'ble') return 'BLE'
  if (t === 'bredr') return 'BR/EDR'
  if (t === 'dual' || t === 'both') return L('双模', 'Dual')
  return L('未知', 'Unknown')
}

export function transportClass(device) {
  const { le, bredr } = deviceTransports(device)
  if (le && bredr) return 'info'
  if (bredr) return 'warning'
  if (le) return 'success'
  return 'neutral'
}

export function deviceDisplayName(device) {
  if (!device) return ''
  return device.display_name || device.name || device.alias || L('（未命名设备）', '(unnamed device)')
}

/* ------------------------------------------------------------------ */
/* Findings, status, security                                          */
/* ------------------------------------------------------------------ */

export function severityLabel(sev) {
  return ({
    high: L('高危', 'High'),
    critical: L('严重', 'Critical'),
    medium: L('中危', 'Medium'),
    warn: L('警告', 'Warn'),
    low: L('低危', 'Low'),
    info: L('提示', 'Info'),
    pass: L('通过', 'Pass'),
  })[sev] || sev || ''
}

export function severityClass(sev) {
  if (sev === 'high' || sev === 'critical') return 'danger'
  if (sev === 'warn' || sev === 'medium') return 'warning'
  if (sev === 'info' || sev === 'low') return 'info'
  if (sev === 'pass') return 'success'
  return 'neutral'
}

export function securityLabel(value) {
  return ({ pass: L('通过', 'Pass'), warn: L('需关注', 'Warn'), fail: L('不通过', 'Fail') })[value] || value || '—'
}

export function securityClass(value) {
  return value === 'pass' ? 'success' : value === 'warn' ? 'warning' : value === 'fail' ? 'danger' : 'neutral'
}

export function statusLabel(s) {
  return ({
    running: L('运行中', 'Running'),
    completed: L('已完成', 'Completed'),
    succeeded: L('已完成', 'Succeeded'),
    failed: L('失败', 'Failed'),
    canceled: L('已停止', 'Canceled'),
    interrupted: L('已中断', 'Interrupted'),
    timeout: L('超时', 'Timed out'),
    needs_continuation: L('需续跑', 'Needs continuation'),
    ready: L('可用', 'Ready'),
    degraded: L('受限', 'Degraded'),
    unavailable: L('不可用', 'Unavailable'),
  })[s] || s || ''
}

export function statusClass(s) {
  if (s === 'succeeded' || s === 'completed' || s === 'ready') return 'success'
  if (s === 'failed' || s === 'unavailable') return 'danger'
  if (s === 'canceled' || s === 'interrupted' || s === 'timeout' || s === 'degraded' || s === 'needs_continuation') return 'warning'
  if (s === 'running') return 'info'
  return 'neutral'
}

export function transportModeLabel(mode) {
  return ({
    dual: L('双模 (BR/EDR+BLE)', 'Dual (BR/EDR+BLE)'),
    'ble-only': L('仅 BLE', 'BLE only'),
    'bredr-only': L('仅 BR/EDR', 'BR/EDR only'),
  })[mode] || mode || L('未知', 'Unknown')
}

export function detectedRoleLabel(role) {
  return ({
    'dual-primary': L('双模主测', 'Dual primary'),
    'bredr-workhorse': L('BR/EDR 主力', 'BR/EDR workhorse'),
    'ble-fixture-host': L('BLE Fixture 承载', 'BLE fixture host'),
    'ble-controller': L('BLE 控制器', 'BLE controller'),
    'bredr-controller': L('BR/EDR 控制器', 'BR/EDR controller'),
  })[role] || role || ''
}

export function testCategoryClass(category, isDoS) {
  if (category === 'dos-load' || category === 'lifecycle-stress') return 'danger'
  if (category === 'write-stress' || isDoS) return 'warning'
  if (category === 'security-audit' || category === 'discovery') return 'info'
  if (category === 'fixture') return 'success'
  return 'neutral'
}

/* ------------------------------------------------------------------ */
/* Numbers, time, values                                               */
/* ------------------------------------------------------------------ */

export function formatBytes(n) {
  const num = Number(n) || 0
  if (num < 1024) return `${num} B`
  if (num < 1024 * 1024) return `${(num / 1024).toFixed(1)} KB`
  if (num < 1024 * 1024 * 1024) return `${(num / 1024 / 1024).toFixed(2)} MB`
  return `${(num / 1024 / 1024 / 1024).toFixed(2)} GB`
}

export function fmtTime(iso) {
  if (!iso) return '—'
  try {
    const d = new Date(iso)
    if (Number.isNaN(d.getTime())) return String(iso)
    return d.toLocaleString()
  } catch (_) {
    return String(iso)
  }
}

export function fmtElapsed(ms) {
  const total = Math.max(0, Number(ms) || 0)
  const sec = Math.floor(total / 1000)
  if (sec < 60) return `${sec}s`
  if (sec < 3600) return `${Math.floor(sec / 60)}m ${sec % 60}s`
  return `${Math.floor(sec / 3600)}h ${Math.floor((sec % 3600) / 60)}m`
}

export function fmtValue(value) {
  if (value == null) return '—'
  if (typeof value === 'boolean') return value ? L('是', 'yes') : L('否', 'no')
  if (typeof value === 'number') return Number.isInteger(value) ? String(value) : String(Math.round(value * 1000) / 1000)
  if (typeof value === 'string') return value || '—'
  if (Array.isArray(value)) {
    if (!value.length) return '—'
    if (value.every((v) => v == null || typeof v !== 'object')) return value.join(', ')
    try { return JSON.stringify(value) } catch (_) { return String(value) }
  }
  try { return JSON.stringify(value) } catch (_) { return String(value) }
}

export function prettyJson(value) {
  try { return JSON.stringify(value, null, 2) } catch (_) { return String(value) }
}

export function normalizeEvidence(evidence) {
  if (evidence == null || evidence === '') return []
  if (Array.isArray(evidence)) return evidence.map((e) => (typeof e === 'string' ? e : JSON.stringify(e))).filter(Boolean)
  if (typeof evidence === 'string') return [evidence]
  try { return [JSON.stringify(evidence)] } catch (_) { return [String(evidence)] }
}

/* ------------------------------------------------------------------ */
/* Validation helpers shared by test forms                             */
/* ------------------------------------------------------------------ */

export const MAC_RE = /^([0-9a-fA-F]{2}:){5}[0-9a-fA-F]{2}$/
export const CHARACTERISTIC_RE = /^(0x[0-9a-fA-F]{1,4}|[0-9a-fA-F]{4}|[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})$/
