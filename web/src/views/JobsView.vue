<script setup>
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { api } from '../api.js'
import { L } from '../i18n.js'
import { toast, toastError } from '../toast.js'
import { statusLabel, statusClass, fmtTime, fmtElapsed } from '../format.js'
import JobTerminal from '../components/JobTerminal.vue'
import TestResultPanel from '../components/TestResultPanel.vue'
import AppIcon from '../components/AppIcon.vue'

const route = useRoute()

const KINDS = ['', 'br-sdp', 'br-channel', 'l2ping', 'ble-read', 'ble-write', 'ble-cycle', 'ble-write-command', 'gatt-audit']
const kindLabels = {
  'br-sdp': ['BR/EDR · SDP 负载', 'BR/EDR · SDP load'],
  'br-channel': ['BR/EDR · L2CAP 信道', 'BR/EDR · L2CAP channel'],
  l2ping: ['BR/EDR · l2ping', 'BR/EDR · l2ping'],
  'ble-read': ['BLE · GATT 读取', 'BLE · GATT read'],
  'ble-write': ['BLE · GATT 写入', 'BLE · GATT write'],
  'ble-cycle': ['BLE · 连接周期', 'BLE · connection cycle'],
  'ble-write-command': ['BLE · Fixture 写入', 'BLE · fixture write'],
  'gatt-audit': ['BLE · GATT 审计', 'BLE · GATT audit'],
}

const jobs = ref([])
const kind = ref('')
const loading = ref(true)
const pollError = ref('')
const selectedId = ref('')
const selectedJob = ref(null)
const detailRef = ref(null)
const stoppingId = ref('')
let pollTimer = null
let inFlight = false

const selectedResult = computed(() => {
  const r = selectedJob.value && selectedJob.value.result
  if (!r || typeof r !== 'object' || Array.isArray(r)) return null
  return Object.keys(r).length ? r : null
})
const showResultPanel = computed(() => Boolean(selectedResult.value && selectedJob.value && selectedJob.value.status !== 'running'))

function kindLabel(k) {
  if (!k) return L('全部类型', 'All kinds')
  const pair = kindLabels[k]
  return pair ? L(pair[0], pair[1]) : k
}

async function load(silent = false) {
  if (inFlight) return
  inFlight = true
  try {
    const res = await api.jobs(kind.value)
    jobs.value = (res && res.jobs) || []
    pollError.value = ''
    if (selectedId.value) {
      const found = jobs.value.find((j) => j.id === selectedId.value)
      if (found) {
        if (!selectedJob.value || selectedJob.value.id !== found.id) {
          selectedJob.value = found
        } else if (selectedJob.value.status === found.status) {
          selectedJob.value = { ...selectedJob.value, ...found }
        }
      }
    } else {
      const wanted = route.query.id ? String(route.query.id) : ''
      if (wanted) {
        const found = jobs.value.find((j) => j.id === wanted)
        if (found) select(found)
        else selectById(wanted)
      } else {
        const runningJob = jobs.value.find((j) => j && j.status === 'running')
        if (runningJob) select(runningJob)
      }
    }
  } catch (err) {
    pollError.value = err.message || String(err)
    if (!silent) toastError(err)
  } finally {
    inFlight = false
    loading.value = false
  }
}

function startPolling() {
  stopPolling()
  pollTimer = setInterval(() => {
    if (typeof document !== 'undefined' && document.hidden) return
    load(true)
  }, 2500)
}

function stopPolling() {
  if (pollTimer) {
    clearInterval(pollTimer)
    pollTimer = null
  }
}

function onVisibility() {
  if (typeof document !== 'undefined' && document.hidden) return
  load(true)
}

function select(job, scroll = false) {
  if (!job || !job.id) return
  selectedId.value = job.id
  selectedJob.value = job
  if (scroll) {
    nextTick(() => {
      if (detailRef.value && typeof detailRef.value.scrollIntoView === 'function') {
        detailRef.value.scrollIntoView({ behavior: 'smooth', block: 'start' })
      }
    })
  }
  api.job(job.id).then((full) => {
    if (!full || selectedId.value !== job.id) return
    selectedJob.value = { ...selectedJob.value, ...full }
    const idx = jobs.value.findIndex((j) => j.id === job.id)
    if (idx >= 0) jobs.value[idx] = { ...jobs.value[idx], ...full }
  }).catch(() => { /* list snapshot is sufficient */ })
}

async function selectById(id) {
  try {
    const job = await api.job(id)
    if (job && job.id) select(job)
  } catch (_) { /* job may have expired after restart */ }
}

async function stopJob(job, ev) {
  if (ev) ev.stopPropagation()
  if (stoppingId.value) return
  stoppingId.value = job.id
  try {
    await api.stopJob(job.id)
    toast(L('已请求停止任务', 'Stop requested'), 'info')
    load(true)
  } catch (err) {
    toastError(err)
  } finally {
    stoppingId.value = ''
  }
}

async function selectByRoute() {
  const wanted = route.query.id ? String(route.query.id) : ''
  if (wanted) {
    if (wanted === selectedId.value) return
    const found = jobs.value.find((j) => j.id === wanted)
    if (found) select(found)
    else await selectById(wanted)
    return
  }
  if (selectedId.value) return
  const running = jobs.value.find((j) => j && j.status === 'running')
  if (running) select(running)
}

watch(
  () => route.query.id,
  () => {
    const wanted = route.query.id ? String(route.query.id) : ''
    if (wanted) {
      selectByRoute()
    } else {
      selectedId.value = ''
      selectedJob.value = null
    }
  },
)

function onUpdateJob(job) {
  if (!job || !job.id) return
  if (selectedId.value === job.id) {
    selectedJob.value = { ...(selectedJob.value || {}), ...job }
  }
  const idx = jobs.value.findIndex((j) => j.id === job.id)
  if (idx >= 0) jobs.value[idx] = { ...jobs.value[idx], ...job }
}

function setKind(v) {
  kind.value = v
  load()
}

onMounted(async () => {
  await load()
  await selectByRoute()
  startPolling()
  document.addEventListener('visibilitychange', onVisibility)
})
onUnmounted(() => {
  stopPolling()
  document.removeEventListener('visibilitychange', onVisibility)
})
</script>

<template>
  <section>
    <header class="page-header">
      <div>
        <p class="eyebrow">{{ L('后台任务与实时日志', 'Background Jobs &amp; Live Logs') }}</p>
        <h1>{{ L('任务中心', 'Job Center') }}</h1>
        <p>{{ L('所有 BR/EDR 与 BLE 测试任务都保存在后端内存中，可在列表中按类型筛选、查看实时日志并停止运行中的任务。容器重启后任务历史会清空，但已完成的运行证据会保留。', 'All BR/EDR and BLE test jobs live in backend memory. Filter by kind, watch live logs and stop running jobs here. Restarting the container clears history, while completed run evidence is retained.') }}</p>
      </div>
      <div class="page-actions">
        <button class="button secondary" type="button" :disabled="loading" @click="load()">
          <AppIcon :name="loading ? 'spinner' : 'refresh'" :size="15" />{{ loading ? L('刷新中...', 'Refreshing...') : L('刷新', 'Refresh') }}
        </button>
      </div>
    </header>

    <div v-if="pollError" class="notice warning mb">
      <span class="notice-mark"><AppIcon name="alert" :size="14" /></span>
      <div class="grow">
        <strong>{{ L('任务列表刷新失败', 'Failed to refresh jobs') }}</strong>
        <p>{{ pollError }}</p>
      </div>
      <button class="button secondary small" type="button" @click="load()">{{ L('重试', 'Retry') }}</button>
    </div>

    <div class="card card-pad mb">
      <div class="toolbar">
        <label class="field" style="min-width: 230px">
          <span>{{ L('按任务类型筛选', 'Filter by job kind') }}</span>
          <select :value="kind" :disabled="loading" @change="setKind($event.target.value)">
            <option v-for="k in KINDS" :key="k" :value="k">{{ kindLabel(k) }}</option>
          </select>
        </label>
        <span class="badge" :class="jobs.length ? 'info' : 'neutral'">{{ jobs.length }} {{ L('个任务', 'jobs') }}</span>
      </div>

      <div v-if="jobs.length" class="table-wrap">
        <table>
          <thead>
            <tr>
              <th>{{ L('状态', 'Status') }}</th>
              <th>{{ L('任务', 'Job') }}</th>
              <th>{{ L('类型', 'Kind') }}</th>
              <th>{{ L('开始时间', 'Started') }}</th>
              <th>{{ L('耗时', 'Elapsed') }}</th>
              <th class="table-actions">{{ L('操作', 'Actions') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="j in jobs"
              :key="j.id"
              class="clickable"
              :class="{ selected: selectedId === j.id }"
              tabindex="0"
              @click="select(j, true)"
              @keydown.enter.prevent="select(j, true)"
              @keydown.space.prevent="select(j, true)"
            >
              <td>
                <span class="status-pill" :class="statusClass(j.status)">
                  <span class="dot" :class="{ pulsing: j.status === 'running' }"></span>{{ statusLabel(j.status) }}
                </span>
              </td>
              <td>
                <span class="table-primary">{{ j.title || j.kind || j.id }}</span>
                <span class="table-secondary mono">{{ j.id }}</span>
              </td>
              <td><span class="tag">{{ kindLabel(j.kind) }}</span></td>
              <td class="small">{{ fmtTime(j.started_at) }}</td>
              <td>{{ fmtElapsed(j.elapsed_ms) }}</td>
              <td class="table-actions">
                <div class="row gap-sm">
                  <router-link
                    v-if="j.result && j.result.run_id"
                    class="button secondary tiny"
                    :to="{ path: '/runs', query: { id: j.result.run_id } }"
                    @click.stop
                  >
                    <AppIcon name="shield" :size="12" />{{ L('证据', 'Run') }}
                  </router-link>
                  <button
                    v-if="j.status === 'running'"
                    class="button danger tiny"
                    type="button"
                    :disabled="stoppingId === j.id"
                    @click="stopJob(j, $event)"
                  >
                    <AppIcon :name="stoppingId === j.id ? 'spinner' : 'stop'" :size="12" />{{ stoppingId === j.id ? L('停止中', 'Stopping') : L('停止', 'Stop') }}
                  </button>
                  <button v-else class="button secondary tiny" type="button" @click.stop="select(j, true)">
                    <AppIcon name="eye" :size="12" />{{ L('查看', 'View') }}
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <div v-else class="state-panel compact bare">
        <div v-if="loading" class="empty">{{ L('加载中...', 'Loading...') }}</div>
        <div v-else>
          <div class="state-symbol"><AppIcon name="jobs" :size="18" /></div>
          <h3>{{ kind ? L('该类型下暂无任务', 'No jobs of this kind') : L('暂无后台任务', 'No jobs yet') }}</h3>
          <p>{{ L('从 BR/EDR、BLE 测试页面或扫描页的 GATT 审计按钮发起的任务都会出现在这里，并可查看实时日志与结果。', 'Jobs started from BR/EDR, BLE test pages or the GATT audit button on Scan appear here with live logs and results.') }}</p>
          <div class="row gap-sm state-actions">
            <router-link class="button primary small" to="/br">BR/EDR</router-link>
            <router-link class="button secondary small" to="/ble">BLE</router-link>
            <router-link class="button secondary small" to="/scan">{{ L('扫描设备', 'Scan devices') }}</router-link>
          </div>
        </div>
      </div>
    </div>

    <template v-if="selectedId">
      <div ref="detailRef" class="card card-pad mb scroll-anchor">
        <div class="card-head">
          <div>
            <h2>{{ L('任务详情', 'Job details') }}</h2>
            <p class="mono small">{{ selectedId }}</p>
          </div>
          <div class="row gap-sm">
            <span v-if="selectedJob" class="status-pill" :class="statusClass(selectedJob.status)">
              <span class="dot" :class="{ pulsing: selectedJob.status === 'running' }"></span>{{ statusLabel(selectedJob.status) }}
            </span>
            <button
              v-if="selectedJob && selectedJob.status === 'running'"
              class="button danger small"
              type="button"
              :disabled="stoppingId === selectedJob.id"
              @click="stopJob(selectedJob)"
            >
              <AppIcon :name="stoppingId === selectedJob.id ? 'spinner' : 'stop'" :size="13" />{{ stoppingId === selectedJob.id ? L('停止中...', 'Stopping...') : L('停止任务', 'Stop job') }}
            </button>
          </div>
        </div>
        <JobTerminal
          :job-id="selectedId"
          :initial-job="selectedJob"
          @update:job="onUpdateJob"
          @finished="onUpdateJob"
        />
        <div v-if="selectedJob && selectedJob.error" class="error-panel mt">
          <strong>{{ L('任务错误', 'Job error') }}</strong>
          <p>{{ selectedJob.error }}</p>
        </div>
      </div>

      <TestResultPanel
        v-if="showResultPanel"
        :job="selectedJob"
        :result="selectedResult"
        :fallback-target="(selectedResult && selectedResult.target) || ''"
        :fallback-adapter="(selectedResult && selectedResult.adapter) || ''"
      />

      <div v-else-if="selectedJob && selectedJob.status === 'running'" class="notice info">
        <span class="notice-mark"><AppIcon name="info" :size="14" /></span>
        <div>
          <strong>{{ L('任务仍在运行', 'Job still running') }}</strong>
          <p>{{ L('任务结束后，结果指标与安全发现会自动显示在这里。', 'Result metrics and findings appear here once the job finishes.') }}</p>
        </div>
      </div>
    </template>
  </section>
</template>
