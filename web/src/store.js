import { reactive } from 'vue'
import { api } from './api.js'
import { L } from './i18n.js'
import { toast } from './toast.js'

const POLL_LIVE_MS = 3000
const POLL_HEALTH_MS = 15000
const TARGET_KEY = 'btt-target'

function storedSidebarCollapsed() {
  try {
    return typeof localStorage !== 'undefined' && localStorage.getItem('btt-sidebar') === '1'
  } catch (_) {
    return false
  }
}

function loadTarget() {
  try {
    const raw = typeof sessionStorage !== 'undefined' ? sessionStorage.getItem(TARGET_KEY) : null
    if (!raw) return null
    const parsed = JSON.parse(raw)
    return parsed && typeof parsed === 'object' && parsed.address ? parsed : null
  } catch (_) {
    return null
  }
}

export const store = reactive({
  connState: 'connecting',
  version: '',
  adapters: [],
  sniffers: [],
  otherUsb: [],
  recommendedAdapter: '',
  preferredAdapter: '',
  externalOnly: true,
  ignoredInternal: [],
  capabilities: null,
  adapterError: '',
  runningJobs: [],
  snifferRunning: false,
  snifferPackets: 0,
  snifferTarget: '',
  fixtureRunning: false,
  fixtureAdapter: '',
  fixtureAddress: '',
  fixtureName: 'BTFixture',
  target: loadTarget(),
  lastScan: null,
  inspectCache: {},
  sidebarCollapsed: storedSidebarCollapsed(),
  mobileMenuOpen: false,
})

export function toggleSidebar() {
  store.sidebarCollapsed = !store.sidebarCollapsed
  try {
    localStorage.setItem('btt-sidebar', store.sidebarCollapsed ? '1' : '0')
  } catch (_) { /* storage may be unavailable */ }
}

/* ------------------------------------------------------------------ */
/* Polling                                                             */
/* ------------------------------------------------------------------ */

let liveTimer = null
let healthTimer = null
let polling = false
let visibilityBound = false

let healthInFlight = false
let liveInFlight = false

export async function refreshHealth() {
  if (healthInFlight) return
  healthInFlight = true
  try {
    const res = await api.health()
    store.connState = 'online'
    if (res && res.version) store.version = res.version
  } catch (_) {
    store.connState = 'offline'
  } finally {
    healthInFlight = false
  }
}

function applyAdapters(res) {
  if (!res || typeof res !== 'object') return
  store.adapters = Array.isArray(res.adapters) ? res.adapters : []
  store.sniffers = Array.isArray(res.sniffers) ? res.sniffers : []
  store.otherUsb = Array.isArray(res.other_usb) ? res.other_usb : []
  store.recommendedAdapter = res.recommended || res.default || ''
  store.preferredAdapter = res.preferred_adapter || ''
  if (typeof res.external_only === 'boolean') store.externalOnly = res.external_only
  store.ignoredInternal = Array.isArray(res.ignored_internal) ? res.ignored_internal : []
  if (res.capabilities && typeof res.capabilities === 'object') {
    store.capabilities = res.capabilities
  }
  store.adapterError = ''
}

export async function refreshAdapters() {
  try {
    const res = await api.adapters()
    applyAdapters(res)
    return store.adapters
  } catch (err) {
    store.adapterError = (err && err.message) || String(err)
    return store.adapters
  }
}

export async function updateAdapterPolicy(patch = {}) {
  const res = await api.setAdapterPolicy(patch)
  applyAdapters(res)
  return res
}

export async function refreshLive() {
  if (liveInFlight) return
  liveInFlight = true
  try {
    const [adaptersRes, jobsRes, snifferRes, fixtureRes] = await Promise.allSettled([
      api.adapters(),
      api.jobs(),
      api.snifferStatus(),
      api.fixtureStatus(),
    ])
    if (adaptersRes.status === 'fulfilled') {
      applyAdapters(adaptersRes.value)
    } else if (adaptersRes.reason) {
      store.adapterError = (adaptersRes.reason && adaptersRes.reason.message) || String(adaptersRes.reason)
    }
    if (jobsRes.status === 'fulfilled') {
      const list = (jobsRes.value && jobsRes.value.jobs) || []
      store.runningJobs = list.filter((j) => j && j.status === 'running')
    }
    if (snifferRes.status === 'fulfilled' && snifferRes.value && typeof snifferRes.value === 'object') {
      const st = snifferRes.value.status || snifferRes.value
      store.snifferRunning = Boolean(st && st.running)
      store.snifferPackets = Number(st && st.packets) || 0
      store.snifferTarget = (st && st.target) || ''
    }
    if (fixtureRes.status === 'fulfilled' && fixtureRes.value && typeof fixtureRes.value === 'object') {
      const f = fixtureRes.value
      store.fixtureRunning = Boolean(f.running)
      store.fixtureAdapter = f.adapter || ''
      store.fixtureAddress = f.address || ''
      store.fixtureName = f.name || 'BTFixture'
    }
  } finally {
    liveInFlight = false
  }
}

function onVisibilityChange() {
  if (typeof document !== 'undefined' && document.hidden) return
  refreshHealth()
  refreshLive()
}

export function startStorePolling() {
  if (polling || typeof window === 'undefined') return
  polling = true
  if (!visibilityBound && typeof document !== 'undefined') {
    document.addEventListener('visibilitychange', onVisibilityChange)
    visibilityBound = true
  }
  refreshHealth()
  refreshLive()
  refreshLatestScan()
  liveTimer = setInterval(() => {
    if (!document.hidden) refreshLive()
  }, POLL_LIVE_MS)
  healthTimer = setInterval(() => {
    if (!document.hidden) refreshHealth()
  }, POLL_HEALTH_MS)
}

export function stopStorePolling() {
  polling = false
  if (liveTimer) { clearInterval(liveTimer); liveTimer = null }
  if (healthTimer) { clearInterval(healthTimer); healthTimer = null }
  if (visibilityBound && typeof document !== 'undefined') {
    document.removeEventListener('visibilitychange', onVisibilityChange)
    visibilityBound = false
  }
}

/* ------------------------------------------------------------------ */
/* Adapters                                                            */
/* ------------------------------------------------------------------ */

export function adapterSupports(a, requireTransport) {
  if (!a || !requireTransport) return true
  const mode = String(a.transport_mode || '').toLowerCase()
  const hasBR = typeof a.supports_bredr === 'boolean' ? a.supports_bredr : (mode === 'dual' || mode === 'bredr-only' || !mode)
  const hasLE = typeof a.supports_le === 'boolean' ? a.supports_le : (mode === 'dual' || mode === 'ble-only' || !mode)
  const hasPeriph = typeof a.supports_peripheral === 'boolean'
    ? a.supports_peripheral
    : (hasLE && (a.supports_advertising || (Array.isArray(a.roles) && a.roles.includes('peripheral'))))
  switch (String(requireTransport).toLowerCase()) {
    case 'bredr': return hasBR
    case 'le': return hasLE
    case 'dual': return hasBR && hasLE
    case 'peripheral': return hasLE && hasPeriph
    default: return true
  }
}

export function featureCapability(id) {
  const feats = store.capabilities && store.capabilities.features
  return (feats && feats[id]) || null
}

export function defaultAdapterId(requireTransport = '') {
  const list = (store.adapters || []).filter((a) => adapterSupports(a, requireTransport))
  const caps = store.capabilities || {}
  const preferredId =
    requireTransport === 'bredr' ? caps.primary_br
      : requireTransport === 'le' ? caps.primary_ble
        : requireTransport === 'peripheral' ? caps.fixture_host
          : store.recommendedAdapter
  const preferred = list.find((a) => a && a.id === preferredId)
  if (preferred && !preferred.busy_by && preferred.powered) return preferred.id
  const recommended = list.find((a) => a && a.id === store.recommendedAdapter)
  if (recommended && !recommended.busy_by && recommended.powered) return recommended.id
  const free = list.find((a) => a && !a.busy_by && a.powered) || list.find((a) => a && !a.busy_by)
  return (free && free.id) || (preferred && preferred.id) || (recommended && recommended.id) || (list[0] && list[0].id) || ''
}

export function getAdapter(id) {
  return (store.adapters || []).find((a) => a && a.id === id) || null
}

export function adapterBusy(id) {
  const a = getAdapter(id)
  return (a && a.busy_by) || null
}

/* ------------------------------------------------------------------ */
/* Test target (persisted in sessionStorage)                           */
/* ------------------------------------------------------------------ */

export function setTarget(device, transport) {
  if (!device || !device.address) return null
  const target = {
    address: device.address,
    name: device.display_name || device.name || device.alias || '',
    transport: transport || 'auto',
    address_type: device.address_type || '',
    vendor: device.vendor || '',
    set_at: new Date().toISOString(),
  }
  store.target = target
  try {
    sessionStorage.setItem(TARGET_KEY, JSON.stringify(target))
  } catch (_) { /* storage may be unavailable */ }
  return target
}

export function clearTarget() {
  store.target = null
  try {
    sessionStorage.removeItem(TARGET_KEY)
  } catch (_) { /* storage may be unavailable */ }
}

/* ------------------------------------------------------------------ */
/* Last scan cache                                                     */
/* ------------------------------------------------------------------ */

export async function refreshLatestScan() {
  try {
    const res = await api.scanLatest()
    if (res && Array.isArray(res.devices) && res.devices.length) {
      setLastScan(res)
    }
    return res
  } catch (_) {
    return null
  }
}

export function setLastScan(result) {
  if (!result) return
  const devices = Array.isArray(result.devices) ? result.devices : []
  const findings = Array.isArray(result.findings) ? result.findings : []
  const s = result.summary || {}
  store.lastScan = {
    adapter: result.adapter || '',
    transport: result.transport || 'both',
    durationMs: result.duration_ms || 0,
    scannedAt: result.scanned_at || new Date().toISOString(),
    devices,
    findings,
    summary: {
      total: s.total != null ? s.total : devices.length,
      le: s.le || 0,
      bredr: s.bredr || 0,
      dual: s.dual || 0,
      unknown: s.unknown || 0,
      named: s.named || 0,
      paired: s.paired || 0,
    },
  }
}

/* ------------------------------------------------------------------ */
/* Inspect cache                                                       */
/* ------------------------------------------------------------------ */

function addressKey(address) {
  return String(address || '').trim().toLowerCase()
}

export function cacheInspect(address, result) {
  if (!address || !result) return
  const key = addressKey(address)
  store.inspectCache[key] = { ...result, cached_at: new Date().toISOString() }
}

export function getCachedInspect(address) {
  const key = addressKey(address)
  // Never fall back to a different device when a target address is specified.
  if (key) return store.inspectCache[key] || null
  const entries = Object.values(store.inspectCache)
  if (!entries.length) return null
  return entries.reduce((latest, cur) => {
    const a = String((latest && latest.inspected_at) || '')
    const b = String((cur && cur.inspected_at) || '')
    return b > a ? cur : latest
  }, null)
}

export function cachedCharacteristics(address) {
  const cached = getCachedInspect(address)
  const services = (cached && cached.gatt && cached.gatt.services) || []
  const out = []
  const seen = new Set()
  for (const svc of services) {
    for (const ch of svc.characteristics || []) {
      if (!ch || !ch.uuid || seen.has(ch.uuid)) continue
      seen.add(ch.uuid)
      out.push({
        uuid: ch.uuid,
        description: ch.description || '',
        handle: ch.handle,
        service_uuid: svc.uuid,
      })
    }
  }
  return out
}

/* ------------------------------------------------------------------ */
/* Clipboard & downloads                                               */
/* ------------------------------------------------------------------ */

export async function copyText(text, okMessage) {
  if (text == null || text === '') return false
  const value = String(text)
  let ok = false
  try {
    if (typeof navigator !== 'undefined' && navigator.clipboard && navigator.clipboard.writeText) {
      await navigator.clipboard.writeText(value)
      ok = true
    }
  } catch (_) {
    ok = false
  }
  if (!ok && typeof document !== 'undefined') {
    try {
      const ta = document.createElement('textarea')
      ta.value = value
      ta.setAttribute('readonly', '')
      ta.style.position = 'fixed'
      ta.style.top = '-1000px'
      ta.style.opacity = '0'
      document.body.appendChild(ta)
      ta.select()
      ok = document.execCommand('copy')
      document.body.removeChild(ta)
    } catch (_) {
      ok = false
    }
  }
  if (ok) toast(okMessage || L('已复制到剪贴板', 'Copied to clipboard'), 'info')
  else toast(L('复制失败，请手动选择文本', 'Copy failed; select the text manually'), 'error')
  return ok
}

function triggerDownload(blob, filename) {
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  a.style.display = 'none'
  document.body.appendChild(a)
  a.click()
  document.body.removeChild(a)
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

export function downloadText(filename, text, mime = 'text/plain;charset=utf-8') {
  triggerDownload(new Blob([text == null ? '' : text], { type: mime }), filename)
}

export function exportJson(filename, data) {
  const name = filename.endsWith('.json') ? filename : `${filename}.json`
  triggerDownload(new Blob([JSON.stringify(data, null, 2)], { type: 'application/json' }), name)
}

export function exportCsv(filename, headers, rows) {
  const esc = (v) => `"${String(v == null ? '' : v).replaceAll('"', '""')}"`
  const lines = [headers, ...(Array.isArray(rows) ? rows : [])].map((r) => r.map(esc).join(','))
  const name = filename.endsWith('.csv') ? filename : `${filename}.csv`
  triggerDownload(new Blob(['\ufeff' + lines.join('\r\n')], { type: 'text/csv;charset=utf-8' }), name)
}
