<script setup>
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { api } from '../api.js'
import { L } from '../i18n.js'
import { toast, toastError } from '../toast.js'
import { store, defaultAdapterId, refreshLive, cachedCharacteristics, featureCapability, adapterSupports, getAdapter } from '../store.js'
import { MAC_RE, CHARACTERISTIC_RE, testCategoryClass, statusLabel, statusClass } from '../format.js'
import AdapterSelect from '../components/AdapterSelect.vue'
import TargetQuickPick from '../components/TargetQuickPick.vue'
import JobTerminal from '../components/JobTerminal.vue'
import TestResultPanel from '../components/TestResultPanel.vue'
import AppIcon from '../components/AppIcon.vue'

const route = useRoute()

const BLE_KINDS = new Set(['ble-read', 'ble-write', 'ble-cycle', 'ble-write-command', 'gatt-audit'])

const scenarios = [
  {
    id: 'ble-read',
    icon: 'ble',
    code: 'LE-01 · ble-read',
    category: 'dos-load',
    isDos: true,
    typeZh: '有界 DoS · 读取负载压测',
    typeEn: 'Bounded DoS · Read Load',
    zh: 'GATT 特征读取负载',
    en: 'GATT characteristic read load',
    descZh: '按设定速率重复读取目标 GATT 特征，观察 BLE 协议栈与外设在高频读请求下的响应退化。',
    descEn: 'Repeatedly read a confirmed GATT characteristic at a bounded rate to observe BLE stack responsiveness.',
  },
  {
    id: 'ble-write',
    icon: 'save',
    code: 'LE-04 · ble-write',
    category: 'write-stress',
    isDos: true,
    typeZh: '有界写入压测 / 健壮性测试',
    typeEn: 'Bounded Write Stress',
    zh: '通用 GATT 有界写入',
    en: 'Generic bounded GATT write',
    descZh: '向选定特征连续发送固定十六进制载荷（有响应/无响应写），测试写通道抗压与状态处理；需确认。',
    descEn: 'Send a fixed payload repeatedly to a chosen characteristic with or without response; confirmation required.',
  },
  {
    id: 'ble-cycle',
    icon: 'refresh',
    code: 'LE-02 · ble-cycle',
    category: 'lifecycle-stress',
    isDos: true,
    typeZh: '有界 DoS · 连接耗尽压测',
    typeEn: 'Bounded DoS · Connection Churn',
    zh: 'LE 连接生命周期',
    en: 'LE connection lifecycle',
    descZh: '循环建立、保持与断开 LE 连接，验证外设重广播与连接槽位回收是否泄漏或卡死。',
    descEn: 'Sequentially connect, hold and disconnect LE links to check re-advertising and connection-slot cleanup.',
  },
  {
    id: 'ble-write-command',
    icon: 'terminal',
    code: 'LE-03 · ble-write-command',
    category: 'dos-load',
    isDos: true,
    typeZh: '有界 DoS · 无响应写洪泛压测',
    typeEn: 'Bounded DoS · Write-Command Flood',
    zh: '专用 Fixture 无响应写入',
    en: 'Dedicated fixture write-without-response',
    descZh: '仅用于固定测试 Fixture（如内置 nRF52840 Fixture）：高速发送 BTDS+序号无响应写并用探针检测通信退化。',
    descEn: 'Fixed test fixture only: high-rate BTDS+seq write-without-response with same-link health probes.',
  },
  {
    id: 'gatt-audit',
    icon: 'shield',
    code: 'LE-05 · gatt-audit',
    category: 'security-audit',
    isDos: false,
    typeZh: '只读安全审计（非 DoS）',
    typeEn: 'Read-Only Audit (Non-DoS)',
    zh: 'GATT 安全审计',
    en: 'GATT security audit',
    descZh: '非压测：不配对枚举 GATT 服务并对可读特征做限次只读审计，排查未授权敏感数据暴露。',
    descEn: 'Non-DoS: enumerate GATT services without pairing and run bounded read-only audits on readable characteristics.',
  },
]

const adapter = ref('')
const target = ref(String(route.query.target || (store.target && store.target.address) || ''))
const scenario = ref(BLE_KINDS.has(String(route.query.case || '')) ? String(route.query.case) : 'ble-read')
const starting = ref(false)
const error = ref('')
const jobId = ref('')
const initialJob = ref(null)
const currentJob = ref(null)
const fixture = ref(null)
let fixtureLookupTimer = null
let fixtureLookupFor = ''

const fixtureRunning = computed(() => Boolean(fixture.value && fixture.value.running))
const fixtureTarget = computed(() => (
  fixtureRunning.value &&
  fixture.value.address &&
  String(fixture.value.address).trim().toUpperCase() === target.value.trim().toUpperCase()
))

const form = reactive({
  // ble-read
  readCharacteristic: '',
  readRate: 10,
  readDuration: 10,
  readMaxOps: 200,
  // ble-write
  writeCharacteristic: '',
  writePayload: '0102',
  writeMode: 'without',
  writeRate: 5,
  writeDuration: 5,
  writeMaxOps: 25,
  writeConfirm: false,
  // ble-cycle
  cycleCycles: 5,
  cycleHold: 2,
  cycleGap: 3,
  // ble-write-command
  cmdRate: 100,
  cmdDuration: 10,
  cmdMaxOps: 1000,
  cmdBaseline: 5,
  cmdRecovery: 10,
  cmdConfirm: false,
  // gatt-audit
  auditMaxReads: 64,
})

const activeScenario = computed(() => scenarios.find((s) => s.id === scenario.value) || scenarios[0])
const activeCap = computed(() => featureCapability(scenario.value))
const running = computed(() => Boolean(currentJob.value && currentJob.value.status === 'running'))
const finished = computed(() => Boolean(currentJob.value && currentJob.value.status !== 'running'))
const result = computed(() => (currentJob.value && currentJob.value.result) || null)

const characteristics = computed(() => cachedCharacteristics(target.value.trim()))

const targetError = computed(() => {
  const v = target.value.trim()
  if (!v) return L('请填写目标设备 MAC 地址', 'Target device MAC address is required')
  return MAC_RE.test(v) ? '' : L('目标地址格式应为 aa:bb:cc:dd:ee:ff', 'Target must look like aa:bb:cc:dd:ee:ff')
})

function charError(value, label) {
  const v = String(value || '').trim()
  if (!v) return L(`${label}不能为空（UUID 或 0x句柄）`, `${label} is required (UUID or 0xHANDLE)`)
  if (!CHARACTERISTIC_RE.test(v)) return L('需为 16/128 位 UUID 或 0x 句柄（如 0x0010）', 'Must be a 16/128-bit UUID or 0xHANDLE (e.g. 0x0010)')
  return ''
}

const payloadBytes = computed(() => {
  const v = String(form.writePayload || '').trim()
  return /^([0-9a-fA-F]{2})+$/.test(v) ? v.length / 2 : NaN
})

const errors = computed(() => {
  const e = {}
  const num = (v) => (v === '' || v == null ? NaN : Number(v))
  const integer = (v) => Number.isInteger(num(v))
  if (!adapter.value) {
    e.adapter = L('请选择蓝牙适配器', 'Select a Bluetooth adapter')
  } else {
    const ad = getAdapter(adapter.value)
    if (ad && !adapterSupports(ad, 'le')) {
      e.adapter = L(`适配器 ${ad.id} 不支持 BLE（请切换双模或 BLE 适配器）`, `Adapter ${ad.id} does not support BLE`)
    }
  }
  if (targetError.value) e.target = targetError.value

  if (scenario.value === 'ble-read') {
    const ce = charError(form.readCharacteristic, L('特征', 'Characteristic'))
    if (ce) e.characteristic = ce
    const rate = num(form.readRate)
    if (!Number.isFinite(rate) || rate < 0.1 || rate > 20) e.rate = L('速率需在 0.1-20 次/秒之间', 'Rate must be between 0.1 and 20 ops/s')
    const dur = num(form.readDuration)
    if (!Number.isFinite(dur) || dur < 1 || dur > 60) e.duration = L('持续时间需在 1-60 秒之间', 'Duration must be between 1 and 60 seconds')
    if (!integer(form.readMaxOps) || form.readMaxOps < 1 || form.readMaxOps > 400) e.max_ops = L('最大操作数需为 1-400 的整数', 'Max ops must be an integer between 1 and 400')
  } else if (scenario.value === 'ble-write') {
    const ce = charError(form.writeCharacteristic, L('特征', 'Characteristic'))
    if (ce) e.characteristic = ce
    const pv = String(form.writePayload || '').trim()
    if (!pv) e.payload_hex = L('请填写写入载荷（十六进制）', 'Payload hex is required')
    else if (!/^([0-9a-fA-F]{2})+$/.test(pv)) e.payload_hex = L('载荷需为非空偶数长度十六进制字符串（如 0102）', 'Payload must be a non-empty even-length hex string (e.g. 0102)')
    else if (pv.length / 2 > 512) e.payload_hex = L('载荷最多 512 字节', 'Payload must be at most 512 bytes')
    const rate = num(form.writeRate)
    if (!Number.isFinite(rate) || rate < 0.1 || rate > 100) e.rate = L('速率需在 0.1-100 次/秒之间', 'Rate must be between 0.1 and 100 ops/s')
    const dur = num(form.writeDuration)
    if (!Number.isFinite(dur) || dur < 1 || dur > 30) e.duration = L('持续时间需在 1-30 秒之间', 'Duration must be between 1 and 30 seconds')
    if (!integer(form.writeMaxOps) || form.writeMaxOps < 1 || form.writeMaxOps > 1000) e.max_ops = L('最大操作数需为 1-1000 的整数', 'Max ops must be an integer between 1 and 1000')
    if (!form.writeConfirm) e.confirm = L('必须勾选写入确认后才能启动', 'Explicit write confirmation is required')
  } else if (scenario.value === 'ble-cycle') {
    if (!integer(form.cycleCycles) || form.cycleCycles < 1 || form.cycleCycles > 10) e.cycles = L('循环次数需为 1-10 的整数', 'Cycles must be an integer between 1 and 10')
    const hold = num(form.cycleHold)
    if (!Number.isFinite(hold) || hold < 1 || hold > 5) e.hold = L('保持时间需在 1-5 秒之间', 'Hold must be between 1 and 5 seconds')
    const gap = num(form.cycleGap)
    if (!Number.isFinite(gap) || gap < 3 || gap > 30) e.gap = L('间隔需在 3-30 秒之间', 'Gap must be between 3 and 30 seconds')
  } else if (scenario.value === 'ble-write-command') {
    const rate = num(form.cmdRate)
    if (!Number.isFinite(rate) || rate < 0.1 || rate > 100) e.rate = L('速率需在 0.1-100 次/秒之间', 'Rate must be between 0.1 and 100 ops/s')
    const dur = num(form.cmdDuration)
    if (!Number.isFinite(dur) || dur < 1 || dur > 10) e.duration = L('持续时间需在 1-10 秒之间', 'Duration must be between 1 and 10 seconds')
    if (!integer(form.cmdMaxOps) || form.cmdMaxOps < 1 || form.cmdMaxOps > 1000) e.max_ops = L('最大操作数需为 1-1000 的整数', 'Max ops must be an integer between 1 and 1000')
    const baseline = num(form.cmdBaseline)
    if (!Number.isFinite(baseline) || baseline < 0 || baseline > 60) e.baseline = L('基线探测需在 0-60 秒之间', 'Baseline must be between 0 and 60 seconds')
    const recovery = num(form.cmdRecovery)
    if (!Number.isFinite(recovery) || recovery < 0 || recovery > 120) e.recovery = L('恢复探测需在 0-120 秒之间', 'Recovery must be between 0 and 120 seconds')
    if (!form.cmdConfirm) e.confirm_fixture = L('必须勾选 Fixture 确认后才能启动', 'Explicit fixture confirmation is required')
  } else if (scenario.value === 'gatt-audit') {
    if (!integer(form.auditMaxReads) || form.auditMaxReads < 1 || form.auditMaxReads > 128) e.max_reads = L('最大读取次数需为 1-128 的整数', 'Max reads must be an integer between 1 and 128')
  }
  return e
})
const errorList = computed(() => Object.values(errors.value))
const formValid = computed(() => errorList.value.length === 0)

watch(
  () => store.adapters,
  () => {
    if (!adapter.value) adapter.value = defaultAdapterId('le')
  },
  { deep: true },
)

function pickAdapter() {
  if (route.query.adapter) adapter.value = String(route.query.adapter)
  if (!adapter.value) adapter.value = defaultAdapterId('le')
}

function applyRouteQuery() {
  const wantedScenario = String(route.query.case || '')
  if (BLE_KINDS.has(wantedScenario) && wantedScenario !== scenario.value) {
    scenario.value = wantedScenario
  }
  if (route.query.target) {
    target.value = String(route.query.target)
  }
  if (route.query.adapter) {
    adapter.value = String(route.query.adapter)
  }
}

async function loadFixtureStatus() {
  try {
    const res = await api.fixtureStatus()
    fixture.value = res && typeof res === 'object' ? res : null
    applyFixturePrefill()
  } catch (_) {
    fixture.value = null
  }
}

function applyFixturePrefill() {
  if (!fixtureTarget.value) return
  const characteristic = fixture.value.characteristic_uuid
  if (!characteristic) return
  if (scenario.value === 'ble-read' && !form.readCharacteristic) {
    form.readCharacteristic = characteristic
  }
  if (scenario.value === 'ble-write' && !form.writeCharacteristic) {
    form.writeCharacteristic = characteristic
  }
}

function scheduleFixtureLookup() {
  const normalized = target.value.trim().toUpperCase()
  if (!/^([0-9A-F]{2}:){5}[0-9A-F]{2}$/.test(normalized)) return
  if (fixtureLookupFor === normalized) return
  fixtureLookupFor = normalized
  if (fixtureLookupTimer) clearTimeout(fixtureLookupTimer)
  fixtureLookupTimer = setTimeout(() => {
    fixtureLookupTimer = null
    loadFixtureStatus()
  }, 250)
}

function buildBody() {
  const base = { adapter: adapter.value, target: target.value.trim().toLowerCase() }
  if (scenario.value === 'ble-read') {
    return {
      ...base,
      characteristic: form.readCharacteristic.trim(),
      rate: Number(form.readRate),
      duration: Number(form.readDuration),
      max_ops: Number(form.readMaxOps),
    }
  }
  if (scenario.value === 'ble-write') {
    return {
      ...base,
      characteristic: form.writeCharacteristic.trim(),
      payload_hex: String(form.writePayload || '').trim().toLowerCase(),
      mode: form.writeMode === 'with' ? 'with' : 'without',
      rate: Number(form.writeRate),
      duration: Number(form.writeDuration),
      max_ops: Number(form.writeMaxOps),
      confirm: !!form.writeConfirm,
    }
  }
  if (scenario.value === 'ble-cycle') {
    return {
      ...base,
      cycles: Number(form.cycleCycles),
      hold: Number(form.cycleHold),
      gap: Number(form.cycleGap),
    }
  }
  if (scenario.value === 'ble-write-command') {
    return {
      ...base,
      rate: Number(form.cmdRate),
      duration: Number(form.cmdDuration),
      max_ops: Number(form.cmdMaxOps),
      baseline: Number(form.cmdBaseline),
      recovery: Number(form.cmdRecovery),
      confirm_fixture: !!form.cmdConfirm,
    }
  }
  return { ...base, max_reads: Number(form.auditMaxReads) }
}

async function start() {
  if (!formValid.value) {
    error.value = errorList.value[0] || L('请检查测试参数', 'Check the test parameters')
    return
  }
  if (starting.value || running.value) return
  starting.value = true
  error.value = ''
  try {
    const res = await api.startTest(scenario.value, buildBody())
    const job = res && res.job ? res.job : res
    if (!job || !job.id) throw new Error(L('后端未返回任务信息', 'Backend did not return a job'))
    initialJob.value = job
    currentJob.value = job
    jobId.value = job.id
    toast(L('BLE 测试任务已启动', 'BLE test job started'), 'info')
  } catch (err) {
    error.value = err.message || String(err)
    toastError(err)
  } finally {
    starting.value = false
  }
}

function onFinished(job) {
  currentJob.value = job
  refreshLive()
  if (job && job.status === 'failed') {
    toast(L('测试失败：', 'Test failed: ') + (job.error || L('请查看日志', 'see logs')), 'error')
  } else if (job && job.status === 'succeeded') {
    toast(L('BLE 测试完成', 'BLE test finished'))
  }
}

async function resumeRunning() {
  try {
    const res = await api.jobs()
    const list = (res && res.jobs) || []
    const found = list.find((j) => j && j.status === 'running' && BLE_KINDS.has(j.kind))
    if (found) {
      scenario.value = found.kind
      initialJob.value = found
      currentJob.value = found
      jobId.value = found.id
    }
  } catch (_) { /* no jobs yet */ }
}

watch(
  () => route.query,
  () => {
    if (running.value) return
    applyRouteQuery()
    applyFixturePrefill()
    if (fixtureTarget.value) loadFixtureStatus()
  },
  { deep: true },
)

watch(
  () => [scenario.value, target.value],
  () => {
    applyFixturePrefill()
    scheduleFixtureLookup()
  },
)

onMounted(async () => {
  pickAdapter()
  if (store.target && store.target.address && !target.value) target.value = store.target.address
  applyFixturePrefill()
  await Promise.all([loadFixtureStatus(), resumeRunning()])
  applyFixturePrefill()
})

onUnmounted(() => {
  if (fixtureLookupTimer) clearTimeout(fixtureLookupTimer)
})
</script>

<template>
  <section>
    <header class="page-header">
      <div>
        <p class="eyebrow">{{ L('BLE 低功耗蓝牙有界测试', 'Bounded BLE Tests') }}</p>
        <h1>{{ L('BLE 低功耗蓝牙测试', 'BLE Tests') }}</h1>
        <p>{{ L('在已授权的 BLE 设备上执行有界 GATT 读取、写入、连接周期、专用 Fixture 无响应写入与 GATT 安全审计。写入类场景需显式勾选确认，且每次运行都会留存证据与报告。', 'Run bounded GATT reads, writes, connection cycles, dedicated-fixture write-without-response loads and GATT security audits on authorized BLE devices. Write scenarios require explicit confirmation, and every run keeps evidence and a report.') }}</p>
      </div>
    </header>

    <div class="notice warning mb">
      <span class="notice-mark"><AppIcon name="alert" :size="14" /></span>
      <div>
        <strong>{{ L('仅限授权测试', 'Authorized testing only') }}</strong>
        <p>{{ L('这些场景会连接并向目标 BLE 设备发送 GATT 请求；写入场景可能修改设备状态。仅对已获授权的设备使用，同一适配器同一时间只能运行一个任务。', 'These scenarios connect to the BLE target and send GATT requests; write scenarios may change device state. Use only on authorized devices; one adapter runs one job at a time.') }}</p>
      </div>
    </div>

    <div class="card card-pad mb">
      <div class="card-head">
        <div>
          <h2>{{ L('选择测试场景', 'Choose a scenario') }}</h2>
          <p>{{ L('所有场景均有上限并由后端再次校验；写入与 Fixture 场景需要显式确认。', 'All scenarios are bounded and re-validated by the backend; write and fixture scenarios require explicit confirmation.') }}</p>
        </div>
      </div>
      <div class="choice-card-grid">
        <button
          v-for="s in scenarios"
          :key="s.id"
          class="choice-card"
          :class="{ active: scenario === s.id }"
          type="button"
          :disabled="running"
          @click="scenario = s.id"
        >
          <span class="row gap-sm">
            <span class="badge" :class="testCategoryClass(s.category, s.isDos)">{{ L(s.typeZh, s.typeEn) }}</span>
            <span v-if="featureCapability(s.id)" class="badge" :class="statusClass(featureCapability(s.id).status)">{{ statusLabel(featureCapability(s.id).status) }}</span>
          </span>
          <strong>{{ L(s.zh, s.en) }}</strong>
          <span>{{ L(s.descZh, s.descEn) }}</span>
          <code>{{ s.code }}</code>
        </button>
      </div>
    </div>

    <div v-if="activeCap && (!activeCap.available || activeCap.reason_zh)" class="notice mb" :class="activeCap.available ? 'info' : 'warning'">
      <span class="notice-mark"><AppIcon :name="activeCap.available ? 'info' : 'alert'" :size="14" /></span>
      <div>
        <strong>{{ activeCap.available ? L('硬件运行提示', 'Hardware note') : L('当前硬件/环境不支持此测试', 'Current hardware/environment cannot run this test') }}</strong>
        <p>{{ L(activeCap.reason_zh || '请检查适配器或工具链状态。', activeCap.reason_en || 'Check adapter or toolchain status.') }}</p>
      </div>
    </div>

    <div class="grid two wide-left">
      <div class="card card-pad">
        <div class="card-head">
          <div>
            <h2>{{ L('测试参数', 'Test parameters') }}</h2>
            <p>{{ L(activeScenario.zh, activeScenario.en) }} · <span class="mono">{{ activeScenario.id }}</span></p>
          </div>
          <span class="badge" :class="testCategoryClass(activeScenario.category, activeScenario.isDos)">{{ L(activeScenario.typeZh, activeScenario.typeEn) }}</span>
        </div>

        <div class="form-grid">
          <div class="field">
            <span>{{ L('蓝牙适配器', 'Bluetooth adapter') }}<i class="req">*</i></span>
            <AdapterSelect v-model="adapter" require-transport="le" :disabled="running || starting" />
            <small v-if="errors.adapter" class="field-error">{{ errors.adapter }}</small>
          </div>
          <div class="field">
            <span>{{ L('目标设备 MAC', 'Target device MAC') }}<i class="req">*</i></span>
            <input
              v-model="target"
              type="text"
              class="mono"
              :class="{ invalid: !!targetError }"
              placeholder="aa:bb:cc:dd:ee:ff"
              :disabled="running || starting"
              autocomplete="off"
              spellcheck="false"
            >
            <TargetQuickPick v-model="target" transport="le" :disabled="running || starting" />
            <small v-if="targetError" class="field-error">{{ targetError }}</small>
            <small v-else>{{ L('点击上方候选设备快速填入，或在“扫描与识别”页设为目标', 'Click a candidate above or set one from Scan &amp; Inspect') }}</small>
          </div>

          <template v-if="scenario === 'ble-read'">
            <label class="field full">
              <span>{{ L('GATT 特征（UUID 或 0x句柄）', 'GATT characteristic (UUID or 0xHANDLE)') }}<i class="req">*</i></span>
              <input
                v-model="form.readCharacteristic"
                type="text"
                class="mono"
                list="ble-characteristics"
                placeholder="0x0010 / 2a00 / 00002a00-0000-1000-8000-00805f9b34fb"
                :class="{ invalid: !!errors.characteristic }"
                :disabled="running || starting"
                autocomplete="off"
                spellcheck="false"
              >
              <datalist id="ble-characteristics">
                <option v-for="ch in characteristics" :key="ch.uuid" :value="ch.uuid">{{ ch.description || 'characteristic' }} · {{ ch.service_uuid }}</option>
              </datalist>
              <small v-if="errors.characteristic" class="field-error">{{ errors.characteristic }}</small>
              <small v-else-if="fixtureTarget">{{ L('当前目标是内置 BLE Fixture，已自动填入固定写入/回读特征；可直接启动。', 'This target is the built-in BLE fixture; the fixed write/readback characteristic is filled automatically.') }}</small>
              <small v-else-if="characteristics.length">{{ L(`已缓存 ${characteristics.length} 个特征，可在输入框中选择；也可手动输入 UUID / 0x句柄。`, `${characteristics.length} cached characteristics available in the dropdown; or type a UUID / 0xHANDLE.`) }}</small>
              <small v-else>{{ L('暂无特征缓存：可先在“扫描与识别”页面对该设备执行 GATT 识别，或手动输入 16/128 位 UUID 或 0x句柄。', 'No cached characteristics: run GATT inspect on this device in Scan &amp; Inspect first, or type a 16/128-bit UUID or 0xHANDLE.') }}</small>
            </label>
            <label class="field">
              <span>{{ L('读取速率（次/秒）', 'Read rate (ops/s)') }}<i class="req">*</i></span>
              <input v-model.number="form.readRate" type="number" min="0.1" max="20" step="0.1" :class="{ invalid: !!errors.rate }" :disabled="running || starting">
              <small v-if="errors.rate" class="field-error">{{ errors.rate }}</small>
              <small v-else>{{ L('范围 0.1-20 次/秒', 'Range 0.1-20 ops/s') }}</small>
            </label>
            <label class="field">
              <span>{{ L('持续时间（秒）', 'Duration (s)') }}<i class="req">*</i></span>
              <input v-model.number="form.readDuration" type="number" min="1" max="60" step="1" :class="{ invalid: !!errors.duration }" :disabled="running || starting">
              <small v-if="errors.duration" class="field-error">{{ errors.duration }}</small>
              <small v-else>{{ L('范围 1-60 秒', 'Range 1-60 seconds') }}</small>
            </label>
            <label class="field">
              <span>{{ L('最大操作数', 'Max operations') }}<i class="req">*</i></span>
              <input v-model.number="form.readMaxOps" type="number" min="1" max="400" step="1" :class="{ invalid: !!errors.max_ops }" :disabled="running || starting">
              <small v-if="errors.max_ops" class="field-error">{{ errors.max_ops }}</small>
              <small v-else>{{ L('上限 400，达到后提前结束', 'Cap 400; the job stops early once reached') }}</small>
            </label>
          </template>

          <template v-else-if="scenario === 'ble-write'">
            <label class="field full">
              <span>{{ L('GATT 特征（UUID 或 0x句柄）', 'GATT characteristic (UUID or 0xHANDLE)') }}<i class="req">*</i></span>
              <input
                v-model="form.writeCharacteristic"
                type="text"
                class="mono"
                list="ble-characteristics"
                placeholder="0x0012 / 2a06 / 00002a06-0000-1000-8000-00805f9b34fb"
                :class="{ invalid: !!errors.characteristic }"
                :disabled="running || starting"
                autocomplete="off"
                spellcheck="false"
              >
              <small v-if="errors.characteristic" class="field-error">{{ errors.characteristic }}</small>
              <small v-else-if="fixtureTarget">{{ L('当前目标是内置 BLE Fixture，已自动填入固定写入/回读特征；勾选写入确认后可直接启动。', 'This target is the built-in BLE fixture; the fixed write/readback characteristic is filled automatically. Confirm the write to start.') }}</small>
              <small v-else-if="characteristics.length">{{ L(`已缓存 ${characteristics.length} 个特征，可在输入框中选择。`, `${characteristics.length} cached characteristics available in the dropdown.`) }}</small>
              <small v-else>{{ L('暂无特征缓存：可先执行 GATT 识别，或手动输入 UUID / 0x句柄。', 'No cached characteristics: run GATT inspect first, or type a UUID / 0xHANDLE.') }}</small>
            </label>
            <label class="field full">
              <span>{{ L('写入载荷（十六进制）', 'Payload (hex)') }}<i class="req">*</i></span>
              <input
                v-model="form.writePayload"
                type="text"
                class="mono"
                placeholder="0102"
                :class="{ invalid: !!errors.payload_hex }"
                :disabled="running || starting"
                autocomplete="off"
                spellcheck="false"
              >
              <small v-if="errors.payload_hex" class="field-error">{{ errors.payload_hex }}</small>
              <small v-else-if="Number.isFinite(payloadBytes)">{{ L(`共 ${payloadBytes} 字节（最多 512 字节）`, `${payloadBytes} bytes (max 512)`) }}</small>
              <small v-else>{{ L('偶数长度十六进制字符串，如 0102 表示 2 字节', 'Even-length hex string, e.g. 0102 is 2 bytes') }}</small>
            </label>
            <div class="field full">
              <span>{{ L('写入模式', 'Write mode') }}</span>
              <div class="choice-group" role="group" :aria-label="L('写入模式', 'Write mode')">
                <button class="choice" :class="{ active: form.writeMode === 'with' }" type="button" :disabled="running || starting" @click="form.writeMode = 'with'">{{ L('有响应（Write Request）', 'With response (Write Request)') }}</button>
                <button class="choice" :class="{ active: form.writeMode === 'without' }" type="button" :disabled="running || starting" @click="form.writeMode = 'without'">{{ L('无响应（Write Command）', 'Without response (Write Command)') }}</button>
              </div>
              <small>{{ L('无响应写入更快但无 ACK；有响应写入由服务端逐包确认。', 'Write without response is faster without ACKs; write with response is acknowledged per packet.') }}</small>
            </div>
            <label class="field">
              <span>{{ L('写入速率（次/秒）', 'Write rate (ops/s)') }}<i class="req">*</i></span>
              <input v-model.number="form.writeRate" type="number" min="0.1" max="100" step="0.1" :class="{ invalid: !!errors.rate }" :disabled="running || starting">
              <small v-if="errors.rate" class="field-error">{{ errors.rate }}</small>
              <small v-else>{{ L('范围 0.1-100 次/秒', 'Range 0.1-100 ops/s') }}</small>
            </label>
            <label class="field">
              <span>{{ L('持续时间（秒）', 'Duration (s)') }}<i class="req">*</i></span>
              <input v-model.number="form.writeDuration" type="number" min="1" max="30" step="1" :class="{ invalid: !!errors.duration }" :disabled="running || starting">
              <small v-if="errors.duration" class="field-error">{{ errors.duration }}</small>
              <small v-else>{{ L('范围 1-30 秒', 'Range 1-30 seconds') }}</small>
            </label>
            <label class="field">
              <span>{{ L('最大操作数', 'Max operations') }}<i class="req">*</i></span>
              <input v-model.number="form.writeMaxOps" type="number" min="1" max="1000" step="1" :class="{ invalid: !!errors.max_ops }" :disabled="running || starting">
              <small v-if="errors.max_ops" class="field-error">{{ errors.max_ops }}</small>
              <small v-else>{{ L('上限 1000，达到后提前结束', 'Cap 1000; the job stops early once reached') }}</small>
            </label>
            <div class="field full">
              <label class="check">
                <input v-model="form.writeConfirm" type="checkbox" :disabled="running || starting">
                <span>{{ L('我确认仅对已获授权的目标设备执行写入测试，并了解写入固定载荷可能修改设备状态或触发异常行为。', 'I confirm this write test targets an authorized device, and understand a fixed payload may change its state or trigger unexpected behavior.') }}</span>
              </label>
              <small v-if="errors.confirm" class="field-error">{{ errors.confirm }}</small>
            </div>
          </template>

          <template v-else-if="scenario === 'ble-cycle'">
            <label class="field">
              <span>{{ L('循环次数', 'Cycles') }}<i class="req">*</i></span>
              <input v-model.number="form.cycleCycles" type="number" min="1" max="10" step="1" :class="{ invalid: !!errors.cycles }" :disabled="running || starting">
              <small v-if="errors.cycles" class="field-error">{{ errors.cycles }}</small>
              <small v-else>{{ L('范围 1-10 次', 'Range 1-10 cycles') }}</small>
            </label>
            <label class="field">
              <span>{{ L('保持时间（秒）', 'Hold (s)') }}<i class="req">*</i></span>
              <input v-model.number="form.cycleHold" type="number" min="1" max="5" step="1" :class="{ invalid: !!errors.hold }" :disabled="running || starting">
              <small v-if="errors.hold" class="field-error">{{ errors.hold }}</small>
              <small v-else>{{ L('范围 1-5 秒', 'Range 1-5 seconds') }}</small>
            </label>
            <label class="field">
              <span>{{ L('周期间隔（秒）', 'Gap (s)') }}<i class="req">*</i></span>
              <input v-model.number="form.cycleGap" type="number" min="3" max="30" step="1" :class="{ invalid: !!errors.gap }" :disabled="running || starting">
              <small v-if="errors.gap" class="field-error">{{ errors.gap }}</small>
              <small v-else>{{ L('范围 3-30 秒', 'Range 3-30 seconds') }}</small>
            </label>
          </template>

          <template v-else-if="scenario === 'ble-write-command'">
            <div class="field full">
              <div class="notice warning">
                <span class="notice-mark"><AppIcon name="alert" :size="14" /></span>
                <div>
                  <strong>{{ L('专用测试 Fixture 场景', 'Dedicated test fixture scenario') }}</strong>
                  <p>{{ L('此场景不需要指定特征：目标应是“BLE Fixture 模式”页面启动的内置 Fixture（或兼容的固定外设）。后端会使用固定服务/特征，先做同链路基线探测（baseline），再连续发送 BTDS+序号的无响应写入，最后做恢复探测（recovery）。请勿对普通生产设备使用。', 'No characteristic is needed: the target should be the built-in fixture started on the BLE Fixture Mode page (or a compatible dedicated peripheral). The backend uses the fixed service/characteristic, runs same-link baseline probes, sends continuous BTDS+sequence write-without-response traffic, then runs recovery probes. Never use on ordinary production devices.') }}</p>
                </div>
              </div>
            </div>
            <label class="field">
              <span>{{ L('写入速率（次/秒）', 'Write rate (ops/s)') }}<i class="req">*</i></span>
              <input v-model.number="form.cmdRate" type="number" min="0.1" max="100" step="0.1" :class="{ invalid: !!errors.rate }" :disabled="running || starting">
              <small v-if="errors.rate" class="field-error">{{ errors.rate }}</small>
              <small v-else>{{ L('范围 0.1-100 次/秒', 'Range 0.1-100 ops/s') }}</small>
            </label>
            <label class="field">
              <span>{{ L('持续时间（秒）', 'Duration (s)') }}<i class="req">*</i></span>
              <input v-model.number="form.cmdDuration" type="number" min="1" max="10" step="1" :class="{ invalid: !!errors.duration }" :disabled="running || starting">
              <small v-if="errors.duration" class="field-error">{{ errors.duration }}</small>
              <small v-else>{{ L('范围 1-10 秒', 'Range 1-10 seconds') }}</small>
            </label>
            <label class="field">
              <span>{{ L('最大操作数', 'Max operations') }}<i class="req">*</i></span>
              <input v-model.number="form.cmdMaxOps" type="number" min="1" max="1000" step="1" :class="{ invalid: !!errors.max_ops }" :disabled="running || starting">
              <small v-if="errors.max_ops" class="field-error">{{ errors.max_ops }}</small>
              <small v-else>{{ L('上限 1000', 'Cap 1000') }}</small>
            </label>
            <label class="field">
              <span>{{ L('基线探测时长（秒）', 'Baseline probe (s)') }}<i class="req">*</i></span>
              <input v-model.number="form.cmdBaseline" type="number" min="0" max="60" step="1" :class="{ invalid: !!errors.baseline }" :disabled="running || starting">
              <small v-if="errors.baseline" class="field-error">{{ errors.baseline }}</small>
              <small v-else>{{ L('范围 0-60 秒，默认 5 秒', 'Range 0-60 seconds, default 5') }}</small>
            </label>
            <label class="field">
              <span>{{ L('恢复探测时长（秒）', 'Recovery probe (s)') }}<i class="req">*</i></span>
              <input v-model.number="form.cmdRecovery" type="number" min="0" max="120" step="1" :class="{ invalid: !!errors.recovery }" :disabled="running || starting">
              <small v-if="errors.recovery" class="field-error">{{ errors.recovery }}</small>
              <small v-else>{{ L('范围 0-120 秒，默认 10 秒', 'Range 0-120 seconds, default 10') }}</small>
            </label>
            <div class="field full">
              <label class="check">
                <input v-model="form.cmdConfirm" type="checkbox" :disabled="running || starting">
                <span>{{ L('我确认目标设备是专用测试 Fixture 外设，且已获得执行无响应写入负载与链路探测的授权。', 'I confirm the target is the dedicated test fixture peripheral and I am authorized to run write-without-response load and link probes.') }}</span>
              </label>
              <small v-if="errors.confirm_fixture" class="field-error">{{ errors.confirm_fixture }}</small>
            </div>
          </template>

          <template v-else>
            <div class="field full">
              <div class="notice info">
                <span class="notice-mark"><AppIcon name="info" :size="14" /></span>
                <div>
                  <strong>{{ L('只读审计', 'Read-only audit') }}</strong>
                  <p>{{ L('不发起配对，枚举目标设备的 GATT 服务与特征，并对可读特征做限次读取，记录可读值与读取错误。', 'No pairing: enumerate GATT services and characteristics, then perform bounded reads on readable characteristics and record values or errors.') }}</p>
                </div>
              </div>
            </div>
            <label class="field">
              <span>{{ L('最大读取次数', 'Max reads') }}<i class="req">*</i></span>
              <input v-model.number="form.auditMaxReads" type="number" min="1" max="128" step="1" :class="{ invalid: !!errors.max_reads }" :disabled="running || starting">
              <small v-if="errors.max_reads" class="field-error">{{ errors.max_reads }}</small>
              <small v-else>{{ L('范围 1-128 次，默认 64 次', 'Range 1-128 reads, default 64') }}</small>
            </label>
          </template>
        </div>

        <div v-if="error" class="error-panel mt">
          <strong>{{ L('无法启动测试', 'Cannot start test') }}</strong>
          <p>{{ error }}</p>
        </div>
        <div v-else-if="!formValid && (target || adapter)" class="form-error">
          {{ L('请先修正上方标红的参数或勾选必要确认。', 'Fix the highlighted parameters or tick the required confirmations first.') }}
        </div>

        <div class="form-actions">
          <button
            class="button primary"
            type="button"
            :disabled="starting || running || !formValid"
            @click="start"
          >
            <AppIcon :name="starting ? 'spinner' : activeScenario.icon" :size="15" />
            {{ running ? L('测试运行中...', 'Test running...') : starting ? L('正在启动...', 'Starting...') : L('开始 BLE 测试', 'Start BLE test') }}
          </button>
          <router-link
            v-if="(store.sniffers || []).length > 0 && target && !targetError"
            class="button secondary"
            :to="{ path: '/capture', query: { tab: 'ota', target: target.trim(), label: activeScenario.id } }"
          >
            <AppIcon name="radio" :size="15" />{{ L('空口同步抓包', 'OTA Sniffer') }}
          </router-link>
        </div>
      </div>

      <div class="stack">
        <div class="card card-pad">
          <div class="card-head">
            <div>
              <h2>{{ L('实时输出', 'Live output') }}</h2>
              <p>{{ L('任务在后台执行，日志与状态约每 0.7 秒刷新', 'Jobs run in the background; logs and status refresh about every 0.7s') }}</p>
            </div>
          </div>
          <JobTerminal
            v-if="jobId"
            :job-id="jobId"
            :initial-job="initialJob"
            @update:job="currentJob = $event"
            @finished="onFinished"
          />
          <div v-else class="state-panel compact bare">
            <div>
              <div class="state-symbol"><AppIcon name="ble" :size="18" /></div>
              <h3>{{ L('尚未开始测试', 'No test started yet') }}</h3>
              <p>{{ L('选择场景、适配器并填写目标 MAC 后点击“开始 BLE 测试”，实时输出会显示在这里。', 'Pick a scenario, adapter and target MAC, then click Start BLE test; live output appears here.') }}</p>
            </div>
          </div>
        </div>

        <div v-if="finished && currentJob && currentJob.error && !result" class="error-panel">
          <strong>{{ L('任务失败', 'Job failed') }}</strong>
          <p>{{ currentJob.error }}</p>
        </div>

        <TestResultPanel
          v-if="finished && result"
          :job="currentJob"
          :result="result"
          :fallback-target="target"
          :fallback-adapter="adapter"
        />

        <div class="notice info">
          <span class="notice-mark"><AppIcon name="info" :size="14" /></span>
          <div>
            <strong>{{ L('特征缓存', 'Characteristic cache') }}</strong>
            <p>{{ L('在“扫描与识别”页面对目标设备执行 GATT 识别后，其服务与特征会缓存到本次会话，并在此处的特征输入框中提供下拉选择。', 'After running GATT inspect on the target in Scan &amp; Inspect, its services and characteristics are cached for this session and offered in the characteristic input above.') }}</p>
          </div>
        </div>
      </div>
    </div>
  </section>
</template>
