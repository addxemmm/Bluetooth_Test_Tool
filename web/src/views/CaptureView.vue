<script setup>
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { api } from '../api.js'
import { L } from '../i18n.js'
import { toast, toastError } from '../toast.js'
import { formatBytes } from '../format.js'
import FileDropzone from '../components/FileDropzone.vue'
import AppIcon from '../components/AppIcon.vue'

const route = useRoute()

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

onMounted(async () => {
  const wanted = route.query.run_id ? String(route.query.run_id) : ''
  if (wanted) selectedRunId.value = wanted
  await loadRuns()
  if (wanted) {
    selectedRunId.value = wanted
    await analyzeRun()
  }
})
</script>

<template>
  <section>
    <header class="page-header">
      <div>
        <p class="eyebrow">{{ L('HCI 抓包分析', 'HCI Capture Analysis') }}</p>
        <h1>{{ L('BTSnoop 抓包分析', 'BTSnoop Capture Analysis') }}</h1>
        <p>{{ L('上传 .btsnoop (HCI snoop log) 或选择证据运行中的抓包，被动统计 HCI 命令/事件、ACL/SCO/ISO 数据、LE Meta 事件、ATT 与 SMP 操作分布，辅助分析测试期间的链路行为。', 'Upload a .btsnoop (HCI snoop log) or pick a capture from a run to passively summarize HCI commands/events, ACL/SCO/ISO data, LE Meta events, ATT and SMP operations observed during a test.') }}</p>
      </div>
    </header>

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
  </section>
</template>
