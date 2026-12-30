<script setup>
import { computed, nextTick, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { api } from '../api.js'
import { L } from '../i18n.js'
import { toast, toastError } from '../toast.js'
import { store, setTarget } from '../store.js'
import { formatBytes, fmtTime, MAC_RE } from '../format.js'
import FileDropzone from '../components/FileDropzone.vue'
import FindingsList from '../components/FindingsList.vue'
import AppIcon from '../components/AppIcon.vue'

const route = useRoute()

const activeTab = ref('ota')

// ---------------------------------------------------------------------------
// BTSnoop (HCI) tab state — preserved intact
// ---------------------------------------------------------------------------
const runs = ref([])
const runsLoading = ref(true)
const runsError = ref('')
const selectedRunId = ref('')
const uploadFile = ref(null)
const busy = ref(false)
const uploading = ref(false)
const error = ref('')
const result = ref(null)
const sourceLabel = ref('')

const captureRuns = computed(() => (runs.value || []).filter((r) => r && r.capture))
const busyAny = computed(() => busy.value || uploading.value)

function normalizeList(items) {
  const list = Array.isArray(items) ? items.filter((it) => it && it.name) : []
  const total = list.reduce((sum, it) => sum + (Number(it.count) || 0), 0)
  return { list, total }
}

const tables = computed(() => {
  const r = result.value
  if (!r) return []
  return [
    { key: 'commands', title: L('HCI 命令 Top', 'Top HCI commands'), subtitle: L('主机发往控制器的命令', 'Commands sent host → controller'), ...normalizeList(r.top_commands) },
    { key: 'events', title: L('HCI 事件 Top', 'Top HCI events'), subtitle: L('控制器上报的事件', 'Events reported by the controller'), ...normalizeList(r.top_events) },
    { key: 'le_meta', title: L('LE Meta 事件', 'LE Meta events'), subtitle: L('BLE 链路层相关事件', 'BLE link-layer events'), ...normalizeList(r.le_meta) },
    { key: 'att_ops', title: L('ATT 操作', 'ATT operations'), subtitle: L('GATT 读写与通知操作', 'GATT read/write/notification operations'), ...normalizeList(r.att_ops) },
    { key: 'smp_ops', title: L('SMP 操作', 'SMP operations'), subtitle: L('配对与密钥协商操作', 'Pairing and key negotiation operations'), ...normalizeList(r.smp_ops) },
  ]
})

function shareWidth(count, total) {
  const n = Number(count) || 0
  if (!total || total <= 0) return '0%'
  return `${Math.max(2, Math.min(100, Math.round((n / total) * 100)))}%`
}

function fmtTs(value) {
  if (!value) return '—'
  return String(value)
}

async function loadRuns() {
  runsLoading.value = true
  runsError.value = ''
  try {
    const res = await api.runs()
    runs.value = (res && res.runs) || []
    const list = captureRuns.value
    if (selectedRunId.value && !list.some((r) => r.id === selectedRunId.value)) {
      selectedRunId.value = list.length ? list[0].id : ''
    } else if (!selectedRunId.value && list.length) {
      selectedRunId.value = list[0].id
    }
  } catch (err) {
    runsError.value = err.message || String(err)
  } finally {
    runsLoading.value = false
  }
}

async function analyzeRun() {
  if (!selectedRunId.value) {
    error.value = L('请先选择包含抓包的运行记录', 'Select a run with a capture first')
    return
  }
  if (busyAny.value) return
  busy.value = true
  error.value = ''
  try {
    const res = await api.analyzeBtsnoopRun(selectedRunId.value)
    result.value = res
    const run = captureRuns.value.find((r) => r.id === selectedRunId.value)
    sourceLabel.value = run ? `${run.title || run.case || run.id} · ${run.capture}` : selectedRunId.value
    toast(L('抓包分析完成', 'Capture analysis complete'))
  } catch (err) {
    error.value = err.message || String(err)
    toastError(err)
  } finally {
    busy.value = false
  }
}

async function uploadAndAnalyze() {
  if (!uploadFile.value) {
    toast(L('请先选择 .btsnoop 文件', 'Choose a .btsnoop file first'), 'info')
    return
  }
  if (busyAny.value) return
  uploading.value = true
  error.value = ''
  try {
    const file = uploadFile.value
    const res = await api.analyzeBtsnoop(file)
    result.value = res
    sourceLabel.value = `${file.name} (${formatBytes(file.size)})`
    uploadFile.value = null
    toast(L('上传并分析完成', 'Uploaded and analyzed'))
  } catch (err) {
    error.value = err.message || String(err)
    toastError(err)
  } finally {
    uploading.value = false
  }
}

// ---------------------------------------------------------------------------
// OTA Sniffer (nRF52840) tab state
// ---------------------------------------------------------------------------
const snifferInfo = ref({ status: { running: false }, sniffers: [], tshark_available: false })
const snifferLog = ref('')
const snifferLogEl = ref(null)
const snifferStarting = ref(false)
const snifferStopping = ref(false)
const snifferError = ref('')

const otaCaptures = ref([])
const otaLoading = ref(false)
const otaAnalyzing = ref(false)
const otaUploading = ref(false)
const otaUploadFile = ref(null)
const otaError = ref('')
const otaResult = ref(null)
const otaSourceLabel = ref('')

const otaForm = reactive({
  mode: 'scan', // 'scan' | 'follow'
  port: '',
  target: '',
  addrType: 'public',
  duration: 30,
  label: '',
})

let snifferPollTimer = null
let prevSnifferRunning = false

const snifferRunning = computed(() => Boolean(snifferInfo.value && snifferInfo.value.status && snifferInfo.value.status.running))
const snifferStatus = computed(() => (snifferInfo.value && snifferInfo.value.status) || {})
const detectedSniffers = computed(() => {
  const local = (snifferInfo.value && Array.isArray(snifferInfo.value.sniffers) && snifferInfo.value.sniffers.length)
    ? snifferInfo.value.sniffers
    : (store.sniffers || [])
  return local
})
const tsharkAvailable = computed(() => Boolean(snifferInfo.value && snifferInfo.value.tshark_available))
const availablePorts = computed(() => {
  const out = []
  for (const s of detectedSniffers.value) {
    for (const p of (s && s.ports) || []) {
      if (p && !out.includes(p)) out.push(p)
    }
  }
  return out
})
const snifferTargetError = computed(() => {
  if (otaForm.mode !== 'follow') return ''
  const v = otaForm.target.trim()
  if (!v) return L('跟踪模式需要填写 BLE 目标 MAC 地址', 'Target BLE MAC is required in follow mode')
  return MAC_RE.test(v) ? '' : L('MAC 地址格式应为 AA:BB:CC:DD:EE:FF', 'MAC must look like AA:BB:CC:DD:EE:FF')
})
const snifferCrcRate = computed(() => {
  const ok = Number(snifferStatus.value.crc_ok) || 0
  const err = Number(snifferStatus.value.crc_err) || 0
  const total = ok + err
  if (!total) return '—'
  return `${Math.round((ok * 1000) / total) / 10}%`
})
const otaCrcRate = computed(() => {
  const r = otaResult.value
  if (!r) return '—'
  const total = (Number(r.crc_ok) || 0) + (Number(r.crc_err) || 0)
  if (!total) return '—'
  return `${Math.round(((Number(r.crc_ok) || 0) * 1000) / total) / 10}%`
})

const otaTables = computed(() => {
  const r = otaResult.value
  if (!r) return []
  return [
    { key: 'channels', title: L('空口信道分布', 'RF channel distribution'), subtitle: L('37/38/39 为广播信道，0–36 为数据信道', '37/38/39 advertising, 0–36 data'), ...normalizeList(r.channels) },
    { key: 'pdu_types', title: L('PDU 类型分布', 'PDU types'), subtitle: L('ADV_IND / SCAN_RSP / CONNECT_IND 等', 'Advertising and connection PDUs'), ...normalizeList(r.pdu_types) },
    { key: 'protocols', title: L('协议分布', 'Protocol breakdown'), subtitle: L('tshark 解码协议层', 'Dissected by tshark'), ...normalizeList(r.protocols) },
    { key: 'att_ops', title: L('ATT 操作（明文）', 'ATT operations (cleartext)'), subtitle: L('未加密链路可直接看到的 GATT 读写', 'Visible unencrypted GATT traffic'), ...normalizeList(r.att_ops) },
    { key: 'smp_ops', title: L('SMP 配对操作', 'SMP pairing operations'), subtitle: L('配对请求与密钥协商帧', 'Pairing & key negotiation'), ...normalizeList(r.smp_ops) },
  ]
})

async function refreshSniffer() {
  try {
    const res = await api.snifferStatus()
    if (res && typeof res === 'object') {
      snifferInfo.value = res
      const nowRunning = Boolean(res.status && res.status.running)
      if (prevSnifferRunning && !nowRunning) {
        const capId = res.status && res.status.capture_id
        await loadOtaCaptures()
        if (capId) {
          toast(L(`空口抓包已完成：${capId}`, `OTA capture finished: ${capId}`))
        }
      }
      prevSnifferRunning = nowRunning
    }
  } catch (_) {
    // Keep last state
  }
}

async function refreshSnifferLog() {
  try {
    const res = await api.snifferLog()
    if (res && typeof res === 'object') {
      const prev = snifferLog.value
      snifferLog.value = res.chunk || ''
      if (res.status && typeof res.status === 'object') {
        snifferInfo.value = { ...snifferInfo.value, status: res.status }
      }
      if (snifferLog.value !== prev) {
        await nextTick()
        if (snifferLogEl.value) snifferLogEl.value.scrollTop = snifferLogEl.value.scrollHeight
      }
    }
  } catch (_) { /* ignore transient poll failure */ }
}

async function loadOtaCaptures() {
  otaLoading.value = true
  try {
    const res = await api.otaCaptures()
    otaCaptures.value = (res && Array.isArray(res.captures)) ? res.captures : []
  } catch (err) {
    otaError.value = err.message || String(err)
  } finally {
    otaLoading.value = false
  }
}

async function startSnifferCapture() {
  snifferError.value = ''
  if (snifferTargetError.value) {
    snifferError.value = snifferTargetError.value
    return
  }
  const dur = Number(otaForm.duration)
  if (!Number.isFinite(dur) || dur < 5 || dur > 600) {
    snifferError.value = L('抓包时长需在 5–600 秒之间', 'Duration must be between 5 and 600 seconds')
    return
  }
  snifferStarting.value = true
  try {
    const st = await api.startSniffer({
      port: otaForm.port,
      target: otaForm.mode === 'follow' ? otaForm.target.trim() : '',
      addr_type: otaForm.addrType,
      duration: Math.round(dur),
      label: otaForm.label.trim(),
    })
    snifferInfo.value = { ...snifferInfo.value, status: st }
    prevSnifferRunning = true
    toast(L(`空口抓包已启动（${st.port || 'auto'}）`, `OTA capture started (${st.port || 'auto'})`))
    await refreshSnifferLog()
    startSnifferPolling()
  } catch (err) {
    snifferError.value = err.message || String(err)
    toastError(err)
  } finally {
    snifferStarting.value = false
  }
}

async function stopSnifferCapture() {
  snifferStopping.value = true
  snifferError.value = ''
  try {
    const st = await api.stopSniffer()
    snifferInfo.value = { ...snifferInfo.value, status: st }
    prevSnifferRunning = false
    await refreshSnifferLog()
    await loadOtaCaptures()
    if (st && st.capture_id && st.bytes > 24 && tsharkAvailable.value) {
      toast(L('抓包已停止，正在自动分析...', 'Capture stopped, running tshark analysis...'))
      await analyzeOtaById(st.capture_id)
    } else {
      toast(L('空口抓包已停止', 'OTA capture stopped'))
    }
  } catch (err) {
    snifferError.value = err.message || String(err)
    toastError(err)
  } finally {
    snifferStopping.value = false
  }
}

async function analyzeOtaById(id) {
  if (!id || otaAnalyzing.value) return
  otaAnalyzing.value = true
  otaError.value = ''
  try {
    const res = await api.analyzeOtaCapture(id)
    otaResult.value = res
    otaSourceLabel.value = `${id}.pcap`
    toast(L('空口抓包深度分析完成', 'OTA analysis complete'))
  } catch (err) {
    otaError.value = err.message || String(err)
    toastError(err)
  } finally {
    otaAnalyzing.value = false
  }
}

async function uploadAndAnalyzeOta() {
  if (!otaUploadFile.value || otaUploading.value) return
  otaUploading.value = true
  otaError.value = ''
  try {
    const file = otaUploadFile.value
    const res = await api.analyzeOtaUpload(file)
    otaResult.value = res
    otaSourceLabel.value = `${file.name} (${formatBytes(file.size)})`
    otaUploadFile.value = null
    toast(L('外部抓包上传分析完成', 'Uploaded capture analyzed'))
  } catch (err) {
    otaError.value = err.message || String(err)
    toastError(err)
  } finally {
    otaUploading.value = false
  }
}

async function removeOtaCapture(id) {
  try {
    await api.deleteOtaCapture(id)
    await loadOtaCaptures()
    if (otaSourceLabel.value === `${id}.pcap`) {
      otaResult.value = null
      otaSourceLabel.value = ''
    }
    toast(L('已删除空口抓包文件', 'Deleted OTA capture'))
  } catch (err) {
    toastError(err)
  }
}

function useCurrentTargetForOta() {
  if (!store.target || !store.target.address) return
  otaForm.mode = 'follow'
  otaForm.target = store.target.address
  if (store.target.address_type === 'random') otaForm.addrType = 'random'
  else otaForm.addrType = 'public'
}

function followAdvertiser(adv) {
  if (!adv || !adv.address) return
  otaForm.mode = 'follow'
  otaForm.target = adv.address
  otaForm.label = adv.name ? `${adv.name}` : adv.address
  if (typeof window !== 'undefined') window.scrollTo({ top: 0, behavior: 'smooth' })
  toast(L(`已填入跟踪目标：${adv.address}`, `Set follow target: ${adv.address}`), 'info')
}

function setAdvertiserAsTestTarget(adv) {
  if (!adv || !adv.address) return
  setTarget({ address: adv.address, name: adv.name || '', display_name: adv.name || '' }, 'le')
  toast(L(`已设为全局测试目标：${adv.address}`, `Set global test target: ${adv.address}`))
}

function startSnifferPolling() {
  if (snifferPollTimer) return
  snifferPollTimer = setInterval(async () => {
    if (typeof document !== 'undefined' && document.hidden) return
    await refreshSniffer()
    if (snifferRunning.value || prevSnifferRunning) {
      await refreshSnifferLog()
    }
  }, 1500)
}

function stopSnifferPolling() {
  if (snifferPollTimer) {
    clearInterval(snifferPollTimer)
    snifferPollTimer = null
  }
}

watch(() => route.query.tab, (tab) => {
  if (tab === 'ota' || tab === 'btsnoop') activeTab.value = tab
})

onMounted(async () => {
  if (route.query.run_id) {
    activeTab.value = 'btsnoop'
  } else if (route.query.tab === 'btsnoop') {
    activeTab.value = 'btsnoop'
  } else if (route.query.tab === 'ota' || (store.sniffers && store.sniffers.length > 0)) {
    activeTab.value = 'ota'
  } else {
    activeTab.value = 'btsnoop'
  }

  const wanted = route.query.run_id ? String(route.query.run_id) : ''
  if (wanted) selectedRunId.value = wanted

  await Promise.allSettled([loadRuns(), refreshSniffer(), refreshSnifferLog(), loadOtaCaptures()])
  prevSnifferRunning = snifferRunning.value
  if (snifferRunning.value) startSnifferPolling()

  if (wanted) {
    selectedRunId.value = wanted
    await analyzeRun()
  }
})

onUnmounted(stopSnifferPolling)
</script>

<template>
  <section>
    <header class="page-header">
      <div>
        <p class="eyebrow">{{ L('HCI 抓包与独立空口嗅探', 'HCI Capture &amp; OTA Sniffer') }}</p>
        <h1>{{ L('抓包与空口嗅探', 'Capture &amp; OTA Sniffer') }}</h1>
        <p>{{ L('支持两种取证路径：使用独立 nRF52840 Sniffer 直接抓取真实 BLE 空口报文（.pcap，配合 tshark 深度解析与 Wireshark 下载），或分析测试任务自动保存的 BTSnoop HCI 日志。', 'Two capture paths: run live over-the-air BLE captures using a standalone nRF52840 Sniffer (.pcap with tshark dissection & Wireshark download), or analyze BTSnoop HCI logs produced by test jobs.') }}</p>
      </div>
      <div class="choice-group" role="tablist">
        <button class="choice" :class="{ active: activeTab === 'ota' }" type="button" @click="activeTab = 'ota'">
          <AppIcon name="radio" :size="14" />{{ L('空口 BLE Sniffer', 'OTA BLE Sniffer') }}
          <span v-if="detectedSniffers.length" class="badge success ml">{{ detectedSniffers.length }}</span>
        </button>
        <button class="choice" :class="{ active: activeTab === 'btsnoop' }" type="button" @click="activeTab = 'btsnoop'">
          <AppIcon name="capture" :size="14" />{{ L('BTSnoop HCI 分析', 'BTSnoop HCI') }}
        </button>
      </div>
    </header>

    <!-- ==================== TAB 1: OTA BLE SNIFFER ==================== -->
    <template v-if="activeTab === 'ota'">
      <div class="card card-pad mb">
        <div class="card-head">
          <div>
            <h2>{{ L('实时空口 BLE 抓包（nRF52840 Sniffer）', 'Live OTA BLE Capture (nRF52840 Sniffer)') }}</h2>
            <p v-if="detectedSniffers.length">
              {{ L('已识别硬件：', 'Detected hardware: ') }}
              <span class="mono">{{ detectedSniffers.map((s) => `${s.name} (${s.vid}:${s.pid})`).join(', ') }}</span>
              <template v-if="availablePorts.length"> · <span class="mono">{{ availablePorts.join(', ') }}</span></template>
            </p>
            <p v-else>{{ L('未检测到 nRF52840 Sniffer（1915:522a）。你仍可上传外部 .pcap / .pcapng 文件进行 tshark 深度分析。', 'No nRF52840 Sniffer (1915:522a) detected. You can still upload external .pcap / .pcapng files for tshark analysis.') }}</p>
          </div>
          <div class="row gap-sm">
            <span class="badge" :class="snifferRunning ? 'info' : (detectedSniffers.length ? 'success' : 'warning')">
              {{ snifferRunning ? L('抓包中', 'Capturing') : (detectedSniffers.length ? L('硬件就绪', 'Ready') : L('未接入', 'Not attached')) }}
            </span>
            <span class="badge" :class="tsharkAvailable ? 'success' : 'warning'">
              {{ tsharkAvailable ? L('tshark 已就绪', 'tshark ready') : L('tshark 缺失', 'tshark missing') }}
            </span>
          </div>
        </div>

        <div class="form-grid three mb">
          <div class="field">
            <span>{{ L('抓包模式', 'Capture mode') }}</span>
            <div class="choice-group">
              <button class="choice" :class="{ active: otaForm.mode === 'scan' }" type="button" :disabled="snifferRunning" @click="otaForm.mode = 'scan'">{{ L('全信道广播扫描', 'All-channel scan') }}</button>
              <button class="choice" :class="{ active: otaForm.mode === 'follow' }" type="button" :disabled="snifferRunning" @click="otaForm.mode = 'follow'">{{ L('跟踪指定 MAC', 'Follow MAC') }}</button>
            </div>
          </div>
          <label class="field">
            <span>{{ L('抓包时长（秒）', 'Duration (seconds)') }}</span>
            <input v-model.number="otaForm.duration" type="number" min="5" max="600" :disabled="snifferRunning" />
            <small>{{ L('5–600 秒，可随时手动停止', '5–600s, stop manually anytime') }}</small>
          </label>
          <label class="field">
            <span>{{ L('串口选择', 'Serial port') }}</span>
            <select v-model="otaForm.port" :disabled="snifferRunning">
              <option value="">{{ L('自动探测可用串口（推荐）', 'Auto-probe active UART (recommended)') }}</option>
              <option v-for="p in availablePorts" :key="p" :value="p">{{ p }}</option>
            </select>
          </label>
        </div>

        <div class="form-grid three mb">
          <label v-if="otaForm.mode === 'follow'" class="field">
            <span>{{ L('目标 BLE MAC 地址', 'Target BLE MAC') }}</span>
            <div class="row gap-sm">
              <input v-model="otaForm.target" class="mono grow" placeholder="AA:BB:CC:DD:EE:FF" :disabled="snifferRunning" />
              <button v-if="store.target && store.target.address" class="button secondary tiny" type="button" :disabled="snifferRunning" @click="useCurrentTargetForOta">{{ L('填入目标', 'Use target') }}</button>
            </div>
            <small v-if="snifferTargetError" class="field-hint warn">{{ snifferTargetError }}</small>
          </label>
          <label v-if="otaForm.mode === 'follow'" class="field">
            <span>{{ L('地址类型', 'Address type') }}</span>
            <select v-model="otaForm.addrType" :disabled="snifferRunning">
              <option value="public">Public</option>
              <option value="random">Random</option>
            </select>
          </label>
          <label class="field">
            <span>{{ L('备注标签（可选）', 'Label (optional)') }}</span>
            <input v-model="otaForm.label" maxlength="80" :placeholder="L('例如：Mi10-BLE-配对抓包', 'e.g. pairing-audit')" :disabled="snifferRunning" />
          </label>
        </div>

        <div class="row gap-sm">
          <button
            v-if="!snifferRunning"
            class="button primary"
            type="button"
            :disabled="snifferStarting || !detectedSniffers.length || Boolean(snifferTargetError)"
            @click="startSnifferCapture"
          >
            <AppIcon :name="snifferStarting ? 'spinner' : 'play'" :size="15" />
            {{ snifferStarting ? L('正在探测串口并启动...', 'Probing UART & starting...') : L('开始空口抓包', 'Start OTA capture') }}
          </button>
          <button
            v-else
            class="button danger"
            type="button"
            :disabled="snifferStopping"
            @click="stopSnifferCapture"
          >
            <AppIcon :name="snifferStopping ? 'spinner' : 'stop'" :size="15" />
            {{ snifferStopping ? L('正在停止并保存...', 'Stopping & saving...') : L('停止并自动分析', 'Stop & analyze') }}
          </button>
          <button class="button secondary" type="button" :disabled="snifferStarting || snifferStopping" @click="refreshSniffer(); loadOtaCaptures()">
            <AppIcon name="refresh" :size="15" />{{ L('刷新状态', 'Refresh') }}
          </button>
          <button
            v-if="!snifferRunning && snifferStatus.capture_id && snifferStatus.bytes > 24"
            class="button secondary"
            type="button"
            :disabled="otaAnalyzing"
            @click="analyzeOtaById(snifferStatus.capture_id)"
          >
            <AppIcon :name="otaAnalyzing ? 'spinner' : 'capture'" :size="15" />{{ L('分析上次抓包', 'Analyze last capture') }}
          </button>
        </div>

        <div v-if="snifferError" class="error-panel mt">
          <strong>{{ L('空口抓包异常', 'OTA sniffer error') }}</strong>
          <p class="mono small mono-wrap">{{ snifferError }}</p>
        </div>

        <div v-if="snifferRunning || snifferStatus.packets > 0" class="metric-grid mt">
          <div class="card metric">
            <p class="metric-label">{{ L('已捕获空口帧', 'Captured frames') }}</p>
            <span class="metric-value">{{ snifferStatus.packets || 0 }}</span>
            <small>{{ formatBytes(snifferStatus.bytes || 0) }} · {{ snifferStatus.port || '—' }}</small>
          </div>
          <div class="card metric">
            <p class="metric-label">{{ L('广播 / 数据包', 'Adv / Data PDUs') }}</p>
            <span class="metric-value">{{ snifferStatus.adv_packets || 0 }} / {{ snifferStatus.data_packets || 0 }}</span>
          </div>
          <div class="card metric">
            <p class="metric-label">{{ L('CRC 通过率', 'CRC pass rate') }}</p>
            <span class="metric-value">{{ snifferCrcRate }}</span>
            <small>OK {{ snifferStatus.crc_ok || 0 }} · Err {{ snifferStatus.crc_err || 0 }}</small>
          </div>
          <div class="card metric">
            <p class="metric-label">{{ L('发现 BLE 设备', 'Unique BLE devices') }}</p>
            <span class="metric-value">{{ snifferStatus.unique_devices || 0 }}</span>
          </div>
        </div>

        <details v-if="snifferLog" class="disclosure" :open="snifferRunning">
          <summary>
            <AppIcon name="terminal" :size="14" />
            <span>{{ L('查看 Sniffer 实时日志', 'View Sniffer log') }}</span>
            <AppIcon class="chevron" name="chevron-down" :size="14" />
          </summary>
          <pre ref="snifferLogEl" class="terminal mt-sm">{{ snifferLog }}</pre>
        </details>
      </div>

      <div class="card card-pad mb">
        <div class="card-head">
          <div>
            <h2>{{ L('已保存空口抓包（.pcap）', 'Saved OTA captures (.pcap)') }}</h2>
            <p>{{ L('兼容 Wireshark 直接打开（LINKTYPE_NORDIC_BLE = 272），也可在下方直接用 tshark 深度分析。', 'Wireshark-compatible (LINKTYPE_NORDIC_BLE = 272); analyze here with tshark or download.') }}</p>
          </div>
          <span class="badge info">{{ otaCaptures.length }} {{ L('个文件', 'files') }}</span>
        </div>
        <div v-if="otaCaptures.length" class="table-wrap">
          <table>
            <thead>
              <tr>
                <th>{{ L('抓包 ID', 'Capture ID') }}</th>
                <th>{{ L('时间', 'Time') }}</th>
                <th>{{ L('模式 / 标签', 'Mode / Label') }}</th>
                <th>{{ L('帧数 / 设备', 'Frames / Devices') }}</th>
                <th>{{ L('大小', 'Size') }}</th>
                <th class="table-actions">{{ L('操作', 'Actions') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="c in otaCaptures" :key="c.id">
                <td>
                  <span class="table-primary mono">{{ c.id }}</span>
                  <span v-if="c.port" class="table-secondary mono">{{ c.port }}</span>
                </td>
                <td class="small">{{ fmtTime(c.created_at) }}</td>
                <td class="small">
                  <span v-if="c.target" class="chip mono">{{ c.target }}</span>
                  <span v-else class="badge neutral">{{ L('全信道', 'Scan') }}</span>
                  <span v-if="c.label" class="table-secondary">{{ c.label }}</span>
                </td>
                <td class="small">{{ c.packets || 0 }} / {{ c.unique_devices || 0 }}</td>
                <td class="small mono">{{ formatBytes(c.bytes) }}</td>
                <td class="table-actions">
                  <div class="row gap-sm">
                    <button class="button primary tiny" type="button" :disabled="otaAnalyzing || !tsharkAvailable" @click="analyzeOtaById(c.id)">{{ L('深度分析', 'Analyze') }}</button>
                    <a class="button secondary tiny" :href="api.otaCaptureDownloadUrl(c.id)" download>{{ L('下载', 'Download') }}</a>
                    <button class="button secondary tiny" type="button" @click="removeOtaCapture(c.id)">{{ L('删除', 'Delete') }}</button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-else class="empty">{{ otaLoading ? L('加载中...', 'Loading...') : L('暂无已保存的空口抓包，点击上方「开始空口抓包」即可生成。', 'No saved OTA captures yet. Start a capture above to create one.') }}</div>

        <div class="or-divider" role="separator"><span>{{ L('或上传外部 .pcap / .pcapng 分析', 'or upload an external .pcap / .pcapng') }}</span></div>
        <div class="upload-zone-centered">
          <FileDropzone
            v-model="otaUploadFile"
            accept=".pcap,.pcapng,application/vnd.tcpdump.pcap,application/octet-stream"
            centered
            compact
            :disabled="otaUploading || otaAnalyzing"
            :hint="L('支持 Wireshark / nRF Sniffer 导出的 .pcap / .pcapng（最大 64 MB）', 'Accepts .pcap / .pcapng files (max 64 MB)')"
          />
          <div class="row mt-sm center-row">
            <button class="button secondary small" type="button" :disabled="otaUploading || !otaUploadFile || !tsharkAvailable" @click="uploadAndAnalyzeOta">
              <AppIcon :name="otaUploading ? 'spinner' : 'upload'" :size="14" />
              {{ otaUploading ? L('分析中...', 'Analyzing...') : L('上传并深度分析', 'Upload & analyze') }}
            </button>
          </div>
        </div>

        <div v-if="otaError" class="error-panel mt">
          <strong>{{ L('空口分析失败', 'OTA analysis failed') }}</strong>
          <p class="mono small mono-wrap">{{ otaError }}</p>
        </div>
      </div>

      <template v-if="otaResult">
        <div class="metric-grid five compact">
          <div class="card metric">
            <p class="metric-label">{{ L('解析总帧数', 'Total frames') }}</p>
            <span class="metric-value">{{ otaResult.packets }}</span>
            <small>{{ formatBytes(otaResult.bytes) }}</small>
          </div>
          <div class="card metric">
            <p class="metric-label">{{ L('CRC 通过率', 'CRC pass rate') }}</p>
            <span class="metric-value">{{ otaCrcRate }}</span>
            <small>OK {{ otaResult.crc_ok }} · Err {{ otaResult.crc_err }}</small>
          </div>
          <div class="card metric">
            <p class="metric-label">{{ L('广播 / 数据', 'Adv / Data') }}</p>
            <span class="metric-value">{{ otaResult.adv_packets }} / {{ otaResult.data_packets }}</span>
          </div>
          <div class="card metric">
            <p class="metric-label">{{ L('发现设备', 'Advertisers') }}</p>
            <span class="metric-value">{{ (otaResult.advertisers && otaResult.advertisers.length) || 0 }}</span>
          </div>
          <div class="card metric">
            <p class="metric-label">CONNECT_IND</p>
            <span class="metric-value">{{ otaResult.connect_inds || 0 }}</span>
            <small>{{ otaSourceLabel }}</small>
          </div>
        </div>

        <div v-if="otaResult.findings && otaResult.findings.length" class="card card-pad mb">
          <div class="card-head">
            <div>
              <h2>{{ L('空口安全分析发现', 'OTA security findings') }}</h2>
              <p>{{ L('自动识别未加密明文 ATT、配对握手风险与射频质量问题', 'Automated checks for cleartext ATT, pairing security and RF quality') }}</p>
            </div>
          </div>
          <FindingsList :findings="otaResult.findings" />
        </div>

        <div class="card card-pad mb">
          <div class="card-head">
            <div>
              <h2>{{ L('空口发现的 BLE 广播设备', 'Advertisers seen over the air') }}</h2>
              <p>{{ L('按抓包帧数排序（最多前 30 台），可直接设为测试目标或填入跟踪抓包。', 'Top 30 advertisers by packet count; jump straight to targeting or follow capture.') }}</p>
            </div>
          </div>
          <div v-if="otaResult.advertisers && otaResult.advertisers.length" class="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>MAC</th>
                  <th>{{ L('设备名', 'Name') }}</th>
                  <th>RSSI</th>
                  <th>{{ L('信道', 'Channels') }}</th>
                  <th>{{ L('PDU 类型', 'PDUs') }}</th>
                  <th>{{ L('帧数', 'Packets') }}</th>
                  <th class="table-actions">{{ L('操作', 'Actions') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="adv in otaResult.advertisers" :key="adv.address">
                  <td class="mono small">{{ adv.address }}</td>
                  <td class="small">{{ adv.name || '—' }}</td>
                  <td class="mono small">{{ adv.has_rssi ? (adv.min_rssi === adv.max_rssi ? `${adv.max_rssi} dBm` : `${adv.min_rssi}..${adv.max_rssi} dBm`) : '—' }}</td>
                  <td class="mono small">{{ (adv.channels || []).join(', ') || '—' }}</td>
                  <td class="small">{{ (adv.pdu_types || []).join(', ') || '—' }}</td>
                  <td class="mono small">{{ adv.packets }}</td>
                  <td class="table-actions">
                    <div class="row gap-sm">
                      <button class="button secondary tiny" type="button" @click="setAdvertiserAsTestTarget(adv)">{{ L('设为目标', 'Set target') }}</button>
                      <button class="button secondary tiny" type="button" @click="followAdvertiser(adv)">{{ L('跟踪抓包', 'Follow') }}</button>
                    </div>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
          <div v-else class="empty">{{ L('未检测到广播设备地址', 'No advertising addresses observed') }}</div>
        </div>

        <div class="grid two capture-tables">
          <div v-for="t in otaTables" :key="t.key" class="card card-pad">
            <div class="card-head">
              <div>
                <h2>{{ t.title }}</h2>
                <p>{{ t.subtitle }}</p>
              </div>
              <span class="badge" :class="t.list.length ? 'info' : 'neutral'">{{ t.list.length }} {{ L('类', 'types') }}</span>
            </div>
            <div v-if="t.list.length" class="table-wrap">
              <table>
                <thead>
                  <tr>
                    <th>{{ L('名称', 'Name') }}</th>
                    <th>{{ L('次数', 'Count') }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="it in t.list" :key="it.name">
                    <td><span class="mono small">{{ it.name }}</span></td>
                    <td>
                      <div class="count-cell">
                        <div class="share-track"><div class="share-fill" :style="{ width: shareWidth(it.count, t.total) }"></div></div>
                        <span class="count-num">{{ it.count }}</span>
                      </div>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
            <div v-else class="empty">{{ L('未观察到该类记录', 'No records observed') }}</div>
          </div>
        </div>
      </template>
    </template>

    <!-- ==================== TAB 2: BTSNOOP HCI ANALYSIS ==================== -->
    <template v-else>
      <div class="card card-pad mb">
        <div class="card-head">
          <div>
            <h2>{{ L('选择抓包来源', 'Choose a capture source') }}</h2>
            <p>{{ L('运行记录中的 HCI 抓包由测试任务自动生成', 'HCI captures in runs are produced automatically by test jobs') }}</p>
          </div>
        </div>
        <div v-if="runsError" class="notice warning mb">
          <span class="notice-mark"><AppIcon name="alert" :size="14" /></span>
          <div class="grow">
            <strong>{{ L('无法加载运行记录', 'Failed to load runs') }}</strong>
            <p>{{ runsError }}</p>
          </div>
          <button class="button secondary small" type="button" @click="loadRuns">{{ L('重试', 'Retry') }}</button>
        </div>
        <div class="form-grid pcap-select-row">
          <label class="field">
            <span>{{ L('运行记录抓包', 'Capture from run') }}</span>
            <select v-model="selectedRunId" :disabled="busyAny || runsLoading || !captureRuns.length">
              <option v-if="!captureRuns.length" value="" disabled>{{ runsLoading ? L('加载中...', 'Loading...') : L('暂无包含抓包的运行记录', 'No runs with captures yet') }}</option>
              <option v-for="r in captureRuns" :key="r.id" :value="r.id">
                {{ r.title || r.case || r.id }} · {{ r.capture }}
              </option>
            </select>
            <small v-if="captureRuns.length">{{ L('共 ', '') }}{{ captureRuns.length }}{{ L(' 条包含抓包的运行记录', ' runs with captures') }}</small>
            <small v-else-if="!runsLoading && !runsError">{{ L('完成一次测试任务后，其 HCI 抓包会出现在这里。', 'HCI captures appear here after a test job completes.') }}</small>
          </label>
          <div class="field cta-field">
            <span>{{ L('操作', 'Actions') }}</span>
            <div class="row">
              <button class="button primary" type="button" :disabled="busyAny || !selectedRunId" @click="analyzeRun">
                <AppIcon :name="busy ? 'spinner' : 'capture'" :size="15" />
                {{ busy ? L('分析中...', 'Analyzing...') : L('分析所选抓包', 'Analyze capture') }}
              </button>
              <button class="button secondary" type="button" :disabled="busyAny" @click="loadRuns">
                <AppIcon name="refresh" :size="15" />{{ L('刷新', 'Refresh') }}
              </button>
            </div>
          </div>
        </div>

        <div class="or-divider" role="separator" aria-label="or"><span>{{ L('或上传本地 .btsnoop 文件', 'or upload a local .btsnoop file') }}</span></div>
        <div class="upload-zone-centered">
          <FileDropzone
            v-model="uploadFile"
            accept=".btsnoop,.log,application/octet-stream,text/plain"
            centered
            compact
            :disabled="busyAny"
            :hint="L('支持 HCI snoop log (.btsnoop / .log，最大 64 MB)', 'Accepts HCI snoop logs (.btsnoop / .log, max 64 MB)')"
          />
          <div class="row mt-sm center-row">
            <button class="button secondary small" type="button" :disabled="busyAny || !uploadFile" @click="uploadAndAnalyze">
              <AppIcon :name="uploading ? 'spinner' : 'upload'" :size="14" />
              {{ uploading ? L('上传并分析中...', 'Uploading...') : L('上传并分析', 'Upload &amp; analyze') }}
            </button>
          </div>
        </div>

        <div v-if="error" class="error-panel mt">
          <strong>{{ L('分析失败', 'Analysis failed') }}</strong>
          <p>{{ error }}</p>
        </div>
      </div>

      <div v-if="!result && !busyAny && !error" class="state-panel compact mb">
        <div>
          <div class="state-symbol"><AppIcon name="capture" :size="18" /></div>
          <h3>{{ L('尚未分析抓包', 'No capture analyzed yet') }}</h3>
          <p>{{ L('从上方选择运行记录中的抓包并点击“分析所选抓包”，或上传新的 .btsnoop 文件。分析结果会展示 HCI 包类型计数以及命令、事件、LE Meta、ATT、SMP 的 Top 分布。', 'Pick a run capture above and click Analyze, or upload a new .btsnoop file. Results show HCI packet class counts and top commands, events, LE Meta, ATT and SMP operations.') }}</p>
          <button class="button primary small" type="button" :disabled="!selectedRunId" @click="analyzeRun">
            <AppIcon name="capture" :size="14" />{{ L('分析选中的抓包', 'Analyze selected capture') }}
          </button>
        </div>
      </div>

      <template v-if="result">
        <div class="metric-grid five compact">
          <div class="card metric">
            <p class="metric-label">{{ L('数据包', 'Packets') }}</p>
            <span class="metric-value">{{ result.packets }}</span>
            <small>{{ formatBytes(result.bytes) }}</small>
          </div>
          <div class="card metric">
            <p class="metric-label">{{ L('HCI 命令', 'HCI commands') }}</p>
            <span class="metric-value">{{ (result.hci && result.hci.commands) || 0 }}</span>
          </div>
          <div class="card metric">
            <p class="metric-label">{{ L('HCI 事件', 'HCI events') }}</p>
            <span class="metric-value">{{ (result.hci && result.hci.events) || 0 }}</span>
          </div>
          <div class="card metric">
            <p class="metric-label">ACL</p>
            <span class="metric-value">{{ (result.hci && result.hci.acl) || 0 }}</span>
            <small>{{ L('数据包', 'data packets') }}</small>
          </div>
          <div class="card metric">
            <p class="metric-label">{{ L('其他类型', 'SCO / ISO / Other') }}</p>
            <span class="metric-value">{{ ((result.hci && result.hci.sco) || 0) + ((result.hci && result.hci.iso) || 0) + ((result.hci && result.hci.other) || 0) }}</span>
            <small>SCO {{ (result.hci && result.hci.sco) || 0 }} · ISO {{ (result.hci && result.hci.iso) || 0 }} · {{ L('其他', 'other') }} {{ (result.hci && result.hci.other) || 0 }}</small>
          </div>
        </div>
        <div class="card card-pad mb">
          <div class="card-head">
            <div>
              <h2>{{ L('抓包概览', 'Capture overview') }}</h2>
              <p class="mono small mono-wrap">{{ sourceLabel || '—' }}</p>
            </div>
            <span class="badge" :class="result.ok ? 'success' : 'danger'">{{ result.ok ? L('解析成功', 'Parsed') : L('解析失败', 'Failed') }}</span>
          </div>
          <dl class="summary-list four">
            <div class="summary-item"><dt>{{ L('格式', 'Format') }}</dt><dd class="mono">{{ result.format || '—' }}</dd></div>
            <div class="summary-item"><dt>Datalink</dt><dd class="mono">{{ result.datalink != null ? result.datalink : '—' }}</dd></div>
            <div class="summary-item"><dt>{{ L('首个时间戳', 'First timestamp') }}</dt><dd class="mono small">{{ fmtTs(result.first_ts) }}</dd></div>
            <div class="summary-item"><dt>{{ L('末个时间戳', 'Last timestamp') }}</dt><dd class="mono small">{{ fmtTs(result.last_ts) }}</dd></div>
          </dl>
        </div>

        <div v-if="result.warnings && result.warnings.length" class="notice warning mb">
          <span class="notice-mark"><AppIcon name="alert" :size="14" /></span>
          <div>
            <strong>{{ L('解析警告', 'Parser warnings') }} ({{ result.warnings.length }})</strong>
            <p v-for="(w, i) in result.warnings" :key="i">{{ w }}</p>
          </div>
        </div>

        <div class="grid two capture-tables">
          <div v-for="t in tables" :key="t.key" class="card card-pad">
            <div class="card-head">
              <div>
                <h2>{{ t.title }}</h2>
                <p>{{ t.subtitle }}</p>
              </div>
              <span class="badge" :class="t.list.length ? 'info' : 'neutral'">{{ t.list.length }} {{ L('类', 'types') }}</span>
            </div>
            <div v-if="t.list.length" class="table-wrap">
              <table>
                <thead>
                  <tr>
                    <th>{{ L('名称', 'Name') }}</th>
                    <th>{{ L('次数', 'Count') }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="it in t.list" :key="it.name">
                    <td><span class="mono small">{{ it.name }}</span></td>
                    <td>
                      <div class="count-cell">
                        <div class="share-track"><div class="share-fill" :style="{ width: shareWidth(it.count, t.total) }"></div></div>
                        <span class="count-num">{{ it.count }}</span>
                      </div>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
            <div v-else class="empty">{{ L('未观察到该类记录', 'No records observed') }}</div>
          </div>
        </div>
      </template>
    </template>
  </section>
</template>
