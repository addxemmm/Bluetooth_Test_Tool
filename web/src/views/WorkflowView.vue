<script setup>
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { api } from '../api.js'
import { L } from '../i18n.js'
import { toast, toastError } from '../toast.js'
import { store, refreshLive, setTarget, clearTarget, copyText, defaultAdapterId, featureCapability, updateAdapterPolicy } from '../store.js'
import {
  deviceTransports, deviceDisplayName,
  statusLabel, statusClass, securityLabel, securityClass,
  testCategoryClass,
  fmtTime, fmtElapsed,
} from '../format.js'
import AppIcon from '../components/AppIcon.vue'

const route = useRoute()

const path = ref(route.query.path === 'bredr' ? 'bredr' : 'ble')
const selectedStepId = ref('env')

const system = ref(null)
const fixture = ref({
  running: false,
  adapter: '',
  address: '',
  name: 'BTFixture',
  writes: 0,
  last_seq: 0,
  error: '',
})
const scan = ref(null)
const runs = ref([])
const latestDetail = ref(null)
const latestDetailLoading = ref(false)
const verifyResult = ref(null)
const verifyBusy = ref(false)
const fixtureBusy = ref(false)
const fixtureError = ref('')
const policyBusy = ref(false)

async function enableOnboardBt() {
  if (policyBusy.value) return
  policyBusy.value = true
  try {
    await updateAdapterPolicy({ external_only: false })
    toast(L('已启用宿主机内置蓝牙控制器', 'Enabled onboard Bluetooth controller'))
    await refresh()
  } catch (err) {
    toastError(err)
  } finally {
    policyBusy.value = false
  }
}

const loading = ref(true)
const refreshing = ref(false)
const error = ref('')

let pollTimer = null
let pollBusy = false
let detailToken = 0

const BLE_CASES = new Set(['ble-read', 'ble-write', 'ble-cycle', 'ble-write-command', 'gatt-audit'])
const BR_CASES = new Set(['br-sdp', 'br-channel', 'l2ping'])

const adapters = computed(() => {
  const storeAdapters = Array.isArray(store.adapters) ? store.adapters : []
  if (storeAdapters.length) return storeAdapters
  const sysAdapters = system.value && Array.isArray(system.value.adapters) ? system.value.adapters : []
  return sysAdapters
})
const recommendedAdapter = computed(() => store.recommendedAdapter || (system.value && system.value.recommended_adapter) || '')
const primaryTestAdapter = computed(() => {
  const fixtureAdapter = fixtureRunning.value ? fixture.value.adapter : ''
  const list = adapters.value || []
  const rec = list.find((a) => a && a.id === recommendedAdapter.value)
  if (rec && rec.id !== fixtureAdapter && !rec.busy_by) return rec.id
  const free = list.find((a) => a && a.id !== fixtureAdapter && !a.busy_by && a.powered) ||
    list.find((a) => a && a.id !== fixtureAdapter && !a.busy_by)
  return (free && free.id) || (rec && rec.id) || recommendedAdapter.value || ''
})
const helperOk = computed(() => Boolean(system.value && system.value.helper && system.value.helper.available))
const captureOk = computed(() => Boolean(system.value && system.value.capture_available))
const fixtureRunning = computed(() => Boolean(fixture.value && fixture.value.running))
const fixtureAddress = computed(() => (fixture.value && fixture.value.address) || '')
const target = computed(() => store.target || null)
function transportOf(value) {
  return String(value || '').trim().toLowerCase()
}
function isLETransport(value) {
  const tr = transportOf(value)
  return tr === 'le' || tr === 'ble'
}
function isBRTransport(value) {
  const tr = transportOf(value)
  return tr === 'bredr' || tr === 'br' || tr === 'br/edr' || tr === 'classic'
}
const compatibleTarget = computed(() => {
  const current = target.value
  if (!current || !current.address) return null
  if (path.value === 'ble') return isBRTransport(current.transport) ? null : current
  return isLETransport(current.transport) ? null : current
})
const activeTarget = computed(() => {
  if (compatibleTarget.value) return compatibleTarget.value.address
  return path.value === 'ble' && fixtureRunning.value ? fixtureAddress.value : ''
})
const activeTargetName = computed(() => {
  if (compatibleTarget.value) return compatibleTarget.value.name || ''
  if (path.value === 'ble' && fixtureRunning.value) return fixture.value.name || 'BTFixture'
  return ''
})

const scanDevices = computed(() => {
  if (!scan.value || !Array.isArray(scan.value.devices)) return []
  return scan.value.devices
})
const candidateDevices = computed(() => {
  const wantLE = path.value === 'ble'
  return scanDevices.value
    .filter((d) => {
      if (!d || !d.address) return false
      const t = deviceTransports(d)
      return wantLE ? t.le : t.bredr
    })
    .sort((a, b) => Number(b.rssi || -999) - Number(a.rssi || -999))
    .slice(0, 6)
})

const pathRuns = computed(() => runs.value.filter((r) => {
  if (!r) return false
  const c = String(r.case || '')
  return path.value === 'ble' ? BLE_CASES.has(c) : BR_CASES.has(c)
}))
const latestRun = computed(() => pathRuns.value[0] || null)
function runSucceeded(status) {
  return status === 'completed' || status === 'succeeded'
}

const reportReady = computed(() => {
  if (!latestRun.value) return false
  const files = (latestDetail.value && latestDetail.value.files) || []
  if (files.length) return files.some((f) => f && /\.md$/i.test(String(f.name || '')))
  return runSucceeded(latestRun.value.status) && Boolean(latestRun.value.report_url)
})
const reportUrl = computed(() => (latestRun.value ? api.runFileUrl(latestRun.value.id, 'report.md') : ''))
const latestVerify = computed(() => {
  if (!latestRun.value || !verifyResult.value) return null
  return verifyResult.value.runId === latestRun.value.id ? verifyResult.value : null
})

const preferredFixtureAdapter = computed(() => {
  if (fixtureRunning.value && fixture.value.adapter) return fixture.value.adapter
  const list = adapters.value || []
  const zephyr = list.find((a) => a && !a.busy_by && a.usb && String(a.usb.vid || '').toLowerCase() === '2fe3')
  if (zephyr) return zephyr.id
  const free = list.find((a) => a && !a.busy_by && a.powered)
  return (free && free.id) || defaultAdapterId()
})

function scenarioType(id) {
  const cap = featureCapability(id)
  if (!cap) return null
  const isDos = Boolean(cap.is_dos)
  return {
    label: isDos
      ? L('有界 DoS', 'Bounded DoS')
      : cap.category === 'security-audit'
        ? L('只读审计（非 DoS）', 'Read-only audit (Non-DoS)')
        : L('连通性（非 DoS）', 'Connectivity (Non-DoS)'),
    detail: L(cap.category_zh || '', cap.category_en || ''),
    cls: testCategoryClass(cap.category, isDos),
  }
}

const rawScenarios = computed(() => (path.value === 'ble'
  ? [
      { id: 'gatt-audit', icon: 'shield', code: 'LE-05', title: L('GATT 安全审计', 'GATT security audit'), desc: L('枚举服务与特征，限次只读审计', 'Enumerate services/characteristics and run bounded read-only audits') },
      { id: 'ble-read', icon: 'ble', code: 'LE-01', title: L('GATT 读取负载', 'GATT read load'), desc: L('对已确认特征重复读取并核对响应', 'Repeat reads on a confirmed characteristic') },
      { id: 'ble-write', icon: 'save', code: 'LE-04', title: L('通用有界写入', 'Generic bounded write'), desc: L('固定载荷有/无响应写入（需确认）', 'Fixed payload write with or without response (confirm required)') },
      { id: 'ble-cycle', icon: 'refresh', code: 'LE-02', title: L('LE 连接生命周期', 'LE connection lifecycle'), desc: L('连接、保持与主动断开循环', 'Connect, hold and disconnect cycles') },
      { id: 'ble-write-command', icon: 'terminal', code: 'LE-03', title: L('Fixture 无响应写入', 'Fixture write-without-response'), desc: L('固定 Fixture 的 BTDS+序号负载与探针', 'BTDS+sequence workload and probes on the fixed fixture') },
    ]
  : [
      { id: 'br-sdp', icon: 'br', code: 'BR-01', title: L('SDP 服务搜索负载', 'SDP service search load'), desc: L('在 SDP PSM 1 上发送有界 ServiceSearch 请求', 'Bounded ServiceSearch requests on SDP PSM 1') },
      { id: 'l2ping', icon: 'radio', code: 'BR-03', title: L('L2CAP Ping 回显', 'L2CAP ping echo'), desc: L('限次 Echo 请求统计 RTT 与丢包', 'Bounded Echo requests with RTT and loss') },
      { id: 'br-channel', icon: 'link', code: 'BR-02', title: L('L2CAP 信道生命周期', 'L2CAP channel lifecycle'), desc: L('重复建立、保持并关闭 PSM 1 信道', 'Repeated open, hold and close on PSM 1') },
    ]))

const scenarios = computed(() => rawScenarios.value.map((s) => ({ ...s, type: scenarioType(s.id) })))

function scenarioTo(item) {
  const q = { case: item.id }
  if (activeTarget.value) q.target = activeTarget.value
  if (primaryTestAdapter.value) q.adapter = primaryTestAdapter.value
  return { path: path.value === 'ble' ? '/ble' : '/br', query: q }
}

function rawStepStatus(step) {
  if (step.state === 'todo') return 'todo'
  return step.state
}

const steps = computed(() => {
  const envOk = Boolean(adapters.value.length && helperOk.value)
  const envState = envOk ? 'done' : 'warn'
  const envSummary = L(
    `${adapters.value.length} 个适配器 · 辅助程序${helperOk.value ? '可用' : '不可用'} · HCI 抓包${captureOk.value ? '可用' : '不可用'}`,
    `${adapters.value.length} adapters · helper ${helperOk.value ? 'ready' : 'missing'} · capture ${captureOk.value ? 'ready' : 'unavailable'}`,
  )

  let targetState = 'todo'
  let targetSummary = ''
  if (path.value === 'ble') {
    if (fixtureRunning.value && fixtureAddress.value) {
      targetState = 'done'
      targetSummary = L(`内置 Fixture · ${fixture.value.adapter} · ${fixtureAddress.value}`, `Built-in fixture · ${fixture.value.adapter} · ${fixtureAddress.value}`)
    } else if (compatibleTarget.value) {
      targetState = 'done'
      targetSummary = L(`外部目标 · ${compatibleTarget.value.address}`, `External target · ${compatibleTarget.value.address}`)
    } else if (target.value && target.value.address) {
      targetState = 'warn'
      targetSummary = L(`目标标记为 BR/EDR，请确认支持 BLE · ${target.value.address}`, `Target is marked BR/EDR; confirm BLE support · ${target.value.address}`)
    } else {
      targetSummary = L('启动 BLE Fixture，或扫描并设置外部目标', 'Start the BLE fixture, or scan and set an external target')
    }
  } else if (compatibleTarget.value) {
    const current = compatibleTarget.value
    targetState = 'done'
    targetSummary = L(`经典目标 · ${current.address}${current.name ? ' · ' + current.name : ''}`, `Classic target · ${current.address}${current.name ? ' · ' + current.name : ''}`)
  } else if (target.value && target.value.address) {
    targetState = 'warn'
    targetSummary = L(`目标标记为 BLE，请确认支持 BR/EDR · ${target.value.address}`, `Target is marked BLE; confirm BR/EDR support · ${target.value.address}`)
  } else {
    targetSummary = L('扫描并选择一台支持 BR/EDR 的目标设备', 'Scan and choose a BR/EDR-capable target')
  }

  let runState = 'todo'
  let runSummary = L('尚未执行该路径的测试', 'No test run for this path yet')
  if (latestRun.value) {
    const r = latestRun.value
    if (r.status === 'running') {
      runState = 'active'
      runSummary = L(`运行中 · ${r.case || r.kind}`, `Running · ${r.case || r.kind}`)
    } else if (runSucceeded(r.status)) {
      runState = 'done'
      runSummary = L(`${r.case || r.kind} · 已完成`, `${r.case || r.kind} · completed`)
    } else {
      runState = 'warn'
      runSummary = L(`${r.case || r.kind} · ${statusLabel(r.status)}`, `${r.case || r.kind} · ${statusLabel(r.status)}`)
    }
  }

  let captureState = 'todo'
  let captureSummary = L('测试运行后自动生成 HCI 抓包', 'HCI capture is generated after a test run')
  if (latestRun.value) {
    if (latestRun.value.capture) {
      captureState = 'done'
      captureSummary = latestRun.value.capture
    } else {
      captureState = 'warn'
      captureSummary = L('本次运行未生成 HCI 抓包', 'No HCI capture for this run')
    }
  }

  let verifyState = 'todo'
  let verifySummary = L('运行完成后校验证据清单', 'Verify the evidence manifest after a run')
  if (latestRun.value) {
    if (latestDetailLoading.value) {
      verifyState = 'active'
      verifySummary = L('正在读取证据清单...', 'Loading evidence manifest...')
    } else if ((latestVerify.value && latestVerify.value.ok) || (latestDetail.value && latestDetail.value.manifest_ok)) {
      verifyState = 'done'
      verifySummary = L('SHA-256 清单校验通过', 'SHA-256 manifest verified')
    } else if (latestVerify.value && !latestVerify.value.ok) {
      verifyState = 'warn'
      verifySummary = L('清单校验失败，请检查文件', 'Manifest verification failed; check files')
    } else if (latestDetail.value) {
      verifyState = 'warn'
      verifySummary = L('运行已生成证据，等待校验清单', 'Evidence ready; manifest verification pending')
    }
  }

  let reportState = 'todo'
  let reportSummary = L('测试运行后生成 Markdown 报告', 'Markdown report is generated after a test run')
  if (latestRun.value && reportReady.value) {
    reportState = 'done'
    reportSummary = L('report.md 已生成，可预览与下载', 'report.md is ready to preview and download')
  }

  const base = [
    {
      id: 'env', num: '01', icon: 'hardware', state: rawStepStatus({ state: envState }), summary: envSummary,
      kicker: L('步骤 1 · 硬件与工具链', 'Step 1 · Hardware & toolchain'),
      title: L('环境与适配器', 'Environment & adapters'),
      desc: L('确认 Linux 蓝牙适配器、Python 辅助程序与 btmon 抓包能力均已就绪。建议主测适配器与 BLE Fixture 适配器分开选择。', 'Confirm the Bluetooth adapters, Python helper and btmon capture capability are ready. Use separate adapters for the primary tests and the BLE fixture.'),
    },
    {
      id: 'target', num: '02', icon: path.value === 'ble' ? 'gatt' : 'target', state: rawStepStatus({ state: targetState }), summary: targetSummary,
      kicker: L('步骤 2 · 测试目标', 'Step 2 · Test target'),
      title: path.value === 'ble' ? L('准备 BLE 目标 / Fixture', 'Prepare BLE target / fixture') : L('选择 BR/EDR 目标', 'Select BR/EDR target'),
      desc: path.value === 'ble'
        ? L('BLE 正例推荐用另一只适配器承载内置 Fixture；也可以扫描并选择一台已授权的 BLE 外设。Fixture 运行时会独占承载它的适配器。', 'For positive BLE tests, host the built-in fixture on another adapter; you can also scan and choose an authorized BLE peripheral. The fixture leases its host adapter while running.')
        : L('填写或从扫描结果选择一台已授权的经典蓝牙目标设备。若目标只支持 BLE，请更换设备后再执行 BR/EDR 测试。', 'Enter or choose an authorized classic Bluetooth target from scan results. If the target only supports BLE, pick another device before running BR/EDR tests.'),
    },
    {
      id: 'run', num: '03', icon: path.value === 'ble' ? 'ble' : 'br', state: rawStepStatus({ state: runState }), summary: runSummary,
      kicker: L('步骤 3 · 有界测试', 'Step 3 · Bounded tests'),
      title: L('执行测试场景', 'Run a test scenario'),
      desc: L('选择一条有界测试场景，后端会在启动前再次校验参数、占用主测适配器、记录执行计划与 HCI 抓包，并生成独立运行目录。', 'Choose a bounded test scenario; the backend re-validates parameters, leases the primary adapter, records the plan and HCI capture, and creates an isolated run directory.'),
    },
    {
      id: 'capture', num: '04', icon: 'capture', state: rawStepStatus({ state: captureState }), summary: captureSummary,
      kicker: L('步骤 4 · 证据采集', 'Step 4 · Evidence capture'),
      title: L('HCI 抓包与结果', 'HCI capture & results'),
      desc: L('每次测试运行都会尽量采集 btmon HCI snoop（capture.btsnoop），同时落盘 plan.json、events.jsonl、worker.log 与 result.json。', 'Each run captures btmon HCI snoop (capture.btsnoop) when possible and writes plan.json, events.jsonl, worker.log and result.json.'),
    },
    {
      id: 'verify', num: '05', icon: 'shield', state: rawStepStatus({ state: verifyState }), summary: verifySummary,
      kicker: L('步骤 5 · 完整性校验', 'Step 5 · Integrity verification'),
      title: L('校验证据清单', 'Verify evidence manifest'),
      desc: L('重新计算运行目录中每个证据文件的 SHA-256，与 manifest.json 对照，确认结果、抓包与报告未被修改。', 'Recompute SHA-256 for every evidence file in the run directory and compare with manifest.json to confirm results, capture and report are intact.'),
    },
    {
      id: 'report', num: '06', icon: 'file-text', state: rawStepStatus({ state: reportState }), summary: reportSummary,
      kicker: L('步骤 6 · 报告与归档', 'Step 6 · Report & archive'),
      title: L('查看报告与运行记录', 'Report & run history'),
      desc: L('在运行记录中查看结构化结果、安全发现、报告预览、证据文件清单，并下载报告和证据文件。', 'Review structured results, security findings, report preview and evidence file list, then download the report and evidence files.'),
    },
  ]

  const firstPending = base.findIndex((s) => s.state !== 'done')
  const currentIndex = firstPending === -1 ? base.length - 1 : firstPending
  return base.map((step, i) => {
    let state = step.state
    if (i === currentIndex && firstPending !== -1 && state === 'todo') state = 'active'
    return {
      ...step,
      state,
      current: i === currentIndex,
      stateLabel: state === 'done'
        ? L('已完成', 'Done')
        : state === 'active'
          ? L('进行中', 'Current')
          : state === 'warn'
            ? L('需注意', 'Attention')
            : L('待开始', 'Pending'),
      stateIcon: state === 'done' ? 'check' : state === 'active' ? 'play' : state === 'warn' ? 'alert' : 'clock',
      badgeClass: state === 'done' ? 'success' : state === 'active' ? 'info' : state === 'warn' ? 'warning' : 'neutral',
      connectorDone: i < currentIndex && step.state === 'done',
    }
  })
})

const selectedStep = computed(() => steps.value.find((s) => s.id === selectedStepId.value) || steps.value[0])
const doneCount = computed(() => steps.value.filter((s) => s.state === 'done').length)
const progressPct = computed(() => Math.round((doneCount.value / steps.value.length) * 100))

const evidenceChain = computed(() => {
  const run = latestRun.value
  const detail = latestDetail.value
  const files = (detail && Array.isArray(detail.files) ? detail.files : [])
  const manifest = detail ? Boolean(detail.manifest_ok) : false
  return [
    {
      key: 'run', icon: 'run', label: L('测试运行', 'Test run'),
      value: run ? `${run.case || run.kind} · ${statusLabel(run.status)}` : L('尚未运行', 'No run'),
      state: !run ? 'todo' : runSucceeded(run.status) ? 'done' : run.status === 'running' ? 'active' : 'warn',
    },
    {
      key: 'capture', icon: 'capture', label: L('HCI 抓包', 'HCI capture'),
      value: run && run.capture ? run.capture : L('无抓包', 'No capture'),
      state: !run ? 'todo' : run.capture ? 'done' : 'warn',
    },
    {
      key: 'result', icon: 'file-text', label: L('结果与计划', 'Result & plan'),
      value: detail ? `${files.length} ${L('个证据文件', 'evidence files')}` : L('读取中...', 'Loading...'),
      state: detail ? 'done' : 'todo',
    },
    {
      key: 'manifest', icon: 'shield', label: L('SHA-256 清单', 'SHA-256 manifest'),
      value: detail ? (manifest ? L('完整', 'Intact') : L('待校验', 'Unverified')) : L('尚未生成', 'Not generated'),
      state: !detail ? 'todo' : manifest ? 'done' : 'warn',
    },
    {
      key: 'report', icon: 'download', label: L('报告归档', 'Report'),
      value: reportReady.value ? 'report.md' : L('待生成', 'Pending'),
      state: reportReady.value ? 'done' : 'todo',
    },
  ]
})

const scanSummary = computed(() => {
  if (!scan.value || !Array.isArray(scan.value.devices)) return L('尚未扫描', 'No scan yet')
  return L(`${scan.value.devices.length} 台设备 · ${fmtTime(scan.value.scanned_at)}`, `${scan.value.devices.length} devices · ${fmtTime(scan.value.scanned_at)}`)
})

async function refreshData(silent = true) {
  if (pollBusy) return
  pollBusy = true
  try {
    const [fixtureRes, runsRes, scanRes] = await Promise.allSettled([
      api.fixtureStatus(),
      api.runs(),
      api.scanLatest(),
      refreshLive(),
    ])
    if (fixtureRes.status === 'fulfilled' && fixtureRes.value && typeof fixtureRes.value === 'object') {
      fixture.value = {
        running: false, adapter: '', address: '', name: 'BTFixture', writes: 0, last_seq: 0, error: '',
        ...fixtureRes.value,
      }
    }
    if (runsRes.status === 'fulfilled') {
      const list = (runsRes.value && runsRes.value.runs) || []
      runs.value = [...list].sort((a, b) => String(b.created_at || '').localeCompare(String(a.created_at || '')))
    }
    if (scanRes.status === 'fulfilled') {
      scan.value = scanRes.value || null
    }
    if (!silent && error.value) error.value = ''
  } finally {
    pollBusy = false
  }
}

async function load() {
  loading.value = true
  error.value = ''
  const [sysRes] = await Promise.allSettled([api.system(), refreshLive(), refreshData(true)])
  if (sysRes.status === 'fulfilled') system.value = sysRes.value
  else error.value = (sysRes.reason && sysRes.reason.message) || String(sysRes.reason)
  loading.value = false
}

async function refresh() {
  if (refreshing.value) return
  refreshing.value = true
  error.value = ''
  const [sysRes] = await Promise.allSettled([api.system(), refreshLive(), refreshData(false)])
  if (sysRes.status === 'fulfilled') system.value = sysRes.value
  else error.value = (sysRes.reason && sysRes.reason.message) || String(sysRes.reason)
  refreshing.value = false
}

async function startFixture() {
  if (fixtureBusy.value) return
  fixtureBusy.value = true
  fixtureError.value = ''
  try {
    const adapterId = preferredFixtureAdapter.value
    if (!adapterId) {
      throw new Error(L('没有可用于 Fixture 的空闲适配器', 'No idle adapter available for the fixture'))
    }
    const res = await api.startFixture({ adapter: adapterId, name: 'BTFixture' })
    fixture.value = { ...fixture.value, ...(res || { running: true }) }
    await refreshData(false)
    toast(L('BLE Fixture 已启动', 'BLE fixture started'))
  } catch (err) {
    fixtureError.value = err.message || String(err)
    toastError(err)
  } finally {
    fixtureBusy.value = false
  }
}

async function stopFixture() {
  if (fixtureBusy.value) return
  fixtureBusy.value = true
  fixtureError.value = ''
  try {
    const stoppedAddress = fixture.value.address
    const res = await api.stopFixture()
    fixture.value = { ...fixture.value, ...(res || { running: false }) }
    if (stoppedAddress && target.value && target.value.address === stoppedAddress) {
      clearCurrentTarget()
    }
    await refreshData(false)
    toast(L('BLE Fixture 已停止', 'BLE fixture stopped'), 'info')
  } catch (err) {
    fixtureError.value = err.message || String(err)
    toastError(err)
  } finally {
    fixtureBusy.value = false
  }
}

function setCurrentTarget(device) {
  if (!device || !device.address) return
  setTarget(device, path.value === 'ble' ? 'le' : 'bredr')
  toast(L('已设为当前测试目标', 'Set as current test target'))
}

function useFixtureAsTarget() {
  if (!fixtureAddress.value) return
  setCurrentTarget({ address: fixtureAddress.value, display_name: fixture.value.name || 'BTFixture', transport: 'le' })
}

function clearCurrentTarget() {
  clearTarget()
  toast(L('已清除当前目标', 'Cleared current target'), 'info')
}

async function copyValue(value, label) {
  if (!value) return
  await copyText(value, L(`已复制 ${label}`, `Copied ${label}`))
}

async function verifyManifest() {
  const run = latestRun.value
  if (!run || verifyBusy.value) return
  verifyBusy.value = true
  verifyResult.value = null
  try {
    const res = await api.verifyRun(run.id)
    verifyResult.value = { runId: run.id, ...(res || { ok: false, checked: 0, errors: [] }) }
    if (latestDetail.value && latestDetail.value.id === run.id) {
      latestDetail.value = { ...latestDetail.value, manifest_ok: Boolean(res && res.ok) }
    }
    if (res && res.ok) toast(L('证据清单校验通过', 'Evidence manifest verified'))
    else toast(L('证据清单校验失败，请检查文件', 'Manifest verification failed; check files'), 'error')
  } catch (err) {
    toastError(err)
  } finally {
    verifyBusy.value = false
  }
}

watch(
  () => (latestRun.value && latestRun.value.id) || '',
  async (id) => {
    detailToken++
    const token = detailToken
    verifyResult.value = null
    latestDetail.value = null
    latestDetailLoading.value = false
    if (!id) return
    latestDetailLoading.value = true
    try {
      const detail = await api.run(id)
      if (token === detailToken) latestDetail.value = detail
    } catch (_) {
      if (token === detailToken) latestDetail.value = null
    } finally {
      if (token === detailToken) latestDetailLoading.value = false
    }
  },
)

onMounted(async () => {
  await load()
  await refreshData(true)
  pollTimer = setInterval(() => {
    if (!document.hidden) refreshData(true)
  }, 4000)
})

onUnmounted(() => {
  if (pollTimer) clearInterval(pollTimer)
  pollTimer = null
})
</script>

<template>
  <section>
    <header class="page-header">
      <div>
        <p class="eyebrow">{{ L('图形化测试流程', 'Guided Test Workflow') }}</p>
        <h1>{{ L('操作与验证流程', 'Operation &amp; Verification Workflow') }}</h1>
        <p>{{ L('从适配器与工具链检查、准备 Fixture/目标、执行有界测试，到 HCI 抓包、SHA-256 清单校验与报告归档，按图形化步骤完成整套操作与验证。', 'Walk through adapter/toolchain readiness, fixture/target preparation, bounded tests, HCI capture, SHA-256 manifest verification and report archiving as a visual workflow.') }}</p>
      </div>
      <div class="page-actions">
        <button class="button secondary" type="button" :disabled="refreshing" @click="refresh">
          <AppIcon :name="refreshing ? 'spinner' : 'refresh'" :size="15" />{{ refreshing ? L('刷新中...', 'Refreshing...') : L('刷新流程状态', 'Refresh workflow') }}
        </button>
      </div>
    </header>

    <div v-if="error" class="error-panel mb">
      <strong>{{ L('无法完整加载流程状态', 'Failed to load full workflow state') }}</strong>
      <p>{{ error }}</p>
      <button class="button secondary small" type="button" @click="refresh">{{ L('重试', 'Retry') }}</button>
    </div>

    <div class="card card-pad workflow-path-card mb">
      <div class="workflow-path-copy">
        <p class="eyebrow">{{ L('验证路径', 'Verification path') }}</p>
        <h2>{{ L('选择本次要走的测试链路', 'Choose the test path') }}</h2>
        <p>{{ L('流程状态会实时读取适配器、Fixture、最近扫描与运行记录；切换路径后步骤 2–6 会自动切换为对应协议的目标与场景。', 'Live state is read from adapters, fixture, latest scan and runs; switching the path updates steps 2–6 for the selected protocol.') }}</p>
      </div>
      <div class="workflow-path-switch" role="tablist" :aria-label="L('测试路径', 'Test path')">
        <button
          class="workflow-path-option"
          :class="{ active: path === 'ble' }"
          type="button"
          role="tab"
          :aria-selected="path === 'ble'"
          @click="path = 'ble'"
        >
          <span class="workflow-path-icon"><AppIcon name="ble" :size="18" /></span>
          <span>
            <strong>BLE</strong>
            <small>{{ L('Fixture → GATT 审计/读取/写入 → 证据校验', 'Fixture → GATT audit/read/write → evidence verification') }}</small>
          </span>
        </button>
        <button
          class="workflow-path-option"
          :class="{ active: path === 'bredr' }"
          type="button"
          role="tab"
          :aria-selected="path === 'bredr'"
          @click="path = 'bredr'"
        >
          <span class="workflow-path-icon"><AppIcon name="br" :size="18" /></span>
          <span>
            <strong>BR/EDR</strong>
            <small>{{ L('经典目标 → SDP/L2CAP/l2ping → 证据校验', 'Classic target → SDP/L2CAP/l2ping → evidence verification') }}</small>
          </span>
        </button>
      </div>
    </div>

    <div class="card card-pad workflow-rail-card mb">
      <div class="card-head">
        <div>
          <h2>{{ L('六步操作与验证流程', 'Six-step operation &amp; verification flow') }}</h2>
          <p>{{ L('点击步骤卡片查看详情、实时检查项与可执行操作', 'Click a step card for details, live checks and actions') }}</p>
        </div>
        <span class="badge" :class="doneCount === steps.length ? 'success' : 'info'">{{ doneCount }}/{{ steps.length }} {{ L('步已完成', 'steps done') }}</span>
      </div>
      <div class="workflow-progress-head">
        <span>{{ path === 'ble' ? L('BLE 标准验证', 'BLE standard verification') : L('BR/EDR 经典验证', 'BR/EDR classic verification') }}</span>
        <strong>{{ progressPct }}%</strong>
      </div>
      <div class="progress mb"><div class="progress-bar" :style="{ width: `${progressPct}%` }"></div></div>

      <div class="flow-rail" role="list">
        <template v-for="(step, i) in steps" :key="step.id">
          <button
            type="button"
            class="flow-step"
            :class="[step.state, { selected: selectedStepId === step.id }]"
            role="listitem"
            :aria-current="selectedStepId === step.id ? 'step' : undefined"
            @click="selectedStepId = step.id"
          >
            <span class="flow-step-head">
              <span class="flow-step-icon"><AppIcon :name="step.icon" :size="16" /></span>
              <span class="flow-step-num">{{ step.num }}</span>
              <span class="flow-step-state" :title="step.stateLabel"><AppIcon :name="step.stateIcon" :size="12" /></span>
            </span>
            <strong class="flow-step-title">{{ step.title }}</strong>
            <small class="flow-step-summary">{{ step.summary }}</small>
          </button>
          <div v-if="i < steps.length - 1" class="flow-link" :class="{ done: step.connectorDone }" aria-hidden="true">
            <AppIcon name="chevron-right" :size="14" />
          </div>
        </template>
      </div>
    </div>

    <div class="grid two wide-left workflow-main-grid">
      <div class="card card-pad workflow-detail-card">
        <div class="card-head">
          <div>
            <p class="workflow-detail-eyebrow">
              <span class="step-badge">{{ selectedStep.num }}</span>
              <span>{{ selectedStep.kicker }}</span>
            </p>
            <h2>{{ selectedStep.title }}</h2>
            <p>{{ selectedStep.desc }}</p>
          </div>
          <span class="badge" :class="selectedStep.badgeClass">{{ selectedStep.stateLabel }}</span>
        </div>

        <!-- Step 1: environment -->
        <template v-if="selectedStep.id === 'env'">
          <div class="workflow-check-grid">
            <div class="workflow-check" :class="adapters.length ? 'ok' : 'warn'">
              <span class="workflow-check-icon"><AppIcon :name="adapters.length ? 'check' : 'alert'" :size="15" /></span>
              <div>
                <strong>{{ L('蓝牙适配器', 'Bluetooth adapters') }}</strong>
                <small>{{ adapters.length ? L(`检测到 ${adapters.length} 个适配器，推荐 ${recommendedAdapter || '—'}`, `${adapters.length} adapters detected; recommended ${recommendedAdapter || '—'}`) : L('未检测到适配器，请检查 USB 直通与 BlueZ', 'No adapter detected; check USB passthrough and BlueZ') }}</small>
              </div>
            </div>
            <div class="workflow-check" :class="helperOk ? 'ok' : 'warn'">
              <span class="workflow-check-icon"><AppIcon :name="helperOk ? 'check' : 'alert'" :size="15" /></span>
              <div>
                <strong>{{ L('Python 辅助程序', 'Python helper') }}</strong>
                <small>{{ helperOk ? L('Bleak / BlueZ 辅助程序可调用', 'Bleak / BlueZ helper is callable') : L('辅助程序不可用，BLE/BR 测试会失败', 'Helper unavailable; BLE/BR tests will fail') }}</small>
              </div>
            </div>
            <div class="workflow-check" :class="captureOk ? 'ok' : 'warn'">
              <span class="workflow-check-icon"><AppIcon :name="captureOk ? 'check' : 'alert'" :size="15" /></span>
              <div>
                <strong>{{ L('HCI 抓包能力', 'HCI capture capability') }}</strong>
                <small>{{ captureOk ? L('btmon 可为测试生成 .btsnoop', 'btmon can generate .btsnoop captures') : L('抓包不可用，测试仍会运行但缺少 HCI 证据', 'Capture unavailable; tests run without HCI evidence') }}</small>
              </div>
            </div>
            <div class="workflow-check" :class="recommendedAdapter ? 'ok' : 'warn'">
              <span class="workflow-check-icon"><AppIcon :name="recommendedAdapter ? 'check' : 'alert'" :size="15" /></span>
              <div>
                <strong>{{ L('推荐主测适配器', 'Recommended primary adapter') }}</strong>
                <small class="mono">{{ recommendedAdapter || '—' }}</small>
              </div>
            </div>
            <div v-if="(store.sniffers || []).length > 0" class="workflow-check ok">
              <span class="workflow-check-icon"><AppIcon name="radio" :size="15" /></span>
              <div>
                <strong>{{ L('nRF52840 空口 Sniffer', 'nRF52840 OTA Sniffer') }}</strong>
                <small class="mono">{{ store.sniffers.map((s) => (s.ports && s.ports.length ? s.ports.join(', ') : s.name)).join(' · ') }}</small>
              </div>
            </div>
          </div>
          <div class="workflow-actions">
            <button
              v-if="adapters.length === 0 && (store.ignoredInternal || []).length > 0"
              class="button primary"
              type="button"
              :disabled="policyBusy"
              @click="enableOnboardBt"
            >
              <AppIcon :name="policyBusy ? 'spinner' : 'bluetooth'" :size="15" />
              {{ policyBusy ? L('启用中...', 'Enabling...') : L(`一键启用宿主机内置蓝牙 (${store.ignoredInternal.length})`, `Enable onboard BT (${store.ignoredInternal.length})`) }}
            </button>
            <router-link class="button primary" to="/system"><AppIcon name="system" :size="15" />{{ L('系统与工具链', 'System &amp; toolchain') }}</router-link>
            <router-link class="button secondary" to="/hardware"><AppIcon name="hardware" :size="15" />{{ L('硬件与适配器指南', 'Hardware &amp; adapter guide') }}</router-link>
            <button class="button secondary" type="button" :disabled="refreshing" @click="refresh">
              <AppIcon :name="refreshing ? 'spinner' : 'refresh'" :size="15" />{{ L('重新检查', 'Recheck') }}
            </button>
          </div>
        </template>

        <!-- Step 2: target -->
        <template v-else-if="selectedStep.id === 'target'">
          <template v-if="path === 'ble'">
            <div class="workflow-status-box" :class="fixtureRunning ? 'ok' : 'idle'">
              <div class="workflow-status-head">
                <div class="row gap-sm">
                  <span class="flow-step-icon"><AppIcon name="gatt" :size="16" /></span>
                  <div>
                    <strong>{{ L('内置 BLE Fixture', 'Built-in BLE fixture') }}</strong>
                    <small>{{ fixtureRunning ? L(`运行中 · ${fixture.adapter || '—'}`, `Running · ${fixture.adapter || '—'}`) : L('未运行', 'Stopped') }}</small>
                  </div>
                </div>
                <span class="badge" :class="fixtureRunning ? 'success' : 'neutral'">{{ fixtureRunning ? L('运行中', 'Running') : L('未运行', 'Stopped') }}</span>
              </div>
              <dl v-if="fixtureRunning" class="summary-list three mt-sm">
                <div class="summary-item">
                  <dt>{{ L('广播名称', 'Advertising name') }}</dt>
                  <dd class="mono">{{ fixture.name || 'BTFixture' }}</dd>
                </div>
                <div class="summary-item">
                  <dt>{{ L('目标地址', 'Target address') }}</dt>
                  <dd class="mono">
                    {{ fixture.address || '—' }}
                    <button v-if="fixture.address" class="icon-button tiny subtle" type="button" :aria-label="L('复制目标地址', 'Copy target address')" @click="copyValue(fixture.address, L('目标地址', 'target address'))">
                      <AppIcon name="copy" :size="12" />
                    </button>
                  </dd>
                </div>
                <div class="summary-item">
                  <dt>{{ L('目标端写入', 'Target writes') }}</dt>
                  <dd>{{ fixture.writes || 0 }} <span v-if="fixture.last_seq" class="muted small">· last_seq {{ fixture.last_seq }}</span></dd>
                </div>
              </dl>
              <p v-if="fixture.error" class="field-error mt-sm">{{ fixture.error }}</p>
              <div class="workflow-actions">
                <button v-if="!fixtureRunning" class="button primary" type="button" :disabled="fixtureBusy" @click="startFixture">
                  <AppIcon :name="fixtureBusy ? 'spinner' : 'play'" :size="15" />{{ fixtureBusy ? L('启动中...', 'Starting...') : L('启动 BLE Fixture', 'Start BLE fixture') }}
                </button>
                <button v-else class="button danger" type="button" :disabled="fixtureBusy" @click="stopFixture">
                  <AppIcon :name="fixtureBusy ? 'spinner' : 'stop'" :size="15" />{{ fixtureBusy ? L('停止中...', 'Stopping...') : L('停止 BLE Fixture', 'Stop BLE fixture') }}
                </button>
                <router-link class="button secondary" to="/fixture"><AppIcon name="external" :size="15" />{{ L('打开 Fixture 页面', 'Open fixture page') }}</router-link>
                <button v-if="fixtureRunning" class="button secondary" type="button" @click="useFixtureAsTarget">
                  <AppIcon name="target" :size="15" />{{ L('设为当前目标', 'Use as target') }}
                </button>
              </div>
              <p v-if="fixtureError" class="field-error mt-sm">{{ fixtureError }}</p>
            </div>
          </template>

          <div class="workflow-target-current mt">
            <div class="workflow-target-main">
              <span class="flow-step-icon"><AppIcon name="target" :size="16" /></span>
              <div>
                <strong>{{ L('当前测试目标', 'Current test target') }}</strong>
                <small v-if="activeTarget" class="mono">
                  {{ activeTarget }}<span v-if="activeTargetName"> · {{ activeTargetName }}</span>
                  <span v-if="path === 'ble' && fixtureRunning && activeTarget === fixtureAddress" class="badge success ml">{{ L('来自 Fixture', 'From fixture') }}</span>
                </small>
                <small v-else-if="target && target.address" class="mono">{{ target.address }} <span class="badge warning ml">{{ L('当前路径不适用', 'Not usable on this path') }}</span></small>
                <small v-else>{{ L('尚未设置目标', 'No target set') }}</small>
              </div>
            </div>
            <div class="workflow-actions">
              <button v-if="target && target.address" class="button secondary small" type="button" @click="clearCurrentTarget">{{ L('清除目标', 'Clear target') }}</button>
              <router-link class="button secondary small" to="/scan"><AppIcon name="scan" :size="14" />{{ L('扫描设备', 'Scan devices') }}</router-link>
            </div>
          </div>

          <div class="workflow-candidates mt">
            <div class="card-head">
              <div>
                <h3>{{ path === 'ble' ? L('最近扫描的 BLE 候选设备', 'Recent BLE scan candidates') : L('最近扫描的 BR/EDR 候选设备', 'Recent BR/EDR scan candidates') }}</h3>
                <p>{{ scanSummary }}</p>
              </div>
              <router-link class="button secondary small" to="/scan">{{ L('去扫描', 'Scan now') }}</router-link>
            </div>
            <div v-if="candidateDevices.length" class="workflow-candidate-list">
              <button v-for="d in candidateDevices" :key="d.address" class="workflow-candidate" type="button" @click="setCurrentTarget(d)">
                <span class="workflow-candidate-main">
                  <strong>{{ deviceDisplayName(d) }}</strong>
                  <small class="mono">{{ d.address }}<span v-if="d.rssi != null"> · {{ d.rssi }} dBm</span></small>
                </span>
                <span class="badge info">{{ L('设为目标', 'Use target') }}</span>
              </button>
            </div>
            <div v-else class="empty compact">{{ L('尚无匹配设备，请在“扫描与识别”页面完成一次扫描。', 'No matching devices yet; run a scan from Scan &amp; Inspect.') }}</div>
          </div>
        </template>

        <!-- Step 3: run -->
        <template v-else-if="selectedStep.id === 'run'">
          <div class="workflow-scenario-grid">
            <router-link v-for="s in scenarios" :key="s.id" class="workflow-scenario" :to="scenarioTo(s)">
              <span class="workflow-scenario-icon"><AppIcon :name="s.icon" :size="17" /></span>
              <span class="workflow-scenario-copy">
                <strong>{{ s.title }}</strong>
                <small>{{ s.desc }}</small>
              </span>
              <span v-if="s.type" class="badge" :class="s.type.cls" :title="s.type.detail">{{ s.type.label }}</span>
              <span class="workflow-scenario-code mono">{{ s.code }}</span>
              <AppIcon class="quick-arrow" name="chevron-right" :size="15" />
            </router-link>
          </div>
          <div v-if="latestRun" class="workflow-run-summary mt">
            <div class="workflow-run-head">
              <div>
                <strong>{{ latestRun.title || latestRun.case || latestRun.kind }}</strong>
                <small class="mono">{{ latestRun.id }} · {{ fmtTime(latestRun.created_at) }}</small>
              </div>
              <span class="status-pill" :class="statusClass(latestRun.status)"><span class="dot"></span>{{ statusLabel(latestRun.status) }}</span>
            </div>
            <dl class="summary-list four mt-sm">
              <div class="summary-item"><dt>{{ L('目标', 'Target') }}</dt><dd class="mono">{{ latestRun.target || '—' }}</dd></div>
              <div class="summary-item"><dt>{{ L('适配器', 'Adapter') }}</dt><dd class="mono">{{ latestRun.adapter || '—' }}</dd></div>
              <div class="summary-item"><dt>{{ L('耗时', 'Duration') }}</dt><dd>{{ fmtElapsed(latestRun.duration_ms) }}</dd></div>
              <div class="summary-item"><dt>{{ L('安全评级', 'Security') }}</dt><dd><span class="badge" :class="securityClass(latestRun.security)">{{ securityLabel(latestRun.security) }}</span></dd></div>
            </dl>
          </div>
          <div v-if="store.runningJobs.length" class="notice info mt">
            <span class="notice-mark"><AppIcon name="jobs" :size="14" /></span>
            <div>
              <strong>{{ L('后台任务运行中', 'Background jobs running') }}</strong>
              <p>{{ store.runningJobs.length }} {{ L('个任务正在执行；完成后本页会自动刷新最近运行状态。', 'jobs are running; this page refreshes the latest run automatically.') }}</p>
            </div>
            <router-link class="button secondary small" to="/jobs">{{ L('任务中心', 'Job center') }}</router-link>
          </div>
          <p v-if="!activeTarget" class="field-hint mt">{{ L('提示：先在步骤 2 启动 Fixture 或设置测试目标，测试表单会自动带入目标地址。', 'Tip: start the fixture or set a target in step 2 first; the test form will prefill the target address.') }}</p>
        </template>

        <!-- Step 4: capture -->
        <template v-else-if="selectedStep.id === 'capture'">
          <div class="workflow-check-grid">
            <div class="workflow-check" :class="latestRun && latestRun.capture ? 'ok' : latestRun ? 'warn' : 'idle'">
              <span class="workflow-check-icon"><AppIcon :name="latestRun && latestRun.capture ? 'check' : 'alert'" :size="15" /></span>
              <div>
                <strong>{{ L('HCI snoop 抓包', 'HCI snoop capture') }}</strong>
                <small :class="{ mono: latestRun && latestRun.capture }">{{ latestRun && latestRun.capture ? latestRun.capture : (latestRun ? L('本次运行未生成抓包', 'No capture generated for this run') : L('执行测试后自动生成', 'Generated automatically after a run')) }}</small>
              </div>
            </div>
            <div class="workflow-check" :class="latestDetail ? 'ok' : latestRun ? 'active' : 'idle'">
              <span class="workflow-check-icon"><AppIcon :name="latestDetail ? 'check' : 'clock'" :size="15" /></span>
              <div>
                <strong>{{ L('结果与执行计划', 'Result &amp; execution plan') }}</strong>
                <small>{{ latestDetail ? `${(latestDetail.files || []).length} ${L('个证据文件已生成', 'evidence files generated')}` : (latestRun ? L('正在读取运行详情...', 'Loading run detail...') : L('尚无运行记录', 'No run yet')) }}</small>
              </div>
            </div>
          </div>
          <div v-if="latestRun && latestRun.capture" class="workflow-file-box mt">
            <div>
              <strong class="mono">{{ latestRun.capture }}</strong>
              <small>{{ L('可在 BTSnoop 抓包分析页查看 HCI 命令、事件、ACL、LE Meta、ATT 与 SMP 分布。', 'Inspect HCI commands, events, ACL, LE Meta, ATT and SMP distribution on the BTSnoop analysis page.') }}</small>
            </div>
            <router-link class="button primary small" :to="{ path: '/capture', query: { run_id: latestRun.id } }">
              <AppIcon name="capture" :size="14" />{{ L('分析抓包', 'Analyze capture') }}
            </router-link>
          </div>
          <div v-else class="empty mt">{{ L('完成一次测试后，生成的 capture.btsnoop 会显示在这里。', 'After a test run, its capture.btsnoop appears here.') }}</div>
          <div class="workflow-actions">
            <router-link v-if="latestRun" class="button secondary" :to="{ path: '/runs', query: { id: latestRun.id } }">
              <AppIcon name="eye" :size="15" />{{ L('查看本次运行', 'View run detail') }}
            </router-link>
            <router-link
              v-if="(store.sniffers || []).length > 0"
              class="button secondary"
              :to="{ path: '/capture', query: { tab: 'ota', target: activeTarget || undefined } }"
            >
              <AppIcon name="radio" :size="15" />{{ L('打开空口 BLE Sniffer', 'Open OTA BLE Sniffer') }}
            </router-link>
          </div>
        </template>

        <!-- Step 5: verify -->
        <template v-else-if="selectedStep.id === 'verify'">
          <div v-if="!latestRun" class="empty">{{ L('先完成一次测试运行，再校验证据清单。', 'Complete a test run before verifying the evidence manifest.') }}</div>
          <template v-else>
            <div class="workflow-check-grid">
              <div class="workflow-check" :class="latestDetail && latestDetail.manifest_ok ? 'ok' : latestDetail ? 'warn' : 'active'">
                <span class="workflow-check-icon"><AppIcon :name="latestDetail && latestDetail.manifest_ok ? 'check' : 'shield'" :size="15" /></span>
                <div>
                  <strong>{{ L('manifest.json 完整性', 'manifest.json integrity') }}</strong>
                  <small>{{ latestDetail ? (latestDetail.manifest_ok ? L('清单与当前文件一致', 'Manifest matches current files') : L('尚未校验或存在差异，请点击校验', 'Unverified or mismatched; run verification')) : L('正在读取证据清单...', 'Loading evidence manifest...') }}</small>
                </div>
              </div>
              <div class="workflow-check" :class="latestDetail ? 'ok' : 'idle'">
                <span class="workflow-check-icon"><AppIcon :name="latestDetail ? 'check' : 'clock'" :size="15" /></span>
                <div>
                  <strong>{{ L('证据文件', 'Evidence files') }}</strong>
                  <small>{{ latestDetail ? `${(latestDetail.files || []).length} ${L('个文件含 SHA-256 摘要', 'files with SHA-256 digests')}` : L('待读取', 'Pending') }}</small>
                </div>
              </div>
            </div>
            <div v-if="latestVerify" class="notice mt" :class="latestVerify.ok ? 'success' : 'danger'">
              <span class="notice-mark"><AppIcon :name="latestVerify.ok ? 'check' : 'alert'" :size="14" /></span>
              <div>
                <strong>{{ latestVerify.ok ? L('证据清单校验通过', 'Evidence manifest verified') : L('证据清单校验失败', 'Manifest verification failed') }}</strong>
                <p>{{ L('已校验 ', 'Checked ') }}{{ latestVerify.checked || 0 }}{{ L(' 个文件', ' files') }}<template v-if="latestVerify.errors && latestVerify.errors.length"> · {{ latestVerify.errors.length }} {{ L('个错误', 'errors') }}</template></p>
                <p v-for="(e, i) in latestVerify.errors || []" :key="i" class="mono small">{{ e }}</p>
              </div>
            </div>
            <div class="workflow-actions">
              <button class="button primary" type="button" :disabled="verifyBusy || latestDetailLoading" @click="verifyManifest">
                <AppIcon :name="verifyBusy ? 'spinner' : 'shield'" :size="15" />{{ verifyBusy ? L('校验中...', 'Verifying...') : L('重新校验 SHA-256 清单', 'Verify SHA-256 manifest') }}
              </button>
              <router-link class="button secondary" :to="{ path: '/runs', query: { id: latestRun.id } }">
                <AppIcon name="file-text" :size="15" />{{ L('打开运行详情', 'Open run detail') }}
              </router-link>
            </div>
          </template>
        </template>

        <!-- Step 6: report -->
        <template v-else-if="selectedStep.id === 'report'">
          <div v-if="!latestRun" class="empty">{{ L('完成测试并生成证据后，报告会出现在这里。', 'After a test run and evidence generation, the report appears here.') }}</div>
          <template v-else>
            <div class="workflow-check-grid">
              <div class="workflow-check" :class="reportReady ? 'ok' : 'warn'">
                <span class="workflow-check-icon"><AppIcon :name="reportReady ? 'check' : 'alert'" :size="15" /></span>
                <div>
                  <strong>{{ L('Markdown 报告', 'Markdown report') }}</strong>
                  <small>{{ reportReady ? 'report.md' : L('报告尚未生成', 'Report not generated') }}</small>
                </div>
              </div>
              <div class="workflow-check" :class="latestDetail && latestDetail.manifest_ok ? 'ok' : 'warn'">
                <span class="workflow-check-icon"><AppIcon :name="latestDetail && latestDetail.manifest_ok ? 'check' : 'alert'" :size="15" /></span>
                <div>
                  <strong>{{ L('证据校验状态', 'Evidence verification state') }}</strong>
                  <small>{{ latestDetail && latestDetail.manifest_ok ? L('已通过 SHA-256 校验', 'Passed SHA-256 verification') : L('建议先在步骤 5 校验清单', 'Verify the manifest in step 5 first') }}</small>
                </div>
              </div>
              <div class="workflow-check" :class="runSucceeded(latestRun.status) ? 'ok' : 'warn'">
                <span class="workflow-check-icon"><AppIcon :name="runSucceeded(latestRun.status) ? 'check' : 'alert'" :size="15" /></span>
                <div>
                  <strong>{{ L('运行状态', 'Run status') }}</strong>
                  <small>{{ latestRun.case || latestRun.kind }} · {{ statusLabel(latestRun.status) }} · {{ securityLabel(latestRun.security) }}</small>
                </div>
              </div>
            </div>
            <div class="workflow-actions">
              <router-link class="button primary" :to="{ path: '/runs', query: { id: latestRun.id } }">
                <AppIcon name="eye" :size="15" />{{ L('查看运行与报告', 'View run &amp; report') }}
              </router-link>
              <a v-if="reportReady" class="button secondary" :href="reportUrl" download="report.md">
                <AppIcon name="download" :size="15" />{{ L('下载 report.md', 'Download report.md') }}
              </a>
              <router-link class="button secondary" to="/runs">
                <AppIcon name="shield" :size="15" />{{ L('全部运行记录', 'All runs') }}
              </router-link>
            </div>
          </template>
        </template>
      </div>

      <aside class="stack">
        <div class="card card-pad">
          <div class="card-head">
            <div>
              <h2>{{ L('证据链路', 'Evidence chain') }}</h2>
              <p>{{ L('最近一次流程运行的生成与校验状态', 'Generation and verification state for the latest workflow run') }}</p>
            </div>
            <router-link v-if="latestRun" class="button secondary tiny" :to="{ path: '/runs', query: { id: latestRun.id } }">{{ L('详情', 'Detail') }}</router-link>
          </div>
          <div class="evidence-chain">
            <div v-for="(ev, i) in evidenceChain" :key="ev.key" class="evidence-node" :class="ev.state">
              <span class="evidence-node-icon"><AppIcon :name="ev.icon" :size="15" /></span>
              <div class="evidence-node-copy">
                <strong>{{ ev.label }}</strong>
                <small class="mono">{{ ev.value }}</small>
              </div>
              <span class="evidence-node-state"><AppIcon :name="ev.state === 'done' ? 'check' : ev.state === 'warn' ? 'alert' : ev.state === 'active' ? 'play' : 'clock'" :size="12" /></span>
              <span v-if="i < evidenceChain.length - 1" class="evidence-node-line" aria-hidden="true"></span>
            </div>
          </div>
        </div>

        <div class="card card-pad">
          <div class="card-head">
            <div>
              <h2>{{ L('当前上下文', 'Current context') }}</h2>
              <p>{{ L('流程正在使用的适配器、目标与任务', 'Adapters, target and jobs used by this flow') }}</p>
            </div>
          </div>
          <dl class="workflow-context-list">
            <div class="workflow-context-row">
              <dt>{{ L('验证路径', 'Path') }}</dt>
              <dd><span class="badge info">{{ path === 'ble' ? 'BLE' : 'BR/EDR' }}</span></dd>
            </div>
            <div class="workflow-context-row">
              <dt>{{ L('推荐主测适配器', 'Primary adapter') }}</dt>
              <dd class="mono">{{ primaryTestAdapter || recommendedAdapter || '—' }}</dd>
            </div>
            <div class="workflow-context-row">
              <dt>{{ L('当前路径目标', 'Path target') }}</dt>
              <dd class="mono">
                {{ activeTarget || L('未设置', 'Not set') }}
                <button v-if="activeTarget" class="icon-button tiny subtle" type="button" :aria-label="L('复制目标地址', 'Copy target address')" @click="copyValue(activeTarget, L('目标地址', 'target address'))">
                  <AppIcon name="copy" :size="12" />
                </button>
              </dd>
            </div>
            <div class="workflow-context-row">
              <dt>{{ L('BLE Fixture', 'BLE fixture') }}</dt>
              <dd>
                <span class="badge" :class="fixtureRunning ? 'success' : 'neutral'">{{ fixtureRunning ? L('运行中', 'Running') : L('停止', 'Stopped') }}</span>
                <span v-if="fixtureRunning" class="mono small ml">{{ fixture.adapter }}</span>
              </dd>
            </div>
            <div class="workflow-context-row">
              <dt>{{ L('运行中任务', 'Running jobs') }}</dt>
              <dd>
                <span class="badge" :class="store.runningJobs.length ? 'warning' : 'neutral'">{{ store.runningJobs.length }}</span>
                <router-link v-if="store.runningJobs.length" class="button secondary tiny ml" to="/jobs">{{ L('查看', 'View') }}</router-link>
              </dd>
            </div>
            <div class="workflow-context-row">
              <dt>{{ L('最近扫描', 'Last scan') }}</dt>
              <dd>{{ scanSummary }}</dd>
            </div>
          </dl>
        </div>
      </aside>
    </div>
  </section>
</template>
