<script setup>
import { L } from '../i18n.js'
import { severityLabel, severityClass, normalizeEvidence } from '../format.js'

defineProps({
  findings: { type: Array, default: () => [] },
  emptyText: { type: String, default: '' },
})
</script>

<template>
  <div v-if="findings && findings.length" class="result-findings">
    <div v-for="(f, idx) in findings" :key="f.id || idx" class="finding" :class="f.severity">
      <div class="finding-head">
        <strong>{{ f.title || f.id || L('发现', 'Finding') }}</strong>
        <span class="badge" :class="severityClass(f.severity)">{{ severityLabel(f.severity) }}</span>
      </div>
      <p v-if="f.detail">{{ f.detail }}</p>
      <p v-if="f.remediation" class="rec">{{ L('建议：', 'Fix: ') }}{{ f.remediation }}</p>
      <div v-if="normalizeEvidence(f.evidence).length" class="evidence-chips">
        <span v-for="(ev, i) in normalizeEvidence(f.evidence)" :key="i" class="chip mono">{{ ev }}</span>
      </div>
    </div>
  </div>
  <div v-else-if="emptyText" class="empty">{{ emptyText }}</div>
</template>
