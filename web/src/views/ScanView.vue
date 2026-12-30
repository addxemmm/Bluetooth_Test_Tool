<script setup>
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api } from '../api.js'
import { L } from '../i18n.js'
import { toast, toastError } from '../toast.js'
import {
  store, setLastScan, cacheInspect, defaultAdapterId, refreshAdapters,
  copyText, setTarget, getAdapter, adapterSupports,
} from '../store.js'
import { useFocusTrap } from '../focusTrap.js'
import {
  deviceTransports, transportLabel, transportClass, deviceDisplayName,
  securityLabel, securityClass, fmtTime,
} from '../format.js'
import AdapterSelect from '../components/AdapterSelect.vue'
import FindingsList from '../components/FindingsList.vue'
import AppIcon from '../components/AppIcon.vue'

const route = useRoute()
const router = useRouter()

const adapter = ref('')
const transport = ref('both')
const duration = ref(8)
const scanning = ref(false)
const error = ref('')

const query = ref('')
const chip = ref('all')
const selectedAddress = ref('')
const panelRef = ref(null)

const inspectBusy = ref('')
const inspectError = ref('')

const result = computed(() => store.lastScan)
const summary = computed(() => (store.lastScan && store.lastScan.summary) || { total: 0, le: 0, bredr: 0, dual: 0, unknown: 0, named: 0, paired: 0 })

const selected = computed(() => {
  const devices = (store.lastScan && store.lastScan.devices) || []
  return devices.find((d) => d.address === selectedAddress.value) || null
})
const selectedTransports = computed(() => deviceTransports(selected.value))
const inspectResult = computed(() => {
  const dev = selected.value
  if (!dev || !dev.address) return null
  const key = String(dev.address).trim().toLowerCase()
  return store.inspectCache[key] || null
})

const durationError = computed(() => {
  const n = Number(duration.value)
  if (!Number.isFinite(n)) return L('扫描时长必须为数字', 'Duration must be a number')
  if (n < 3 || n > 30) return L('扫描时长需在 3-30 秒之间', 'Duration must be between 3 and 30 seconds')
  return ''
})

const chips = computed(() => [
  { id: 'all', label: L('全部', 'All'), count: summary.value.total },
  { id: 'le', label: 'BLE', count: summary.value.le },
  { id: 'bredr', label: 'BR/EDR', count: summary.value.bredr },
  { id: 'dual', label: L('双模', 'Dual'), count: summary.value.dual },
  { id: 'named', label: L('已命名', 'Named'), count: summary.value.named },
  { id: 'paired', label: L('已配对', 'Paired'), count: summary.value.paired },
])

function matchesChip(dev, id) {
  if (id === 'all') return true
  const { le, bredr } = deviceTransports(dev)
  if (id === 'le') return le && !bredr
  if (id === 'bredr') return bredr && !le
  if (id === 'dual') return le && bredr
  if (id === 'named') return Boolean(dev.name || dev.alias || dev.display_name)
  if (id === 'paired') return Boolean(dev.paired)
  return true
}

const filtered = computed(() => {
  const devices = (store.lastScan && store.lastScan.devices) || []
  const q = query.value.trim().toLowerCase()
  const list = devices.filter((d) => {
    if (!matchesChip(d, chip.value)) return false
    if (!q) return true
    const hay = [
      d.display_name, d.name, d.alias, d.address, d.vendor, d.address_type,
      ...(Array.isArray(d.uuids) ? d.uuids : []),
    ].filter(Boolean).join(' ').toLowerCase()
    return q.split(/\s+/).every((part) => hay.includes(part))
  })
  return [...list].sort((a, b) => {
    const ar = a.has_rssi ? Number(a.rssi) : -999
    const br = b.has_rssi ? Number(b.rssi) : -999
    if (br !== ar) return br - ar
    return String(deviceDisplayName(a)).localeCompare(String(deviceDisplayName(b)))
  })
})

function applyRouteSelection() {
  const qTransport = route.query.transport ? String(route.query.transport).toLowerCase() : ''
  if (qTransport === 'both' || qTransport === 'bredr' || qTransport === 'le') {
    transport.value = qTransport
  }
  const qAdapter = route.query.adapter ? String(route.query.adapter).toLowerCase() : ''
  if (qAdapter) {
    adapter.value = qAdapter
    if (!qTransport) {
      const ad = getAdapter(qAdapter)
      if (ad && ad.transport_mode === 'ble-only') transport.value = 'le'
      else if (ad && ad.transport_mode === 'bredr-only') transport.value = 'bredr'
    }
  }
}

function pickDefaultAdapter() {
  const req = transport.value === 'both' ? 'dual' : transport.value
  const current = getAdapter(adapter.value)
  if (!adapter.value || (store.adapters.length > 0 && !current) || (current && !adapterSupports(current, req))) {
    adapter.value = defaultAdapterId(req) || defaultAdapterId()
  }
}

watch(() => store.adapters, () => {
  applyRouteSelection()
  pickDefaultAdapter()
}, { deep: true })
watch(() => [route.query.adapter, route.query.transport], () => {
  applyRouteSelection()
  pickDefaultAdapter()
})

async function scan() {
  if (!adapter.value) {
    error.value = L('请先选择蓝牙适配器', 'Select a Bluetooth adapter first')
    return
  }
  if (durationError.value) {
    error.value = durationError.value
    return
  }
  scanning.value = true
  error.value = ''
  selectedAddress.value = ''
  inspectError.value = ''
  try {
    const res = await api.scan({ adapter: adapter.value, transport: transport.value, duration: Number(duration.value) })
    setLastScan(res)
    const total = (res && res.devices ? res.devices.length : 0)
    toast(L(`扫描完成，发现 ${total} 台设备`, `Scan complete: ${total} devices`))
  } catch (err) {
    error.value = err.message || String(err)
  } finally {
    scanning.value = false
  }
}

async function refreshList() {
  await refreshAdapters()
  await loadLatest()
  pickDefaultAdapter()
}

async function loadLatest() {
  try {
    const res = await api.scanLatest()
    if (res && Array.isArray(res.devices) && res.devices.length) {
      setLastScan(res)
      if (!adapter.value && res.adapter) adapter.value = res.adapter
    }
  } catch (_) {
    // No cached scan yet is a normal state.
  }
  const wanted = route.query.address ? String(route.query.address) : ''
  if (wanted && store.lastScan) {
    const dev = (store.lastScan.devices || []).find((d) => d.address === wanted)
    if (dev) selectedAddress.value = dev.address
  }
}

watch(
  () => route.query.address,
  (value) => {
    if (!value || !store.lastScan) return
    const wanted = String(value)
    const dev = (store.lastScan.devices || []).find((d) => d.address === wanted)
    if (dev) {
      selectedAddress.value = dev.address
      inspectError.value = ''
    }
  },
)

function openDevice(dev) {
  if (!dev) return
  selectedAddress.value = dev.address
  inspectError.value = ''
}

function closeDetail() {
  selectedAddress.value = ''
  inspectError.value = ''
}

function copyAddress(address) {
  copyText(address, L('已复制设备地址', 'Device address copied'))
}

async function inspectDevice(kind) {
  const dev = selected.value
  if (!dev) return
  if (!adapter.value) {
    inspectError.value = L('请先在上面选择蓝牙适配器', 'Select a Bluetooth adapter above first')
    return
  }
  if (inspectBusy.value) return
  inspectBusy.value = kind
  inspectError.value = ''
  try {
    const res = await api.inspect({ adapter: adapter.value, address: dev.address, transport: kind, audit: true })
    cacheInspect(dev.address, res)
    if (res && res.transport && !deviceTransports(dev)[res.transport]) {
      toast(L('识别完成（后端自动选择了传输层）', 'Inspection complete (backend chose the transport)'), 'info')
    } else {
      toast(kind === 'le' ? L('GATT 识别完成', 'GATT inspection complete') : L('SDP 识别完成', 'SDP inspection complete'))
    }
  } catch (err) {
    inspectError.value = err.message || String(err)
    toastError(err)
  } finally {
    inspectBusy.value = ''
  }
}

async function gattAudit() {
  const dev = selected.value
  if (!dev) return
  if (!adapter.value) {
    inspectError.value = L('请先在上面选择蓝牙适配器', 'Select a Bluetooth adapter above first')
    return
  }
  if (inspectBusy.value) return
  inspectBusy.value = 'audit'
  inspectError.value = ''
  try {
    const res = await api.startTest('gatt-audit', { adapter: adapter.value, target: dev.address, max_reads: 64 })
    const job = res && res.job ? res.job : res
    if (job && job.id) {
      toast(L('已启动 GATT 安全审计任务', 'GATT audit job started'), 'info')
      closeDetail()
      router.push({ path: '/jobs', query: { id: job.id } })
    } else {
      inspectError.value = L('后端未返回任务信息', 'Backend did not return a job')
    }
  } catch (err) {
    inspectError.value = err.message || String(err)
    toastError(err)
  } finally {
    inspectBusy.value = ''
  }
}

function useAsTarget(dev, tp) {
  if (!dev) return
  setTarget(dev, tp)
  toast(L(`已设为${tp === 'le' ? ' BLE ' : ' BR/EDR '}测试目标`, `Saved as ${tp === 'le' ? 'BLE' : 'BR/EDR'} target`), 'info')
  router.push({ path: tp === 'le' ? '/ble' : '/br', query: { target: dev.address } })
}

function rssiText(dev) {
  return dev && dev.has_rssi ? `${dev.rssi} dBm` : '—'
}

function flagsOf(dev) {
  const out = []
  if (!dev) return out
  if (dev.connected) out.push({ label: L('已连接', 'Connected'), cls: 'success' })
  if (dev.paired) out.push({ label: L('已配对', 'Paired'), cls: 'info' })
  if (dev.bonded) out.push({ label: L('已绑定', 'Bonded'), cls: 'info' })
  if (dev.trusted) out.push({ label: L('受信任', 'Trusted'), cls: 'neutral' })
  if (dev.blocked) out.push({ label: L('已屏蔽', 'Blocked'), cls: 'danger' })
  if (dev.legacy_pairing) out.push({ label: 'Legacy', cls: 'warning' })
  return out
}

const drawerOpen = computed(() => Boolean(selected.value))
useFocusTrap(drawerOpen, panelRef)

function onKeydown(e) {
  if (e.key === 'Escape' && selected.value) closeDetail()
}

function followInSniffer(dev) {
  if (!dev || !dev.address) return
  setTarget(dev, 'le')
  closeDetail()
  router.push({
    path: '/capture',
    query: {
      tab: 'ota',
      target: dev.address,
      addr_type: dev.address_type === 'random' ? 'random' : 'public',
      label: deviceDisplayName(dev),
    },
  })
}

onMounted(async () => {
  applyRouteSelection()
  pickDefaultAdapter()
  await loadLatest()
  applyRouteSelection()
  pickDefaultAdapter()
  document.addEventListener('keydown', onKeydown)
})
onUnmounted(() => {
  document.removeEventListener('keydown', onKeydown)
})
</script>

<template>
  <section>
    <header class="page-header">
      <div>
        <p class="eyebrow">{{ L('发现与识别', 'Discovery &amp; Inspection') }}</p>
        <h1>{{ L('扫描与识别', 'Scan &amp; Inspect') }}</h1>
        <p>{{ L('通过 BlueZ 主动扫描周围的 BLE 与 BR/EDR 设备，汇总传输类型、信号强度与厂商信息；点击任意设备可进一步执行 SDP / GATT 识别与 GATT 安全审计。', 'Actively discover nearby BLE and BR/EDR devices via BlueZ with transport, RSSI and vendor details; click a device for SDP / GATT inspection and GATT security audit.') }}</p>
      </div>
    </header>

    <div class="card card-pad mb">
      <div class="scan-controls bt-scan-controls">
        <label class="field">
          <span>{{ L('蓝牙适配器', 'Bluetooth adapter') }}</span>
          <AdapterSelect v-model="adapter" :require-transport="transport === 'both' ? 'dual' : transport" :disabled="scanning" />
        </label>
        <div class="field">
          <span>{{ L('传输层', 'Transport') }}</span>
          <div class="choice-group" role="group" :aria-label="L('传输层', 'Transport')">
            <button class="choice" :class="{ active: transport === 'both' }" type="button" :disabled="scanning" @click="transport = 'both'">{{ L('双模', 'Both') }}</button>
            <button class="choice" :class="{ active: transport === 'bredr' }" type="button" :disabled="scanning" @click="transport = 'bredr'">BR/EDR</button>
            <button class="choice" :class="{ active: transport === 'le' }" type="button" :disabled="scanning" @click="transport = 'le'">BLE</button>
          </div>
          <small>{{ L('BR/EDR 与 BLE 同时扫描需使用双模适配器', 'Scanning BR/EDR and BLE together needs a dual-mode adapter') }}</small>
        </div>
        <label class="field">
          <span>{{ L('扫描时长（秒）', 'Duration (s)') }}</span>
          <input v-model.number="duration" type="number" min="3" max="30" step="1" :class="{ invalid: !!durationError }" :disabled="scanning">
          <small v-if="durationError" class="field-error">{{ durationError }}</small>
          <small v-else>{{ L('范围 3-30 秒', 'Range 3-30 seconds') }}</small>
        </label>
        <div class="field cta-field">
          <span>&nbsp;</span>
          <div class="row">
            <button class="button primary" type="button" :disabled="scanning || !adapter || !!durationError" @click="scan">
              <AppIcon :name="scanning ? 'spinner' : 'scan'" :size="15" />
              {{ scanning ? L('扫描中...', 'Scanning...') : L('开始扫描', 'Start scan') }}
            </button>
            <button class="button secondary" type="button" :disabled="scanning" @click="refreshList">
              <AppIcon name="refresh" :size="15" />{{ L('刷新', 'Refresh') }}
            </button>
          </div>
        </div>
      </div>
      <div v-if="error" class="error-panel mt">
        <strong>{{ L('扫描失败', 'Scan failed') }}</strong>
        <p>{{ error }}</p>
      </div>
    </div>

    <template v-if="result">
      <div class="metric-grid five compact">
        <div class="card metric">
          <p class="metric-label">{{ L('发现设备', 'Devices') }}</p>
          <span class="metric-value">{{ summary.total }}</span>
          <small>{{ summary.named }} {{ L('台已命名', 'named') }}</small>
        </div>
        <div class="card metric">
          <p class="metric-label">BLE</p>
          <span class="metric-value">{{ summary.le }}</span>
        </div>
        <div class="card metric">
          <p class="metric-label">BR/EDR</p>
          <span class="metric-value">{{ summary.bredr }}</span>
        </div>
        <div class="card metric">
          <p class="metric-label">{{ L('双模设备', 'Dual-mode') }}</p>
          <span class="metric-value">{{ summary.dual }}</span>
        </div>
        <div class="card metric">
          <p class="metric-label">{{ L('已配对', 'Paired') }}</p>
          <span class="metric-value">{{ summary.paired }}</span>
        </div>
      </div>

      <div v-if="result.findings && result.findings.length" class="card card-pad mb">
        <div class="card-head">
          <div>
            <h2>{{ L('扫描级发现', 'Scan findings') }}</h2>
            <p>{{ L('基于本次扫描汇总的安全观察与建议', 'Security observations from this scan') }}</p>
          </div>
          <span class="badge warning">{{ result.findings.length }} {{ L('项', 'items') }}</span>
        </div>
        <FindingsList :findings="result.findings" />
      </div>

      <div class="card card-pad">
        <div class="toolbar">
          <div>
            <h2 class="section-title">{{ L('扫描结果', 'Scan results') }}</h2>
            <p class="muted small mt-0">
              <span class="mono">{{ result.adapter || '—' }}</span> · {{ L('传输', 'transport') }} {{ result.transport }} ·
              {{ L('耗时', 'duration') }} {{ result.durationMs }} ms · {{ fmtTime(result.scannedAt) }} ·
              {{ L('点击行查看详情与识别', 'click a row for details and inspection') }}
            </p>
          </div>
          <div class="toolbar-group">
            <div class="search-wrap">
              <AppIcon class="search-icon" name="search" :size="15" />
              <input v-model="query" class="search-input" type="search" :placeholder="L('过滤名称 / 地址 / 厂商 / UUID', 'Filter name / address / vendor / UUID')">
            </div>
          </div>
        </div>

        <div class="choice-group mb">
          <button
            v-for="c in chips"
            :key="c.id"
            class="choice"
            :class="{ active: chip === c.id }"
            type="button"
            @click="chip = c.id"
          >
            {{ c.label }}<span class="chip-count">{{ c.count }}</span>
          </button>
        </div>

        <div v-if="filtered.length" class="table-wrap">
          <table>
            <thead>
              <tr>
                <th>{{ L('设备', 'Device') }}</th>
                <th>{{ L('传输', 'Transport') }}</th>
                <th>RSSI</th>
                <th>{{ L('厂商', 'Vendor') }}</th>
                <th>{{ L('标记', 'Flags') }}</th>
                <th class="table-actions">{{ L('操作', 'Actions') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="dev in filtered"
                :key="dev.address"
                class="clickable"
                :class="{ selected: selectedAddress === dev.address }"
                tabindex="0"
                @click="openDevice(dev)"
                @keydown.enter.prevent="openDevice(dev)"
                @keydown.space.prevent="openDevice(dev)"
              >
                <td>
                  <span class="table-primary">{{ deviceDisplayName(dev) }}</span>
                  <span class="table-secondary mono">{{ dev.address }}<template v-if="dev.address_type"> · {{ dev.address_type }}</template></span>
                </td>
                <td><span class="badge" :class="transportClass(dev)">{{ transportLabel(dev) }}</span></td>
                <td class="small">{{ rssiText(dev) }}</td>
                <td>
                  <span class="table-primary small">{{ dev.vendor || '—' }}</span>
                  <span v-if="dev.company_ids && dev.company_ids.length" class="table-secondary mono">{{ dev.company_ids.join(', ') }}</span>
                </td>
                <td>
                  <div v-if="flagsOf(dev).length" class="flag-row">
                    <span v-for="f in flagsOf(dev)" :key="f.label" class="badge" :class="f.cls">{{ f.label }}</span>
                  </div>
                  <span v-else class="muted small">—</span>
                </td>
                <td class="table-actions">
                  <div class="row-actions">
                    <button
                      v-if="deviceTransports(dev).bredr"
                      class="icon-button tiny"
                      type="button"
                      :title="L('设为 BR/EDR 测试目标', 'Use as BR/EDR target')"
                      :aria-label="L('设为 BR/EDR 测试目标', 'Use as BR/EDR target')"
                      @click.stop="useAsTarget(dev, 'bredr')"
                    >
                      <AppIcon name="br" :size="14" />
                    </button>
                    <button
                      v-if="deviceTransports(dev).le"
                      class="icon-button tiny"
                      type="button"
                      :title="L('设为 BLE 测试目标', 'Use as BLE target')"
                      :aria-label="L('设为 BLE 测试目标', 'Use as BLE target')"
                      @click.stop="useAsTarget(dev, 'le')"
                    >
                      <AppIcon name="ble" :size="14" />
                    </button>
                    <button
                      v-if="deviceTransports(dev).le && (store.sniffers || []).length > 0"
                      class="icon-button tiny"
                      type="button"
                      :title="L('用空口 Sniffer 跟踪抓包', 'Follow with OTA Sniffer')"
                      :aria-label="L('用空口 Sniffer 跟踪抓包', 'Follow with OTA Sniffer')"
                      @click.stop="followInSniffer(dev)"
                    >
                      <AppIcon name="radio" :size="14" />
                    </button>
                    <button class="button secondary tiny" type="button" @click.stop="openDevice(dev)">
                      <AppIcon name="eye" :size="13" />{{ L('详情', 'Details') }}
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-else class="empty">{{ (store.lastScan && store.lastScan.devices.length) ? L('没有匹配的设备', 'No matching devices') : L('本次扫描未发现设备', 'No devices discovered in this scan') }}</div>
      </div>
    </template>

    <div v-else-if="!scanning && !error" class="card card-pad">
      <div class="state-panel bare">
        <div>
          <div class="state-symbol"><AppIcon name="scan" :size="20" /></div>
          <h3>{{ L('尚未执行扫描', 'No scan yet') }}</h3>
          <p>{{ L('选择蓝牙适配器、传输层与时长后点击“开始扫描”。扫描期间适配器会处于发现模式，设备响应可能需要几秒。', 'Pick an adapter, transport and duration, then click Start scan. The adapter enters discovery mode and devices may take a few seconds to respond.') }}</p>
        </div>
      </div>
    </div>

    <Transition name="drawer">
      <div v-if="selected" class="drawer-layer">
        <div class="detail-backdrop" @click="closeDetail"></div>
        <aside ref="panelRef" class="detail-panel" role="dialog" aria-modal="true" :aria-label="L('设备详情', 'Device details')">
          <div class="detail-head">
            <div>
              <span class="badge" :class="transportClass(selected)">{{ transportLabel(selected) }}</span>
              <span v-if="inspectResult && inspectResult.security" class="badge ml" :class="securityClass(inspectResult.security)">
                {{ L('安全评估', 'Security') }}: {{ securityLabel(inspectResult.security) }}
              </span>
              <h2>{{ deviceDisplayName(selected) }}</h2>
              <p class="mono muted small mt-sm row gap-sm">
                <span>{{ selected.address }}</span>
                <button class="icon-button tiny subtle" type="button" :aria-label="L('复制地址', 'Copy address')" :title="L('复制地址', 'Copy address')" @click="copyAddress(selected.address)">
                  <AppIcon name="copy" :size="12" />
                </button>
              </p>
            </div>
            <button class="icon-button" type="button" :aria-label="L('关闭', 'Close')" @click="closeDetail">
              <AppIcon name="close" :size="17" />
            </button>
          </div>

          <div class="detail-sections">
            <div class="detail-section">
              <h3>{{ L('设为测试目标', 'Use as test target') }}</h3>
              <div class="row">
                <button
                  v-if="selectedTransports.bredr"
                  class="button primary small"
                  type="button"
                  @click="useAsTarget(selected, 'bredr')"
                >
                  <AppIcon name="br" :size="14" />{{ L('BR/EDR 测试', 'BR/EDR tests') }}
                </button>
                <button
                  v-if="selectedTransports.le"
                  class="button primary small"
                  type="button"
                  @click="useAsTarget(selected, 'le')"
                >
                  <AppIcon name="ble" :size="14" />{{ L('BLE 测试', 'BLE tests') }}
                </button>
                <button
                  v-if="selectedTransports.le && (store.sniffers || []).length > 0"
                  class="button secondary small"
                  type="button"
                  @click="followInSniffer(selected)"
                >
                  <AppIcon name="radio" :size="14" />{{ L('空口跟踪抓包', 'OTA Sniffer follow') }}
                </button>
                <button class="button secondary small" type="button" @click="copyAddress(selected.address)">
                  <AppIcon name="copy" :size="14" />{{ L('复制地址', 'Copy address') }}
                </button>
              </div>
            </div>

            <div class="detail-section">
              <h3>{{ L('识别与审计', 'Inspection &amp; audit') }}</h3>
              <div class="row">
                <button
                  v-if="selectedTransports.bredr"
                  class="button secondary small"
                  type="button"
                  :disabled="!!inspectBusy || !selectedTransports.bredr"
                  @click="inspectDevice('bredr')"
                >
                  <AppIcon :name="inspectBusy === 'bredr' ? 'spinner' : 'br'" :size="14" />{{ L('SDP 识别', 'SDP inspect') }}
                </button>
                <button
                  v-if="selectedTransports.le"
                  class="button secondary small"
                  type="button"
                  :disabled="!!inspectBusy"
                  @click="inspectDevice('le')"
                >
                  <AppIcon :name="inspectBusy === 'le' ? 'spinner' : 'ble'" :size="14" />{{ L('GATT 识别', 'GATT inspect') }}
                </button>
                <button
                  v-if="selectedTransports.le"
                  class="button secondary small"
                  type="button"
                  :disabled="!!inspectBusy"
                  @click="gattAudit"
                >
                  <AppIcon :name="inspectBusy === 'audit' ? 'spinner' : 'shield'" :size="14" />{{ L('GATT 安全审计', 'GATT audit') }}
                </button>
              </div>
              <p v-if="!selectedTransports.bredr && !selectedTransports.le" class="muted small mt-sm">
                {{ L('未从扫描结果判断出 LE/BR 证据，可先使用“双模”传输层重新扫描。', 'No LE/BR evidence in scan data; re-scan with Both transport.') }}
              </p>
              <p v-else class="muted small mt-sm">
                {{ L('识别会连接设备并主动读取服务（只读，不发起配对）。', 'Inspection connects and reads services (read-only, no pairing).') }}
              </p>
              <div v-if="inspectBusy" class="notice info mt">
                <span class="notice-mark"><AppIcon name="spinner" :size="14" /></span>
                <div>
                  <strong>{{ inspectBusy === 'audit' ? L('正在启动 GATT 审计任务...', 'Starting GATT audit job...') : L('正在识别服务，请稍候...', 'Inspecting services, please wait...') }}</strong>
                  <p>{{ L('识别过程可能需要 10-30 秒，取决于设备响应速度。', 'Inspection may take 10-30 seconds depending on the device.') }}</p>
                </div>
              </div>
              <div v-if="inspectError" class="error-panel mt">
                <strong>{{ L('识别失败', 'Inspection failed') }}</strong>
                <p>{{ inspectError }}</p>
              </div>
            </div>

            <template v-if="inspectResult">
              <div class="detail-section">
                <h3>{{ L('安全评估与发现', 'Security assessment &amp; findings') }}</h3>
                <div
                  class="notice"
                  :class="inspectResult.security === 'pass' ? 'success' : inspectResult.security === 'warn' ? 'warning' : 'danger'"
                >
                  <span class="notice-mark">
                    <AppIcon :name="inspectResult.security === 'pass' ? 'check' : 'alert'" :size="14" />
                  </span>
                  <div>
                    <strong>{{ securityLabel(inspectResult.security) }} · {{ inspectResult.transport === 'le' ? 'BLE / GATT' : 'BR/EDR / SDP' }}</strong>
                    <p>{{ L('识别时间：', 'Inspected at: ') }}{{ fmtTime(inspectResult.inspected_at) }}</p>
                  </div>
                </div>
                <div class="mt">
                  <FindingsList
                    :findings="inspectResult.findings || []"
                    :empty-text="L('此次识别未产生安全发现。', 'No findings from this inspection.')"
                  />
                </div>
              </div>

              <div v-if="inspectResult.sdp" class="detail-section">
                <h3>SDP {{ L('服务', 'services') }} ({{ (inspectResult.sdp.services || []).length }})</h3>
                <p v-if="inspectResult.sdp.warning" class="field-hint warn mb-sm">
                  <AppIcon name="alert" :size="13" /><span>{{ inspectResult.sdp.warning }}</span>
                </p>
                <div v-if="inspectResult.sdp.services && inspectResult.sdp.services.length" class="service-list">
                  <div v-for="(svc, si) in inspectResult.sdp.services" :key="si" class="service-item">
                    <div class="service-item-head">
                      <strong>{{ svc.name || L('未命名服务', 'Unnamed service') }}</strong>
                      <span class="mono muted small">#{{ svc.handle || '—' }}</span>
                    </div>
                    <div class="service-item-meta">
                      <span v-if="svc.protocol" class="badge info">{{ svc.protocol }}</span>
                      <span v-if="svc.psm != null" class="chip mono">PSM {{ svc.psm }}</span>
                      <span v-if="svc.rfcomm_channel != null" class="chip mono">RFCOMM {{ svc.rfcomm_channel }}</span>
                      <span v-for="c in svc.classes || []" :key="c.uuid" class="chip mono" :title="c.name">{{ c.name || c.uuid }}</span>
                    </div>
                  </div>
                </div>
                <div v-else class="empty">{{ L('未发现 SDP 服务记录', 'No SDP service records') }}</div>
              </div>

              <div v-if="inspectResult.gatt" class="detail-section">
                <h3>
                  GATT {{ L('服务', 'services') }} ({{ (inspectResult.gatt.services || []).length }})
                  <span class="badge ml" :class="inspectResult.gatt.connected ? 'success' : 'neutral'">
                    {{ inspectResult.gatt.connected ? L('已连接', 'Connected') : L('未连接', 'Disconnected') }}
                  </span>
                </h3>
                <div v-if="inspectResult.gatt.services && inspectResult.gatt.services.length" class="gatt-tree">
                  <details
                    v-for="(svc, si) in inspectResult.gatt.services"
                    :key="svc.uuid + '-' + svc.handle + '-' + si"
                    class="gatt-service"
                    :open="si === 0"
                  >
                    <summary>
                      <span class="mono small">{{ svc.uuid }}</span>
                      <span class="muted small">{{ svc.description || '' }}</span>
                      <span class="tag ml">#{{ svc.handle }}</span>
                    </summary>
                    <div class="gatt-service-body">
                      <div
                        v-for="(ch, ci) in svc.characteristics || []"
                        :key="ch.uuid + '-' + ch.handle + '-' + ci"
                        class="gatt-char"
                      >
                        <div class="gatt-char-head">
                          <div>
                            <div class="gatt-char-uuid">{{ ch.uuid }}</div>
                            <div class="gatt-char-desc">{{ ch.description || L('（无描述）', '(no description)') }} · #{{ ch.handle }}</div>
                          </div>
                          <div class="gatt-props">
                            <span v-for="p in ch.properties || []" :key="p" class="badge neutral">{{ p }}</span>
                          </div>
                        </div>
                        <div v-if="ch.max_write_without_response_size" class="gatt-desc-row">
                          <span>{{ L('无响应写最大长度', 'Max write without response') }}:</span>
                          <span class="mono">{{ ch.max_write_without_response_size }} B</span>
                        </div>
                        <div v-for="(d, di) in ch.descriptors || []" :key="d.uuid + '-' + d.handle + '-' + di" class="gatt-desc-row">
                          <span>{{ L('描述符', 'Descriptor') }}:</span>
                          <span class="mono">{{ d.uuid }}</span>
                          <span v-if="d.description">{{ d.description }}</span>
                          <span class="tag">#{{ d.handle }}</span>
                        </div>
                      </div>
                      <div v-if="!(svc.characteristics || []).length" class="empty">{{ L('该服务没有特征', 'No characteristics in this service') }}</div>
                    </div>
                  </details>
                </div>
                <div v-else class="empty">{{ L('未发现 GATT 服务', 'No GATT services') }}</div>

                <template v-if="inspectResult.gatt.read_audit && inspectResult.gatt.read_audit.length">
                  <h3 class="mt">{{ L('只读审计结果', 'Read audit results') }} ({{ inspectResult.gatt.read_audit.length }})</h3>
                  <div class="service-item">
                    <div
                      v-for="(a, ai) in inspectResult.gatt.read_audit"
                      :key="ai"
                      class="audit-row"
                    >
                      <div class="audit-main">
                        <span class="mono">{{ a.uuid }}</span>
                        <small>
                          {{ L('服务', 'Service') }} {{ a.service_uuid || '—' }} · #{{ a.handle }}
                          <template v-if="a.ok && a.value_hex"> · {{ L('值', 'value') }} <span class="mono">{{ a.value_hex }}</span></template>
                          <template v-if="!a.ok && a.error"> · {{ a.error }}</template>
                        </small>
                      </div>
                      <span class="badge" :class="a.ok ? 'success' : 'danger'">{{ a.ok ? L('可读', 'Readable') : L('失败', 'Failed') }}</span>
                    </div>
                  </div>
                </template>
              </div>

              <div v-if="!inspectResult.sdp && !inspectResult.gatt" class="detail-section">
                <p class="muted small">{{ L('后端未返回 SDP 或 GATT 数据。', 'The backend returned neither SDP nor GATT data.') }}</p>
              </div>
            </template>

            <div class="detail-section">
              <h3>{{ L('设备属性', 'Device properties') }}</h3>
              <div v-if="flagsOf(selected).length" class="flag-row mb-sm">
                <span v-for="f in flagsOf(selected)" :key="f.label" class="badge" :class="f.cls">{{ f.label }}</span>
                <span v-if="selected.services_resolved" class="badge info">{{ L('服务已解析', 'Services resolved') }}</span>
              </div>
              <dl class="kv">
                <div class="kv-row"><dt>{{ L('地址类型', 'Address type') }}</dt><dd class="mono">{{ selected.address_type || '—' }}</dd></div>
                <div class="kv-row"><dt>{{ L('传输层', 'Transport') }}</dt><dd>{{ transportLabel(selected) }} <span class="muted small mono">{{ selected.transport || '' }}</span></dd></div>
                <div class="kv-row"><dt>RSSI</dt><dd>{{ rssiText(selected) }}</dd></div>
                <div v-if="selected.tx_power != null && selected.tx_power !== 0" class="kv-row"><dt>TX Power</dt><dd>{{ selected.tx_power }} dBm</dd></div>
                <div class="kv-row"><dt>{{ L('LE 证据 / BR 证据', 'LE evidence / BR evidence') }}</dt><dd>{{ selected.le_evidence ? L('是', 'yes') : L('否', 'no') }} / {{ selected.bredr_evidence ? L('是', 'yes') : L('否', 'no') }}</dd></div>
                <div v-if="selected.class" class="kv-row"><dt>Class</dt><dd class="mono">{{ selected.class }}</dd></div>
                <div v-if="selected.icon" class="kv-row"><dt>Icon</dt><dd class="mono">{{ selected.icon }}</dd></div>
                <div v-if="selected.vendor" class="kv-row"><dt>{{ L('厂商', 'Vendor') }}</dt><dd>{{ selected.vendor }}</dd></div>
                <div v-if="selected.company_ids && selected.company_ids.length" class="kv-row"><dt>Company IDs</dt><dd class="mono">{{ selected.company_ids.join(', ') }}</dd></div>
                <div v-if="selected.legacy_pairing" class="kv-row"><dt>Legacy Pairing</dt><dd>{{ L('支持旧版配对', 'Supported') }}</dd></div>
                <div v-if="selected.last_seen" class="kv-row"><dt>{{ L('最近发现', 'Last seen') }}</dt><dd class="small">{{ fmtTime(selected.last_seen) }}</dd></div>
                <div v-if="selected.advertising_flags" class="kv-row"><dt>{{ L('广播标志', 'Advertising flags') }}</dt><dd class="mono small">{{ selected.advertising_flags }}</dd></div>
              </dl>
            </div>

            <div v-if="selected.uuids && selected.uuids.length" class="detail-section">
              <h3>UUIDs ({{ selected.uuids.length }})</h3>
              <div class="tag-row">
                <span v-for="u in selected.uuids" :key="u" class="chip mono">{{ u }}</span>
              </div>
            </div>

            <div v-if="selected.manufacturer_data && Object.keys(selected.manufacturer_data).length" class="detail-section">
              <h3>{{ L('厂商数据', 'Manufacturer data') }}</h3>
              <dl class="kv">
                <div v-for="(hex, key) in selected.manufacturer_data" :key="key" class="kv-row">
                  <dt class="mono">{{ key }}</dt>
                  <dd class="mono small mono-wrap">{{ hex || '—' }}</dd>
                </div>
              </dl>
            </div>

            <div v-if="selected.service_data && Object.keys(selected.service_data).length" class="detail-section">
              <h3>{{ L('服务数据', 'Service data') }}</h3>
              <dl class="kv">
                <div v-for="(hex, key) in selected.service_data" :key="key" class="kv-row">
                  <dt class="mono">{{ key }}</dt>
                  <dd class="mono small mono-wrap">{{ hex || '—' }}</dd>
                </div>
              </dl>
            </div>
          </div>
        </aside>
      </div>
    </Transition>
  </section>
</template>
