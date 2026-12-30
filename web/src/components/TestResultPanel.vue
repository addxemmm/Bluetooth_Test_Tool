<script setup>
import { computed } from 'vue'
import { L } from '../i18n.js'
import { statusLabel, statusClass, fmtElapsed, fmtValue, prettyJson } from '../format.js'
import FindingsList from './FindingsList.vue'
import AppIcon from './AppIcon.vue'

const props = defineProps({
  job: { type: Object, default: null },
  result: { type: Object, required: true },
  fallbackTarget: { type: String, default: '' },
  fallbackAdapter: { type: String, default: '' },
})

const metrics = computed(() => {
  const m = props.result && props.result.metrics
  return m && typeof m === 'object' && !Array.isArray(m) ? Object.entries(m) : []
})

const planEntries = computed(() => {
  const plan = props.result && props.result.plan
  return plan && typeof plan === 'object' ? Object.entries(plan) : []
})

const capturePackets = computed(() => {
  const cs = props.result && props.result.capture_summary
  if (!cs || typeof cs !== 'object') return null
  return cs.packets != null ? cs.packets : null
})

function rowValue(v) {
  return typeof v === 'string' ? v : fmtValue(v)
}
</script>

<template>
  <div class="card card-pad">
    <div class="card-head">
      <div>
        <h2>{{ L('测试结果', 'Test result') }}</h2>
        <p>{{ result.title || result.case || (job && job.kind) || L('测试结果', 'Test result') }} · {{ statusLabel((job && job.status) || result.status) }}</p>
      </div>
      <span class="status-pill" :class="statusClass((job && job.status) || result.status)">
        <span class="dot"></span>{{ statusLabel((job && job.status) || result.status) }}
      </span>
    </div>

    <dl class="summary-list">
      <div class="summary-item"><dt>{{ L('运行 ID', 'Run ID') }}</dt><dd class="mono small mono-wrap">{{ result.run_id || '—' }}</dd></div>
      <div class="summary-item"><dt>{{ L('状态', 'Status') }}</dt><dd>{{ result.status || (job && job.status) || '—' }}</dd></div>
      <div class="summary-item"><dt>{{ L('目标', 'Target') }}</dt><dd class="mono">{{ result.target || fallbackTarget || '—' }}</dd></div>
      <div class="summary-item"><dt>{{ L('适配器', 'Adapter') }}</dt><dd class="mono">{{ result.adapter || fallbackAdapter || '—' }}</dd></div>
      <div class="summary-item">
        <dt>{{ L('耗时', 'Duration') }}</dt>
        <dd>{{ fmtElapsed(result.duration_ms != null ? result.duration_ms : (job && job.elapsed_ms) || 0) }}</dd>
      </div>
      <div class="summary-item"><dt>{{ L('退出码', 'Exit code') }}</dt><dd>{{ job && job.exit_code != null ? job.exit_code : '—' }}</dd></div>
      <div v-if="capturePackets != null" class="summary-item"><dt>HCI {{ L('包数', 'packets') }}</dt><dd>{{ capturePackets }}</dd></div>
      <div v-if="result.version" class="summary-item"><dt>{{ L('平台版本', 'Platform version') }}</dt><dd class="mono">v{{ result.version }}</dd></div>
    </dl>

    <template v-if="metrics.length">
      <h3 class="result-section-title">{{ L('指标', 'Metrics') }}</h3>
      <dl class="summary-list">
        <div v-for="[k, v] in metrics" :key="k" class="summary-item">
          <dt class="mono">{{ k }}</dt>
          <dd>{{ rowValue(v) }}</dd>
        </div>
      </dl>
    </template>

    <template v-if="planEntries.length">
      <h3 class="result-section-title">{{ L('执行计划', 'Plan') }}</h3>
      <pre class="plan-pre">{{ prettyJson(Object.fromEntries(planEntries)) }}</pre>
    </template>

    <template v-if="result.interpretation && result.interpretation.length">
      <h3 class="result-section-title">{{ L('结果解读', 'Interpretation') }}</h3>
      <ul class="list-plain small">
        <li v-for="(line, i) in result.interpretation" :key="i">· {{ line }}</li>
      </ul>
    </template>

    <template v-if="result.findings && result.findings.length">
      <h3 class="result-section-title">{{ L('发现', 'Findings') }} ({{ result.findings.length }})</h3>
      <FindingsList :findings="result.findings" />
    </template>

    <div class="result-exports">
      <router-link v-if="result.run_id" class="button secondary small" :to="{ path: '/runs', query: { id: result.run_id } }">
        <AppIcon name="shield" :size="14" />{{ L('查看运行详情', 'Open run') }}
      </router-link>
      <router-link v-if="result.run_id" class="button secondary small" :to="{ path: '/capture', query: { run_id: result.run_id } }">
        <AppIcon name="capture" :size="14" />{{ L('分析 HCI 抓包', 'Analyze HCI capture') }}
      </router-link>
      <router-link v-if="job && job.id" class="button secondary small" :to="{ path: '/jobs', query: { id: job.id } }">
        <AppIcon name="jobs" :size="14" />{{ L('任务日志', 'Job log') }}
      </router-link>
    </div>
    <dl v-if="result.capture || result.evidence_dir" class="summary-list mt">
      <div v-if="result.capture" class="summary-item"><dt>{{ L('HCI 抓包', 'HCI capture') }}</dt><dd class="mono small mono-wrap">{{ result.capture }}</dd></div>
      <div v-if="result.evidence_dir" class="summary-item"><dt>{{ L('证据目录', 'Evidence dir') }}</dt><dd class="mono small mono-wrap">{{ result.evidence_dir }}</dd></div>
    </dl>
  </div>
</template>
