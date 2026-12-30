<script setup>
import { computed, onMounted, ref } from 'vue'
import { api } from '../api.js'
import { L } from '../i18n.js'
import { toast, toastError } from '../toast.js'
import { store, updateAdapterPolicy } from '../store.js'
import { transportModeLabel, detectedRoleLabel } from '../format.js'
import AppIcon from '../components/AppIcon.vue'

const data = ref(null)
const loading = ref(true)
const policyBusy = ref(false)
const error = ref('')

const adapters = computed(() => (store.adapters && store.adapters.length ? store.adapters : (data.value && Array.isArray(data.value.adapters) ? data.value.adapters : [])))
const internalEnabled = computed(() => adapters.value.some((a) => a && a.location === 'internal'))
const sniffers = computed(() => (store.sniffers && store.sniffers.length ? store.sniffers : (data.value && Array.isArray(data.value.sniffers) ? data.value.sniffers : [])))
const otherUsb = computed(() => (store.otherUsb && store.otherUsb.length ? store.otherUsb : (data.value && Array.isArray(data.value.other_usb) ? data.value.other_usb : [])))
const ignoredInternal = computed(() => (store.ignoredInternal ? store.ignoredInternal : (data.value && Array.isArray(data.value.ignored_internal) ? data.value.ignored_internal : [])))

async function toggleExternalOnly(externalOnly) {
  policyBusy.value = true
  try {
    await updateAdapterPolicy({ external_only: externalOnly })
    await load()
    toast(externalOnly
      ? L('已切换为仅外置 USB 模式', 'Switched to external USB-only mode')
      : L('已启用宿主机内置蓝牙控制器', 'Enabled host onboard Bluetooth controller(s)'))
  } catch (err) {
    toastError(err)
  } finally {
    policyBusy.value = false
  }
}
const recommended = computed(() => store.recommendedAdapter || (data.value && data.value.recommended_adapter) || '')
const tools = computed(() => (data.value && Array.isArray(data.value.tools) ? data.value.tools : []))
const missingRequired = computed(() => tools.value.filter((t) => t && t.required && !t.available))
const helper = computed(() => (data.value && data.value.helper) || { available: false, path: '', version: '', error: '' })
const routesInfo = computed(() => (data.value && data.value.routes) || {})
const availableTools = computed(() => tools.value.filter((t) => t && t.available).length)

async function load() {
  loading.value = true
  error.value = ''
  try {
    data.value = await api.system()
  } catch (err) {
    error.value = err.message || String(err)
    toastError(err)
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>

<template>
  <section>
    <header class="page-header">
      <div>
        <p class="eyebrow">{{ L('运行环境与工具链', 'Runtime &amp; Toolchain') }}</p>
        <h1>{{ L('系统与工具链', 'System &amp; Toolchain') }}</h1>
        <p>{{ L('容器运行环境、蓝牙适配器能力、辅助程序与外部工具版本一览。后端通过宿主 D-Bus / BlueZ 与容器内辅助程序直接操作蓝牙适配器，无需外部 docker exec。', 'Container runtime, Bluetooth adapter capabilities, helper and external tool versions. The backend talks to BlueZ over the host D-Bus and the in-container helper directly, without external docker exec.') }}</p>
      </div>
      <div class="page-actions">
        <button class="button primary" type="button" :disabled="loading" @click="load">
          <AppIcon :name="loading ? 'spinner' : 'refresh'" :size="15" />
          {{ loading ? L('加载中...', 'Loading...') : L('刷新', 'Refresh') }}
        </button>
      </div>
    </header>

    <div v-if="error" class="error-panel mb">
      <strong>{{ L('加载失败', 'Load failed') }}</strong>
      <p>{{ error }}</p>
      <button class="button secondary small" type="button" @click="load">{{ L('重试', 'Retry') }}</button>
    </div>

    <template v-if="loading && !data">
      <div class="card card-pad mb">
        <div class="skeleton skeleton-line tiny"></div>
        <div class="summary-list four mt-sm">
          <div v-for="n in 8" :key="n" class="summary-item">
            <div class="skeleton skeleton-line tiny"></div>
            <div class="skeleton skeleton-line short"></div>
          </div>
        </div>
      </div>
      <div class="card card-pad mb">
        <div class="skeleton skeleton-line short"></div>
        <div class="skeleton skeleton-line"></div>
        <div class="skeleton skeleton-line"></div>
        <div class="skeleton skeleton-line short"></div>
      </div>
      <div class="grid equal mb">
        <div class="card card-pad">
          <div class="skeleton skeleton-line short"></div>
          <div class="skeleton skeleton-line"></div>
          <div class="skeleton skeleton-line"></div>
        </div>
        <div class="card card-pad">
          <div class="skeleton skeleton-line short"></div>
          <div class="skeleton skeleton-line"></div>
          <div class="skeleton skeleton-line"></div>
        </div>
      </div>
    </template>

    <template v-else-if="data">
      <div class="card card-pad mb">
        <div class="card-head">
          <div>
            <h2>{{ L('运行环境', 'Runtime environment') }}</h2>
            <p>Bluetooth Test Tool v{{ data.version }}</p>
          </div>
          <span class="badge info">{{ L('容器控制台', 'Container console') }}</span>
        </div>
        <dl class="summary-list four">
          <div class="summary-item"><dt>{{ L('主机名', 'Hostname') }}</dt><dd class="mono">{{ data.hostname || '—' }}</dd></div>
          <div class="summary-item"><dt>{{ L('操作系统', 'OS') }}</dt><dd>{{ data.os || '—' }}</dd></div>
          <div class="summary-item"><dt>{{ L('内核', 'Kernel') }}</dt><dd class="mono">{{ data.kernel || '—' }}</dd></div>
          <div class="summary-item"><dt>{{ L('架构', 'Arch') }}</dt><dd>{{ data.arch || '—' }}</dd></div>
          <div class="summary-item"><dt>UID</dt><dd class="mono">{{ data.uid != null ? data.uid : '—' }}</dd></div>
          <div class="summary-item"><dt>{{ L('平台版本', 'Platform version') }}</dt><dd class="mono">v{{ data.version || '—' }}</dd></div>
          <div class="summary-item"><dt>{{ L('工具链可用', 'Tools available') }}</dt><dd>{{ availableTools }} / {{ tools.length }}</dd></div>
          <div class="summary-item"><dt>{{ L('推荐适配器', 'Recommended adapter') }}</dt><dd class="mono">{{ recommended || '—' }}</dd></div>
        </dl>
      </div>

      <div v-if="missingRequired.length" class="notice warning mb">
        <span class="notice-mark"><AppIcon name="alert" :size="14" /></span>
        <div>
          <strong>{{ L('必需工具缺失', 'Required tools missing') }}</strong>
          <p>{{ missingRequired.map((t) => t.name).join(' · ') }} — {{ L('请检查容器镜像与辅助程序安装。', 'Check the container image and helper installation.') }}</p>
        </div>
      </div>

      <div v-if="data.adapter_error || store.adapterError" class="notice warning mb">
        <span class="notice-mark"><AppIcon name="alert" :size="14" /></span>
        <div>
          <strong>{{ L('适配器探测异常', 'Adapter probe error') }}</strong>
          <p class="mono small mono-wrap">{{ data.adapter_error || store.adapterError }}</p>
        </div>
      </div>

      <div v-if="ignoredInternal.length || internalEnabled" class="notice info mb">
        <span class="notice-mark"><AppIcon name="info" :size="14" /></span>
        <div class="grow">
          <strong>{{ store.externalOnly ? L('仅外置 USB Dongle 模式', 'External USB-only mode') : L('已启用宿主机内置蓝牙（外置卡优先）', 'Onboard Bluetooth enabled (external preferred)') }}</strong>
          <p v-if="ignoredInternal.length">{{ L(`已自动忽略 ${ignoredInternal.length} 个主机内置/板载蓝牙控制器：`, `Ignored ${ignoredInternal.length} onboard controller(s): `) }}<span class="mono">{{ ignoredInternal.map((a) => `${a.id}${a.usb ? ` (${a.usb.vid}:${a.usb.pid})` : ''}${a.firmware_zh ? ` · ${L(a.firmware_zh, a.firmware_en || a.firmware_zh)}` : ''}`).join('；') }}</span></p>
          <p v-else>{{ L('当前允许在测试时灵活选用宿主机内置蓝牙控制器；若同时接入外置 USB Dongle，系统仍优先推荐外置卡。', 'Host onboard Bluetooth is selectable alongside external USB dongles (external dongles remain recommended first).') }}</p>
        </div>
        <button v-if="store.externalOnly && ignoredInternal.length" class="button primary small" type="button" :disabled="policyBusy" @click="toggleExternalOnly(false)">
          {{ policyBusy ? L('启用中...', 'Enabling...') : L('一键启用内置蓝牙', 'Enable onboard BT') }}
        </button>
        <button v-else class="button secondary small" type="button" :disabled="policyBusy" @click="toggleExternalOnly(true)">
          {{ policyBusy ? L('切换中...', 'Switching...') : L('仅用外置 USB 模式', 'External USB only') }}
        </button>
      </div>

      <div class="grid equal mb">
        <div class="card card-pad">
          <div class="card-head">
            <div>
              <h2>{{ L('抓包能力', 'Capture capability') }}</h2>
              <p>{{ L('HCI snoop 抓包是否可用于测试取证', 'Whether HCI snoop capture is available for evidence') }}</p>
            </div>
            <span class="badge" :class="data.capture_available ? 'success' : 'danger'">
              {{ data.capture_available ? L('可用', 'Available') : L('不可用', 'Unavailable') }}
            </span>
          </div>
          <dl class="summary-list">
            <div class="summary-item">
              <dt>{{ L('状态', 'State') }}</dt>
              <dd>{{ data.capture_available ? L('测试任务可自动生成 .btsnoop', 'Test jobs can generate .btsnoop captures') : L('抓包不可用，测试仍会运行但无 HCI 证据', 'Capture unavailable; tests still run without HCI evidence') }}</dd>
            </div>
            <div v-if="data.capture_error" class="summary-item">
              <dt>{{ L('错误信息', 'Error') }}</dt>
              <dd class="mono small mono-wrap">{{ data.capture_error }}</dd>
            </div>
          </dl>
        </div>

        <div class="card card-pad">
          <div class="card-head">
            <div>
              <h2>{{ L('Python 辅助程序', 'Python helper') }}</h2>
              <p>{{ L('负责 BLE / BR/EDR 连接、GATT 与 SDP 操作', 'Handles BLE / BR/EDR connections, GATT and SDP operations') }}</p>
            </div>
            <span class="badge" :class="helper.available ? 'success' : 'danger'">
              {{ helper.available ? L('可用', 'Available') : L('不可用', 'Unavailable') }}
            </span>
          </div>
          <dl class="summary-list">
            <div class="summary-item"><dt>{{ L('状态', 'State') }}</dt><dd>{{ helper.available ? L('辅助程序可正常调用', 'Helper is callable') : L('辅助程序不可用，BLE/BR 测试会失败', 'Helper unavailable; BLE/BR tests will fail') }}</dd></div>
            <div class="summary-item"><dt>{{ L('版本', 'Version') }}</dt><dd class="mono">{{ helper.version || '—' }}</dd></div>
            <div class="summary-item"><dt>{{ L('路径', 'Path') }}</dt><dd class="mono small mono-wrap">{{ helper.path || '—' }}</dd></div>
            <div v-if="helper.error" class="summary-item"><dt>{{ L('错误信息', 'Error') }}</dt><dd class="mono small mono-wrap">{{ helper.error }}</dd></div>
          </dl>
        </div>
      </div>

      <div class="card card-pad mb">
        <div class="card-head">
          <div>
            <h2>{{ L('蓝牙适配器与能力', 'Bluetooth adapters &amp; capabilities') }}</h2>
            <p>{{ L('来自 BlueZ / D-Bus 的适配器信息，每 3 秒刷新', 'Adapter details from BlueZ / D-Bus, refreshed every 3 seconds') }}</p>
          </div>
          <span class="badge" :class="adapters.length ? 'success' : 'warning'">{{ adapters.length }} {{ L('个适配器', 'adapters') }}</span>
        </div>
        <div v-if="adapters.length" class="table-wrap">
          <table class="iface-table">
            <thead>
              <tr>
                <th>{{ L('适配器', 'Adapter') }}</th>
                <th>{{ L('地址', 'Address') }}</th>
                <th>{{ L('版本 / 厂商', 'Version / Manufacturer') }}</th>
                <th>USB</th>
                <th>{{ L('驱动', 'Driver') }}</th>
                <th>{{ L('识别固件 / 用途', 'Firmware / Purpose') }}</th>
                <th>{{ L('能力', 'Capabilities') }}</th>
                <th>{{ L('状态', 'State') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="a in adapters" :key="a.id">
                <td>
                  <span class="table-primary mono">{{ a.id }}</span>
                  <span class="table-secondary">{{ a.alias || a.name || '—' }}</span>
                </td>
                <td class="mono small">{{ a.address || '—' }}</td>
                <td>
                  <span class="table-primary small">{{ a.version_name || a.version || '—' }}</span>
                  <span class="table-secondary">{{ a.manufacturer_name || a.manufacturer || '—' }}</span>
                </td>
                <td class="mono small">{{ a.usb ? `${a.usb.vid}:${a.usb.pid}` : '—' }}<span v-if="a.usb && a.usb.product" class="table-secondary"> {{ a.usb.product }}</span></td>
                <td class="mono small">{{ a.driver || '—' }}</td>
                <td class="small hw-col-wrap">
                  <span class="table-primary">{{ L(a.firmware_zh || '—', a.firmware_en || '—') }}</span>
                  <span class="table-secondary">{{ L(a.purpose_zh || '', a.purpose_en || '') }}</span>
                </td>
                <td>
                  <div class="flag-row">
                    <span v-if="a.powered" class="badge success">{{ L('已上电', 'Powered') }}</span>
                    <span v-else class="badge danger">{{ L('未上电', 'Off') }}</span>
                    <span v-if="a.location === 'internal'" class="badge warning">{{ L('宿主机内置', 'Onboard') }}</span>
                    <span v-else-if="a.location === 'external'" class="badge success">{{ L('外置 USB', 'External USB') }}</span>
                    <span v-if="a.transport_mode" class="badge" :class="a.transport_mode === 'dual' ? 'info' : 'neutral'">{{ transportModeLabel(a.transport_mode) }}</span>
                    <span v-if="a.detected_role" class="chip">{{ detectedRoleLabel(a.detected_role) }}</span>
                    <span v-if="a.discoverable" class="badge info">{{ L('可被发现', 'Discoverable') }}</span>
                    <span v-if="a.pairable" class="badge info">{{ L('可配对', 'Pairable') }}</span>
                    <span v-if="a.discovering" class="badge warning">{{ L('发现中', 'Discovering') }}</span>
                    <span v-for="role in a.roles || []" :key="role" class="chip">{{ role }}</span>
                  </div>
                </td>
                <td>
                  <span v-if="a.recommended || a.id === recommended" class="badge info">{{ L('推荐', 'Recommended') }}</span>
                  <span v-if="a.busy_by" class="badge warning">{{ L('占用中', 'Busy') }}: {{ a.busy_by.kind || a.busy_by.title || a.busy_by.job_id }}</span>
                  <span v-if="!a.recommended && a.id !== recommended && !a.busy_by" class="muted small">—</span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-else class="empty">{{ L('未检测到蓝牙适配器', 'No Bluetooth adapter detected') }}</div>
      </div>

      <div class="card card-pad mb">
        <div class="card-head">
          <div>
            <h2>{{ L('独立空口 Sniffer（旁路抓包硬件）', 'Standalone OTA Sniffer (side-channel capture hardware)') }}</h2>
            <p>{{ L('独立空口嗅探器通过 USB 串口供 Wireshark/tshark 旁路抓包，不作为 hciN 蓝牙适配器接入测试。', 'Standalone OTA sniffers attach over USB serial for Wireshark/tshark side-channel capture and never appear as hciN test adapters.') }}</p>
          </div>
          <span class="badge" :class="sniffers.length ? 'success' : 'neutral'">{{ sniffers.length }} {{ L('个 Sniffer', 'sniffers') }}</span>
        </div>
        <div v-if="sniffers.length" class="table-wrap">
          <table>
            <thead>
              <tr>
                <th>{{ L('名称', 'Name') }}</th>
                <th>VID:PID</th>
                <th>{{ L('串口', 'Serial ports') }} <span class="mono">/dev/ttyACM*</span></th>
                <th>{{ L('序列号', 'Serial') }}</th>
                <th>{{ L('识别固件 / 用途说明', 'Firmware / Purpose') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="(s, i) in sniffers" :key="s.serial || s.kind || i">
                <td>
                  <span class="table-primary">{{ s.name || s.product || s.kind || '—' }}</span>
                  <span v-if="s.product && s.product !== s.name" class="table-secondary">{{ s.product }}</span>
                </td>
                <td class="mono small">{{ s.vid && s.pid ? `${s.vid}:${s.pid}` : '—' }}</td>
                <td class="mono small">{{ s.ports && s.ports.length ? s.ports.join(', ') : '—' }}</td>
                <td class="mono small">{{ s.serial || '—' }}</td>
                <td class="small muted">
                  <span class="table-primary">{{ L(s.firmware_zh || s.note_zh || '', s.firmware_en || s.note_en || '') || '—' }}</span>
                  <span class="table-secondary">{{ L(s.purpose_zh || s.note_zh || '', s.purpose_en || s.note_en || '') }}</span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-else class="empty">
          {{ L('未检测到独立空口 Sniffer。nRF52840 Sniffer（1915:522a）等独立 OTA 嗅探器会显示在这里，而不会出现在上方 hciN 适配器列表中。', 'No standalone OTA sniffer detected. OTA sniffers such as the nRF52840 Sniffer (1915:522a) appear here, not in the hciN adapter list above.') }}
        </div>
      </div>

      <div v-if="otherUsb.length" class="card card-pad mb">
        <div class="card-head">
          <div>
            <h2>{{ L('其他非 HCI 蓝牙 USB 设备（需刷固件）', 'Other non-HCI Bluetooth USB devices (needs firmware)') }}</h2>
            <p>{{ L('以下设备已接入 USB，但处于 DFU 引导或私有串口固件模式，无法被 BlueZ 识别为 hciN。', 'Attached USB devices currently in DFU bootloader or proprietary serial mode, not exposed as hciN by BlueZ.') }}</p>
          </div>
          <span class="badge warning">{{ otherUsb.length }}</span>
        </div>
        <div class="table-wrap">
          <table>
            <thead>
              <tr>
                <th>{{ L('名称', 'Name') }}</th>
                <th>VID:PID</th>
                <th>{{ L('串口', 'Serial ports') }}</th>
                <th>{{ L('识别固件 / 处置建议', 'Firmware / Guidance') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="(u, i) in otherUsb" :key="u.serial || u.vid + ':' + u.pid || i">
                <td><span class="table-primary">{{ u.name }}</span></td>
                <td class="mono small">{{ u.vid }}:{{ u.pid }}</td>
                <td class="mono small">{{ u.ports && u.ports.length ? u.ports.join(', ') : '—' }}</td>
                <td class="small">
                  <span class="table-primary">{{ L(u.firmware_zh, u.firmware_en) }}</span>
                  <span class="table-secondary">{{ L(u.usage_hint_zh, u.usage_hint_en) }}</span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <div class="card card-pad mb">
        <div class="card-head">
          <div>
            <h2>{{ L('工具链', 'Toolchain') }}</h2>
            <p>{{ L('后端直接调用的外部工具与辅助程序', 'External tools and helpers invoked directly by the backend') }}</p>
          </div>
        </div>
        <div v-if="tools.length" class="table-wrap">
          <table class="tools-table">
            <thead>
              <tr>
                <th>{{ L('工具', 'Tool') }}</th>
                <th>{{ L('状态', 'Status') }}</th>
                <th>{{ L('版本', 'Version') }}</th>
                <th>{{ L('路径', 'Path') }}</th>
                <th>{{ L('必需', 'Required') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="tool in tools" :key="tool.name">
                <td><span class="table-primary mono">{{ tool.name }}</span></td>
                <td><span class="badge" :class="tool.available ? 'success' : 'danger'">{{ tool.available ? L('可用', 'available') : L('缺失', 'missing') }}</span></td>
                <td class="mono small">{{ tool.version || '—' }}</td>
                <td class="mono small">{{ tool.path || '—' }}</td>
                <td>
                  <span class="badge" :class="tool.required ? 'info' : 'neutral'">{{ tool.required ? L('必需', 'required') : L('可选', 'optional') }}</span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-else class="empty">{{ L('未返回工具链信息', 'No toolchain information') }}</div>
      </div>

      <div class="card card-pad">
        <div class="card-head">
          <div>
            <h2>{{ L('存储与路由', 'Storage &amp; routes') }}</h2>
            <p>{{ L('服务端数据目录、证据目录与抓包目录', 'Server data, evidence and capture directories') }}</p>
          </div>
          <span class="badge">{{ L('服务端路径', 'Server paths') }}</span>
        </div>
        <dl class="summary-list three">
          <div class="summary-item"><dt>{{ L('数据目录', 'Data dir') }}</dt><dd class="mono small mono-wrap">{{ routesInfo.data_dir || '—' }}</dd></div>
          <div class="summary-item"><dt>{{ L('证据目录', 'Evidence dir') }}</dt><dd class="mono small mono-wrap">{{ routesInfo.evidence_dir || '—' }}</dd></div>
          <div class="summary-item"><dt>{{ L('抓包目录', 'Captures dir') }}</dt><dd class="mono small mono-wrap">{{ routesInfo.captures_dir || '—' }}</dd></div>
        </dl>
      </div>
    </template>
  </section>
</template>
