<script setup>
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { api } from '../api.js'
import { L } from '../i18n.js'
import { toast, toastError } from '../toast.js'
import { store, defaultAdapterId, refreshLive, featureCapability, adapterSupports, getAdapter } from '../store.js'
import { MAC_RE, testCategoryClass, statusLabel, statusClass } from '../format.js'
import AdapterSelect from '../components/AdapterSelect.vue'
import TargetQuickPick from '../components/TargetQuickPick.vue'
import JobTerminal from '../components/JobTerminal.vue'
import TestResultPanel from '../components/TestResultPanel.vue'
import AppIcon from '../components/AppIcon.vue'

const route = useRoute()

const BR_KINDS = new Set(['br-sdp', 'br-channel', 'l2ping'])

const scenarios = [
  {
    id: 'br-sdp',
    icon: 'br',
    code: 'BR-01 · br-sdp',
    category: 'dos-load',
    isDos: true,
    typeZh: '有界 DoS · 协议负载压测',
    typeEn: 'Bounded DoS · Protocol Load',
    zh: 'SDP 服务搜索负载',
    en: 'SDP service search load',
    descZh: '持续在 SDP PSM 1 上发送合法 ServiceSearch 请求，观察目标协议栈时延退化、丢响应或断连。',
    descEn: 'Continuously send bounded ServiceSearch requests on SDP PSM 1 to observe latency degradation, drops or disconnects.',
  },
  {
    id: 'br-channel',
    icon: 'link',
    code: 'BR-02 · br-channel',
    category: 'lifecycle-stress',
    isDos: true,
    typeZh: '有界 DoS · 信道耗尽压测',
    typeEn: 'Bounded DoS · Channel Churn',
    zh: 'L2CAP 信道生命周期',
    en: 'L2CAP channel lifecycle',
    descZh: '反复建立、保持并关闭到 SDP PSM 1 的 L2CAP 信道，验证连接槽位与资源回收是否泄漏或卡死。',
    descEn: 'Repeatedly open, hold and close L2CAP channels to SDP PSM 1 to verify slot cleanup and stability.',
  },
  {
    id: 'l2ping',
    icon: 'radio',
    code: 'BR-03 · l2ping',
    category: 'connectivity',
    isDos: false,
    typeZh: '连通性 / 时延测试（可选 Flood 压测）',
    typeEn: 'Connectivity / Latency (Optional Flood)',
    zh: 'L2CAP Ping 回显',
    en: 'L2CAP ping echo',
    descZh: '默认探测 BR/EDR 连通性、RTT 时延与丢包率；勾选 Flood (-f) 时可作有界回显洪泛压测。',
    descEn: 'Measures BR/EDR reachability, RTT latency and packet loss by default; Flood (-f) enables bounded echo flood.',
  },
]

const adapter = ref('')
const target = ref(String(route.query.target || (store.target && store.target.address) || ''))
const scenario = ref(BR_KINDS.has(String(route.query.case || '')) ? String(route.query.case) : 'br-sdp')
const starting = ref(false)
const error = ref('')
const jobId = ref('')
const initialJob = ref(null)
const currentJob = ref(null)

const form = reactive({
  // br-sdp
  sdpRate: 10,
  sdpDuration: 10,
  sdpMaxOps: 200,
  sdpUuid: '110B',
  // br-channel
  channelCycles: 5,
  channelHold: 2,
  channelGap: 3,
  // l2ping
  pingCount: 10,
  pingSize: 44,
  pingDelay: 200,
  pingTimeout: 1000,
  pingFlood: false,
  pingVerify: false,
})

const activeScenario = computed(() => scenarios.find((s) => s.id === scenario.value) || scenarios[0])
const activeCap = computed(() => featureCapability(scenario.value))
const running = computed(() => Boolean(currentJob.value && currentJob.value.status === 'running'))
const finished = computed(() => Boolean(currentJob.value && currentJob.value.status !== 'running'))
const result = computed(() => (currentJob.value && currentJob.value.result) || null)

const targetError = computed(() => {
  const v = target.value.trim()
  if (!v) return L('请填写目标设备 MAC 地址', 'Target device MAC address is required')
  return MAC_RE.test(v) ? '' : L('目标地址格式应为 aa:bb:cc:dd:ee:ff', 'Target must look like aa:bb:cc:dd:ee:ff')
})

const errors = computed(() => {
  const e = {}
  const num = (v) => (v === '' || v == null ? NaN : Number(v))
  const integer = (v) => Number.isInteger(num(v))
  if (!adapter.value) {
    e.adapter = L('请选择蓝牙适配器', 'Select a Bluetooth adapter')
  } else {
    const ad = getAdapter(adapter.value)
    if (ad && !adapterSupports(ad, 'bredr')) {
      e.adapter = L(`适配器 ${ad.id} 不支持 BR/EDR（请切换双模或 BR/EDR 适配器）`, `Adapter ${ad.id} does not support BR/EDR`)
    }
  }
  if (targetError.value) e.target = targetError.value
  const uuid = form.sdpUuid.trim().replace(/^0x/i, '')
  if (scenario.value === 'br-sdp') {
    const rate = num(form.sdpRate)
    if (!Number.isFinite(rate) || rate < 0.1 || rate > 20) e.rate = L('速率需在 0.1-20 次/秒之间', 'Rate must be between 0.1 and 20 ops/s')
    const dur = num(form.sdpDuration)
    if (!Number.isFinite(dur) || dur < 1 || dur > 60) e.duration = L('持续时间需在 1-60 秒之间', 'Duration must be between 1 and 60 seconds')
    if (!integer(form.sdpMaxOps) || form.sdpMaxOps < 1 || form.sdpMaxOps > 400) e.max_ops = L('最大操作数需为 1-400 的整数', 'Max ops must be an integer between 1 and 400')
    if (uuid && !/^[0-9a-fA-F]{1,4}$/.test(uuid)) e.uuid16 = L('UUID16 需为 1-4 位十六进制（如 110B）', 'UUID16 must be 1-4 hex digits (e.g. 110B)')
  } else if (scenario.value === 'br-channel') {
    if (!integer(form.channelCycles) || form.channelCycles < 1 || form.channelCycles > 10) e.cycles = L('循环次数需为 1-10 的整数', 'Cycles must be an integer between 1 and 10')
    const hold = num(form.channelHold)
    if (!Number.isFinite(hold) || hold < 1 || hold > 5) e.hold = L('保持时间需在 1-5 秒之间', 'Hold must be between 1 and 5 seconds')
    const gap = num(form.channelGap)
    if (!Number.isFinite(gap) || gap < 3 || gap > 30) e.gap = L('间隔需在 3-30 秒之间', 'Gap must be between 3 and 30 seconds')
  } else if (scenario.value === 'l2ping') {
    if (!integer(form.pingCount) || form.pingCount < 1 || form.pingCount > 1000) e.count = L('次数需为 1-1000 的整数', 'Count must be an integer between 1 and 1000')
    if (!integer(form.pingSize) || form.pingSize < 44 || form.pingSize > 1024) e.size = L('载荷大小需为 44-1024 字节', 'Size must be between 44 and 1024 bytes')
    const delay = num(form.pingDelay)
    if (!form.pingFlood && (!Number.isFinite(delay) || delay < 0 || delay > 5000)) e.delay_ms = L('间隔需在 0-5000 ms 之间', 'Delay must be between 0 and 5000 ms')
    if (!integer(form.pingTimeout) || form.pingTimeout < 100 || form.pingTimeout > 10000) e.timeout_ms = L('超时需在 100-10000 ms 之间', 'Timeout must be between 100 and 10000 ms')
  }
  return e
})
const errorList = computed(() => Object.values(errors.value))
const formValid = computed(() => errorList.value.length === 0)

watch(
  () => store.adapters,
  () => {
    if (!adapter.value) adapter.value = defaultAdapterId('bredr')
  },
  { deep: true },
)

function pickAdapter() {
  if (route.query.adapter) adapter.value = String(route.query.adapter)
  if (!adapter.value) adapter.value = defaultAdapterId('bredr')
}

function applyRouteQuery() {
  const wantedScenario = String(route.query.case || '')
  if (BR_KINDS.has(wantedScenario) && wantedScenario !== scenario.value) {
    scenario.value = wantedScenario
  }
  if (route.query.target) {
    target.value = String(route.query.target)
  }
  if (route.query.adapter) {
    adapter.value = String(route.query.adapter)
  }
}

function buildBody() {
  const base = { adapter: adapter.value, target: target.value.trim().toLowerCase() }
  if (scenario.value === 'br-sdp') {
    const uuidHex = form.sdpUuid.trim().replace(/^0x/i, '')
    return {
      ...base,
      rate: Number(form.sdpRate),
      duration: Number(form.sdpDuration),
      max_ops: Number(form.sdpMaxOps),
      uuid16: parseInt(uuidHex, 16) || 0,
    }
  }
  if (scenario.value === 'br-channel') {
    return {
      ...base,
      cycles: Number(form.channelCycles),
      hold: Number(form.channelHold),
      gap: Number(form.channelGap),
    }
  }
  return {
    ...base,
    count: Number(form.pingCount),
    size: Number(form.pingSize),
    delay_ms: form.pingFlood ? 0 : Number(form.pingDelay),
    timeout_ms: Number(form.pingTimeout),
    flood: !!form.pingFlood,
    verify: !!form.pingVerify,
  }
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
    toast(L('BR/EDR 测试任务已启动', 'BR/EDR test job started'), 'info')
  } catch (err) {
    error.value = err.message || String(err)
    toastError(err)
  } finally {
    starting.value = false
  }
}

function useCachedTarget() {
  if (store.target && store.target.address && !target.value) target.value = store.target.address
}

function onFinished(job) {
  currentJob.value = job
  refreshLive()
  if (job && job.status === 'failed') {
    toast(L('测试失败：', 'Test failed: ') + (job.error || L('请查看日志', 'see logs')), 'error')
  } else if (job && job.status === 'succeeded') {
    toast(L('BR/EDR 测试完成', 'BR/EDR test finished'))
  }
}

async function resumeRunning() {
  try {
    const res = await api.jobs()
    const list = (res && res.jobs) || []
    const found = list.find((j) => j && j.status === 'running' && BR_KINDS.has(j.kind))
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
  },
  { deep: true },
)

onMounted(async () => {
  pickAdapter()
  useCachedTarget()
  await resumeRunning()
})
</script>

<template>
  <section>
    <header class="page-header">
      <div>
        <p class="eyebrow">{{ L('BR/EDR 经典蓝牙有界测试', 'Bounded BR/EDR Classic Tests') }}</p>
        <h1>{{ L('BR/EDR 经典蓝牙测试', 'BR/EDR Classic Tests') }}</h1>
        <p>{{ L('在已授权的经典蓝牙设备上执行有界 SDP 负载、L2CAP 信道生命周期与 l2ping 测试；每次测试自动留存证据、HCI 抓包与报告，并可通过任务终端实时查看输出。', 'Run bounded SDP load, L2CAP channel lifecycle and l2ping tests against authorized classic Bluetooth devices. Every run saves evidence, HCI captures and a report, with live output in the job terminal.') }}</p>
      </div>
    </header>

    <div class="notice warning mb">
      <span class="notice-mark"><AppIcon name="alert" :size="14" /></span>
      <div>
        <strong>{{ L('仅限授权测试', 'Authorized testing only') }}</strong>
        <p>{{ L('这些场景会向目标设备发送真实的 SDP / L2CAP / Echo 请求，可能造成目标短时繁忙。仅对已获授权的设备使用；同一适配器同一时间只能运行一个任务。', 'These scenarios send real SDP / L2CAP / Echo traffic and may briefly load the target. Use only on authorized devices; a single adapter can run one job at a time.') }}</p>
      </div>
    </div>

    <div class="card card-pad mb">
      <div class="card-head">
        <div>
          <h2>{{ L('选择测试场景', 'Choose a scenario') }}</h2>
          <p>{{ L('所有场景参数均有上限，后端会再次校验；填写目标 MAC 并选择适配器后启动。', 'Every scenario is bounded and validated again by the backend. Pick an adapter and target MAC to start.') }}</p>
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

    <div v-if="activeCap && !activeCap.available" class="notice warning mb">
      <span class="notice-mark"><AppIcon name="alert" :size="14" /></span>
      <div>
        <strong>{{ L('当前硬件/环境不支持此测试', 'Current hardware/environment cannot run this test') }}</strong>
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
            <AdapterSelect v-model="adapter" require-transport="bredr" :disabled="running || starting" />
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
            <TargetQuickPick v-model="target" transport="bredr" :disabled="running || starting" />
            <small v-if="targetError" class="field-error">{{ targetError }}</small>
            <small v-else>{{ L('点击上方候选设备快速填入，或在“扫描与识别”页设为目标', 'Click a candidate above or set one from Scan &amp; Inspect') }}</small>
          </div>

          <template v-if="scenario === 'br-sdp'">
            <label class="field">
              <span>{{ L('请求速率（次/秒）', 'Rate (ops/s)') }}<i class="req">*</i></span>
              <input v-model.number="form.sdpRate" type="number" min="0.1" max="20" step="0.1" :class="{ invalid: !!errors.rate }" :disabled="running || starting">
              <small v-if="errors.rate" class="field-error">{{ errors.rate }}</small>
              <small v-else>{{ L('范围 0.1-20 次/秒', 'Range 0.1-20 ops/s') }}</small>
            </label>
            <label class="field">
              <span>{{ L('持续时间（秒）', 'Duration (s)') }}<i class="req">*</i></span>
              <input v-model.number="form.sdpDuration" type="number" min="1" max="60" step="1" :class="{ invalid: !!errors.duration }" :disabled="running || starting">
              <small v-if="errors.duration" class="field-error">{{ errors.duration }}</small>
              <small v-else>{{ L('范围 1-60 秒', 'Range 1-60 seconds') }}</small>
            </label>
            <label class="field">
              <span>{{ L('最大操作数', 'Max operations') }}<i class="req">*</i></span>
              <input v-model.number="form.sdpMaxOps" type="number" min="1" max="400" step="1" :class="{ invalid: !!errors.max_ops }" :disabled="running || starting">
              <small v-if="errors.max_ops" class="field-error">{{ errors.max_ops }}</small>
              <small v-else>{{ L('上限 400，达到后提前结束', 'Cap 400; the job stops early once reached') }}</small>
            </label>
            <label class="field">
              <span>{{ L('SDP UUID16（十六进制）', 'SDP UUID16 (hex)') }}</span>
              <input v-model="form.sdpUuid" type="text" class="mono" maxlength="6" placeholder="110B" :class="{ invalid: !!errors.uuid16 }" :disabled="running || starting" autocomplete="off" spellcheck="false">
              <small v-if="errors.uuid16" class="field-error">{{ errors.uuid16 }}</small>
              <small v-else>{{ L('1-4 位十六进制，默认 110B，留空使用后端默认值', '1-4 hex digits, default 110B; empty uses the backend default') }}</small>
            </label>
          </template>

          <template v-else-if="scenario === 'br-channel'">
            <label class="field">
              <span>{{ L('循环次数', 'Cycles') }}<i class="req">*</i></span>
              <input v-model.number="form.channelCycles" type="number" min="1" max="10" step="1" :class="{ invalid: !!errors.cycles }" :disabled="running || starting">
              <small v-if="errors.cycles" class="field-error">{{ errors.cycles }}</small>
              <small v-else>{{ L('范围 1-10 次', 'Range 1-10 cycles') }}</small>
            </label>
            <label class="field">
              <span>{{ L('保持时间（秒）', 'Hold (s)') }}<i class="req">*</i></span>
              <input v-model.number="form.channelHold" type="number" min="1" max="5" step="1" :class="{ invalid: !!errors.hold }" :disabled="running || starting">
              <small v-if="errors.hold" class="field-error">{{ errors.hold }}</small>
              <small v-else>{{ L('范围 1-5 秒', 'Range 1-5 seconds') }}</small>
            </label>
            <label class="field">
              <span>{{ L('周期间隔（秒）', 'Gap (s)') }}<i class="req">*</i></span>
              <input v-model.number="form.channelGap" type="number" min="3" max="30" step="1" :class="{ invalid: !!errors.gap }" :disabled="running || starting">
              <small v-if="errors.gap" class="field-error">{{ errors.gap }}</small>
              <small v-else>{{ L('范围 3-30 秒', 'Range 3-30 seconds') }}</small>
            </label>
          </template>

          <template v-else>
            <label class="field">
              <span>{{ L('Ping 次数', 'Ping count') }}<i class="req">*</i></span>
              <input v-model.number="form.pingCount" type="number" min="1" max="1000" step="1" :class="{ invalid: !!errors.count }" :disabled="running || starting">
              <small v-if="errors.count" class="field-error">{{ errors.count }}</small>
              <small v-else>{{ L('范围 1-1000 次', 'Range 1-1000 pings') }}</small>
            </label>
            <label class="field">
              <span>{{ L('载荷大小（字节）', 'Payload size (bytes)') }}<i class="req">*</i></span>
              <input v-model.number="form.pingSize" type="number" min="44" max="1024" step="1" :class="{ invalid: !!errors.size }" :disabled="running || starting">
              <small v-if="errors.size" class="field-error">{{ errors.size }}</small>
              <small v-else>{{ L('范围 44-1024 字节', 'Range 44-1024 bytes') }}</small>
            </label>
            <label class="field">
              <span>{{ L('发包间隔（毫秒）', 'Delay (ms)') }}</span>
              <input v-model.number="form.pingDelay" type="number" min="0" max="5000" step="10" :class="{ invalid: !!errors.delay_ms }" :disabled="running || starting || form.pingFlood">
              <small v-if="errors.delay_ms" class="field-error">{{ errors.delay_ms }}</small>
              <small v-else-if="form.pingFlood">{{ L('Flood 模式下忽略间隔', 'Ignored in flood mode') }}</small>
              <small v-else>{{ L('范围 0-5000 ms', 'Range 0-5000 ms') }}</small>
            </label>
            <label class="field">
              <span>{{ L('超时（毫秒）', 'Timeout (ms)') }}<i class="req">*</i></span>
              <input v-model.number="form.pingTimeout" type="number" min="100" max="10000" step="100" :class="{ invalid: !!errors.timeout_ms }" :disabled="running || starting">
              <small v-if="errors.timeout_ms" class="field-error">{{ errors.timeout_ms }}</small>
              <small v-else>{{ L('范围 100-10000 ms', 'Range 100-10000 ms') }}</small>
            </label>
            <div class="field wide">
              <div class="check-row">
                <label class="check"><input v-model="form.pingFlood" type="checkbox" :disabled="running || starting"> {{ L('Flood 模式（无间隔发送）', 'Flood mode (no delay)') }}</label>
                <label class="check"><input v-model="form.pingVerify" type="checkbox" :disabled="running || starting"> {{ L('校验回显载荷', 'Verify echoed payload') }}</label>
              </div>
            </div>
          </template>
        </div>

        <div v-if="error" class="error-panel mt">
          <strong>{{ L('无法启动测试', 'Cannot start test') }}</strong>
          <p>{{ error }}</p>
        </div>
        <div v-else-if="!formValid && (target || adapter)" class="form-error">
          {{ L('请先修正上方标红的参数。', 'Fix the highlighted parameters first.') }}
        </div>

        <div class="form-actions">
          <button
            class="button primary"
            type="button"
            :disabled="starting || running || !formValid"
            @click="start"
          >
            <AppIcon :name="starting ? 'spinner' : activeScenario.icon" :size="15" />
            {{ running ? L('测试运行中...', 'Test running...') : starting ? L('正在启动...', 'Starting...') : L('开始 BR/EDR 测试', 'Start BR/EDR test') }}
          </button>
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
              <div class="state-symbol"><AppIcon name="br" :size="18" /></div>
              <h3>{{ L('尚未开始测试', 'No test started yet') }}</h3>
              <p>{{ L('选择场景、适配器并填写目标 MAC 后点击“开始 BR/EDR 测试”，实时输出会显示在这里。', 'Pick a scenario, adapter and target MAC, then click Start BR/EDR test; live output appears here.') }}</p>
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
            <strong>{{ L('适配器独占', 'Adapter exclusivity') }}</strong>
            <p>{{ L('同一适配器同一时间只允许一个任务；若适配器被占用，请等待当前任务结束或更换适配器。BR/EDR 场景需要双模经典蓝牙适配器。', 'An adapter runs one job at a time; wait for the current job or pick another adapter. BR/EDR scenarios require a dual-mode classic Bluetooth adapter.') }}</p>
          </div>
        </div>
      </div>
    </div>
  </section>
</template>
