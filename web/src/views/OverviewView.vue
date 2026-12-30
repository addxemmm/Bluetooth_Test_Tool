<script setup>
import { computed, onMounted, ref } from 'vue'
import { api } from '../api.js'
import { L } from '../i18n.js'
import { store, refreshLive, refreshLatestScan } from '../store.js'
import { statusLabel, statusClass, fmtTime, fmtElapsed, testCategoryClass, transportModeLabel, detectedRoleLabel } from '../format.js'
import AppIcon from '../components/AppIcon.vue'

const data = ref(null)
const runs = ref([])
const runsError = ref('')
const loading = ref(true)
const error = ref('')

const adapters = computed(() => (store.adapters && store.adapters.length ? store.adapters : (data.value && data.value.adapters) || []))
const sniffers = computed(() => (store.sniffers && store.sniffers.length ? store.sniffers : (data.value && Array.isArray(data.value.sniffers) ? data.value.sniffers : [])))
const recommended = computed(() => store.recommendedAdapter || (data.value && data.value.recommended_adapter) || '')
const caps = computed(() => (data.value && data.value.capabilities && data.value.capabilities.features ? data.value.capabilities : store.capabilities))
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

const quickLinks = [
  { to: '/workflow', icon: 'activity', zh: '图形化操作与验证流程', en: 'Graphical operation & verification workflow' },
  { to: '/scan', icon: 'scan', zh: '扫描周围 BLE / BR/EDR 设备并识别', en: 'Scan nearby BLE / BR/EDR devices' },
  { to: '/br', icon: 'br', zh: 'BR/EDR SDP、L2CAP 生命周期与 l2ping', en: 'BR/EDR SDP, L2CAP lifecycle and l2ping' },
  { to: '/ble', icon: 'ble', zh: 'BLE GATT 读取、写入、连接周期与审计', en: 'BLE GATT read, write, cycle and audit' },
  { to: '/capture', icon: 'capture', zh: '分析 .btsnoop HCI 抓包', en: 'Analyze .btsnoop HCI captures' },
  { to: '/runs', icon: 'shield', zh: '查看证据运行记录与报告', en: 'Browse evidence runs and reports' },
  { to: '/jobs', icon: 'jobs', zh: '查看后台任务日志与结果', en: 'Inspect background job logs and results' },
  { to: '/system', icon: 'system', zh: '系统环境、工具链与能力状态', en: 'System, toolchain and capabilities' },
  { to: '/hardware', icon: 'hardware', zh: 'USB 适配器角色与直通指南', en: 'USB adapter roles and passthrough guide' },
]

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
              <span><strong>{{ adapters.length }}</strong> {{ L('个蓝牙适配器', 'adapters') }}</span>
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
        <router-link class="card metric metric-link accent-info" to="/system">
          <span class="metric-icon"><AppIcon name="bluetooth" :size="16" /></span>
          <p class="metric-label">{{ L('蓝牙适配器', 'Bluetooth adapters') }}</p>
          <span class="metric-value">{{ adapters.length }}</span>
          <small>{{ recommended ? L('推荐：', 'Recommended: ') + recommended : L('未检测到可用适配器', 'No adapter detected') }}</small>
        </router-link>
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

      <div class="grid two mb">
        <div class="card card-pad">
          <div class="card-head">
            <div>
              <h2>{{ L('蓝牙适配器', 'Bluetooth adapters') }}</h2>
              <p>{{ L('来自 /adapters 的实时探测结果，每 3 秒刷新', 'Live view from /adapters, refreshed every 3 seconds') }}</p>
            </div>
            <span class="badge" :class="adapters.length ? 'success' : 'warning'">{{ adapters.length }} {{ L('个适配器', 'adapters') }}</span>
          </div>
          <div v-if="adapters.length" class="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>{{ L('适配器', 'Adapter') }}</th>
                  <th>{{ L('地址 / 版本', 'Address / Version') }}</th>
                  <th>USB</th>
                  <th>{{ L('状态', 'State') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="a in adapters" :key="a.id">
                  <td>
                    <span class="table-primary mono iface-name">{{ a.id }}</span>
                    <span class="table-secondary">{{ a.alias || a.name || '—' }}</span>
                    <span v-if="a.transport_mode" class="badge mt-xs" :class="a.transport_mode === 'dual' ? 'info' : 'neutral'">{{ transportModeLabel(a.transport_mode) }}</span>
                    <span v-if="a.detected_role" class="chip ml">{{ detectedRoleLabel(a.detected_role) }}</span>
                  </td>
                  <td>
                    <span class="table-primary mono small">{{ a.address || '—' }}</span>
                    <span class="table-secondary">{{ a.version_name || a.version || '—' }}<template v-if="a.manufacturer_name || a.manufacturer"> · {{ a.manufacturer_name || a.manufacturer }}</template></span>
                  </td>
                  <td class="mono small">{{ a.usb ? `${a.usb.vid}:${a.usb.pid}` : '—' }}<span v-if="a.usb && a.usb.product" class="table-secondary"> {{ a.usb.product }}</span></td>
                  <td>
                    <span class="badge" :class="a.powered ? 'success' : 'danger'">{{ a.powered ? L('已上电', 'Powered') : L('未上电', 'Off') }}</span>
                    <span v-if="a.recommended || a.id === recommended" class="badge info ml">{{ L('推荐', 'Recommended') }}</span>
                    <span v-if="a.busy_by" class="badge warning ml">{{ L('占用中', 'Busy') }}</span>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
          <div v-else class="state-panel bare">
            <div>
              <div class="state-symbol"><AppIcon name="alert" :size="20" /></div>
              <h3>{{ L('未发现蓝牙适配器', 'No Bluetooth adapter found') }}</h3>
              <p>{{ L('请确认宿主机 BlueZ 正常运行、D-Bus 已挂载到容器，并且 USB 蓝牙适配器已直通到容器内。', 'Check that host BlueZ is running, D-Bus is mounted into the container and the USB Bluetooth adapter is passed through.') }}</p>
              <router-link class="button secondary small" to="/hardware">{{ L('查看硬件指南', 'Hardware guide') }}</router-link>
            </div>
          </div>
        </div>

        <div class="card card-pad">
          <div class="card-head">
            <div>
              <h2>{{ L('快速入口', 'Quick actions') }}</h2>
              <p>{{ L('常用测试流程', 'Common test workflows') }}</p>
            </div>
          </div>
          <div class="quick-links">
            <router-link v-for="link in quickLinks" :key="link.to" class="quick-link" :to="link.to">
              <span class="row gap-sm">
                <AppIcon :name="link.icon" :size="15" />
                <span>{{ L(link.zh, link.en) }}</span>
              </span>
              <AppIcon class="quick-arrow" name="chevron-right" :size="15" />
            </router-link>
          </div>
        </div>
      </div>

      <div v-if="store.ignoredInternal && store.ignoredInternal.length" class="notice info mb">
        <span class="notice-mark"><AppIcon name="info" :size="14" /></span>
        <div>
          <strong>{{ L('仅外置 USB Dongle 模式已启用', 'External USB-only mode active') }}</strong>
          <p>{{ L(`已自动忽略 ${store.ignoredInternal.length} 个主机内置/板载蓝牙控制器：`, `Automatically ignored ${store.ignoredInternal.length} onboard controller(s): `) }}<span class="mono">{{ store.ignoredInternal.map((a) => `${a.id}${a.usb ? ` (${a.usb.vid}:${a.usb.pid})` : ''}`).join(', ') }}</span>{{ L('。如需包含内置蓝牙，请在环境变量设置 BT_EXTERNAL_ONLY=false。', '. Set BT_EXTERNAL_ONLY=false to include onboard controllers.') }}</p>
        </div>
      </div>

      <div v-if="sniffers.length" class="notice info mb">
        <span class="notice-mark"><AppIcon name="info" :size="14" /></span>
        <div>
          <strong>{{ L('已检测到独立空口 Sniffer', 'External OTA sniffer detected') }}</strong>
          <p>
            <template v-for="(s, i) in sniffers" :key="s.serial || s.kind || i">
              <span v-if="i"> · </span>
              <span class="mono">{{ s.name || s.product || s.kind }}</span>
              <span v-if="s.vid && s.pid" class="mono"> ({{ s.vid }}:{{ s.pid }})</span>
              <span v-if="s.ports && s.ports.length" class="mono"> — {{ s.ports.join(', ') }}</span>
            </template>
            <span> · {{ tsharkOk ? L('tshark 已就绪', 'tshark ready') : L('tshark 未安装', 'tshark not installed') }}</span>
          </p>
        </div>
      </div>

      <div v-if="caps && featureRows.length" class="card card-pad mb">
        <div class="card-head">
          <div>
            <h2>{{ L('主动硬件检测与功能可用性矩阵', 'Detected Hardware &amp; Feature Availability') }}</h2>
            <p>{{ L(caps.summary_zh || '', caps.summary_en || '') }}</p>
          </div>
          <div class="row gap-sm">
            <span v-if="caps.primary_br" class="chip mono">BR: {{ caps.primary_br }}</span>
            <span v-if="caps.primary_ble" class="chip mono">BLE: {{ caps.primary_ble }}</span>
            <span v-if="caps.fixture_host" class="chip mono">Fixture: {{ caps.fixture_host }}</span>
          </div>
        </div>
        <div class="table-wrap">
          <table>
            <thead>
              <tr>
                <th>{{ L('测试项目 / 功能', 'Test / Feature') }}</th>
                <th>{{ L('类型（是否 DoS）', 'Type (DoS?)') }}</th>
                <th>{{ L('传输层', 'Transport') }}</th>
                <th>{{ L('可用性', 'Availability') }}</th>
                <th>{{ L('推荐适配器 / 说明', 'Adapter / Notes') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="f in featureRows" :key="f.id">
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
              </tr>
            </tbody>
          </table>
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
