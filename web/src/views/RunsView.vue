<script setup>
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api } from '../api.js'
import { L } from '../i18n.js'
import { toast, toastError } from '../toast.js'
import { copyText } from '../store.js'
import {
  statusLabel, statusClass, securityLabel, securityClass,
  fmtTime, fmtElapsed, formatBytes, fmtValue, prettyJson,
} from '../format.js'
import ConfirmModal from '../components/ConfirmModal.vue'
import MarkdownView from '../components/MarkdownView.vue'
import FindingsList from '../components/FindingsList.vue'
import AppIcon from '../components/AppIcon.vue'

const route = useRoute()
const router = useRouter()

const runs = ref([])
const loading = ref(true)
const error = ref('')
const query = ref('')
const statusFilter = ref('all') // 'all' | 'succeeded' | 'failed' | 'findings'

const selectedId = ref('')
const detailRef = ref(null)
const detail = ref(null)
const detailLoading = ref(false)
const detailError = ref('')
const report = ref('')
const reportLoading = ref(false)
const reportError = ref('')
const verifyBusy = ref(false)
const verifyResult = ref(null)

const deleteOpen = ref(false)
const deleteBusy = ref(false)

let selectToken = 0

const BR_CASES = new Set(['br-sdp', 'br-channel', 'l2ping'])
const BLE_CASES = new Set(['ble-read', 'ble-write', 'ble-cycle', 'ble-write-command', 'gatt-audit'])

function isRunOk(r) {
  return r && (r.status === 'succeeded' || r.status === 'completed')
}

function isRunFailed(r) {
  return r && (r.status === 'failed' || r.status === 'timeout' || r.status === 'canceled')
}

const runCounts = computed(() => {
  let succeeded = 0
  let failed = 0
  let findings = 0
  for (const r of runs.value) {
    if (isRunOk(r)) succeeded++
    else if (isRunFailed(r)) failed++
    if (Number(r.findings_count) > 0) findings++
  }
  return { all: runs.value.length, succeeded, failed, findings }
})

const filteredRuns = computed(() => {
  const q = query.value.trim().toLowerCase()
  return runs.value.filter((r) => {
    if (statusFilter.value === 'succeeded' && !isRunOk(r)) return false
    if (statusFilter.value === 'failed' && !isRunFailed(r)) return false
    if (statusFilter.value === 'findings' && !(Number(r.findings_count) > 0)) return false
    if (!q) return true
    const hay = `${r.id} ${r.case || ''} ${r.kind || ''} ${r.title || ''} ${r.target || ''} ${r.status || ''}`.toLowerCase()
    return q.split(/\s+/).every((part) => hay.includes(part))
  })
})

const selectedRun = computed(() => runs.value.find((r) => r.id === selectedId.value) || null)
const result = computed(() => (detail.value && detail.value.result) || null)
const rerunRoute = computed(() => {
  const src = result.value || selectedRun.value
  if (!src) return null
  const caseId = String(src.case || src.kind || '')
  const target = src.target ? String(src.target) : undefined
  const adapter = src.adapter ? String(src.adapter) : undefined
  if (BR_CASES.has(caseId)) {
    return { path: '/br', query: { case: caseId, target, adapter } }
  }
  if (BLE_CASES.has(caseId)) {
    return { path: '/ble', query: { case: caseId, target, adapter } }
  }
  return null
})
const reportFile = computed(() => {
  const files = (detail.value && detail.value.files) || []
  const md = files.find((f) => f && /\.md$/i.test(String(f.name || '')))
  return (md && md.name) || 'report.md'
})
const metrics = computed(() => {
  const m = result.value && result.value.metrics
  return m && typeof m === 'object' && !Array.isArray(m) ? Object.entries(m) : []
})

function metricValue(v) {
  return typeof v === 'string' ? v : fmtValue(v)
}

async function loadRuns(silent = false) {
  if (!silent) loading.value = true
  error.value = ''
  try {
    const res = await api.runs()
    const list = (res && res.runs) || []
    runs.value = [...list].sort((a, b) => String(b.created_at || '').localeCompare(String(a.created_at || '')))
    if (selectedId.value && !runs.value.some((r) => r.id === selectedId.value)) {
      clearSelection()
    }
  } catch (err) {
    error.value = err.message || String(err)
    if (!silent) toastError(err)
  } finally {
    loading.value = false
  }
}

function clearSelection() {
  selectToken++
  selectedId.value = ''
  detail.value = null
  detailError.value = ''
  report.value = ''
  reportError.value = ''
  verifyResult.value = null
  detailLoading.value = false
  reportLoading.value = false
}

async function selectRun(runOrId, updateQuery = true) {
  const id = typeof runOrId === 'string' ? runOrId : (runOrId && runOrId.id) || ''
  if (!id) return
  const token = ++selectToken
  selectedId.value = id
  detail.value = null
  detailError.value = ''
  report.value = ''
  reportError.value = ''
  verifyResult.value = null
  detailLoading.value = true
  reportLoading.value = true
  if (updateQuery) router.replace({ path: '/runs', query: { id } })
  if (updateQuery) {
    nextTick(() => {
      if (detailRef.value && typeof detailRef.value.scrollIntoView === 'function') {
        detailRef.value.scrollIntoView({ behavior: 'smooth', block: 'start' })
      }
    })
  }

  const [detailRes, reportRes] = await Promise.allSettled([api.run(id), api.runReport(id)])
  if (token !== selectToken) return
  detailLoading.value = false
  reportLoading.value = false
  if (detailRes.status === 'fulfilled') {
    detail.value = detailRes.value
  } else {
    detailError.value = (detailRes.reason && detailRes.reason.message) || String(detailRes.reason)
  }
  if (reportRes.status === 'fulfilled') {
    report.value = typeof reportRes.value === 'string' ? reportRes.value : (reportRes.value == null ? '' : String(reportRes.value))
  } else {
    reportError.value = (reportRes.reason && reportRes.reason.message) || String(reportRes.reason)
  }
}

async function reloadDetail() {
  if (!selectedId.value) return
  const id = selectedId.value
  detailLoading.value = true
  detailError.value = ''
  try {
    detail.value = await api.run(id)
  } catch (err) {
    detailError.value = err.message || String(err)
  } finally {
    detailLoading.value = false
  }
}

async function verifyManifest() {
  if (!selectedId.value || verifyBusy.value) return
  verifyBusy.value = true
  verifyResult.value = null
  try {
    const res = await api.verifyRun(selectedId.value)
    verifyResult.value = res || { ok: false, checked: 0, errors: [] }
    if (detail.value) detail.value = { ...detail.value, manifest_ok: !!res.ok }
    if (res && res.ok) toast(L('证据清单校验通过', 'Evidence manifest verified'))
    else toast(L('证据清单校验失败，请检查文件', 'Manifest verification failed; check the files'), 'error')
  } catch (err) {
    toastError(err)
  } finally {
    verifyBusy.value = false
  }
}

function askDelete() {
  if (!selectedId.value) return
  deleteOpen.value = true
}

async function confirmDelete() {
  if (!selectedId.value) return
  const id = selectedId.value
  deleteBusy.value = true
  try {
    await api.deleteRun(id)
    toast(L('已删除运行记录', 'Run deleted'), 'info')
    deleteOpen.value = false
    clearSelection()
    router.replace({ path: '/runs' })
    await loadRuns(true)
  } catch (err) {
    toastError(err)
  } finally {
    deleteBusy.value = false
  }
}

function copySha(sha) {
  copyText(sha, L('已复制 SHA-256', 'SHA-256 copied'))
}

function copyId(id) {
  copyText(id, L('已复制运行 ID', 'Run ID copied'))
}

function fmtTs(v) {
  return v ? fmtTime(v) : '—'
}

async function applyRouteQuery() {
  const wanted = route.query.id ? String(route.query.id) : ''
  if (wanted && wanted !== selectedId.value) {
    await selectRun(wanted, false)
  } else if (!wanted && selectedId.value) {
    clearSelection()
  }
}

watch(
  () => route.query.id,
  () => {
    applyRouteQuery()
  },
)

onMounted(async () => {
  await loadRuns()
  const wanted = route.query.id ? String(route.query.id) : ''
  if (wanted) await selectRun(wanted, false)
})
</script>

<template>
  <section>
    <header class="page-header">
      <div>
        <p class="eyebrow">{{ L('证据与报告', 'Evidence &amp; Reports') }}</p>
        <h1>{{ L('证据与运行记录', 'Runs &amp; Evidence') }}</h1>
        <p>{{ L('每次测试都会生成一条运行记录，包含结果指标、安全发现、执行计划、证据文件清单与 Markdown 报告。可在此预览报告、校验清单并下载证据文件。', 'Every test produces a run with result metrics, findings, execution plan, an evidence file manifest and a Markdown report. Preview the report, verify the manifest and download evidence files here.') }}</p>
      </div>
      <div class="page-actions">
        <button class="button secondary" type="button" :disabled="loading" @click="loadRuns()">
          <AppIcon :name="loading ? 'spinner' : 'refresh'" :size="15" />{{ loading ? L('刷新中...', 'Refreshing...') : L('刷新', 'Refresh') }}
        </button>
      </div>
    </header>

    <div v-if="error" class="error-panel mb">
      <strong>{{ L('无法加载运行记录', 'Failed to load runs') }}</strong>
      <p>{{ error }}</p>
      <button class="button secondary small" type="button" @click="loadRuns()">{{ L('重试', 'Retry') }}</button>
    </div>

    <div class="card card-pad mb">
      <div class="toolbar">
        <div>
          <h2 class="section-title">{{ L('运行列表', 'Runs') }}</h2>
          <p class="muted small mt-0">{{ L('点击行查看结果、报告与证据文件', 'Click a row for results, report and evidence files') }}</p>
        </div>
        <div class="toolbar-group">
          <div class="search-wrap">
            <AppIcon class="search-icon" name="search" :size="15" />
            <input v-model="query" class="search-input" type="search" :placeholder="L('过滤 ID / 场景 / 目标 / 状态', 'Filter ID / case / target / status')">
          </div>
          <span class="badge" :class="runs.length ? 'info' : 'neutral'">{{ filteredRuns.length }} / {{ runs.length }} {{ L('条记录', 'runs') }}</span>
        </div>
      </div>

      <div v-if="runs.length" class="choice-group mb">
        <button class="choice" :class="{ active: statusFilter === 'all' }" type="button" @click="statusFilter = 'all'">{{ L('全部', 'All') }}<span class="chip-count">{{ runCounts.all }}</span></button>
        <button class="choice" :class="{ active: statusFilter === 'succeeded' }" type="button" @click="statusFilter = 'succeeded'">{{ L('成功', 'Succeeded') }}<span class="chip-count">{{ runCounts.succeeded }}</span></button>
        <button v-if="runCounts.failed" class="choice" :class="{ active: statusFilter === 'failed' }" type="button" @click="statusFilter = 'failed'">{{ L('失败/中止', 'Failed') }}<span class="chip-count">{{ runCounts.failed }}</span></button>
        <button v-if="runCounts.findings" class="choice" :class="{ active: statusFilter === 'findings' }" type="button" @click="statusFilter = 'findings'">{{ L('含发现', 'With findings') }}<span class="chip-count">{{ runCounts.findings }}</span></button>
      </div>

      <div v-if="loading && !runs.length" class="stack">
        <div v-for="n in 4" :key="n" class="skeleton skeleton-line"></div>
      </div>
      <div v-else-if="filteredRuns.length" class="table-wrap">
        <table>
          <thead>
            <tr>
              <th>{{ L('状态', 'Status') }}</th>
              <th>{{ L('运行', 'Run') }}</th>
              <th>{{ L('目标 / 适配器', 'Target / Adapter') }}</th>
              <th>{{ L('时间', 'Created') }}</th>
              <th>{{ L('耗时', 'Duration') }}</th>
              <th>{{ L('发现', 'Findings') }}</th>
              <th class="table-actions">{{ L('操作', 'Actions') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="r in filteredRuns"
              :key="r.id"
              class="clickable"
              :class="{ selected: selectedId === r.id }"
              tabindex="0"
              @click="selectRun(r)"
              @keydown.enter.prevent="selectRun(r)"
              @keydown.space.prevent="selectRun(r)"
            >
              <td><span class="status-pill" :class="statusClass(r.status)"><span class="dot"></span>{{ statusLabel(r.status) }}</span></td>
              <td>
                <span class="table-primary">{{ r.title || r.case || r.id }}</span>
                <span class="table-secondary mono">{{ r.case || r.kind }} · {{ r.id }}</span>
              </td>
              <td>
                <span class="table-primary mono small">{{ r.target || '—' }}</span>
                <span class="table-secondary mono">{{ r.adapter || '—' }}</span>
              </td>
              <td class="small">{{ fmtTime(r.created_at) }}</td>
              <td class="small">{{ fmtElapsed(r.duration_ms) }}</td>
              <td>
                <span class="badge" :class="Number(r.findings_count) ? 'warning' : 'neutral'">{{ r.findings_count || 0 }}</span>
                <span v-if="r.security" class="badge ml" :class="securityClass(r.security)">{{ securityLabel(r.security) }}</span>
              </td>
              <td class="table-actions">
                <button class="button secondary tiny" type="button" @click.stop="selectRun(r)">
                  <AppIcon name="eye" :size="13" />{{ L('查看', 'View') }}
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <div v-else class="state-panel compact bare">
        <div>
          <div class="state-symbol"><AppIcon name="shield" :size="18" /></div>
          <h3>{{ runs.length ? L('没有匹配的运行记录', 'No matching runs') : L('暂无运行记录', 'No runs yet') }}</h3>
          <p>{{ runs.length ? L('调整搜索关键字后重试。', 'Adjust the search query and try again.') : L('完成一次 BR/EDR 或 BLE 测试后，结果与证据会自动保存在这里。', 'Completed BR/EDR or BLE tests are saved here with results and evidence.') }}</p>
          <div v-if="!runs.length" class="row gap-sm state-actions">
            <router-link class="button primary small" to="/scan">{{ L('去扫描设备', 'Scan devices') }}</router-link>
            <router-link class="button secondary small" to="/br">BR/EDR</router-link>
            <router-link class="button secondary small" to="/ble">BLE</router-link>
          </div>
        </div>
      </div>
    </div>

    <div v-if="selectedId" ref="detailRef" class="scroll-anchor">
      <div v-if="detailLoading && !detail" class="card card-pad mb">
        <div class="skeleton skeleton-line short"></div>
        <div class="skeleton skeleton-value"></div>
        <div class="skeleton skeleton-line"></div>
        <div class="skeleton skeleton-line"></div>
      </div>

      <div v-else-if="detailError" class="error-panel mb">
        <strong>{{ L('无法加载运行详情', 'Failed to load run detail') }}</strong>
        <p>{{ detailError }}</p>
        <button class="button secondary small" type="button" @click="reloadDetail">{{ L('重试', 'Retry') }}</button>
      </div>

      <template v-else-if="detail">
        <div class="card card-pad mb">
          <div class="card-head">
            <div>
              <h2>{{ (result && (result.title || result.case)) || (selectedRun && (selectedRun.title || selectedRun.case)) || L('运行详情', 'Run detail') }}</h2>
              <p class="row gap-sm mono small">
                <span>{{ detail.id }}</span>
                <button class="icon-button tiny subtle" type="button" :aria-label="L('复制运行 ID', 'Copy run ID')" :title="L('复制运行 ID', 'Copy run ID')" @click="copyId(detail.id)">
                  <AppIcon name="copy" :size="12" />
                </button>
              </p>
            </div>
            <div class="row gap-sm wrap">
              <span class="status-pill" :class="statusClass((result && result.status) || (selectedRun && selectedRun.status))">
                <span class="dot"></span>{{ statusLabel((result && result.status) || (selectedRun && selectedRun.status)) }}
              </span>
              <router-link v-if="rerunRoute" class="button primary small" :to="rerunRoute">
                <AppIcon name="play" :size="14" />{{ L('重新执行', 'Re-run') }}
              </router-link>
              <button class="button secondary small" type="button" :disabled="verifyBusy" @click="verifyManifest">
                <AppIcon :name="verifyBusy ? 'spinner' : 'shield'" :size="14" />{{ verifyBusy ? L('校验中...', 'Verifying...') : L('校验清单', 'Verify manifest') }}
              </button>
              <button class="button danger small" type="button" :disabled="detailLoading" @click="askDelete">
                <AppIcon name="trash" :size="14" />{{ L('删除', 'Delete') }}
              </button>
            </div>
          </div>

          <div
            v-if="verifyResult"
            class="notice mb"
            :class="verifyResult.ok ? 'success' : 'danger'"
          >
            <span class="notice-mark"><AppIcon :name="verifyResult.ok ? 'check' : 'alert'" :size="14" /></span>
            <div>
              <strong>{{ verifyResult.ok ? L('证据清单校验通过', 'Manifest verified') : L('证据清单校验失败', 'Manifest verification failed') }}</strong>
              <p>{{ L('已校验 ', 'Checked ') }}{{ verifyResult.checked || 0 }}{{ L(' 个文件', ' files') }}<template v-if="verifyResult.errors && verifyResult.errors.length"> · {{ verifyResult.errors.length }} {{ L('个错误', 'errors') }}</template></p>
              <p v-for="(e, i) in verifyResult.errors || []" :key="i" class="mono small">{{ e }}</p>
            </div>
          </div>

          <div
            class="notice mb"
            :class="detail.manifest_ok ? 'success' : 'warning'"
          >
            <span class="notice-mark"><AppIcon :name="detail.manifest_ok ? 'check' : 'alert'" :size="14" /></span>
            <div>
              <strong>{{ detail.manifest_ok ? L('清单状态：完整', 'Manifest: intact') : L('清单状态：未校验或存在差异', 'Manifest: unverified or mismatched') }}</strong>
              <p>{{ L('证据文件保存在服务端证据目录；可点击“校验清单”重新计算 SHA-256 并与 manifest 对比。', 'Evidence files live in the evidence directory; click Verify manifest to recompute SHA-256 hashes and compare with the manifest.') }}</p>
              <p v-for="(e, i) in detail.manifest_errors || []" :key="i" class="mono small">{{ e }}</p>
            </div>
          </div>

          <dl v-if="result" class="summary-list four">
            <div class="summary-item"><dt>{{ L('场景', 'Case') }}</dt><dd class="mono">{{ result.case || '—' }}</dd></div>
            <div class="summary-item"><dt>{{ L('类型', 'Kind') }}</dt><dd class="mono">{{ result.kind || '—' }}</dd></div>
            <div class="summary-item"><dt>{{ L('目标', 'Target') }}</dt><dd class="mono">{{ result.target || '—' }}</dd></div>
            <div class="summary-item"><dt>{{ L('适配器', 'Adapter') }}</dt><dd class="mono">{{ result.adapter || '—' }}</dd></div>
            <div class="summary-item"><dt>{{ L('开始时间', 'Started') }}</dt><dd class="small">{{ fmtTs(result.started_at) }}</dd></div>
            <div class="summary-item"><dt>{{ L('结束时间', 'Finished') }}</dt><dd class="small">{{ fmtTs(result.finished_at) }}</dd></div>
            <div class="summary-item"><dt>{{ L('耗时', 'Duration') }}</dt><dd>{{ fmtElapsed(result.duration_ms) }}</dd></div>
            <div class="summary-item"><dt>{{ L('平台版本', 'Version') }}</dt><dd class="mono">{{ result.version ? 'v' + result.version : '—' }}</dd></div>
          </dl>

          <div v-if="result && result.error" class="error-panel mt">
            <strong>{{ L('运行错误', 'Run error') }}</strong>
            <p>{{ result.error }}</p>
          </div>
        </div>

        <div v-if="result" class="card card-pad mb">
          <div class="card-head">
            <div>
              <h2>{{ L('结果指标与发现', 'Result metrics &amp; findings') }}</h2>
              <p>{{ L('来自 result.json 的结构化结果', 'Structured result from result.json') }}</p>
            </div>
          </div>

          <template v-if="metrics.length">
            <h3 class="result-section-title">{{ L('指标', 'Metrics') }}</h3>
            <dl class="summary-list">
              <div v-for="[k, v] in metrics" :key="k" class="summary-item">
                <dt class="mono">{{ k }}</dt>
                <dd>{{ metricValue(v) }}</dd>
              </div>
            </dl>
          </template>
          <p v-else class="muted small">{{ L('该运行没有 metrics 字段。', 'No metrics field in this run.') }}</p>

          <template v-if="result.interpretation && result.interpretation.length">
            <h3 class="result-section-title">{{ L('结果解读', 'Interpretation') }}</h3>
            <ul class="list-plain small">
              <li v-for="(line, i) in result.interpretation" :key="i">· {{ line }}</li>
            </ul>
          </template>

          <template v-if="result.findings && result.findings.length">
            <h3 class="result-section-title">{{ L('安全发现', 'Findings') }} ({{ result.findings.length }})</h3>
            <FindingsList :findings="result.findings" />
          </template>
          <p v-else class="muted small mt">{{ L('该运行没有安全发现。', 'No findings for this run.') }}</p>

          <div class="result-exports">
            <router-link v-if="result.capture" class="button secondary small" :to="{ path: '/capture', query: { run_id: detail.id } }">
              <AppIcon name="capture" :size="14" />{{ L('分析 HCI 抓包', 'Analyze HCI capture') }}
            </router-link>
          </div>
          <dl v-if="result.capture || result.evidence_dir || result.capture_summary" class="summary-list mt">
            <div v-if="result.capture" class="summary-item"><dt>{{ L('HCI 抓包', 'HCI capture') }}</dt><dd class="mono small mono-wrap">{{ result.capture }}</dd></div>
            <div v-if="result.evidence_dir" class="summary-item"><dt>{{ L('证据目录', 'Evidence dir') }}</dt><dd class="mono small mono-wrap">{{ result.evidence_dir }}</dd></div>
            <div v-if="result.capture_summary && result.capture_summary.packets != null" class="summary-item"><dt>{{ L('抓包包数', 'Capture packets') }}</dt><dd>{{ result.capture_summary.packets }}</dd></div>
          </dl>
        </div>

        <div class="grid two mb">
          <div class="card card-pad">
            <div class="card-head">
              <div>
                <h2>{{ L('报告预览', 'Report preview') }}</h2>
                <p>{{ L('由服务端生成的 Markdown 报告（安全渲染，不执行原始 HTML）', 'Server-generated Markdown report (safely rendered, no raw HTML)') }}</p>
              </div>
              <a class="button secondary small" :href="api.runFileUrl(detail.id, reportFile)" :download="reportFile">
                <AppIcon name="download" :size="14" />.md
              </a>
            </div>
            <div v-if="reportLoading" class="stack">
              <div class="skeleton skeleton-line short"></div>
              <div class="skeleton skeleton-line"></div>
              <div class="skeleton skeleton-line"></div>
              <div class="skeleton skeleton-line short"></div>
            </div>
            <div v-else-if="reportError" class="error-panel">
              <strong>{{ L('无法加载报告', 'Failed to load report') }}</strong>
              <p>{{ reportError }}</p>
              <button class="button secondary small" type="button" @click="selectRun(detail.id, false)">{{ L('重试', 'Retry') }}</button>
            </div>
            <div v-else-if="report" class="report-preview">
              <MarkdownView :source="report" />
            </div>
            <div v-else class="empty">{{ L('该运行暂无报告内容', 'No report content for this run') }}</div>
          </div>

          <div class="stack">
            <div class="card card-pad">
              <div class="card-head">
                <div>
                  <h2>{{ L('证据文件', 'Evidence files') }}</h2>
                  <p>{{ (detail.files && detail.files.length) || 0 }} {{ L('个文件，含 SHA-256', 'files with SHA-256') }}</p>
                </div>
              </div>
              <div v-if="detail.files && detail.files.length">
                <div v-for="f in detail.files" :key="f.name" class="file-item">
                  <div class="file-item-main">
                    <strong class="mono">{{ f.name }}</strong>
                    <small>{{ formatBytes(f.size) }} · <span class="mono">SHA-256 {{ (f.sha256 || '').slice(0, 20) }}{{ (f.sha256 || '').length > 20 ? '…' : '' }}</span></small>
                  </div>
                  <div class="row gap-sm">
                    <button
                      v-if="f.sha256"
                      class="icon-button tiny subtle"
                      type="button"
                      :aria-label="L('复制 SHA-256', 'Copy SHA-256')"
                      :title="L('复制完整 SHA-256', 'Copy full SHA-256')"
                      @click="copySha(f.sha256)"
                    >
                      <AppIcon name="copy" :size="13" />
                    </button>
                    <a class="button secondary tiny" :href="api.runFileUrl(detail.id, f.name)" :download="f.name">
                      <AppIcon name="download" :size="13" />{{ L('下载', 'Download') }}
                    </a>
                  </div>
                </div>
              </div>
              <div v-else class="empty">{{ L('该运行没有证据文件列表', 'No evidence files listed') }}</div>
            </div>

            <div class="card card-pad">
              <div class="card-head">
                <div>
                  <h2>{{ L('执行计划', 'Execution plan') }}</h2>
                  <p>{{ L('测试启动时的参数与预算', 'Parameters and budgets at test start') }}</p>
                </div>
              </div>
              <details v-if="detail.plan && Object.keys(detail.plan).length" class="disclosure" open>
                <summary>
                  <span>{{ L('展开 / 收起 plan.json', 'Show / hide plan.json') }}</span>
                  <AppIcon class="chevron" name="chevron-down" :size="15" />
                </summary>
                <pre class="plan-pre mt-sm">{{ prettyJson(detail.plan) }}</pre>
              </details>
              <div v-else class="empty">{{ L('该运行没有执行计划', 'No plan for this run') }}</div>
            </div>
          </div>
        </div>
      </template>
    </div>

    <div v-else-if="!loading && runs.length" class="state-panel compact">
      <div>
        <div class="state-symbol"><AppIcon name="file-text" :size="18" /></div>
        <h3>{{ L('选择一条运行记录', 'Select a run') }}</h3>
        <p>{{ L('从上方列表点击任意运行记录，查看结果指标、安全发现、报告预览与证据文件。', 'Click any run above to view metrics, findings, report preview and evidence files.') }}</p>
      </div>
    </div>

    <ConfirmModal
      :open="deleteOpen"
      :title="L('删除运行记录？', 'Delete run?')"
      :confirm-label="L('删除', 'Delete')"
      danger
      :busy="deleteBusy"
      @confirm="confirmDelete"
      @cancel="deleteOpen = false"
    >
      <p>{{ L('将永久删除该运行的结果、报告与证据文件目录，不可恢复：', 'This permanently deletes the run result, report and evidence directory:') }} <b class="mono">{{ selectedId }}</b></p>
    </ConfirmModal>
  </section>
</template>
