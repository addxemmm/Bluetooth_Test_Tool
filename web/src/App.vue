<script setup>
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { routes } from './router.js'
import { L, tr, locale, toggleLocale, theme, toggleTheme } from './i18n.js'
import { toasts, dismissToast, toast } from './toast.js'
import { store, startStorePolling, stopStorePolling, toggleSidebar, getAdapter, clearTarget } from './store.js'
import AppIcon from './components/AppIcon.vue'
import CommandPalette from './components/CommandPalette.vue'

const route = useRoute()
const paletteOpen = ref(false)

const navItems = routes.filter((r) => r.meta && r.meta.nav)
const navGroups = computed(() => {
  const groups = []
  for (const item of navItems) {
    const key = item.meta.group ? item.meta.group[0] : ''
    let group = groups.find((g) => g.key === key)
    if (!group) {
      group = { key, label: item.meta.group || ['', ''], items: [] }
      groups.push(group)
    }
    group.items.push(item)
  }
  return groups
})

const pageTitle = computed(() => (route.meta && route.meta.title ? tr(route.meta.title) : ''))

const adapterPill = computed(() => {
  const adapters = store.adapters || []
  const sniffers = store.sniffers || []
  const otherUsb = store.otherUsb || []
  const rec = getAdapter(store.recommendedAdapter) || adapters[0] || null
  if (!rec && sniffers.length === 0 && otherUsb.length === 0) {
    return { active: false, label: L('无可用硬件', 'No hardware') }
  }
  if (!rec) {
    const parts = []
    if (sniffers.length) parts.push(`${sniffers.length} Sniffer`)
    if (otherUsb.length) parts.push(`${otherUsb.length} USB`)
    return { active: sniffers.length > 0, label: parts.join(' + ') }
  }
  const name = rec.alias || rec.name || ''
  let label = `${rec.id}${name ? ' · ' + name : ''}`
  if (sniffers.length > 0 || otherUsb.length > 0) {
    const extra = [`${adapters.length} HCI`]
    if (sniffers.length) extra.push(`${sniffers.length} Sniffer`)
    if (otherUsb.length) extra.push(`${otherUsb.length} ${L('待刷', 'DFU')}`)
    label = `${rec.id} · ${extra.join(' + ')}`
  }
  return {
    active: Boolean(rec.powered) && !rec.busy_by,
    label,
  }
})

const targetPill = computed(() => {
  if (!store.target || !store.target.address) return { active: false, label: L('未设测试目标', 'No target') }
  const name = store.target.name ? ` · ${store.target.name}` : ''
  return { active: true, label: `${store.target.address}${name}` }
})

const targetRoute = computed(() => {
  if (!store.target || !store.target.address) return '/scan'
  return {
    path: store.target.transport === 'bredr' ? '/br' : '/ble',
    query: { target: store.target.address },
  }
})

function onClearTarget() {
  clearTarget()
  toast(L('已清除当前测试目标', 'Cleared current test target'), 'info')
}

function onGlobalKeydown(e) {
  if (e.key === 'Escape' && store.mobileMenuOpen) {
    store.mobileMenuOpen = false
  }
}

onMounted(() => {
  startStorePolling()
  document.addEventListener('keydown', onGlobalKeydown)
})
onUnmounted(() => {
  stopStorePolling()
  document.removeEventListener('keydown', onGlobalKeydown)
})

watch(
  () => route.fullPath,
  () => {
    store.mobileMenuOpen = false
  },
)
</script>

<template>
  <div class="shell" :class="{ 'sidebar-collapsed': store.sidebarCollapsed }">
    <a class="skip-link" href="#main-content">{{ L('跳到主要内容', 'Skip to main content') }}</a>
    <Transition name="fade">
      <div v-if="store.mobileMenuOpen" class="sidebar-backdrop" @click="store.mobileMenuOpen = false"></div>
    </Transition>

    <aside class="sidebar" :class="{ open: store.mobileMenuOpen }" aria-label="Primary navigation">
      <router-link class="brand" to="/" :aria-label="L('Bluetooth Test Tool 首页', 'Bluetooth Test Tool home')">
        <span class="brand-mark"><AppIcon name="bluetooth" :size="24" /></span>
        <span class="brand-text">
          <strong>Bluetooth Test Tool</strong>
          <small>{{ L('蓝牙安全测试平台', 'Bluetooth Security Lab') }}</small>
        </span>
      </router-link>

      <nav class="nav">
        <template v-for="group in navGroups" :key="group.key">
          <p class="nav-group-label">{{ tr(group.label) }}</p>
          <router-link
            v-for="item in group.items"
            :key="item.name"
            :to="item.path"
            class="nav-link"
            active-class="active"
            :aria-current="route.name === item.name ? 'page' : undefined"
            :title="tr(item.meta.title)"
            @click="store.mobileMenuOpen = false"
          >
            <AppIcon class="nav-icon" :name="item.meta.icon" :size="18" />
            <span class="nav-label">{{ tr(item.meta.title) }}</span>
            <span
              v-if="item.name === 'jobs' && store.runningJobs.length"
              class="nav-count"
              :title="L('运行中的任务数', 'Running jobs')"
            >{{ store.runningJobs.length }}</span>
            <span
              v-else-if="item.name === 'capture' && store.snifferRunning"
              class="nav-live-badge"
              :title="L('空口抓包运行中', 'OTA capture running')"
            >OTA</span>
            <span
              v-else-if="item.name === 'fixture' && store.fixtureRunning"
              class="nav-live-badge is-fixture"
              :title="L('BLE Fixture 运行中', 'BLE Fixture running')"
            >ON</span>
            <span
              v-else-if="item.name === 'br' && store.target && store.target.address"
              class="nav-live-dot"
              :title="L('已设置测试目标', 'Test target set')"
            ></span>
            <span
              v-else-if="item.name === 'ble' && store.target && store.target.address"
              class="nav-live-dot"
              :title="L('已设置测试目标', 'Test target set')"
            ></span>
          </router-link>
        </template>
      </nav>

      <div class="sidebar-foot">
        <div class="connection-state" :class="store.connState" role="status">
          <span class="state-dot" :class="{ pulsing: store.connState === 'online' }" aria-hidden="true"></span>
          <span class="connection-label">
            <span v-if="store.connState === 'online'">{{ L('后端服务在线', 'Backend online') }}</span>
            <span v-else-if="store.connState === 'offline'">{{ L('后端服务离线', 'Backend offline') }}</span>
            <span v-else>{{ L('正在连接', 'Connecting') }}</span>
          </span>
        </div>
        <p>v{{ store.version || '1.0.0' }} · {{ L('无状态容器控制台', 'Stateless container console') }}</p>
      </div>
    </aside>

    <div class="workspace">
      <header class="topbar">
        <div class="topbar-leading">
          <button
            class="icon-button desktop-only"
            type="button"
            :aria-label="store.sidebarCollapsed ? L('展开侧边栏', 'Expand sidebar') : L('收起侧边栏', 'Collapse sidebar')"
            :title="store.sidebarCollapsed ? L('展开侧边栏', 'Expand sidebar') : L('收起侧边栏', 'Collapse sidebar')"
            :aria-pressed="store.sidebarCollapsed"
            @click="toggleSidebar"
          >
            <AppIcon name="panel" :size="18" />
          </button>
          <button
            class="icon-button mobile-only"
            type="button"
            :aria-label="L('打开导航', 'Open navigation')"
            :aria-expanded="store.mobileMenuOpen"
            @click="store.mobileMenuOpen = !store.mobileMenuOpen"
          >
            <AppIcon name="menu" :size="18" />
          </button>
          <div class="crumb">
            <span class="crumb-root">{{ L('控制台', 'Console') }}</span>
            <AppIcon class="crumb-sep" name="chevron-right" :size="12" />
            <strong>{{ pageTitle }}</strong>
          </div>
        </div>

        <div class="topbar-actions">
          <div class="live-pills">
            <router-link
              class="live-pill"
              :class="{ active: adapterPill.active }"
              to="/system"
              :title="L('蓝牙适配器', 'Bluetooth adapter') + ' · ' + adapterPill.label"
            >
              <span class="live-dot" :class="{ pulsing: adapterPill.active }"></span>
              <AppIcon name="bluetooth" :size="14" />
              <span class="live-pill-label">{{ adapterPill.label }}</span>
            </router-link>
            <router-link
              class="live-pill"
              :class="{ active: store.runningJobs.length > 0 }"
              to="/jobs"
              :title="L('任务中心', 'Job center')"
            >
              <span class="live-dot" :class="{ pulsing: store.runningJobs.length > 0 }"></span>
              <AppIcon name="jobs" :size="14" />
              <span class="live-pill-label">{{ store.runningJobs.length }} {{ L('任务运行中', 'running') }}</span>
            </router-link>
            <router-link
              v-if="store.snifferRunning"
              class="live-pill active is-sniffer"
              :to="{ path: '/capture', query: { tab: 'ota' } }"
              :title="L('空口抓包运行中，点击查看实时报文', 'OTA capture running, click to open live feed')"
            >
              <span class="live-dot pulsing"></span>
              <AppIcon name="radio" :size="14" />
              <span class="live-pill-label">OTA · {{ store.snifferPackets }}</span>
            </router-link>
            <router-link
              v-if="store.fixtureRunning"
              class="live-pill active is-fixture"
              to="/fixture"
              :title="L('BLE Fixture 运行中，点击管理', 'BLE Fixture running, click to manage')"
            >
              <span class="live-dot pulsing"></span>
              <AppIcon name="gatt" :size="14" />
              <span class="live-pill-label">Fixture · {{ store.fixtureAdapter || 'ON' }}</span>
            </router-link>
            <div class="live-pill-group">
              <router-link
                class="live-pill"
                :class="{ active: targetPill.active, 'has-clear': targetPill.active }"
                :to="targetRoute"
                :title="targetPill.active
                  ? (L('点击前往测试当前目标 · ', 'Open test page for target · ') + targetPill.label)
                  : L('未设测试目标，点击前往扫描', 'No test target, click to scan')"
              >
                <span class="live-dot" :class="{ pulsing: targetPill.active }"></span>
                <AppIcon name="target" :size="14" />
                <span class="live-pill-label">{{ targetPill.label }}</span>
              </router-link>
              <button
                v-if="targetPill.active"
                class="live-pill-clear"
                type="button"
                :aria-label="L('清除当前测试目标', 'Clear current target')"
                :title="L('清除当前测试目标', 'Clear current target')"
                @click.stop.prevent="onClearTarget"
              >
                <AppIcon name="close" :size="12" />
              </button>
            </div>
          </div>
          <button
            class="icon-button palette-trigger"
            type="button"
            :aria-label="L('打开命令面板 (Ctrl+K)', 'Open command palette (Ctrl+K)')"
            :title="L('命令面板 (Ctrl+K)', 'Command palette (Ctrl+K)')"
            @click="paletteOpen = true"
          >
            <AppIcon name="search" :size="17" />
          </button>
          <button
            class="text-button compact"
            type="button"
            :aria-label="L('切换语言', 'Switch language')"
            :title="L('切换语言', 'Switch language')"
            @click="toggleLocale"
          >
            <AppIcon name="globe" :size="15" />
            <span>{{ locale === 'zh' ? 'EN' : '中文' }}</span>
          </button>
          <button
            class="icon-button"
            type="button"
            :aria-label="L('切换主题', 'Toggle theme')"
            :title="L('切换主题', 'Toggle theme')"
            @click="toggleTheme"
          >
            <AppIcon :name="theme === 'light' ? 'moon' : 'sun'" :size="18" />
          </button>
        </div>
      </header>

      <main class="main" id="main-content" tabindex="-1">
        <router-view />
      </main>
    </div>

    <CommandPalette v-model:open="paletteOpen" />

    <div class="toast-region" aria-live="polite" aria-atomic="false">
      <div
        v-for="item in toasts"
        :key="item.id"
        class="toast"
        :class="item.type"
        :role="item.type === 'error' ? 'alert' : 'status'"
        tabindex="0"
        :aria-label="item.message"
        @click="dismissToast(item.id)"
        @keydown.enter.prevent="dismissToast(item.id)"
        @keydown.space.prevent="dismissToast(item.id)"
        @keydown.esc.prevent="dismissToast(item.id)"
      >
        <AppIcon :name="item.type === 'error' ? 'alert' : item.type === 'info' ? 'info' : 'check'" :size="16" />
        <span class="toast-text">{{ item.message }}</span>
        <button
          class="toast-close"
          type="button"
          :aria-label="L('关闭通知', 'Dismiss notification')"
          @click.stop="dismissToast(item.id)"
        >
          <AppIcon name="close" :size="13" />
        </button>
      </div>
    </div>
  </div>
</template>
