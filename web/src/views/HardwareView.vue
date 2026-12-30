<script setup>
import { computed, ref } from 'vue'
import { L } from '../i18n.js'
import { toast, toastError } from '../toast.js'
import { store, updateAdapterPolicy } from '../store.js'
import { transportModeLabel, detectedRoleLabel } from '../format.js'
import AppIcon from '../components/AppIcon.vue'

const caps = computed(() => store.capabilities)
const policyBusy = ref(false)
const internalEnabled = computed(() => (store.adapters || []).some((a) => a && a.location === 'internal'))
const totalExternal = computed(() => (store.adapters || []).length + (store.sniffers || []).length + (store.otherUsb || []).length)

async function toggleExternalOnly(externalOnly) {
  policyBusy.value = true
  try {
    await updateAdapterPolicy({ external_only: externalOnly })
    toast(externalOnly
      ? L('已切换为仅外置 USB 模式', 'Switched to external USB-only mode')
      : L('已启用宿主机内置蓝牙控制器', 'Enabled host onboard Bluetooth controller(s)'))
  } catch (err) {
    toastError(err)
  } finally {
    policyBusy.value = false
  }
}

const roles = [
  {
    name: 'CSR 4.0 USB',
    tag: ['经典蓝牙主力', 'BR/EDR workhorse'],
    icon: 'br',
    zh: '常见的 Cambridge Silicon Radio（CSR）方案 USB 蓝牙 4.0 适配器，接入宿主机后由 BlueZ 以 hci 设备管理。适合作为 BR/EDR 测试适配器：设备发现、SDP 识别、SDP 搜索负载、L2CAP 信道生命周期与 l2ping。',
    en: 'A common Cambridge Silicon Radio (CSR) USB Bluetooth 4.0 dongle managed by host BlueZ as an hci device. Best used as the BR/EDR test adapter: discovery, SDP inspection, SDP search load, L2CAP channel lifecycle and l2ping.',
    pointsZh: [
      'BR/EDR 场景：br-sdp、br-channel、l2ping 与 SDP 识别',
      'BLE 支持取决于固件与内核，属于尽力而为；BLE 测试优先使用蓝牙 5.0 双模适配器',
      '同一时间只承载一个测试任务，任务运行期间会显示“占用中”',
    ],
    pointsEn: [
      'BR/EDR scenarios: br-sdp, br-channel, l2ping and SDP inspection',
      'BLE support depends on firmware/kernel and is best-effort; prefer the Bluetooth 5.0 dual-mode dongle for BLE tests',
      'Runs one job at a time and shows “Busy” while a job is active',
    ],
  },
  {
    name: 'Bluetooth 5.0 USB',
    tag: ['双模主力（BR/EDR + BLE）', 'Dual-mode primary'],
    icon: 'ble',
    zh: '通用 USB 蓝牙 5.0 适配器，推荐作为双模测试主适配器：既可用于 BLE 扫描、GATT 识别、GATT 读取/写入/连接周期/审计，也可用于 BR/EDR 测试。实际支持的 BLE 5 特性（2M PHY、扩展广播等）由芯片与固件决定。',
    en: 'A generic USB Bluetooth 5.0 adapter, recommended as the primary dual-mode test adapter: use it for BLE discovery, GATT inspection, GATT read/write/connection-cycle/audit, as well as BR/EDR tests. Actual BLE 5 features (2M PHY, extended advertising, etc.) depend on chipset and firmware.',
    pointsZh: [
      '双模角色：BLE 与 BR/EDR 测试均推荐使用',
      '启动任务前确认适配器已上电且未被其他任务占用',
      '若同时接入 CSR 4.0，可让两块适配器分别承担不同测试以并行验证（每块适配器仍只运行一个任务）',
    ],
    pointsEn: [
      'Dual-mode role: recommended for both BLE and BR/EDR tests',
      'Confirm the adapter is powered and not busy before starting a job',
      'If a CSR 4.0 is also attached, split tests across both adapters (each adapter still runs one job at a time)',
    ],
  },
  {
    name: 'nRF52840 Dongle（Zephyr HCI）',
    tag: ['BLE 控制器 / 内置 Fixture 承载适配器', 'BLE controller / built-in fixture host'],
    icon: 'hardware',
    zh: '刷入 Zephyr hci_usb 固件后，nRF52840 会以 2fe3:000b 枚举为标准蓝牙 HCI 控制器，出现在 /adapters 与“系统与工具链”中；它只支持 BLE，可作为第二只 BLE 适配器承载“BLE Fixture 模式”的固定 GATT 外设，供主测适配器运行全部 BLE 正例。仍为 nRF52 Connectivity 串口固件时不会作为 hci 适配器出现。',
    en: 'With Zephyr hci_usb firmware, the nRF52840 enumerates as a standard Bluetooth HCI controller (2fe3:000b) in /adapters and System & Toolchain. It is BLE-only and works as the second BLE adapter hosting the fixed GATT peripheral in BLE Fixture Mode so the primary adapter can run all positive BLE tests. With nRF52 Connectivity serial firmware it does not appear as an hci adapter.',
    pointsZh: [
      '刷 Zephyr hci_usb 后可直接选择为 BLE 测试适配器或 Fixture 承载适配器；仍参与 hci 适配器独占租约',
      '在“BLE Fixture 模式”或测试流程中启动 Fixture 后，用另一只适配器连接其广播地址运行 ble-read/ble-write/ble-cycle/gatt-audit/ble-write-command',
      '也可改用参考外设固件作为外部 BLE 对端，或改用嗅探固件做独立空口抓包；专用 Fixture 固件暂未内置',
    ],
    pointsEn: [
      'With Zephyr hci_usb it can be selected as a BLE test adapter or fixture host and participates in the hci adapter lease',
      'Start the fixture in BLE Fixture Mode or the workflow, then use another adapter to run ble-read/ble-write/ble-cycle/gatt-audit/ble-write-command against its advertised address',
      'It can alternatively run reference-peripheral firmware as an external BLE peer or sniffer firmware for over-the-air capture; a dedicated fixture firmware is not bundled',
    ],
  },
]

const matrix = [
  {
    device: 'CSR 4.0 USB',
    roleZh: 'BR/EDR 测试适配器',
    roleEn: 'BR/EDR test adapter',
    useZh: 'BR/EDR 扫描、SDP 识别、br-sdp、br-channel、l2ping',
    useEn: 'BR/EDR discovery, SDP inspect, br-sdp, br-channel, l2ping',
    noteZh: 'BLE 场景可用但不保证稳定；以 /system 中显示的版本与能力为准。',
    noteEn: 'BLE scenarios may work but are not guaranteed; confirm version and capabilities in /system.',
  },
  {
    device: 'Bluetooth 5.0 USB',
    roleZh: '双模主适配器（推荐）',
    roleEn: 'Primary dual-mode adapter (recommended)',
    useZh: 'BLE 扫描 / GATT 识别 / ble-read / ble-write / ble-cycle / gatt-audit / ble-write-command，以及全部 BR/EDR 场景',
    useEn: 'BLE scan / GATT inspect / ble-read / ble-write / ble-cycle / gatt-audit / ble-write-command, plus all BR/EDR scenarios',
    noteZh: '需确认芯片在 Linux BlueZ 下被正确驱动；任务运行期间独占该适配器。',
    noteEn: 'Confirm the chipset is driven correctly by Linux BlueZ; the adapter is exclusive while a job runs.',
  },
  {
    device: 'nRF52840 Dongle（Zephyr HCI）',
    roleZh: 'BLE Fixture 承载适配器 / BLE 控制器',
    roleEn: 'BLE fixture host / BLE controller',
    useZh: '承载内置 BLE Fixture（GATT 服务 + 广播 + 写入统计），或作为第二只 BLE 测试适配器',
    useEn: 'Host the built-in BLE fixture (GATT service + advertising + write counters), or act as a second BLE test adapter',
    noteZh: '需为 Zephyr hci_usb 固件（2fe3:000b）；nRF52 Connectivity 串口固件不会作为 hci 适配器出现。',
    noteEn: 'Requires Zephyr hci_usb firmware (2fe3:000b); nRF52 Connectivity serial firmware does not appear as an hci adapter.',
  },
]

const kits = [
  {
    tier: 'L1',
    nameZh: '基础版 1 卡',
    nameEn: 'Basic · 1 dongle',
    hwZh: '1 × 外置 USB 双模蓝牙 5.x Dongle（如 V5.0 双模卡；新购推荐 Realtek RTL8761B/BW）',
    hwEn: '1 × external USB dual-mode Bluetooth 5.x dongle (e.g. V5.0; Realtek RTL8761B/BW recommended)',
    fwZh: '免刷（出厂标准 HCI 固件）',
    fwEn: 'No flashing (stock HCI firmware)',
    capZh: '测外部目标：扫描、SDP/GATT 识别、全部 BR/EDR + BLE 用例（串行）与 btmon HCI 抓包',
    capEn: 'External targets: scan, SDP/GATT inspection, all BR/EDR + BLE cases (serial) and btmon HCI capture',
  },
  {
    tier: 'L2',
    nameZh: '标准自闭环版 2 卡（主推）',
    nameEn: 'Standard loopback · 2 dongles (recommended)',
    hwZh: 'L1 + 1 × nRF52840 Dongle（如红色板子）',
    hwEn: 'L1 + 1 × nRF52840 dongle (e.g. red board)',
    fwZh: 'Zephyr hci_usb（枚举为 2fe3:000b 标准 hciN，纯 BLE）',
    fwEn: 'Zephyr hci_usb (enumerates as 2fe3:000b standard hciN, BLE-only)',
    capZh: '完整功能：双模卡主测，红色 nRF52840 专职承载内置 BLE Fixture，本机闭环执行 ble-write-command 等全部 BLE 用例',
    capEn: 'Full feature coverage: dual-mode dongle runs tests while the red nRF52840 hosts the built-in BLE fixture for local loopback (ble-write-command and all BLE cases)',
  },
  {
    tier: 'L3',
    nameZh: '专业空口抓包版 3 卡',
    nameEn: 'Pro OTA capture · 3 dongles',
    hwZh: 'L2 + 1 × 第 2 块 nRF52840 Dongle（如蓝色 PCA10059）',
    hwEn: 'L2 + 1 × second nRF52840 dongle (e.g. blue PCA10059)',
    fwZh: 'Nordic nRF Sniffer for Bluetooth LE',
    fwEn: 'Nordic nRF Sniffer for Bluetooth LE',
    capZh: 'L2 全部能力 + 独立空口 OTA 抓包（配合 Wireshark 分析重传、空口丢包、连接参数与加密流程；不作为 hciN 接入工具）',
    capEn: 'All L2 capabilities + standalone OTA capture (inspect retransmissions, air loss, connection parameters and pairing with Wireshark; not exposed as an hciN adapter)',
  },
  {
    tier: 'L3+',
    nameZh: '完整实验室四件套 4 卡',
    nameEn: 'Full lab quad · 4 dongles',
    hwZh: 'L3 + 1 × CSR 4.0 USB Dongle',
    hwEn: 'L3 + 1 × CSR 4.0 USB dongle',
    fwZh: '免刷（出厂标准 HCI 固件）',
    fwEn: 'No flashing (stock HCI firmware)',
    capZh: 'L3 全部能力 + 独立 BR/EDR 副卡（可与 5.x 双模卡并行跑 BR/EDR 任务、老芯片兼容性对比，或临时充当 BR/EDR 被测对端）',
    capEn: 'All L3 capabilities + dedicated BR/EDR secondary adapter (run BR/EDR jobs in parallel with the 5.x dual-mode dongle, compare legacy chipsets, or act as a temporary BR/EDR peer)',
  },
]
</script>

<template>
  <section>
    <header class="page-header">
      <div>
        <p class="eyebrow">{{ L('硬件与适配器指南', 'Hardware &amp; Adapter Guide') }}</p>
        <h1>{{ L('硬件与适配器指南', 'Hardware &amp; Adapter Guide') }}</h1>
        <p>{{ L('针对常见 USB 蓝牙硬件（CSR 4.0、通用蓝牙 5.0/5.3 双模、nRF52840 Zephyr HCI）说明自动检测角色、最少设备组合、适配器独占规则与宿主机 BlueZ / D-Bus 准备。最少组合：只测外部目标需 1 块双模适配器；若要运行内置 BLE Fixture 自环闭环，只需 2 块（1 块 BT 5.x 双模 + nRF52840 Zephyr HCI）。', 'Role guide for common USB Bluetooth hardware (CSR 4.0, generic BT 5.0/5.3 dual-mode, nRF52840 Zephyr HCI), minimum setups, adapter exclusivity and host BlueZ / D-Bus setup. Minimum setup: 1 dual-mode dongle for external targets; 2 controllers (1 BT 5.x dual-mode + nRF52840 Zephyr HCI) for built-in BLE fixture loopback.') }}</p>
      </div>
      <div class="page-actions">
        <router-link class="button secondary" to="/system">
          <AppIcon name="system" :size="15" />{{ L('查看系统状态', 'System status') }}
        </router-link>
        <router-link class="button primary" to="/scan">
          <AppIcon name="scan" :size="15" />{{ L('去扫描设备', 'Scan devices') }}
        </router-link>
      </div>
    </header>

    <div class="notice warning mb">
      <span class="notice-mark"><AppIcon name="alert" :size="14" /></span>
      <div>
        <strong>{{ L('仅限授权测试', 'Authorized testing only') }}</strong>
        <p>{{ L('所有主动测试（SDP 负载、L2CAP 信道生命周期、l2ping、GATT 读写/连接周期、Fixture 写入）仅可在你拥有或已获得明确书面授权的设备与射频环境中使用。', 'All active tests (SDP load, L2CAP lifecycle, l2ping, GATT read/write/connection cycle, fixture write) must only run against devices and RF environments you own or are explicitly authorized in writing to test.') }}</p>
      </div>
    </div>

    <div v-if="caps" class="card card-pad mb">
      <div class="card-head">
        <div>
          <h2>{{ L('当前主机实时检测结果', 'Live host hardware detection') }}</h2>
          <p>{{ L(caps.summary_zh || '', caps.summary_en || '') }}</p>
        </div>
        <div class="row gap-sm wrap">
          <span class="badge success">{{ totalExternal }} {{ L('个外接设备', 'external USB') }}</span>
          <span class="badge info mono">{{ caps.topology }}</span>
        </div>
      </div>
      <div v-if="(store.ignoredInternal && store.ignoredInternal.length) || internalEnabled" class="hw-policy-bar">
        <div class="hw-policy-info">
          <AppIcon name="info" :size="14" />
          <span v-if="store.externalOnly && store.ignoredInternal && store.ignoredInternal.length">
            {{ L(`已按「仅外置 USB 模式」隐藏主机内置控制器：`, `Hidden onboard controller(s): `) }}
            <span class="mono">{{ store.ignoredInternal.map((a) => `${a.id}${a.usb ? ` (${a.usb.vid}:${a.usb.pid})` : ''}`).join(', ') }}</span>
          </span>
          <span v-else>{{ L('已同时启用宿主机内置蓝牙（外置 USB Dongle 仍优先推荐）。', 'Onboard Bluetooth enabled alongside external USB dongles.') }}</span>
        </div>
        <button v-if="store.externalOnly && store.ignoredInternal && store.ignoredInternal.length" class="button primary tiny" type="button" :disabled="policyBusy" @click="toggleExternalOnly(false)">
          {{ policyBusy ? L('启用中...', 'Enabling...') : L('一键启用内置蓝牙', 'Enable onboard BT') }}
        </button>
        <button v-else class="button secondary tiny" type="button" :disabled="policyBusy" @click="toggleExternalOnly(true)">
          {{ policyBusy ? L('切换中...', 'Switching...') : L('仅用外置 USB 模式', 'External USB only') }}
        </button>
      </div>
      <div v-if="store.adapters.length" class="table-wrap">
        <table class="iface-table">
          <thead>
            <tr>
              <th>{{ L('适配器', 'Adapter') }}</th>
              <th>{{ L('来源', 'Source') }}</th>
              <th>{{ L('硬件类型', 'Transport') }}</th>
              <th>{{ L('自动分配角色', 'Detected role') }}</th>
              <th>{{ L('识别固件 / 用途', 'Firmware / Purpose') }}</th>
              <th>USB / {{ L('版本', 'Version') }}</th>
              <th>{{ L('状态', 'State') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="a in store.adapters" :key="a.id">
              <td class="mono">{{ a.id }} <span class="table-secondary">{{ a.address }}</span></td>
              <td><span class="badge" :class="a.location === 'internal' ? 'warning' : 'success'">{{ a.location === 'internal' ? L('宿主机内置', 'Onboard') : L('外置 USB', 'External USB') }}</span></td>
              <td><span class="badge" :class="a.transport_mode === 'dual' ? 'info' : 'neutral'">{{ transportModeLabel(a.transport_mode) }}</span></td>
              <td class="small">{{ detectedRoleLabel(a.detected_role) }}</td>
              <td class="small hw-col-wrap">
                <span class="table-primary">{{ L(a.firmware_zh || '—', a.firmware_en || '—') }}</span>
                <span class="table-secondary">{{ L(a.purpose_zh || '', a.purpose_en || '') }}</span>
              </td>
              <td class="mono small">{{ a.usb ? `${a.usb.vid}:${a.usb.pid}` : '—' }} · BT {{ a.version_name || a.version }}</td>
              <td><span class="badge" :class="a.powered ? 'success' : 'danger'">{{ a.powered ? L('已上电', 'Powered') : L('未上电', 'Off') }}</span></td>
            </tr>
          </tbody>
        </table>
      </div>
      <div v-if="store.sniffers && store.sniffers.length" class="mt">
        <div class="card-head">
          <div>
            <h3>{{ L('独立空口 Sniffer（旁路抓包硬件）', 'Standalone OTA sniffers (side-channel capture hardware)') }}</h3>
            <p>{{ L('以下为已检测到的独立空口嗅探器，通过 USB 串口供 Wireshark/tshark 使用，不会作为 hciN 测试适配器出现。', 'Detected standalone OTA sniffers attach over USB serial for Wireshark/tshark and never appear as hciN test adapters.') }}</p>
          </div>
        </div>
        <div class="table-wrap">
          <table class="iface-table">
            <thead>
              <tr>
                <th>{{ L('名称', 'Name') }}</th>
                <th>VID:PID</th>
                <th>{{ L('串口', 'Serial ports') }}</th>
                <th>{{ L('识别固件 / 用途', 'Firmware / Purpose') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="(s, i) in store.sniffers" :key="s.serial || s.kind || i">
                <td>
                  <span class="table-primary">{{ s.name || s.product || s.kind || '—' }}</span>
                  <span v-if="s.product && s.product !== s.name" class="table-secondary">{{ s.product }}</span>
                </td>
                <td class="mono small">{{ s.vid && s.pid ? `${s.vid}:${s.pid}` : '—' }}</td>
                <td class="mono small">{{ s.ports && s.ports.length ? s.ports.join(', ') : '—' }}</td>
                <td class="small hw-col-wrap">
                  <span class="table-primary">{{ L(s.firmware_zh || s.note_zh || '', s.firmware_en || s.note_en || '') || '—' }}</span>
                  <span class="table-secondary">{{ L(s.purpose_zh || '', s.purpose_en || '') }}</span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
      <div v-if="store.otherUsb && store.otherUsb.length" class="mt">
        <div class="card-head">
          <div>
            <h3>{{ L('其他非 HCI 蓝牙 USB 设备（需刷固件）', 'Other non-HCI Bluetooth USB devices (needs firmware)') }}</h3>
            <p>{{ L('检测到处于 DFU 或私有串口模式的蓝牙 USB 设备，刷写对应固件后才能投入测试或抓包。', 'Detected Bluetooth USB devices in DFU or proprietary serial mode.') }}</p>
          </div>
        </div>
        <div class="table-wrap">
          <table class="iface-table">
            <thead>
              <tr>
                <th>{{ L('名称', 'Name') }}</th>
                <th>VID:PID</th>
                <th>{{ L('识别固件 / 处置建议', 'Firmware / Guidance') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="(u, i) in store.otherUsb" :key="u.serial || u.vid + ':' + u.pid || i">
                <td><span class="table-primary">{{ u.name }}</span></td>
                <td class="mono small">{{ u.vid }}:{{ u.pid }}</td>
                <td class="small hw-col-wrap">
                  <span class="table-primary">{{ L(u.firmware_zh, u.firmware_en) }}</span>
                  <span class="table-secondary">{{ L(u.usage_hint_zh, u.usage_hint_en) }}</span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </div>

    <div class="card card-pad mb">
      <div class="card-head">
        <div>
          <h2>{{ L('硬件套装分级（L1 / L2 / L3 / L3+）', 'Hardware kit tiers (L1 / L2 / L3 / L3+)') }}</h2>
          <p>{{ L('按「精简到满配」分级配置，方便个人复用或团队分发。', 'Tiered from minimal to full lab setup for individual reuse or team distribution.') }}</p>
        </div>
      </div>
      <div class="table-wrap">
        <table class="iface-table">
          <thead>
            <tr>
              <th>{{ L('档位', 'Tier') }}</th>
              <th>{{ L('硬件组成', 'Hardware') }}</th>
              <th>{{ L('固件要求', 'Firmware') }}</th>
              <th>{{ L('覆盖能力', 'Capabilities') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="k in kits" :key="k.tier">
              <td>
                <span class="badge" :class="k.tier === 'L2' ? 'success' : 'info'">{{ k.tier }}</span>
                <span class="table-secondary">{{ L(k.nameZh, k.nameEn) }}</span>
              </td>
              <td class="small">{{ L(k.hwZh, k.hwEn) }}</td>
              <td class="small">{{ L(k.fwZh, k.fwEn) }}</td>
              <td class="small muted">{{ L(k.capZh, k.capEn) }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <div class="notice warning mb">
      <span class="notice-mark"><AppIcon name="alert" :size="14" /></span>
      <div>
        <strong>{{ L('排障：第三方 nRF52840（红板）Zephyr hci_usb 收不到广播/扫描包', 'Troubleshooting: 3rd-party nRF52840 (red board) Zephyr hci_usb receives no advertising/scan packets') }}</strong>
        <p>{{ L('部分第三方 nRF52840（红板）未焊接外部 32.768 kHz 晶振。若 hciN 已正常枚举、fixture_ready 成功，但另一只适配器始终收到 0 条广播/扫描包，请重新编译并烧录 Zephyr ', 'Some 3rd-party nRF52840 (red) boards have no external 32.768 kHz crystal. If hciN enumerates and fixture_ready succeeds yet the other adapter receives 0 advertising/scan packets, rebuild and flash the Zephyr ') }}<code>hci_usb</code>{{ L(' 固件，并启用 ', ' firmware with ') }}<code>CONFIG_CLOCK_CONTROL_NRF_K32SRC_RC=y</code>{{ L('（内部 RC 时钟替代外部 XTAL）；同时用 20–50 cm 的 USB 2.0 延长线把各 dongle 分开摆放，避免 2.4 GHz 近场干扰。', ' (internal RC clock instead of external XTAL). Also separate dongles with a 20–50 cm USB 2.0 extension cable to avoid 2.4 GHz near-field interference.') }}</p>
      </div>
    </div>

    <div class="grid three mb">
      <article v-for="r in roles" :key="r.name" class="hw-card">
        <div class="hw-card-head">
          <span class="hw-role-icon"><AppIcon :name="r.icon" :size="19" /></span>
          <div>
            <h3>{{ r.name }}</h3>
            <small>{{ L(r.tag[0], r.tag[1]) }}</small>
          </div>
        </div>
        <p>{{ L(r.zh, r.en) }}</p>
        <ul>
          <li v-for="(pt, i) in r.pointsZh" :key="i">{{ L(pt, r.pointsEn[i]) }}</li>
        </ul>
      </article>
    </div>

    <div class="card card-pad mb">
      <div class="card-head">
        <div>
          <h2>{{ L('推荐角色矩阵', 'Recommended role matrix') }}</h2>
          <p>{{ L('按固件与设备类型选择角色；只有被 BlueZ 识别为 hciN 的适配器才会出现在测试表单中', 'Assign roles by firmware and device type; only controllers recognized by BlueZ as hciN appear in test forms') }}</p>
        </div>
      </div>
      <div class="table-wrap">
        <table class="iface-table">
          <thead>
            <tr>
              <th>{{ L('设备', 'Device') }}</th>
              <th>{{ L('建议角色', 'Recommended role') }}</th>
              <th>{{ L('适用场景', 'Use cases') }}</th>
              <th>{{ L('注意事项', 'Notes') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="m in matrix" :key="m.device">
              <td><span class="table-primary">{{ m.device }}</span></td>
              <td><span class="badge info">{{ L(m.roleZh, m.roleEn) }}</span></td>
              <td class="small">{{ L(m.useZh, m.useEn) }}</td>
              <td class="small muted">{{ L(m.noteZh, m.noteEn) }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <div class="grid two wide-left">
      <div class="card card-pad">
        <div class="card-head">
          <div>
            <h2>{{ L('USB 直通与宿主机准备', 'USB passthrough &amp; host preparation') }}</h2>
            <p>{{ L('本工具通过挂载的宿主 D-Bus 访问 BlueZ，不需要在容器内启动独立的 bluetoothd', 'The tool reaches BlueZ over the mounted host D-Bus and does not start a separate bluetoothd inside the container') }}</p>
          </div>
        </div>
        <ol class="step-list">
          <li>
            <strong>{{ L('宿主机 BlueZ 运行正常：', 'Host BlueZ is running:') }}</strong>
            {{ L('确认 bluetoothd 已启动（如 ', 'Confirm bluetoothd is active (e.g. ') }}<code>systemctl status bluetooth</code>{{ L('），且适配器未被 rfkill 软/硬阻塞。', ') and the adapter is not rfkill-blocked.') }}
          </li>
          <li>
            <strong>{{ L('接入 USB 适配器并上电：', 'Attach and power the USB adapters:') }}</strong>
            {{ L('在宿主机执行 ', 'On the host run ') }}<code>bluetoothctl list</code> / <code>btmgmt info</code>{{ L('，确认出现 hci 设备且 Powered 为 yes；未上电时执行 ', ', confirm hci devices are listed with Powered: yes; if off, run ') }}<code>bluetoothctl power on</code>{{ L(' 或 ', ' or ') }}<code>rfkill unblock bluetooth</code>。
          </li>
          <li>
            <strong>{{ L('直通到容器：', 'Pass through to the container:') }}</strong>
            {{ L('容器需以特权/直通方式运行，挂载宿主 D-Bus（', 'Run the container privileged/with passthrough, mounting host D-Bus (') }}<code>-v /run/dbus:/run/dbus</code>{{ L('）、USB 设备（', '), USB devices (') }}<code>-v /dev/bus/usb:/dev/bus/usb</code>{{ L('），并使用宿主网络命名空间以便 BlueZ / 抓包正常工作；具体参数见部署脚本。', ') and the host network namespace so BlueZ / capture work correctly; see deploy scripts for the exact flags.') }}
          </li>
          <li>
            <strong>{{ L('在“系统与工具链”验证：', 'Verify in System &amp; Toolchain:') }}</strong>
            {{ L('确认适配器列表显示正常（地址、版本、已上电、能力）、抓包能力可用、Python 辅助程序可用。', 'Confirm adapters show address, version, powered state and capabilities, capture is available and the Python helper is available.') }}
          </li>
          <li>
            <strong>{{ L('开始一次短扫描：', 'Run a short scan:') }}</strong>
            {{ L('前往“扫描与识别”，选择适配器与传输层（Both / BR/EDR / BLE），时长 3-30 秒，确认能发现附近设备。', 'Open Scan &amp; Inspect, pick an adapter and transport (Both / BR/EDR / BLE) for 3-30 seconds and confirm nearby devices appear.') }}
          </li>
        </ol>
      </div>

      <div class="stack">
        <div class="card card-pad">
          <div class="card-head">
            <div>
              <h2>{{ L('适配器独占与命名', 'Adapter exclusivity &amp; naming') }}</h2>
              <p>{{ L('一个适配器同一时间只承载一个任务', 'One adapter runs one job at a time') }}</p>
            </div>
          </div>
          <ul class="list-plain small">
            <li>· {{ L('hci0 / hci1 的编号可能随重启或 USB 端口变化而改变，识别时优先看地址、USB VID:PID 与版本信息。', 'hci0 / hci1 indices can change across reboots or USB ports; identify adapters by address, USB VID:PID and version.') }}</li>
            <li>· {{ L('任务运行期间适配器会显示“占用中”（busy_by），此时不能启动新的任务；请等待结束或改用另一块适配器。', 'While a job runs the adapter shows “Busy” (busy_by) and cannot start another job; wait or use the other adapter.') }}</li>
            <li>· {{ L('BLE 写入、Fixture 写入与 GATT 审计都会连接目标设备，请确保目标未被其他主机占用。', 'BLE write, fixture write and GATT audit all connect to the target; ensure it is not occupied by another host.') }}</li>
            <li>· {{ L('后端会通过 /adapters 返回推荐适配器，并在测试页默认选中；你也可以手动切换到另一块空闲适配器。', 'The backend returns a recommended adapter from /adapters and test pages preselect it; you may switch to another idle adapter.') }}</li>
            <li>· {{ L('nRF52840 只有运行 Zephyr hci_usb 固件时才是 hci 适配器；在 Fixture 模式下建议让它承载 Fixture，用 CSR 4.0 等另一只适配器执行测试。', 'The nRF52840 is an hci adapter only with Zephyr hci_usb firmware; in Fixture Mode let it host the fixture and run tests from another adapter such as a CSR 4.0.') }}</li>
          </ul>
        </div>

        <div class="notice info">
          <span class="notice-mark"><AppIcon name="info" :size="14" /></span>
          <div>
            <strong>{{ L('兼容性提示', 'Compatibility note') }}</strong>
            <p>{{ L('本工具内置抓包仅来自主机—控制器 HCI（btmon -w capture.btsnoop），不包含独立空口 Sniffer 固件控制或 pcapng 解析。不同芯片、固件与内核版本对 BLE 5 特性（2M PHY、扩展广播、LE Coded）支持差异较大；出现连接或识别失败时，请先查看任务日志与 /system 的适配器版本信息。', 'Built-in capture comes solely from host-controller HCI (btmon -w capture.btsnoop); over-the-air sniffer control and pcapng parsing are not built in. Chipset, firmware and kernel versions vary in BLE 5 support. Check job logs and /system adapter capabilities if connections fail.') }}</p>
          </div>
        </div>
      </div>
    </div>
  </section>
</template>
