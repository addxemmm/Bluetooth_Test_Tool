<script setup>
import { computed } from 'vue'
import { L } from '../i18n.js'
import { store, setTarget } from '../store.js'
import { deviceTransports, deviceDisplayName } from '../format.js'
import AppIcon from './AppIcon.vue'

const props = defineProps({
  modelValue: { type: String, default: '' },
  transport: { type: String, default: 'le' }, // 'le' | 'bredr'
  disabled: { type: Boolean, default: false },
})
const emit = defineEmits(['update:modelValue', 'select'])

const normalizedValue = computed(() => String(props.modelValue || '').trim().toLowerCase())

const candidates = computed(() => {
  const out = []
  const seen = new Set()
  const add = (item) => {
    const key = String(item.address || '').trim().toLowerCase()
    if (!key || seen.has(key)) return
    seen.add(key)
    out.push(item)
  }

  // Built-in BLE Fixture always comes first on LE transport when active.
  if (props.transport === 'le' && store.fixtureRunning && store.fixtureAddress) {
    add({
      address: store.fixtureAddress,
      name: store.fixtureName || 'BTFixture',
      address_type: 'public',
      rssi: null,
      isFixture: true,
    })
  }

  // Current global target (if compatible with transport).
  if (store.target && store.target.address) {
    const tr = String(store.target.transport || 'auto').toLowerCase()
    const compat = props.transport === 'le'
      ? (tr !== 'bredr' && tr !== 'br' && tr !== 'classic')
      : (tr !== 'le' && tr !== 'ble')
    if (compat) {
      add({
        address: store.target.address,
        name: store.target.name || '',
        address_type: store.target.address_type || '',
        rssi: null,
        isCurrent: true,
      })
    }
  }

  // Compatible devices from last scan, sorted strongest RSSI first.
  const devices = (store.lastScan && Array.isArray(store.lastScan.devices)) ? store.lastScan.devices : []
  const matching = devices
    .filter((d) => d && d.address && deviceTransports(d)[props.transport])
    .sort((a, b) => {
      const ar = a.has_rssi ? Number(a.rssi) : -999
      const br = b.has_rssi ? Number(b.rssi) : -999
      return br - ar
    })
  for (const d of matching) {
    if (out.length >= 6) break
    add({
      address: d.address,
      name: deviceDisplayName(d),
      address_type: d.address_type || '',
      rssi: d.has_rssi ? Number(d.rssi) : null,
      isFixture: false,
    })
  }
  return out.slice(0, 6)
})

function shortMac(addr) {
  const s = String(addr || '').toUpperCase()
  return s.length > 8 ? `..${s.slice(-8)}` : s
}

function chipLabel(item) {
  if (item.isFixture) return item.name || 'BTFixture'
  const n = String(item.name || '').trim()
  if (n && n.toLowerCase() !== String(item.address || '').toLowerCase() && n !== '—') {
    return n.length > 16 ? `${n.slice(0, 15)}…` : n
  }
  return shortMac(item.address)
}

function pick(item) {
  if (props.disabled) return
  emit('update:modelValue', item.address)
  setTarget({
    address: item.address,
    display_name: item.name || '',
    name: item.name || '',
    address_type: item.address_type || '',
  }, props.transport)
  emit('select', {
    address: item.address,
    name: item.name || '',
    address_type: item.address_type || 'public',
    transport: props.transport,
    isFixture: Boolean(item.isFixture),
  })
}
</script>

<template>
  <div class="target-quick-picks">
    <template v-if="candidates.length">
      <button
        v-for="item in candidates"
        :key="item.address"
        type="button"
        class="target-pick-chip"
        :class="{ active: normalizedValue === item.address.toLowerCase(), 'is-fixture': item.isFixture }"
        :disabled="disabled"
        :title="`${item.name ? item.name + ' · ' : ''}${item.address}${item.rssi != null ? ' · ' + item.rssi + ' dBm' : ''}`"
        @click="pick(item)"
      >
        <AppIcon :name="item.isFixture ? 'gatt' : (transport === 'bredr' ? 'br' : 'ble')" :size="11" />
        <span class="pick-name">{{ chipLabel(item) }}</span>
        <span v-if="item.rssi != null" class="pick-meta mono">{{ item.rssi }}</span>
        <span v-else-if="item.isFixture" class="pick-meta">Fixture</span>
      </button>
    </template>
    <router-link v-else class="target-pick-empty" :to="{ path: '/scan', query: { transport } }">
      <AppIcon name="scan" :size="12" />
      <span>{{ L('暂无候选，去扫描发现设备 →', 'No candidates yet, scan devices →') }}</span>
    </router-link>
  </div>
</template>
