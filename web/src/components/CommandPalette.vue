<script setup>
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { routes } from '../router.js'
import { L, tr, toggleLocale, toggleTheme } from '../i18n.js'
import { store, refreshHealth, refreshLive, setTarget, clearTarget, updateAdapterPolicy } from '../store.js'
import { api } from '../api.js'
import { toast, toastError } from '../toast.js'
import { useFocusTrap } from '../focusTrap.js'
import { deviceTransports, deviceDisplayName, transportLabel } from '../format.js'
import AppIcon from './AppIcon.vue'

const props = defineProps({
  open: { type: Boolean, default: false },
})
const emit = defineEmits(['update:open'])

const router = useRouter()
const inputEl = ref(null)
const rootEl = ref(null)
const paletteEl = ref(null)
const query = ref('')
const activeIndex = ref(0)
const pendingDevice = ref(null)

useFocusTrap(computed(() => props.open), paletteEl, { initialFocus: () => inputEl.value })

const scanDevices = computed(() => {
  const list = (store.lastScan && store.lastScan.devices) || []
  return [...list].slice(0, 60)
})

function close() {
  emit('update:open', false)
}

async function run(fn) {
  close()
  try {
    await fn()
  } catch (err) {
    toastError(err)
  }
}

function openDeviceTests(device, transport) {
  setTarget(device, transport)
  close()
  router.push({ path: transport === 'le' ? '/ble' : '/br', query: { target: device.address } })
}

const actions = computed(() => {
  const list = []
  if (pendingDevice.value) {
    const dev = pendingDevice.value
    const label = deviceDisplayName(dev)
    const { le, bredr } = deviceTransports(dev)
    if (bredr) {
      list.push({
        id: 'dev-br',
        group: label,
        title: L('设为 BR/EDR 测试目标', 'Use as BR/EDR test target'),
        subtitle: L('打开经典蓝牙测试并带入目标地址', 'Open BR/EDR tests with this target address'),
        icon: 'br',
        run: () => openDeviceTests(dev, 'bredr'),
      })
    }
    if (le) {
      list.push({
        id: 'dev-ble',
        group: label,
        title: L('设为 BLE 测试目标', 'Use as BLE test target'),
        subtitle: L('打开 BLE 测试并带入目标地址', 'Open BLE tests with this target address'),
        icon: 'ble',
        run: () => openDeviceTests(dev, 'le'),
      })
      if ((store.sniffers || []).length > 0) {
        list.push({
          id: 'dev-ota',
          group: label,
          title: L('空口 Sniffer 跟踪抓包', 'Follow with OTA Sniffer'),
          subtitle: L('使用 nRF52840 空口跟踪此 BLE MAC', 'Follow this BLE MAC with nRF52840 Sniffer'),
          icon: 'radio',
          run: () => router.push({
            path: '/capture',
            query: {
              tab: 'ota',
              target: dev.address,
              addr_type: dev.address_type === 'random' ? 'random' : 'public',
              label,
            },
          }),
        })
      }
    }
    list.push({
      id: 'dev-scan',
      group: label,
      title: L('在扫描页查看设备', 'View device in Scan'),
      subtitle: dev.address,
      icon: 'scan',
      run: () => router.push({ path: '/scan', query: { address: dev.address } }),
    })
    return list
  }

  for (const item of routes) {
    if (!item.meta || !item.meta.nav) continue
    list.push({
      id: `nav:${item.name}`,
      group: L('跳转模块', 'Jump to module'),
      title: tr(item.meta.title),
      subtitle: item.meta.group ? tr(item.meta.group) : '',
      icon: item.meta.icon,
      keywords: `${item.name} ${item.path}`,
      run: () => router.push(item.path),
    })
  }

  for (const dev of scanDevices.value) {
    if (!dev || !dev.address) continue
    list.push({
      id: `dev:${dev.address}`,
      group: L('最近扫描的设备', 'Cached scan devices'),
      title: deviceDisplayName(dev),
      subtitle: `${dev.address} · ${transportLabel(dev)}`,
      icon: 'bluetooth',
      keywords: `${dev.address} ${dev.name || ''} ${dev.alias || ''} ${dev.vendor || ''}`,
      run: () => {
        pendingDevice.value = dev
        query.value = ''
        activeIndex.value = 0
        emit('update:open', true)
      },
    })
  }

  list.push(
    {
      id: 'refresh',
      group: L('界面与系统', 'UI & system'),
      title: L('刷新适配器与任务状态', 'Refresh adapters and jobs'),
      subtitle: L('立即重新拉取适配器列表、运行中任务与健康状态', 'Re-fetch adapters, running jobs and health now'),
      icon: 'refresh',
      keywords: 'refresh reload 刷新 状态',
      run: async () => {
        await Promise.allSettled([refreshHealth(), refreshLive()])
        toast(L('状态已刷新', 'State refreshed'), 'info')
      },
    },
    {
      id: 'toggle-theme',
      group: L('界面与系统', 'UI & system'),
      title: L('切换明暗主题', 'Toggle light / dark theme'),
      subtitle: L('在浅色与深色控制台之间切换', 'Switch between light and dark console'),
      icon: 'moon',
      keywords: 'theme dark light 主题 深色 浅色',
      run: () => toggleTheme(),
    },
    {
      id: 'toggle-locale',
      group: L('界面与系统', 'UI & system'),
      title: L('切换语言（中文 / English）', 'Switch language (中文 / English)'),
      subtitle: L('在中文与英文界面间切换', 'Toggle Chinese / English UI'),
      icon: 'globe',
      keywords: 'language locale 语言 中文 english',
      run: () => toggleLocale(),
    },
  )

  if (store.target && store.target.address) {
    list.push({
      id: 'clear-target',
      group: L('快捷控制', 'Quick controls'),
      title: L('清除当前测试目标', 'Clear current test target'),
      subtitle: `${store.target.address}${store.target.name ? ' · ' + store.target.name : ''}`,
      icon: 'close',
      keywords: 'clear target 清除 目标',
      run: () => {
        clearTarget()
        toast(L('已清除当前测试目标', 'Cleared current test target'), 'info')
      },
    })
  }

  const hasOnboard = (store.ignoredInternal && store.ignoredInternal.length > 0) ||
    (store.adapters || []).some((a) => a && a.location === 'internal')
  if (hasOnboard) {
    list.push({
      id: 'toggle-onboard-bt',
      group: L('快捷控制', 'Quick controls'),
      title: store.externalOnly
        ? L('启用宿主机内置蓝牙控制器', 'Enable onboard Bluetooth controller')
        : L('隐藏宿主机内置蓝牙（仅外置 USB 模式）', 'Hide onboard Bluetooth (external USB only)'),
      subtitle: store.externalOnly
        ? L('允许与外置 USB Dongle 搭配使用内置蓝牙卡', 'Allow onboard controller alongside external USB dongles')
        : L('自动忽略宿主机内置蓝牙适配器', 'Ignore host onboard Bluetooth adapters'),
      icon: 'bluetooth',
      keywords: 'onboard internal external bluetooth 内置 外置 蓝牙',
      run: async () => {
        const next = !store.externalOnly
        await updateAdapterPolicy({ external_only: next })
        toast(next
          ? L('已切换为仅外置 USB Dongle 模式', 'Switched to external USB-only mode')
          : L('已启用宿主机内置蓝牙控制器', 'Enabled onboard Bluetooth controller'))
      },
    })
  }

  if (store.snifferRunning) {
    list.push({
      id: 'stop-sniffer',
      group: L('运行中服务', 'Active services'),
      title: L('停止运行中的空口 Sniffer 抓包', 'Stop running OTA Sniffer capture'),
      subtitle: L(`已捕获 ${store.snifferPackets} 帧`, `${store.snifferPackets} frames captured`),
      icon: 'radio',
      keywords: 'stop sniffer ota 停止 抓包 嗅探',
      run: async () => {
        await api.stopSniffer()
        await refreshLive()
        toast(L('已停止空口 Sniffer 抓包', 'Stopped OTA Sniffer capture'), 'info')
      },
    })
  }

  if (store.fixtureRunning) {
    list.push({
      id: 'stop-fixture',
      group: L('运行中服务', 'Active services'),
      title: L('停止运行中的 BLE Fixture', 'Stop running BLE Fixture'),
      subtitle: `${store.fixtureName || 'BTFixture'}${store.fixtureAdapter ? ' · ' + store.fixtureAdapter : ''}`,
      icon: 'gatt',
      keywords: 'stop fixture 停止 外设',
      run: async () => {
        await api.stopFixture()
        await refreshLive()
        toast(L('已停止 BLE Fixture', 'Stopped BLE Fixture'), 'info')
      },
    })
  }

  if (store.runningJobs.length) {
    list.push({
      id: 'stop-jobs',
      group: L('停止运行中的任务', 'Stop running jobs'),
      title: L(`停止全部运行中的任务（${store.runningJobs.length}）`, `Stop all running jobs (${store.runningJobs.length})`),
      subtitle: store.runningJobs.map((j) => j.title || j.id).join(' · '),
      icon: 'stop',
      keywords: 'stop jobs 停止 任务',
      run: async () => {
        const jobs = [...store.runningJobs]
        await Promise.allSettled(jobs.map((j) => api.stopJob(j.id)))
        await refreshLive()
        toast(L('已请求停止所有运行中的任务', 'Stop requested for all running jobs'), 'info')
      },
    })
  }

  return list
})

const filtered = computed(() => {
  const q = query.value.trim().toLowerCase()
  if (!q) return actions.value
  return actions.value.filter((a) => {
    const hay = `${a.title || ''} ${a.subtitle || ''} ${a.group || ''} ${a.keywords || ''}`.toLowerCase()
    return q.split(/\s+/).every((part) => hay.includes(part))
  })
})

const groups = computed(() => {
  const map = new Map()
  for (const a of filtered.value) {
    const key = a.group || ''
    if (!map.has(key)) map.set(key, [])
    map.get(key).push(a)
  }
  const out = []
  let idx = 0
  for (const [label, items] of map) {
    out.push({ label, items: items.map((it) => ({ ...it, index: idx++ })) })
  }
  return out
})

function move(delta) {
  const n = filtered.value.length
  if (!n) return
  activeIndex.value = (activeIndex.value + delta + n) % n
  nextTick(() => {
    const el = rootEl.value && rootEl.value.querySelector('.palette-item.active')
    if (el && typeof el.scrollIntoView === 'function') el.scrollIntoView({ block: 'nearest' })
  })
}

function choose(action) {
  if (!action) return
  if (!action.id.startsWith('dev:')) {
    run(action.run)
    return
  }
  action.run()
}

function onInputKeydown(e) {
  if (e.key === 'ArrowDown') {
    e.preventDefault()
    move(1)
  } else if (e.key === 'ArrowUp') {
    e.preventDefault()
    move(-1)
  } else if (e.key === 'Enter') {
    e.preventDefault()
    choose(filtered.value[activeIndex.value])
  } else if (e.key === 'Escape') {
    e.preventDefault()
    if (pendingDevice.value) {
      pendingDevice.value = null
      activeIndex.value = 0
    } else {
      close()
    }
  } else if (e.key === 'Backspace' && pendingDevice.value && !query.value) {
    pendingDevice.value = null
    activeIndex.value = 0
  }
}

function onGlobalKeydown(e) {
  if ((e.ctrlKey || e.metaKey) && !e.altKey && e.key.toLowerCase() === 'k') {
    e.preventDefault()
    emit('update:open', !props.open)
    return
  }
  if (e.key === 'Escape' && props.open && document.activeElement !== inputEl.value) {
    close()
  }
}

watch(query, () => { activeIndex.value = 0 })
watch(
  () => props.open,
  (open) => {
    if (open) {
      query.value = ''
      activeIndex.value = 0
      pendingDevice.value = null
      nextTick(() => {
        if (inputEl.value) inputEl.value.focus()
      })
    }
  },
)

onMounted(() => {
  document.addEventListener('keydown', onGlobalKeydown)
})
onUnmounted(() => {
  document.removeEventListener('keydown', onGlobalKeydown)
})
</script>

<template>
  <Transition name="modal">
    <div v-if="open" class="modal-backdrop palette-backdrop" @click.self="close">
      <div ref="paletteEl" class="command-palette card" role="dialog" aria-modal="true" aria-label="Command palette">
        <div class="palette-search">
          <AppIcon name="search" :size="17" />
          <input
            ref="inputEl"
            v-model="query"
            type="text"
            :placeholder="pendingDevice ? L('选择测试模块（BR/EDR / BLE / 扫描页）...', 'Choose a module (BR/EDR / BLE / Scan)...') : L('搜索模块、最近扫描设备或操作...', 'Search modules, cached scan devices or actions...')"
            :aria-label="L('命令面板搜索', 'Command palette search')"
            @keydown="onInputKeydown"
          >
          <button v-if="pendingDevice" class="button secondary tiny" type="button" @click="pendingDevice = null">
            <AppIcon name="chevron-left" :size="12" />{{ L('返回', 'Back') }}
          </button>
          <kbd>Ctrl K</kbd>
        </div>
        <div ref="rootEl" class="palette-body">
          <template v-if="groups.length">
            <div v-for="g in groups" :key="g.label" class="palette-group">
              <p class="palette-group-label">{{ g.label }}</p>
              <button
                v-for="a in g.items"
                :key="a.id"
                type="button"
                class="palette-item"
                :class="{ active: activeIndex === a.index }"
                @mousemove="activeIndex = a.index"
                @click="choose(a)"
              >
                <span class="palette-icon"><AppIcon :name="a.icon || 'search'" :size="16" /></span>
                <span class="palette-text">
                  <strong>{{ a.title }}</strong>
                  <small v-if="a.subtitle">{{ a.subtitle }}</small>
                </span>
                <AppIcon v-if="!a.id.startsWith('dev:') || pendingDevice" name="chevron-right" :size="14" />
              </button>
            </div>
          </template>
          <div v-else class="empty">
            {{ L('没有匹配的模块或操作', 'No matching module or action') }}
          </div>
        </div>
        <div class="palette-foot">
          <span><kbd>↑</kbd><kbd>↓</kbd>{{ L('选择', 'Navigate') }}</span>
          <span><kbd>Enter</kbd>{{ L('执行', 'Run') }}</span>
          <span><kbd>Esc</kbd>{{ L('关闭', 'Close') }}</span>
        </div>
      </div>
    </div>
  </Transition>
</template>
