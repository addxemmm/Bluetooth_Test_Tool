<script setup>
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api } from '../api.js'
import { L } from '../i18n.js'
import { toast, toastError } from '../toast.js'
import { store, defaultAdapterId, getAdapter, refreshLive, copyText, featureCapability } from '../store.js'
import { fmtTime } from '../format.js'
import AdapterSelect from '../components/AdapterSelect.vue'
import AppIcon from '../components/AppIcon.vue'

const route = useRoute()
const router = useRouter()

const DEFAULT_STATUS = {
  running: false,
  preset: 'standard',
  adapter: '',
  address: '',
  name: 'BTFixture',
  service_uuid: '9fbb0001-6284-4e2e-9c8e-3b7a2d546f10',
  characteristic_uuid: '9fbb0002-6284-4e2e-9c8e-3b7a2d546f10',
  probe_uuid: '00002a00-0000-1000-8000-00805f9b34fb',
  started_at: null,
  stopped_at: null,
  writes: 0,
  last_seq: 0,
  last_payload_hex: '',
  last_write_at: null,
  error: '',
}

const adapter = ref('')
const name = ref('BTFixture')
const status = ref({ ...DEFAULT_STATUS })
const log = ref('')
const logEl = ref(null)
const starting = ref(false)
const stopping = ref(false)
const error = ref('')
let statusTimer = null
let logTimer = null
let pollBusy = false

const running = computed(() => Boolean(status.value && status.value.running))
const busy = computed(() => starting.value || stopping.value)
const nameError = computed(() => {
  const v = String(name.value || '')
  if (!v.trim()) return L('Fixture 名称不能为空', 'Fixture name is required')
  const bytes = new TextEncoder().encode(v)
  if (bytes.length > 20) return L('名称最多 20 字节（UTF-8）', 'Name must be at most 20 bytes (UTF-8)')
  if (!/^[\x20-\x7e]+$/.test(v)) return L('名称需为可打印 ASCII 字符', 'Name must contain printable ASCII characters')
  return ''
})
const adapterError = computed(() => (!adapter.value ? L('请选择承载 Fixture 的蓝牙适配器', 'Select the adapter that will host the fixture') : ''))
const formValid = computed(() => !nameError.value && !adapterError.value)
const nameLength = computed(() => new TextEncoder().encode(String(name.value || '')).length)

function preferredAdapter() {
  const fromQuery = route.query.adapter ? String(route.query.adapter) : ''
  if (fromQuery) return fromQuery
  const list = store.adapters || []
  // Prefer the Zephyr HCI nRF52840 when present; it is a BLE-only controller
  // and is normally not the dual-mode primary test adapter.
  const zephyr = list.find((a) => a && !a.busy_by && a.usb && String(a.usb.vid || '').toLowerCase() === '2fe3')
  if (zephyr) return zephyr.id
  return defaultAdapterId()
}

async function refreshStatus() {
  try {
    const res = await api.fixtureStatus()
    if (res && typeof res === 'object') {
      status.value = { ...DEFAULT_STATUS, ...res }
      if (status.value.running) {
        adapter.value = status.value.adapter || adapter.value
        name.value = status.value.name || name.value
      }
    }
  } catch (_) {
    // Keep the last known state; connection state is shown globally.
  }
}

async function refreshLog() {
  try {
    const res = await api.fixtureLog()
    if (res && typeof res === 'object') {
      const prev = log.value
      log.value = res.chunk || ''
      if (res.status && typeof res.status === 'object') {
        status.value = { ...DEFAULT_STATUS, ...res.status }
      }
      if (log.value !== prev) {
        await nextTick()
        if (logEl.value) logEl.value.scrollTop = logEl.value.scrollHeight
      }
    }
  } catch (_) { /* keep previous log */ }
}

async function poll() {
  if (pollBusy) return
  pollBusy = true
  try {
    await refreshStatus()
    await refreshLog()
  } finally {
    pollBusy = false
  }
}

async function start() {
  error.value = ''
  if (!formValid.value) {
    error.value = nameError.value || adapterError.value
    return
  }
  starting.value = true
  try {
    const res = await api.startFixture({ adapter: adapter.value, name: name.value.trim() })
    status.value = { ...DEFAULT_STATUS, ...(res || {}) }
    await refreshLog()
    await refreshLive()
    toast(L('BLE Fixture 已启动', 'BLE fixture started'))
  } catch (err) {
    error.value = err.message || String(err)
    toastError(err)
    await refreshStatus()
  } finally {
    starting.value = false
  }
}

async function stop() {
  stopping.value = true
  error.value = ''
  try {
    const res = await api.stopFixture()
    status.value = { ...DEFAULT_STATUS, ...(res || {}) }
    await refreshLog()
    await refreshLive()
    toast(L('BLE Fixture 已停止', 'BLE fixture stopped'), 'info')
  } catch (err) {
    error.value = err.message || String(err)
    toastError(err)
  } finally {
    stopping.value = false
  }
}

async function copy(value, label) {
  if (!value) return
  await copyText(value, L(`已复制 ${label}`, `Copied ${label}`))
}

function freeTestAdapter() {
  const fixtureAdapter = status.value.adapter || adapter.value
  const rec = getAdapter(store.recommendedAdapter)
  if (rec && rec.id !== fixtureAdapter && !rec.busy_by) return rec.id
  const free = (store.adapters || []).find((a) => a && a.id !== fixtureAdapter && !a.busy_by && a.powered) ||
    (store.adapters || []).find((a) => a && a.id !== fixtureAdapter && !a.busy_by)
  return (free && free.id) || ''
}

function goBle(caseName) {
  if (!status.value.address) return
  const query = { target: status.value.address, case: caseName }
  const primary = freeTestAdapter()
  if (primary) query.adapter = primary
  router.push({ path: '/ble', query })
}

 watch(
   () => store.adapters,
   () => {
     if (!adapter.value) adapter.value = preferredAdapter()
   },
   { deep: true },
 )

 onMounted(async () => {
  await refreshLive()
  await refreshStatus()
  if (status.value.running && status.value.adapter) adapter.value = status.value.adapter
  if (!adapter.value) adapter.value = preferredAdapter()
  await refreshLog()
  statusTimer = setInterval(() => {
    if (!document.hidden) poll()
  }, 1200)
  logTimer = setInterval(() => {
    if (!document.hidden) refreshLog()
  }, 1000)
})

onUnmounted(() => {
  if (statusTimer) clearInterval(statusTimer)
  if (logTimer) clearInterval(logTimer)
})
</script>

<template>
  <section>
    <header class="page-header">
      <div>
        <p class="eyebrow">{{ L('内置 BLE 测试外设', 'Built-in BLE Test Peripheral') }}</p>
        <h1>{{ L('BLE Fixture 模式', 'BLE Fixture Mode') }}</h1>
        <p>{{ L('在空闲的 BLE 适配器上启动固定 GATT Fixture：暴露测试服务、写入/回读特征与探针特征，供另一只适配器运行全部 BLE 正例测试。Fixture 占用所选适配器，期间该适配器不可用于扫描或其他测试。', 'Start a fixed GATT fixture on an idle BLE adapter: it exposes the test service, write/readback characteristic and probe characteristic so another adapter can run all positive BLE tests. The fixture leases the selected adapter; scans and other tests cannot use it while running.') }}</p>
      </div>
    </header>

    <div class="notice warning mb">
      <span class="notice-mark"><AppIcon name="alert" :size="14" /></span>
      <div>
        <strong>{{ L('仅限授权测试', 'Authorized testing only') }}</strong>
        <p>{{ L('Fixture 会持续对外广播可连接 BLE 外设。仅用于自有或已获授权的测试环境；不要在生产环境中长期开启，也不要对未授权的目标使用写入测试。', 'The fixture continuously advertises a connectable BLE peripheral. Use only in owned or authorized test environments; do not leave it enabled in production or write-test unauthorized targets.') }}</p>
      </div>
    </div>

    <div v-if="featureCapability('ble-fixture-loopback') && featureCapability('ble-fixture-loopback').status === 'degraded'" class="notice info mb">
      <span class="notice-mark"><AppIcon name="info" :size="14" /></span>
      <div>
        <strong>{{ L('单卡运行提示', 'Single-adapter note') }}</strong>
        <p>{{ L(featureCapability('ble-fixture-loopback').reason_zh, featureCapability('ble-fixture-loopback').reason_en) }}</p>
      </div>
    </div>

    <div class="grid two wide-left">
      <div class="card card-pad">
        <div class="card-head">
          <div>
            <h2>{{ L('Fixture 控制', 'Fixture control') }}</h2>
            <p>{{ L('固定服务 9fbb0001…、命令特征 9fbb0002…、探针特征 2a00', 'Fixed service 9fbb0001…, command characteristic 9fbb0002…, probe 2a00') }}</p>
          </div>
          <span class="badge" :class="running ? 'success' : 'neutral'">
            {{ running ? L('运行中', 'Running') : L('未运行', 'Stopped') }}
          </span>
        </div>

        <div class="form-grid">
          <div class="field">
            <span>{{ L('承载 Fixture 的适配器', 'Adapter hosting the fixture') }}<i class="req">*</i></span>
            <AdapterSelect v-model="adapter" require-transport="peripheral" :disabled="running || busy" />
            <small v-if="adapterError" class="field-error">{{ adapterError }}</small>
            <small v-else>{{ L('建议选择 nRF52840（Zephyr hci_usb，仅 BLE）承载 Fixture，把双模适配器留给主动测试。', 'Prefer the nRF52840 (Zephyr hci_usb, BLE-only) for the fixture so dual-mode dongles stay free for active testing.') }}</small>
          </div>
          <div class="field">
            <span>{{ L('广播名称', 'Advertising name') }}<i class="req">*</i></span>
            <input
              v-model="name"
              type="text"
              class="mono"
              :class="{ invalid: !!nameError }"
              maxlength="20"
              :disabled="running || busy"
              autocomplete="off"
              spellcheck="false"
            >
            <small v-if="nameError" class="field-error">{{ nameError }}</small>
            <small v-else>{{ L(`最多 20 字节（当前 ${nameLength} 字节），仅可打印 ASCII`, `Up to 20 bytes (currently ${nameLength}), printable ASCII only`) }}</small>
          </div>

          <div class="field full">
            <div class="notice info">
              <span class="notice-mark"><AppIcon name="info" :size="14" /></span>
              <div>
                <strong>{{ L('Fixture 占用规则', 'Fixture lease') }}</strong>
                <p>{{ L('启动后该适配器会被 Fixture 独占，不能同时执行扫描或其它测试；其它适配器不受影响。停止 Fixture 后适配器立即释放。', 'Once running, the adapter is leased to the fixture and cannot run scans or other tests concurrently; other adapters remain available. Stopping the fixture releases it immediately.') }}</p>
              </div>
            </div>
          </div>
        </div>

        <div class="notice info mt">
          <span class="notice-mark"><AppIcon name="info" :size="14" /></span>
          <div>
            <strong>{{ L('排障提示：主测适配器发现不了 BTFixture', 'Troubleshooting: primary adapter cannot discover BTFixture') }}</strong>
            <p>{{ L('若主测适配器扫描不到 Fixture 广播，请确认 nRF52840 的 Zephyr ', 'If the primary adapter cannot discover the fixture broadcast, check that the nRF52840 Zephyr ') }}<code>hci_usb</code>{{ L(' 固件使用 ', ' firmware uses ') }}<code>CONFIG_CLOCK_CONTROL_NRF_K32SRC_RC=y</code>{{ L('（适用于未焊接外部 32.768 kHz 晶振的第三方红板，改用内部 RC 时钟），并用 20–50 cm 的 USB 2.0 延长线把适配器分开放置。', ' (for 3rd-party red boards without an external 32.768 kHz crystal, using the internal RC clock), and separate adapters with a 20–50 cm USB 2.0 extension cable.') }}</p>
          </div>
        </div>

        <div v-if="error" class="error-panel mt">
          <strong>{{ L('Fixture 操作失败', 'Fixture operation failed') }}</strong>
          <p>{{ error }}</p>
        </div>
        <div v-else-if="status.error && !running" class="error-panel mt">
          <strong>{{ L('上次 Fixture 错误', 'Last fixture error') }}</strong>
          <p>{{ status.error }}</p>
        </div>

        <div class="form-actions">
          <button
            v-if="!running"
            class="button primary"
            type="button"
            :disabled="busy || !formValid"
            @click="start"
          >
            <AppIcon :name="starting ? 'spinner' : 'play'" :size="15" />
            {{ starting ? L('正在启动...', 'Starting...') : L('启动 Fixture', 'Start fixture') }}
          </button>
          <button
            v-else
            class="button danger"
            type="button"
            :disabled="busy"
            @click="stop"
          >
            <AppIcon :name="stopping ? 'spinner' : 'stop'" :size="15" />
            {{ stopping ? L('正在停止...', 'Stopping...') : L('停止 Fixture', 'Stop fixture') }}
          </button>
        </div>

        <div v-if="running || status.address || status.writes" class="mt">
          <div class="card-head">
            <div>
              <h2>{{ L('当前 Fixture 状态', 'Current fixture state') }}</h2>
              <p>{{ L('另一只主测适配器连接以下地址与 UUID 即可运行 BLE 正例。', 'Use another primary adapter to connect to this address and UUIDs for positive BLE tests.') }}</p>
            </div>
            <span class="badge" :class="running ? 'success' : 'warning'">{{ running ? L('广播中', 'Advertising') : L('已停止', 'Stopped') }}</span>
          </div>
          <dl class="kv">
            <div class="kv-row">
              <dt>{{ L('目标地址', 'Target address') }}</dt>
              <dd class="mono">
                {{ status.address || '—' }}
                <button v-if="status.address" class="icon-button tiny" type="button" :aria-label="L('复制目标地址', 'Copy target address')" :title="L('复制目标地址', 'Copy target address')" @click="copy(status.address, L('目标地址', 'target address'))">
                  <AppIcon name="copy" :size="13" />
                </button>
              </dd>
            </div>
            <div class="kv-row"><dt>{{ L('承载适配器', 'Host adapter') }}</dt><dd class="mono">{{ status.adapter || '—' }}</dd></div>
            <div class="kv-row"><dt>{{ L('广播名称', 'Advertising name') }}</dt><dd class="mono">{{ status.name || '—' }}</dd></div>
            <div class="kv-row"><dt>{{ L('测试服务 UUID', 'Service UUID') }}</dt><dd class="mono">{{ status.service_uuid }}</dd></div>
            <div class="kv-row"><dt>{{ L('写入/回读特征', 'Write/readback char') }}</dt><dd class="mono">{{ status.characteristic_uuid }}</dd></div>
            <div class="kv-row"><dt>{{ L('探针特征', 'Probe characteristic') }}</dt><dd class="mono">{{ status.probe_uuid }}</dd></div>
            <div class="kv-row"><dt>{{ L('启动时间', 'Started at') }}</dt><dd>{{ fmtTime(status.started_at) }}</dd></div>
            <div class="kv-row"><dt>{{ L('已接收写入', 'Writes received') }}</dt><dd>{{ status.writes }}<span v-if="status.writes"> · {{ L('末次序号', 'last seq') }} {{ status.last_seq }}</span></dd></div>
            <div class="kv-row" v-if="status.last_payload_hex"><dt>{{ L('末次写入载荷', 'Last payload') }}</dt><dd class="mono">{{ status.last_payload_hex }}</dd></div>
            <div class="kv-row" v-if="status.last_write_at"><dt>{{ L('末次写入时间', 'Last write at') }}</dt><dd>{{ fmtTime(status.last_write_at) }}</dd></div>
          </dl>

          <div class="form-actions">
            <button v-if="running && status.address" class="button secondary" type="button" @click="goBle('ble-write-command')">
              <AppIcon name="ble" :size="15" />
              {{ L('去运行 ble-write-command', 'Run ble-write-command') }}
            </button>
            <button v-if="running && status.address" class="button secondary" type="button" @click="goBle('gatt-audit')">
              <AppIcon name="shield" :size="15" />
              {{ L('去运行 GATT 审计', 'Run GATT audit') }}
            </button>
            <button v-if="running && status.address" class="button secondary" type="button" @click="goBle('ble-read')">
              <AppIcon name="ble" :size="15" />
              {{ L('去运行 BLE 读取', 'Run BLE read') }}
            </button>
            <router-link
              v-if="running && status.address && (store.sniffers || []).length > 0"
              class="button secondary"
              :to="{ path: '/capture', query: { tab: 'ota', target: status.address, addr_type: 'public', label: status.name || 'BTFixture' } }"
            >
              <AppIcon name="radio" :size="15" />
              {{ L('空口抓 Fixture 报文', 'Sniff Fixture OTA') }}
            </router-link>
          </div>
          <p v-if="running && status.address" class="field-hint">
            {{ L('跳转后请确认“蓝牙适配器”选择的是另一只适配器，而不是被 Fixture 占用的适配器。', 'After navigating, make sure the Bluetooth adapter is the other adapter, not the one leased by the fixture.') }}
          </p>
        </div>
      </div>

      <div class="stack">
        <div class="card card-pad">
          <div class="card-head">
            <div>
              <h2>{{ L('Fixture 实时日志', 'Fixture live log') }}</h2>
              <p>{{ L('展示启动、注册、写入统计与错误；约每 1 秒刷新。', 'Shows startup, registration, write stats and errors; refreshes about every second.') }}</p>
            </div>
          </div>
          <pre ref="logEl" class="terminal" aria-live="polite">{{ log || L('尚无 Fixture 日志。启动 Fixture 后会在这里显示 BlueZ GATT/广播状态与写入记录。', 'No fixture log yet. Start the fixture to see BlueZ GATT/advertising status and write events here.') }}</pre>
        </div>

        <div class="notice info">
          <span class="notice-mark"><AppIcon name="info" :size="14" /></span>
          <div>
            <strong>{{ L('自动发起的 BLE 正例流程', 'Positive BLE workflow') }}</strong>
            <p>{{ L('Fixture 启动后，用另一只适配器在“BLE 低功耗蓝牙测试”页选择该目标地址：GATT 审计、特征读取、通用写入、连接周期与 ble-write-command 都可以直接运行。', 'Once the fixture is running, pick its target address on the BLE Tests page with the other adapter: GATT audit, characteristic read, generic write, connection cycle and ble-write-command can run directly.') }}</p>
          </div>
        </div>
      </div>
    </div>
  </section>
</template>
