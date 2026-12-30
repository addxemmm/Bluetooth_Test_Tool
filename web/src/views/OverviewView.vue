<script setup>
import { computed, onMounted, ref } from 'vue'
import { api } from '../api.js'
import { L } from '../i18n.js'
import { store, refreshLive, refreshLatestScan, copyText, updateAdapterPolicy } from '../store.js'
import { toast, toastError } from '../toast.js'
import { statusLabel, statusClass, fmtTime, fmtElapsed, testCategoryClass, transportModeLabel, detectedRoleLabel } from '../format.js'
import AppIcon from '../components/AppIcon.vue'

const data = ref(null)
const runs = ref([])
const runsError = ref('')
const loading = ref(true)
const error = ref('')
const policyBusy = ref(false)

const adapters = computed(() => (store.adapters && store.adapters.length ? store.adapters : (data.value && Array.isArray(data.value.adapters) ? data.value.adapters : [])))
const externalAdapters = computed(() => adapters.value.filter((a) => a && a.location !== 'internal'))
const internalAdapters = computed(() => adapters.value.filter((a) => a && a.location === 'internal'))
const sniffers = computed(() => (store.sniffers && store.sniffers.length ? store.sniffers : (data.value && Array.isArray(data.value.sniffers) ? data.value.sniffers : [])))
const otherUsb = computed(() => (store.otherUsb && store.otherUsb.length ? store.otherUsb : (data.value && Array.isArray(data.value.other_usb) ? data.value.other_usb : [])))
const ignoredInternal = computed(() => (store.ignoredInternal ? store.ignoredInternal : (data.value && Array.isArray(data.value.ignored_internal) ? data.value.ignored_internal : [])))
const hasOnboard = computed(() => ignoredInternal.value.length > 0 || internalAdapters.value.length > 0)
const totalActiveHardware = computed(() => adapters.value.length + sniffers.value.length + otherUsb.value.length)
const externalBreakdown = computed(() => {
  const parts = []
  if (externalAdapters.value.length) parts.push(`${externalAdapters.value.length} ${L('个外置 HCI', 'ext HCI')}`)
  if (internalAdapters.value.length) parts.push(`${internalAdapters.value.length} ${L('个内置 HCI', 'onboard HCI')}`)
  if (sniffers.value.length) parts.push(`${sniffers.value.length} ${L('个空口 Sniffer', 'Sniffer')}`)
  if (otherUsb.value.length) parts.push(`${otherUsb.value.length} ${L('个待刷固件', 'pending flash')}`)
  if (ignoredInternal.value.length) parts.push(`${ignoredInternal.value.length} ${L('个内置未启用', 'onboard hidden')}`)
  return parts.join(' · ')
})
const recommended = computed(() => store.recommendedAdapter || (data.value && data.value.recommended_adapter) || '')
const caps = computed(() => (store.capabilities && store.capabilities.features ? store.capabilities : (data.value && data.value.capabilities && data.value.capabilities.features ? data.value.capabilities : null)))
const recommendations = computed(() => (caps.value && Array.isArray(caps.value.recommendations) ? caps.value.recommendations : []))
const matrixExpanded = ref(false)
const matrixFilter = ref('all') // 'all' | 'ready' | 'degraded' | 'unavailable'
const capabilityOrder = [
  'br-sdp', 'br-channel', 'l2ping',
  'ble-read', 'ble-cycle', 'ble-write-command', 'ble-write', 'gatt-audit',
  'ble-fixture', 'ble-fixture-loopback', 'scan-both', 'hci-capture',
]
const featureRows = computed(() => {
  const feats = caps.value && caps.value.features
  if (!feats) return []
  return capabilityOrder.map((id) => feats[id]).filter(Boolean)
})
const matrixStats = computed(() => {
  let ready = 0
  let degraded = 0
  let unavailable = 0
  for (const f of featureRows.value) {
    if (f.status === 'ready') ready++
    else if (f.status === 'degraded') degraded++
    else unavailable++
  }
  return { total: featureRows.value.length, ready, degraded, unavailable }
})
const filteredFeatureRows = computed(() => {
  if (matrixFilter.value === 'all') return featureRows.value
  if (matrixFilter.value === 'ready') return featureRows.value.filter((f) => f.status === 'ready')
  if (matrixFilter.value === 'degraded') return featureRows.value.filter((f) => f.status === 'degraded')
  return featureRows.value.filter((f) => f.status !== 'ready' && f.status !== 'degraded')
})

function featureRoute(f) {
  if (!f || !f.id) return null
  const id = f.id
  const adapter = f.recommended_adapter && f.available ? f.recommended_adapter : undefined
  if (id === 'br-sdp' || id === 'br-channel' || id === 'l2ping') {
    return { path: '/br', query: { case: id, adapter } }
  }
  if (id === 'ble-read' || id === 'ble-cycle' || id === 'ble-write-command' || id === 'ble-write' || id === 'gatt-audit') {
    return { path: '/ble', query: { case: id, adapter } }
  }
  if (id === 'ble-fixture' || id === 'ble-fixture-loopback') return { path: '/fixture' }
  if (id === 'scan-both') return { path: '/scan', query: { transport: 'both', adapter } }
  if (id === 'hci-capture') return { path: '/capture' }
  return null
}
const availableTools = computed(() => (data.value && Array.isArray(data.value.tools) ? data.value.tools.filter((t) => t.available).length : 0))
const totalTools = computed(() => (data.value && Array.isArray(data.value.tools) ? data.value.tools.length : 0))
const scanDevices = computed(() => (store.lastScan && store.lastScan.devices ? store.lastScan.devices.length : 0))
const helperOk = computed(() => Boolean(data.value && data.value.helper && data.value.helper.available))
const captureOk = computed(() => Boolean(data.value && data.value.capture_available))
const tsharkOk = computed(() => Boolean(data.value && Array.isArray(data.value.tools) && data.value.tools.some((t) => t && t.name === 'tshark' && t.available)))

const recentRuns = computed(() => {
  const list = Array.isArray(runs.value) ? [...runs.value] : []
  return list
    .sort((a, b) => String((b && b.created_at) || '').localeCompare(String((a && a.created_at) || '')))
    .slice(0, 6)
})

const actionMeta = {
  workflow: { to: '/workflow', icon: 'activity', zh: '测试流程', en: 'Workflow' },
  scan: { to: '/scan', icon: 'scan', zh: '去扫描', en: 'Scan' },
  br: { to: '/br', icon: 'br', zh: 'BR/EDR 测试', en: 'BR/EDR tests' },
  ble: { to: '/ble', icon: 'ble', zh: 'BLE 测试', en: 'BLE tests' },
  fixture: { to: '/fixture', icon: 'hardware', zh: 'BLE Fixture 模式', en: 'BLE Fixture' },
}

function adapterActions(adapter) {
  const keys = Array.isArray(adapter && adapter.actions) ? adapter.actions : []
  return keys
    .map((k) => {
      const meta = actionMeta[k]
      if (!meta) return null
      const query = {}
      if (k !== 'workflow' && adapter && adapter.id) query.adapter = adapter.id
      if (k === 'scan' && adapter) {
        if (adapter.transport_mode === 'ble-only') query.transport = 'le'
        else if (adapter.transport_mode === 'bredr-only') query.transport = 'bredr'
      }
      return {
        ...meta,
        target: Object.keys(query).length ? { path: meta.to, query } : meta.to,
      }
    })
    .filter(Boolean)
}

function recommendationTarget(rec) {
  if (!rec) return '/'
  const query = {}
  if (rec.id === 'rec-ota-sniffer') query.tab = 'ota'
  if (rec.adapter) query.adapter = rec.adapter
  if (rec.case) query.case = rec.case
  if (rec.transport) query.transport = rec.transport
  return Object.keys(query).length ? { path: rec.route || '/', query } : (rec.route || '/')
}

async function toggleExternalOnly(externalOnly) {
  policyBusy.value = true
  try {
    await updateAdapterPolicy({ external_only: externalOnly })
    toast(externalOnly
      ? L('已切换为仅外置 USB Dongle 模式（自动忽略内置蓝牙）', 'Switched to external USB-only mode')
      : L('已启用宿主机内置蓝牙控制器，可与外置卡灵活搭配选择', 'Enabled host onboard Bluetooth controller(s)'))
  } catch (err) {
    toastError(err)
  } finally {
    policyBusy.value = false
  }
}

async function pinPreferredAdapter(id) {
  policyBusy.value = true
  try {
    await updateAdapterPolicy({ preferred_adapter: id })
    toast(id
      ? L(`已将 ${id} 设为默认主卡`, `Pinned ${id} as default primary adapter`)
      : L('已恢复自动推荐主卡（优先外置 USB 双模卡）', 'Restored automatic adapter recommendation'))
  } catch (err) {
    toastError(err)
  } finally {
    policyBusy.value = false
  }
}

function adapterIcon(adapter) {
  if (!adapter) return 'bluetooth'
  if (adapter.transport_mode === 'ble-only') return 'ble'
  if (adapter.transport_mode === 'bredr-only') return 'br'
  return 'bluetooth'
}

async function load() {
  loading.value = true
  error.value = ''
  runsError.value = ''
  const [sysRes, runsRes] = await Promise.allSettled([api.system(), api.runs(), refreshLive(), refreshLatestScan()])
  if (sysRes.status === 'fulfilled') {
    data.value = sysRes.value
  } else {
    error.value = (sysRes.reason && sysRes.reason.message) || String(sysRes.reason)
  }
  if (runsRes.status === 'fulfilled') {
    runs.value = (runsRes.value && runsRes.value.runs) || []
  } else {
    runsError.value = (runsRes.reason && runsRes.reason.message) || String(runsRes.reason)
  }
  loading.value = false
}

onMounted(load)
</script>

<template>
  <section>
    <div v-if="error && !data" class="error-panel mb">
      <strong>{{ L('加载系统状态失败', 'Failed to load system status') }}</strong>
      <p>{{ error }}</p>
      <button class="button secondary small" type="button" @click="load">{{ L('重试', 'Retry') }}</button>
    </div>

    <template v-if="loading && !data">
      <div class="card card-pad mb">
        <div class="skeleton skeleton-line tiny"></div>
        <div class="skeleton skeleton-value"></div>
        <div class="skeleton skeleton-line"></div>
        <div class="skeleton skeleton-line short"></div>
        <div class="skeleton skeleton-line tiny"></div>
      </div>
      <div class="metric-grid">
        <div v-for="n in 4" :key="n" class="card metric">
          <div class="skeleton skeleton-line tiny"></div>
          <div class="skeleton skeleton-value"></div>
          <div class="skeleton skeleton-line short"></div>
        </div>
      </div>
      <div class="card card-pad">
        <div class="skeleton skeleton-line short"></div>
        <div class="skeleton skeleton-line"></div>
        <div class="skeleton skeleton-line"></div>
        <div class="skeleton skeleton-line"></div>
      </div>
    </template>

    <template v-else-if="data">
      <div class="card overview-visual mb">
        <div class="overview-copy">
          <p class="eyebrow">{{ L('蓝牙安全测试套件', 'Bluetooth Security Test Suite') }}</p>
          <h1>{{ L('一站式蓝牙安全测试工作台', 'One workbench for Bluetooth security testing') }}</h1>
          <p>{{ L('通过 Web 控制台完成 BLE 与 BR/EDR 设备扫描识别、SDP/GATT 服务枚举与只读审计，以及有界的 SDP 负载、L2CAP 生命周期、l2ping、GATT 读取/写入/连接周期与专用 Fixture 写入测试；所有测试自动留存证据、HCI 抓包与报告。', 'Drive BLE and BR/EDR device discovery, SDP/GATT enumeration and read-only audits, plus bounded SDP load, L2CAP lifecycle, l2ping, GATT read/write/connection-cycle and fixture-write tests from the web console, with evidence, HCI captures and reports saved for every run.') }}</p>
          <div class="hero-actions">
            <router-link class="button primary" to="/workflow">
              <AppIcon name="activity" :size="15" />{{ L('测试流程', 'Test workflow') }}
            </router-link>
            <router-link class="button secondary" to="/scan">
              <AppIcon name="scan" :size="15" />{{ L('扫描设备', 'Scan devices') }}
            </router-link>
            <router-link class="button secondary" to="/br">
              <AppIcon name="br" :size="15" />BR/EDR
            </router-link>
            <router-link class="button secondary" to="/ble">
              <AppIcon name="ble" :size="15" />BLE
            </router-link>
            <router-link class="button secondary" to="/capture">
              <AppIcon name="capture" :size="15" />{{ L('分析抓包', 'Analyze capture') }}
            </router-link>
            <button class="button secondary" type="button" :disabled="loading" @click="load">
              <AppIcon name="refresh" :size="15" />{{ loading ? L('刷新中', 'Refreshing') : L('刷新状态', 'Refresh') }}
            </button>
          </div>
          <div class="hero-status">
            <span class="hero-status-item">
              <AppIcon name="bluetooth" :size="14" />
              <span><strong>{{ totalActiveHardware }}</strong> {{ L('个可用硬件', 'active devices') }}</span>
              <span v-if="sniffers.length || otherUsb.length || internalAdapters.length" class="muted">({{ adapters.length }} HCI<template v-if="sniffers.length"> + {{ sniffers.length }} Sniffer</template><template v-if="otherUsb.length"> + {{ otherUsb.length }} {{ L('待刷', 'DFU') }}</template>)</span>
            </span>
            <span class="hero-status-item">
              <span>{{ L('推荐', 'Recommended') }}</span>
              <strong class="mono">{{ recommended || '—' }}</strong>
            </span>
            <span class="hero-status-item">
              <AppIcon name="terminal" :size="14" />
              <span>{{ L('辅助程序', 'Helper') }}</span>
              <strong>{{ helperOk ? L('可用', 'Available') : L('不可用', 'Unavailable') }}</strong>
            </span>
            <span class="hero-status-item">
              <AppIcon name="capture" :size="14" />
              <span>{{ L('抓包能力', 'Capture') }}</span>
              <strong>{{ captureOk ? L('可用', 'Available') : L('不可用', 'Unavailable') }}</strong>
            </span>
            <span class="hero-status-item">
              <AppIcon name="jobs" :size="14" />
              <span><strong>{{ store.runningJobs.length }}</strong> {{ L('个任务运行中', 'running jobs') }}</span>
            </span>
            <router-link v-if="store.snifferRunning" class="hero-status-item" :to="{ path: '/capture', query: { tab: 'ota' } }">
              <AppIcon name="radio" :size="14" />
              <span>{{ L('空口抓包', 'OTA Sniffer') }} <strong>{{ store.snifferPackets }}</strong> {{ L('帧', 'frames') }}</span>
            </router-link>
            <router-link v-if="store.fixtureRunning" class="hero-status-item" to="/fixture">
              <AppIcon name="gatt" :size="14" />
              <span>Fixture <strong class="mono">{{ store.fixtureAdapter || 'ON' }}</strong></span>
            </router-link>
          </div>
          <div class="hero-badges">
            <span class="badge info">v{{ data.version }}</span>
            <span class="badge success">BlueZ + D-Bus</span>
            <span class="badge">BR/EDR + BLE</span>
            <span class="badge">{{ L('Go + Vue · 无状态', 'Go + Vue · Stateless') }}</span>
          </div>
        </div>
        <svg class="hero-art" viewBox="0 0 360 260" role="img" :aria-label="L('蓝牙安全检测示意图', 'Bluetooth security illustration')">
          <circle class="ping" cx="180" cy="134" r="106" />
          <circle class="ping" cx="180" cy="134" r="80" />
          <path class="wave" d="M72 58a150 150 0 0 1 216 0" opacity=".5" />
          <path class="wave" d="M102 88a110 110 0 0 1 156 0" opacity=".75" />
          <path class="shield" d="M180 62l70 25v54c0 45-30 73-70 85-40-12-70-40-70-85V87z" />
          <path class="rune" d="M167 108l31 25-17 15v-42l17 15-31 25" />
          <circle cx="180" cy="186" r="4" fill="currentColor" opacity=".25" />
        </svg>
      </div>

      <div class="metric-grid">
        <a class="card metric metric-link accent-info" href="#connected-hardware">
          <span class="metric-icon"><AppIcon name="bluetooth" :size="16" /></span>
          <p class="metric-label">{{ L('已连接可用硬件', 'Active Bluetooth hardware') }}</p>
          <span class="metric-value">{{ totalActiveHardware }}</span>
          <small v-if="externalBreakdown">{{ externalBreakdown }}</small>
          <small v-else>{{ recommended ? L('推荐：', 'Recommended: ') + recommended : L('未检测到可用适配器', 'No adapter detected') }}</small>
        </a>
        <router-link class="card metric metric-link accent-success" to="/system">
          <span class="metric-icon"><AppIcon name="terminal" :size="16" /></span>
          <p class="metric-label">{{ L('工具链可用', 'Tools available') }}</p>
          <span class="metric-value">{{ availableTools }}/{{ totalTools }}</span>
          <small>{{ helperOk ? L('Python 辅助程序可用', 'Python helper available') : L('辅助程序不可用', 'Helper unavailable') }}</small>
        </router-link>
        <router-link class="card metric metric-link accent-warning" to="/scan">
          <span class="metric-icon"><AppIcon name="scan" :size="16" /></span>
          <p class="metric-label">{{ L('最近扫描设备', 'Scan devices') }}</p>
          <span class="metric-value">{{ scanDevices }}</span>
          <small>{{ store.lastScan ? fmtTime(store.lastScan.scannedAt) : L('尚未扫描', 'No scan yet') }}</small>
        </router-link>
        <router-link class="card metric metric-link" :class="store.runningJobs.length ? 'accent-warning' : 'accent-neutral'" to="/jobs">
          <span class="metric-icon"><AppIcon name="jobs" :size="16" /></span>
          <p class="metric-label">{{ L('运行中任务', 'Running jobs') }}</p>
          <span class="metric-value">{{ store.runningJobs.length }}</span>
          <small>{{ store.runningJobs.length ? store.runningJobs.map((j) => j.kind || j.title).join(' · ') : L('当前没有后台任务', 'No background jobs') }}</small>
        </router-link>
      </div>

      <div id="connected-hardware" class="card card-pad mb">
        <div class="card-head">
          <div>
            <h2>{{ L('已连接硬件设备全景与使用指南', 'Connected Hardware &amp; Usage Guide') }}</h2>
            <p>{{ L('自动识别所有已接入的 USB 蓝牙设备、当前运行固件、设备用途与可执行入口（每 3 秒自动刷新）', 'Auto-detects all attached USB Bluetooth devices, firmware, purpose and executable actions (refreshed every 3s)') }}</p>
          </div>
          <div class="row gap-sm wrap">
            <span class="badge" :class="adapters.length ? 'success' : 'warning'">{{ adapters.length }} {{ L('HCI 适配器', 'HCI adapters') }}</span>
            <span class="badge" :class="sniffers.length ? 'info' : 'neutral'">{{ sniffers.length }} {{ L('空口 Sniffer', 'OTA sniffers') }}</span>
            <span v-if="otherUsb.length" class="badge warning">{{ otherUsb.length }} {{ L('待刷固件', 'pending flash') }}</span>
            <span v-if="ignoredInternal.length" class="badge neutral">{{ L('已忽略', 'Ignored') }} {{ ignoredInternal.length }} {{ L('内置', 'onboard') }}</span>
          </div>
        </div>

        <div v-if="hasOnboard || store.preferredAdapter" class="hw-policy-bar">
          <div class="hw-policy-info">
            <AppIcon name="system" :size="14" />
            <span v-if="store.externalOnly && ignoredInternal.length">
              {{ L(`当前优先使用外置 USB 模式；检测到 ${ignoredInternal.length} 个宿主机内置蓝牙未启用，可按需一键开启。`, `External USB-only mode active; ${ignoredInternal.length} onboard controller(s) available to enable anytime.`) }}
            </span>
            <span v-else-if="!store.externalOnly && internalAdapters.length">
              {{ L(`已同时启用宿主机内置蓝牙（外置 USB Dongle 仍自动优先推荐）。`, `Onboard Bluetooth enabled (external USB dongles still ranked first).`) }}
            </span>
            <span v-if="store.preferredAdapter" class="chip mono">{{ L('手动主卡：', 'Pinned primary: ') }}{{ store.preferredAdapter }}</span>
          </div>
          <div class="hw-policy-actions">
            <button
              v-if="store.externalOnly && ignoredInternal.length"
              class="button primary tiny"
              type="button"
              :disabled="policyBusy"
              @click="toggleExternalOnly(false)"
            >
              {{ policyBusy ? L('切换中...', 'Switching...') : L(`启用宿主机内置蓝牙 (${ignoredInternal.length})`, `Enable onboard BT (${ignoredInternal.length})`) }}
            </button>
            <button
              v-else-if="!store.externalOnly && hasOnboard"
              class="button secondary tiny"
              type="button"
              :disabled="policyBusy"
              @click="toggleExternalOnly(true)"
            >
              {{ policyBusy ? L('切换中...', 'Switching...') : L('仅使用外置 USB 模式', 'External USB only') }}
            </button>
            <button
              v-if="store.preferredAdapter"
              class="button secondary tiny"
              type="button"
              :disabled="policyBusy"
              @click="pinPreferredAdapter('')"
            >
              {{ L('恢复自动推荐', 'Reset to auto') }}
            </button>
          </div>
        </div>

        <div v-if="totalActiveHardware" class="hw-device-grid">
          <article
            v-for="a in adapters"
            :key="'hci-' + a.id"
            class="hw-device-card"
            :class="{ 'is-recommended': a.recommended || a.id === recommended, 'is-warning': !a.powered }"
          >
            <div class="hw-device-head">
              <div class="hw-device-title">
                <span class="hw-role-icon"><AppIcon :name="adapterIcon(a)" :size="18" /></span>
                <div class="min-w-0">
                  <div class="row gap-sm wrap">
                    <strong class="mono">{{ a.id }}</strong>
                    <span class="badge" :class="a.location === 'internal' ? 'warning' : 'success'">{{ a.location === 'internal' ? L('宿主机内置', 'Onboard') : L('外置 USB', 'External USB') }}</span>
                    <span class="badge" :class="a.powered ? 'success' : 'danger'">{{ a.powered ? L('已上电', 'Powered') : L('未上电', 'Off') }}</span>
                    <span v-if="a.recommended || a.id === recommended" class="badge info">{{ L('推荐主卡', 'Primary') }}</span>
                    <span v-if="a.busy_by" class="badge warning">{{ L('占用中', 'Busy') }}</span>
                  </div>
                  <small>{{ a.alias || a.name || (a.usb && a.usb.product) || '—' }}</small>
                </div>
              </div>
              <div class="hw-device-badges">
                <span v-if="a.transport_mode" class="badge" :class="a.transport_mode === 'dual' ? 'info' : 'neutral'">{{ transportModeLabel(a.transport_mode) }}</span>
                <span v-if="a.detected_role" class="chip">{{ detectedRoleLabel(a.detected_role) }}</span>
              </div>
            </div>

            <div class="hw-device-meta">
              <span v-if="a.address" class="chip mono">{{ a.address }}</span>
              <span v-if="a.version_name || a.version" class="chip">BT {{ a.version_name || a.version }}</span>
              <span v-if="a.usb" class="chip mono">USB {{ a.usb.vid }}:{{ a.usb.pid }}</span>
              <span v-if="a.usb && a.usb.product" class="chip">{{ a.usb.product }}</span>
              <span v-if="a.driver" class="chip mono">{{ a.driver }}</span>
            </div>

            <dl class="hw-device-specs">
              <div>
                <dt>{{ L('识别固件', 'Firmware') }}</dt>
                <dd>{{ L(a.firmware_zh || '—', a.firmware_en || '—') }}</dd>
              </div>
              <div>
                <dt>{{ L('设备作用', 'Purpose') }}</dt>
                <dd>{{ L(a.purpose_zh || '—', a.purpose_en || '—') }}</dd>
              </div>
              <div>
                <dt>{{ L('如何执行', 'How to run') }}</dt>
                <dd>{{ L(a.usage_hint_zh || '—', a.usage_hint_en || '—') }}</dd>
              </div>
            </dl>

            <div v-if="a.warning_zh || a.warning_en" class="hw-device-warn">
              <AppIcon name="alert" :size="14" />
              <span>{{ L(a.warning_zh || a.warning_en, a.warning_en || a.warning_zh) }}</span>
            </div>

            <div v-if="adapterActions(a).length || (a.powered && a.id !== recommended)" class="hw-device-actions">
              <router-link
                v-for="act in adapterActions(a)"
                :key="act.to"
                class="button secondary tiny"
                :to="act.target"
              >
                <AppIcon :name="act.icon" :size="13" />{{ L(act.zh, act.en) }}
              </router-link>
              <button
                v-if="a.powered && a.id !== recommended"
                class="button secondary tiny"
                type="button"
                :disabled="policyBusy"
                @click="pinPreferredAdapter(a.id)"
              >
                <AppIcon name="target" :size="13" />{{ L('设为默认主卡', 'Set as primary') }}
              </button>
            </div>
          </article>

          <article
            v-for="(s, idx) in sniffers"
            :key="'sniffer-' + (s.serial || s.kind || idx)"
            class="hw-device-card is-sniffer"
          >
            <div class="hw-device-head">
              <div class="hw-device-title">
                <span class="hw-role-icon is-sniffer"><AppIcon name="radio" :size="18" /></span>
                <div class="min-w-0">
                  <div class="row gap-sm wrap">
                    <strong>{{ s.name || s.product || s.kind }}</strong>
                    <span class="badge info">{{ L('独立空口 Sniffer（非 HCI）', 'OTA Sniffer (non-HCI)') }}</span>
                    <span class="badge" :class="tsharkOk ? 'success' : 'warning'">{{ tsharkOk ? L('tshark 已就绪', 'tshark ready') : L('tshark 未安装', 'tshark missing') }}</span>
                  </div>
                  <small>{{ s.ports && s.ports.length ? s.ports.join(', ') : L('未检测到串口', 'No serial port') }}</small>
                </div>
              </div>
            </div>

            <div class="hw-device-meta">
              <span v-if="s.vid && s.pid" class="chip mono">USB {{ s.vid }}:{{ s.pid }}</span>
              <span v-for="p in s.ports || []" :key="p" class="chip mono">{{ p }}</span>
              <span v-if="s.serial" class="chip mono">SN: {{ s.serial }}</span>
            </div>

            <dl class="hw-device-specs">
              <div>
                <dt>{{ L('识别固件', 'Firmware') }}</dt>
                <dd>{{ L(s.firmware_zh || s.name || '—', s.firmware_en || s.name || '—') }}</dd>
              </div>
              <div>
                <dt>{{ L('设备作用', 'Purpose') }}</dt>
                <dd>{{ L(s.purpose_zh || s.note_zh || '—', s.purpose_en || s.note_en || '—') }}</dd>
              </div>
              <div>
                <dt>{{ L('如何执行', 'How to run') }}</dt>
                <dd>{{ L(s.usage_hint_zh || s.note_zh || '—', s.usage_hint_en || s.note_en || '—') }}</dd>
              </div>
            </dl>

            <div class="hw-device-actions">
              <router-link class="button primary tiny" :to="{ path: '/capture', query: { tab: 'ota' } }">
                <AppIcon name="radio" :size="13" />{{ L('开始空口抓包', 'Start OTA capture') }}
              </router-link>
              <router-link class="button secondary tiny" to="/hardware">
                <AppIcon name="hardware" :size="13" />{{ L('抓包与硬件指南', 'Hardware guide') }}
              </router-link>
              <button
                v-if="s.ports && s.ports.length"
                class="button secondary tiny"
                type="button"
                @click="copyText(s.ports[0], L('已复制串口路径：', 'Copied serial port: ') + s.ports[0])"
              >
                <AppIcon name="copy" :size="13" />{{ L('复制串口', 'Copy port') }}
              </button>
            </div>
          </article>

          <article
            v-for="(u, idx) in otherUsb"
            :key="'other-' + (u.serial || u.vid + ':' + u.pid || idx)"
            class="hw-device-card is-warning"
          >
            <div class="hw-device-head">
              <div class="hw-device-title">
                <span class="hw-role-icon is-warning"><AppIcon name="alert" :size="18" /></span>
                <div class="min-w-0">
                  <div class="row gap-sm wrap">
                    <strong>{{ u.name }}</strong>
                    <span class="badge warning">{{ L('需刷写固件', 'Needs firmware flash') }}</span>
                  </div>
                  <small>{{ u.ports && u.ports.length ? u.ports.join(', ') : (u.product || `${u.vid}:${u.pid}`) }}</small>
                </div>
              </div>
            </div>

            <div class="hw-device-meta">
              <span class="chip mono">USB {{ u.vid }}:{{ u.pid }}</span>
              <span v-for="p in u.ports || []" :key="p" class="chip mono">{{ p }}</span>
              <span v-if="u.serial" class="chip mono">SN: {{ u.serial }}</span>
            </div>

            <dl class="hw-device-specs">
              <div>
                <dt>{{ L('识别固件', 'Firmware') }}</dt>
                <dd>{{ L(u.firmware_zh, u.firmware_en) }}</dd>
              </div>
              <div>
                <dt>{{ L('设备作用', 'Purpose') }}</dt>
                <dd>{{ L(u.purpose_zh, u.purpose_en) }}</dd>
              </div>
              <div>
                <dt>{{ L('如何执行', 'How to run') }}</dt>
                <dd>{{ L(u.usage_hint_zh, u.usage_hint_en) }}</dd>
              </div>
            </dl>

            <div v-if="u.warning_zh || u.warning_en" class="hw-device-warn">
              <AppIcon name="alert" :size="14" />
              <span>{{ L(u.warning_zh || u.warning_en, u.warning_en || u.warning_zh) }}</span>
            </div>

            <div class="hw-device-actions">
              <router-link class="button secondary tiny" to="/hardware">
                <AppIcon name="hardware" :size="13" />{{ L('查看固件选型指南', 'Firmware guide') }}
              </router-link>
            </div>
          </article>
        </div>

        <div v-else class="state-panel bare">
          <div>
            <div class="state-symbol"><AppIcon name="alert" :size="20" /></div>
            <h3>{{ L('当前没有启用的蓝牙硬件', 'No active Bluetooth hardware') }}</h3>
            <p v-if="ignoredInternal.length">{{ L(`未插入外置 USB 蓝牙 dongle，但检测到 ${ignoredInternal.length} 个宿主机内置蓝牙控制器。点击下方按钮即可立即启用并开始测试。`, `No external USB dongle detected, but ${ignoredInternal.length} host onboard Bluetooth controller(s) are available.`) }}</p>
            <p v-else>{{ L('请插入外置 USB 蓝牙 dongle 或 nRF52840，并确认宿主机 BlueZ 正常运行、D-Bus 与 USB 设备已挂载到容器内。', 'Plug in an external USB Bluetooth dongle or nRF52840, and confirm host BlueZ, D-Bus and USB passthrough are active.') }}</p>
            <div class="row gap-sm center-row">
              <button v-if="ignoredInternal.length" class="button primary small" type="button" :disabled="policyBusy" @click="toggleExternalOnly(false)">
                {{ policyBusy ? L('启用中...', 'Enabling...') : L('一键启用宿主机内置蓝牙', 'Enable onboard Bluetooth') }}
              </button>
              <router-link class="button secondary small" to="/hardware">{{ L('查看硬件指南', 'Hardware guide') }}</router-link>
            </div>
          </div>
        </div>

        <details v-if="ignoredInternal.length" class="disclosure hw-ignored-details">
          <summary>
            <AppIcon name="info" :size="14" />
            <span>{{ L(`已自动忽略 ${ignoredInternal.length} 个宿主机内置蓝牙控制器（仅外置 USB Dongle 模式）：`, `Auto-ignored ${ignoredInternal.length} host onboard Bluetooth controller(s) (external USB-only mode): `) }}<strong class="mono">{{ ignoredInternal.map((a) => `${a.id}${a.usb ? ` (${a.usb.vid}:${a.usb.pid})` : ''}`).join(', ') }}</strong></span>
            <AppIcon class="chevron" name="chevron-down" :size="14" />
          </summary>
          <div class="hw-ignored-list">
            <div v-for="ig in ignoredInternal" :key="'ig-' + ig.id" class="hw-ignored-item">
              <div class="row between gap-sm">
                <div class="row gap-sm">
                  <strong class="mono">{{ ig.id }}</strong>
                  <span v-if="ig.usb" class="chip mono">{{ ig.usb.vid }}:{{ ig.usb.pid }}</span>
                  <span v-if="ig.address" class="chip mono">{{ ig.address }}</span>
                  <span class="badge neutral">{{ L('未启用', 'Hidden') }}</span>
                </div>
                <button class="button primary tiny" type="button" :disabled="policyBusy" @click="toggleExternalOnly(false)">
                  {{ policyBusy ? L('启用中...', 'Enabling...') : L('启用此内置蓝牙卡', 'Enable onboard card') }}
                </button>
              </div>
              <p class="small"><strong>{{ L('识别固件：', 'Firmware: ') }}</strong>{{ L(ig.firmware_zh || '—', ig.firmware_en || '—') }}</p>
              <p class="small muted"><strong>{{ L('说明：', 'Note: ') }}</strong>{{ L(ig.purpose_zh || '', ig.purpose_en || '') }} {{ L(ig.usage_hint_zh || '', ig.usage_hint_en || '') }}</p>
            </div>
          </div>
        </details>
      </div>

      <div v-if="recommendations.length" class="card card-pad mb">
        <div class="card-head">
          <div>
            <h2>{{ L('智能推荐测试方案', 'Smart Recommended Tests') }}</h2>
            <p>{{ L('根据当前已启用硬件组合（外置 USB / 内置蓝牙 / BLE Fixture / 空口 Sniffer）自动生成最佳执行顺序与设备分配', 'Automatically generated from your active hardware topology with pre-assigned adapters') }}</p>
          </div>
          <span class="badge info">{{ recommendations.length }} {{ L('项推荐', 'suggestions') }}</span>
        </div>
        <div class="rec-test-grid">
          <article v-for="rec in recommendations" :key="rec.id" class="rec-test-card" :class="{ 'is-dos': rec.is_dos }">
            <div class="rec-test-head">
              <span class="rec-test-priority">{{ rec.priority }}</span>
              <span class="badge" :class="testCategoryClass(rec.category, rec.is_dos)">{{ L(rec.category_zh, rec.category_en) }}</span>
            </div>
            <h3>{{ L(rec.title_zh, rec.title_en) }}</h3>
            <div class="rec-test-chips">
              <span v-if="rec.adapter" class="chip mono">{{ L('主卡', 'Adapter') }}: {{ rec.adapter }}</span>
              <span v-if="rec.secondary_adapter" class="chip mono">{{ L('协同', 'Peer') }}: {{ rec.secondary_adapter }}</span>
              <span v-if="rec.sniffer_port" class="chip mono">Sniffer: {{ rec.sniffer_port }}</span>
            </div>
            <p>{{ L(rec.reason_zh, rec.reason_en) }}</p>
            <div class="rec-test-foot">
              <button v-if="rec.id === 'enable-internal'" class="button primary small" type="button" :disabled="policyBusy" @click="toggleExternalOnly(false)">
                <AppIcon name="bluetooth" :size="14" />{{ policyBusy ? L('启用中...', 'Enabling...') : L(rec.action_label_zh, rec.action_label_en) }}
              </button>
              <router-link v-else class="button primary small" :to="recommendationTarget(rec)">
                <AppIcon name="play" :size="13" />{{ L(rec.action_label_zh, rec.action_label_en) }}
              </router-link>
            </div>
          </article>
        </div>
      </div>

      <div v-if="caps && featureRows.length" class="card card-pad mb">
        <div class="card-head">
          <div>
            <h2>{{ L('主动硬件检测与功能可用性矩阵', 'Detected Hardware &amp; Feature Availability') }}</h2>
            <p>{{ L(caps.summary_zh || '', caps.summary_en || '') }}</p>
          </div>
          <div class="row gap-sm wrap">
            <span class="badge success">{{ matrixStats.ready }} {{ L('就绪', 'ready') }}</span>
            <span v-if="matrixStats.degraded" class="badge warning">{{ matrixStats.degraded }} {{ L('受限', 'degraded') }}</span>
            <span v-if="matrixStats.unavailable" class="badge danger">{{ matrixStats.unavailable }} {{ L('不可用', 'unavailable') }}</span>
            <button class="button secondary tiny" type="button" @click="matrixExpanded = !matrixExpanded">
              <AppIcon :name="matrixExpanded ? 'chevron-up' : 'chevron-down'" :size="13" />
              {{ matrixExpanded ? L('收起矩阵', 'Collapse') : L(`展开完整矩阵 (${matrixStats.total})`, `Show matrix (${matrixStats.total})`) }}
            </button>
          </div>
        </div>
        <template v-if="matrixExpanded">
          <div class="row between gap-sm wrap mb">
            <div class="choice-group">
              <button class="choice" :class="{ active: matrixFilter === 'all' }" type="button" @click="matrixFilter = 'all'">{{ L('全部', 'All') }} ({{ matrixStats.total }})</button>
              <button class="choice" :class="{ active: matrixFilter === 'ready' }" type="button" @click="matrixFilter = 'ready'">{{ L('就绪', 'Ready') }} ({{ matrixStats.ready }})</button>
              <button v-if="matrixStats.degraded" class="choice" :class="{ active: matrixFilter === 'degraded' }" type="button" @click="matrixFilter = 'degraded'">{{ L('受限', 'Degraded') }} ({{ matrixStats.degraded }})</button>
              <button v-if="matrixStats.unavailable" class="choice" :class="{ active: matrixFilter === 'unavailable' }" type="button" @click="matrixFilter = 'unavailable'">{{ L('不可用', 'Unavailable') }} ({{ matrixStats.unavailable }})</button>
            </div>
            <div class="row gap-sm">
              <span v-if="caps.primary_br" class="chip mono">BR: {{ caps.primary_br }}</span>
              <span v-if="caps.primary_ble" class="chip mono">BLE: {{ caps.primary_ble }}</span>
              <span v-if="caps.fixture_host" class="chip mono">Fixture: {{ caps.fixture_host }}</span>
            </div>
          </div>
          <div v-if="filteredFeatureRows.length" class="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>{{ L('测试项目 / 功能', 'Test / Feature') }}</th>
                  <th>{{ L('类型（是否 DoS）', 'Type (DoS?)') }}</th>
                  <th>{{ L('传输层', 'Transport') }}</th>
                  <th>{{ L('可用性', 'Availability') }}</th>
                  <th>{{ L('推荐适配器 / 说明', 'Adapter / Notes') }}</th>
                  <th class="table-actions">{{ L('入口', 'Open') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="f in filteredFeatureRows" :key="f.id">
                  <td>
                    <span class="table-primary">{{ L(f.title_zh, f.title_en) }}</span>
                    <span class="table-secondary mono">{{ f.id }}</span>
                  </td>
                  <td>
                    <span class="badge" :class="testCategoryClass(f.category, f.is_dos)">{{ L(f.category_zh, f.category_en) }}</span>
                  </td>
                  <td class="small mono">{{ f.transport }}</td>
                  <td>
                    <span class="badge" :class="statusClass(f.status)">{{ statusLabel(f.status) }}</span>
                  </td>
                  <td class="small muted">
                    <span v-if="f.recommended_adapter && f.available" class="mono">{{ f.recommended_adapter }}</span>
                    <span v-if="f.reason_zh || f.reason_en"><template v-if="f.recommended_adapter && f.available"> · </template>{{ L(f.reason_zh || '', f.reason_en || '') }}</span>
                    <span v-else-if="!f.recommended_adapter">—</span>
                  </td>
                  <td class="table-actions">
                    <router-link v-if="f.available && featureRoute(f)" class="button secondary tiny" :to="featureRoute(f)">{{ L('前往', 'Open') }}</router-link>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
          <div v-else class="empty compact">{{ L('当前筛选下没有测试项目。', 'No features match this filter.') }}</div>
        </template>
        <div v-else class="row gap-sm wrap small muted">
          <span v-if="caps.primary_br" class="chip mono">BR: {{ caps.primary_br }}</span>
          <span v-if="caps.primary_ble" class="chip mono">BLE: {{ caps.primary_ble }}</span>
          <span v-if="caps.fixture_host" class="chip mono">Fixture: {{ caps.fixture_host }}</span>
          <span>{{ L('点击右上角“展开完整矩阵”查看每项测试的 DoS 属性、硬件要求与快捷入口。', 'Expand to inspect DoS tags, hardware requirements and quick links.') }}</span>
        </div>
      </div>

      <div class="card card-pad mb">
        <div class="card-head">
          <div>
            <h2>{{ L('最近运行记录', 'Recent runs') }}</h2>
            <p>{{ L('每次测试自动留存结果、HCI 抓包与报告', 'Every test saves results, HCI captures and a report') }}</p>
          </div>
          <router-link class="button secondary small" to="/runs">{{ L('全部记录', 'All runs') }}</router-link>
        </div>
        <div v-if="runsError" class="notice warning">
          <span class="notice-mark"><AppIcon name="alert" :size="14" /></span>
          <div class="grow">
            <strong>{{ L('无法加载运行记录', 'Failed to load runs') }}</strong>
            <p>{{ runsError }}</p>
          </div>
          <button class="button secondary small" type="button" @click="load">{{ L('重试', 'Retry') }}</button>
        </div>
        <div v-else-if="recentRuns.length" class="table-wrap">
          <table>
            <thead>
              <tr>
                <th>{{ L('运行', 'Run') }}</th>
                <th>{{ L('状态', 'Status') }}</th>
                <th>{{ L('目标', 'Target') }}</th>
                <th>{{ L('时间', 'Created') }}</th>
                <th>{{ L('耗时', 'Duration') }}</th>
                <th class="table-actions"></th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="r in recentRuns" :key="r.id">
                <td>
                  <span class="table-primary">{{ r.title || r.case || r.id }}</span>
                  <span class="table-secondary mono">{{ r.case || r.kind }} · {{ r.id }}</span>
                </td>
                <td><span class="status-pill" :class="statusClass(r.status)"><span class="dot"></span>{{ statusLabel(r.status) }}</span></td>
                <td class="mono small">{{ r.target || '—' }}</td>
                <td class="small">{{ fmtTime(r.created_at) }}</td>
                <td class="small">{{ fmtElapsed(r.duration_ms) }}</td>
                <td class="table-actions">
                  <router-link class="button secondary tiny" :to="{ path: '/runs', query: { id: r.id } }">{{ L('查看', 'View') }}</router-link>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-else class="empty">{{ L('暂无运行记录，完成一次测试后会自动出现在这里。', 'No runs yet; completed tests appear here automatically.') }}</div>
      </div>

      <div class="notice warning">
        <span class="notice-mark"><AppIcon name="alert" :size="14" /></span>
        <div>
          <strong>{{ L('仅限授权测试', 'Authorized testing only') }}</strong>
          <p>{{ L('本平台会主动发送 SDP、L2CAP、GATT 与无响应写入流量，仅可用于你拥有或已获得明确书面授权的蓝牙设备与测试环境。', 'This platform actively sends SDP, L2CAP, GATT and write-without-response traffic. Use it only on Bluetooth devices you own or are explicitly authorized in writing to test.') }}</p>
        </div>
      </div>
    </template>
  </section>
</template>
