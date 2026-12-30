<script setup>
import { computed, ref } from 'vue'
import { store, adapterSupports, updateAdapterPolicy } from '../store.js'
import { L } from '../i18n.js'
import { toast, toastError } from '../toast.js'
import { transportModeLabel, detectedRoleLabel } from '../format.js'
import AppIcon from './AppIcon.vue'

const props = defineProps({
  modelValue: { type: String, default: '' },
  adapters: { type: Array, default: null },
  disabled: { type: Boolean, default: false },
  allowEmpty: { type: Boolean, default: false },
  requireTransport: { type: String, default: '' }, // '' | 'bredr' | 'le' | 'dual' | 'peripheral'
})
const emit = defineEmits(['update:modelValue'])

const toggling = ref(false)
const list = computed(() => (props.adapters === null ? store.adapters : props.adapters) || [])
const selected = computed(() => list.value.find((a) => a && a.id === props.modelValue) || null)
const selectedSupported = computed(() => (!selected.value || adapterSupports(selected.value, props.requireTransport)))
const hiddenInternalCount = computed(() => (store.ignoredInternal && store.ignoredInternal.length) || 0)

function locationTag(a) {
  if (!a) return ''
  return a.location === 'internal' ? L('宿主机内置', 'Onboard') : L('外置 USB', 'External USB')
}

function mismatchSuffix() {
  switch (props.requireTransport) {
    case 'bredr': return L('不支持 BR/EDR', 'no BR/EDR')
    case 'le': return L('不支持 BLE', 'no BLE')
    case 'dual': return L('非双模', 'not dual-mode')
    case 'peripheral': return L('不支持外设广播', 'no peripheral')
    default: return ''
  }
}

function optionLabel(a) {
  const parts = [a.id]
  if (a.location === 'internal' || a.location === 'external') parts.push(locationTag(a))
  if (a.transport_mode) parts.push(transportModeLabel(a.transport_mode))
  const nm = a.usb && a.usb.product ? a.usb.product : (a.alias || a.name)
  if (nm) parts.push(nm)
  if (a.version_name) parts.push(`BT ${a.version_name}`)
  if (!adapterSupports(a, props.requireTransport)) {
    parts.push(`· ${mismatchSuffix()}`)
  }
  if (a.busy_by) {
    const kind = a.busy_by.kind || a.busy_by.title || ''
    parts.push(`· ${L('占用中', 'busy')}${kind ? ` (${kind})` : ''}`)
  }
  if (a.recommended && adapterSupports(a, props.requireTransport)) parts.push(`· ${L('推荐', 'recommended')}`)
  return parts.join(' · ')
}

function optionDisabled(a) {
  if (a.id === props.modelValue) return false
  if (a.busy_by) return true
  if (props.requireTransport && !adapterSupports(a, props.requireTransport)) return true
  return false
}

function onChange(e) {
  emit('update:modelValue', e.target.value)
}

async function enableInternal() {
  toggling.value = true
  try {
    const res = await updateAdapterPolicy({ external_only: false })
    toast(L('已启用宿主机内置蓝牙控制器', 'Enabled host onboard Bluetooth controller(s)'))
    if (!props.modelValue && res && res.recommended) {
      emit('update:modelValue', res.recommended)
    }
  } catch (err) {
    toastError(err)
  } finally {
    toggling.value = false
  }
}
</script>

<template>
  <div class="iface-select">
    <select :value="modelValue" :disabled="disabled || !list.length" @change="onChange">
      <option v-if="allowEmpty" value="">{{ L('请选择蓝牙适配器', 'Select Bluetooth adapter') }}</option>
      <option
        v-for="a in list"
        :key="a.id"
        :value="a.id"
        :disabled="optionDisabled(a)"
      >{{ optionLabel(a) }}</option>
      <option v-if="!list.length" value="" disabled>{{ L('未检测到蓝牙适配器', 'No Bluetooth adapter detected') }}</option>
    </select>
    <p v-if="!list.length" class="field-hint warn">
      <AppIcon name="alert" :size="13" />
      <span v-if="hiddenInternalCount">
        {{ L(`仅检测到 ${hiddenInternalCount} 个宿主机内置蓝牙控制器（默认仅用外置 USB 模式）。`, `Only ${hiddenInternalCount} host onboard Bluetooth controller(s) detected (external USB-only mode).`) }}
        <button class="button secondary tiny ml" type="button" :disabled="toggling" @click="enableInternal">
          {{ toggling ? L('启用中...', 'Enabling...') : L('一键启用内置蓝牙', 'Enable onboard BT') }}
        </button>
      </span>
      <span v-else>{{ L('未检测到蓝牙适配器，请确认宿主机 BlueZ 正常运行、D-Bus 已挂载且 USB 适配器已直通进容器。', 'No Bluetooth adapter detected; check that host BlueZ is running, D-Bus is mounted and the USB adapter is passed into the container.') }}</span>
    </p>
    <div v-else-if="selected" class="iface-meta">
      <span class="badge" :class="selected.powered ? 'success' : 'warning'">
        {{ selected.powered ? L('已上电', 'Powered') : L('未上电', 'Powered off') }}
      </span>
      <span v-if="selected.location === 'internal'" class="badge warning">{{ L('宿主机内置', 'Onboard') }}</span>
      <span v-else-if="selected.location === 'external'" class="badge success">{{ L('外置 USB', 'External USB') }}</span>
      <span v-if="selected.transport_mode" class="badge" :class="selected.transport_mode === 'dual' ? 'info' : 'neutral'">
        {{ transportModeLabel(selected.transport_mode) }}
      </span>
      <span v-if="selected.detected_role" class="chip">{{ detectedRoleLabel(selected.detected_role) }}</span>
      <span v-if="selected.version_name" class="chip">BT {{ selected.version_name }}</span>
      <span v-if="selected.usb" class="chip mono">{{ selected.usb.vid }}:{{ selected.usb.pid }}</span>
      <span v-if="selected.busy_by" class="badge warning">
        {{ L('占用中', 'Busy') }}: {{ selected.busy_by.title || selected.busy_by.kind || selected.busy_by.job_id }}
      </span>
      <span v-if="selected.discovering" class="badge info">{{ L('发现中', 'Discovering') }}</span>
      <span v-if="!selectedSupported" class="field-hint warn">{{ L(`当前适配器${mismatchSuffix()}，请切换兼容适配器`, `Selected adapter has ${mismatchSuffix()}; choose a compatible adapter`) }}</span>
      <span v-if="!selected.powered" class="field-hint warn">{{ L('适配器未上电（rfkill / bluetoothctl power on）', 'Adapter is powered off (rfkill / bluetoothctl power on)') }}</span>
    </div>
    <p v-if="list.length && hiddenInternalCount" class="field-hint muted">
      <AppIcon name="info" :size="12" />
      <span>{{ L(`检测到 ${hiddenInternalCount} 个宿主机内置蓝牙未启用。`, `${hiddenInternalCount} onboard controller(s) hidden.`) }}</span>
      <button class="button secondary tiny ml" type="button" :disabled="toggling" @click="enableInternal">
        {{ toggling ? L('启用中...', 'Enabling...') : L('一键启用内置蓝牙', 'Enable onboard BT') }}
      </button>
    </p>
  </div>
</template>
