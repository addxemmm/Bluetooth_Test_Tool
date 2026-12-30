import { L } from './i18n.js'

const BASE = '/api/v1'

export class ApiError extends Error {
  constructor(message, status = 0, code = 0, body = null) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.body = body
  }
}

async function request(path, options = {}) {
  const { method = 'GET', body } = options
  const init = { method, headers: {} }
  if (body instanceof FormData) {
    init.body = body
  } else if (body !== undefined) {
    init.headers['Content-Type'] = 'application/json'
    init.body = JSON.stringify(body)
  }
  let resp
  try {
    resp = await fetch(BASE + path, init)
  } catch (err) {
    throw new ApiError(L('无法连接后端服务，请确认容器正在运行', 'Cannot reach the backend service'), 0, 0)
  }
  const contentType = resp.headers.get('content-type') || ''
  let data = null
  if (resp.status !== 204) {
    try {
      data = contentType.includes('application/json') ? await resp.json() : await resp.text()
    } catch (_) {
      data = null
    }
  }
  if (!resp.ok) {
    const message = (data && typeof data === 'object' && data.message) || (typeof data === 'string' && data) || resp.statusText || 'Request failed'
    const code = data && typeof data === 'object' ? data.code : undefined
    throw new ApiError(message, resp.status, code, data)
  }
  return data
}

export const api = {
  get: (path) => request(path),
  post: (path, body = {}) => request(path, { method: 'POST', body }),
  del: (path) => request(path, { method: 'DELETE' }),

  health: () => request('/health'),
  system: () => request('/system'),
  adapters: () => request('/adapters'),
  setAdapterPolicy: (body = {}) => request('/adapters/policy', { method: 'POST', body }),

  scan: ({ adapter, transport = 'both', duration = 8 } = {}) =>
    request('/scan', { method: 'POST', body: { adapter, transport, duration: Number(duration) || 8 } }),
  scanLatest: () => request('/scan/latest'),

  inspect: ({ adapter, address, transport = 'auto', audit = true } = {}) =>
    request('/inspect', { method: 'POST', body: { adapter, address, transport, audit: !!audit } }),

  startTest: (caseName, body = {}) =>
    request(`/tests/${encodeURIComponent(caseName)}`, { method: 'POST', body }),

  fixtureStatus: () => request('/fixture'),
  startFixture: (body = {}) => request('/fixture/start', { method: 'POST', body }),
  stopFixture: () => request('/fixture/stop', { method: 'POST', body: {} }),
  fixtureLog: () => request('/fixture/log'),

  snifferStatus: () => request('/sniffer'),
  startSniffer: (body = {}) => request('/sniffer/start', { method: 'POST', body }),
  stopSniffer: () => request('/sniffer/stop', { method: 'POST', body: {} }),
  snifferLog: () => request('/sniffer/log'),
  snifferFeed: (params = {}) => {
    const qs = new URLSearchParams()
    if (params.after != null) qs.set('after', String(params.after))
    if (params.hide_crc_err === false) qs.set('hide_crc_err', '0')
    else if (params.hide_crc_err === true) qs.set('hide_crc_err', '1')
    if (params.min_rssi != null && Number(params.min_rssi) < 0) qs.set('min_rssi', String(params.min_rssi))
    if (params.category && params.category !== 'all') qs.set('category', params.category)
    if (params.hide_unnamed) qs.set('hide_unnamed', '1')
    if (params.q) qs.set('q', params.q)
    if (params.limit) qs.set('limit', String(params.limit))
    const qStr = qs.toString()
    return request(qStr ? `/sniffer/feed?${qStr}` : '/sniffer/feed')
  },
  otaCaptures: () => request('/sniffer/captures'),
  otaCapturePackets: (id, params = {}) => {
    const qs = new URLSearchParams()
    if (params.hide_crc_err === false) qs.set('hide_crc_err', '0')
    else if (params.hide_crc_err === true) qs.set('hide_crc_err', '1')
    if (params.dedup === false) qs.set('dedup', '0')
    else if (params.dedup === true) qs.set('dedup', '1')
    if (params.min_rssi != null && Number(params.min_rssi) < 0) qs.set('min_rssi', String(params.min_rssi))
    if (params.category && params.category !== 'all') qs.set('category', params.category)
    if (params.hide_unnamed) qs.set('hide_unnamed', '1')
    if (params.q) qs.set('q', params.q)
    if (params.offset != null) qs.set('offset', String(params.offset))
    if (params.limit != null) qs.set('limit', String(params.limit))
    const qStr = qs.toString()
    const basePath = `/sniffer/captures/${encodeURIComponent(id)}/packets`
    return request(qStr ? `${basePath}?${qStr}` : basePath)
  },
  otaCaptureDownloadUrl: (id) => `${BASE}/sniffer/captures/${encodeURIComponent(id)}/download`,
  deleteOtaCapture: (id) => request(`/sniffer/captures/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  analyzeOtaCapture: (captureId) => request('/analysis/ota', { method: 'POST', body: { capture_id: captureId } }),
  analyzeOtaUpload: (file) => {
    const form = new FormData()
    form.append('file', file, file.name)
    return request('/analysis/ota', { method: 'POST', body: form })
  },

  jobs: (kind = '') => request(kind ? `/jobs?kind=${encodeURIComponent(kind)}` : '/jobs'),
  job: (id) => request(`/jobs/${encodeURIComponent(id)}`),
  jobLog: (id, offset = 0) => request(`/jobs/${encodeURIComponent(id)}/log?offset=${encodeURIComponent(offset)}`),
  stopJob: (id) => request(`/jobs/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  runs: () => request('/runs'),
  run: (id) => request(`/runs/${encodeURIComponent(id)}`),
  runReport: (id) => request(`/runs/${encodeURIComponent(id)}/report`),
  runFileUrl: (id, name) => `${BASE}/runs/${encodeURIComponent(id)}/files/${encodeURIComponent(name)}`,
  verifyRun: (id) => request(`/runs/${encodeURIComponent(id)}/verify`, { method: 'POST', body: {} }),
  deleteRun: (id) => request(`/runs/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  analyzeBtsnoop: (file) => {
    const form = new FormData()
    form.append('file', file, file.name)
    return request('/analysis/btsnoop', { method: 'POST', body: form })
  },
  analyzeBtsnoopRun: (runId) => request('/analysis/btsnoop', { method: 'POST', body: { run_id: runId } }),
}
