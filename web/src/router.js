import { watch } from 'vue'
import { createRouter, createWebHistory } from 'vue-router'
import { locale, tr } from './i18n.js'
import OverviewView from './views/OverviewView.vue'
import WorkflowView from './views/WorkflowView.vue'
import ScanView from './views/ScanView.vue'
import BrView from './views/BrView.vue'
import BleView from './views/BleView.vue'
import FixtureView from './views/FixtureView.vue'
import CaptureView from './views/CaptureView.vue'
import RunsView from './views/RunsView.vue'
import JobsView from './views/JobsView.vue'
import SystemView from './views/SystemView.vue'
import HardwareView from './views/HardwareView.vue'

export const routes = [
  {
    path: '/', name: 'overview', component: OverviewView,
    meta: {
      title: ['总览', 'Overview'], group: ['总览', 'Overview'], nav: true,
      icon: 'overview',
    },
  },
  {
    path: '/workflow', name: 'workflow', component: WorkflowView,
    meta: {
      title: ['测试流程', 'Test Workflow'], group: ['总览', 'Overview'], nav: true,
      icon: 'activity',
    },
  },
  {
    path: '/scan', name: 'scan', component: ScanView,
    meta: {
      title: ['扫描与识别', 'Scan & Inspect'], group: ['测试', 'Testing'], nav: true,
      icon: 'scan',
    },
  },
  {
    path: '/br', name: 'br', component: BrView,
    meta: {
      title: ['BR/EDR 经典蓝牙测试', 'BR/EDR Classic Tests'], group: ['测试', 'Testing'], nav: true,
      icon: 'br',
    },
  },
  {
    path: '/ble', name: 'ble', component: BleView,
    meta: {
      title: ['BLE 低功耗蓝牙测试', 'BLE Tests'], group: ['测试', 'Testing'], nav: true,
      icon: 'ble',
    },
  },
  {
    path: '/fixture', name: 'fixture', component: FixtureView,
    meta: {
      title: ['BLE Fixture 模式', 'BLE Fixture Mode'], group: ['测试', 'Testing'], nav: true,
      icon: 'gatt',
    },
  },
  {
    path: '/capture', name: 'capture', component: CaptureView,
    meta: {
      title: ['BTSnoop 抓包分析', 'BTSnoop Capture Analysis'], group: ['测试', 'Testing'], nav: true,
      icon: 'capture',
    },
  },
  {
    path: '/runs', name: 'runs', component: RunsView,
    meta: {
      title: ['证据与运行记录', 'Runs & Evidence'], group: ['证据', 'Evidence'], nav: true,
      icon: 'shield',
    },
  },
  {
    path: '/jobs', name: 'jobs', component: JobsView,
    meta: {
      title: ['任务中心', 'Job Center'], group: ['证据', 'Evidence'], nav: true,
      icon: 'jobs',
    },
  },
  {
    path: '/system', name: 'system', component: SystemView,
    meta: {
      title: ['系统与工具链', 'System & Toolchain'], group: ['系统', 'System'], nav: true,
      icon: 'system',
    },
  },
  {
    path: '/hardware', name: 'hardware', component: HardwareView,
    meta: {
      title: ['硬件与适配器指南', 'Hardware & Adapter Guide'], group: ['系统', 'System'], nav: true,
      icon: 'hardware',
    },
  },
  { path: '/:pathMatch(.*)*', redirect: '/' },
]

const router = createRouter({
  history: createWebHistory(),
  routes,
  scrollBehavior() {
    return { top: 0 }
  },
})

function applyDocumentTitle(route) {
  if (typeof document === 'undefined') return
  const title = route && route.meta && route.meta.title
  document.title = title ? `${tr(title)} · Bluetooth Test Tool` : 'Bluetooth Test Tool'
}

router.afterEach((to) => {
  applyDocumentTitle(to)
})

watch(locale, () => {
  applyDocumentTitle(router.currentRoute.value)
})

export default router
