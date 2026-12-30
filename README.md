# Bluetooth Test Tool

> All-in-one Bluetooth & BLE security testing, nRF52840 OTA packet sniffing, and evidence archiving workbench.

[![CI](https://github.com/addxemmm/Bluetooth_Test_Tool/actions/workflows/ci.yml/badge.svg)](https://github.com/addxemmm/Bluetooth_Test_Tool/actions/workflows/ci.yml)
[![Release](https://img.shields.io/badge/Release-v0.1.0-0c8a67.svg)](CHANGELOG.md)
[![License: MIT](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.22%2B-00ADD8.svg)](go.mod)
[![Vue](https://img.shields.io/badge/Vue-3-42b883.svg)](web/package.json)
[![Docker](https://img.shields.io/badge/Docker-single%20container-2496ED.svg)](deploy/docker/Dockerfile)

[核心亮点](#核心亮点) · [目录结构](#目录结构) · [硬件选型](#硬件套装分级与选型含固件对照) · [快速开始](#快速开始) · [文档索引](#文档) · [贡献与许可](#贡献与许可)

一体化的蓝牙 / BLE 安全测试与证据归档平台：**Go 后端（纯标准库，零第三方依赖）+ Vue 3 响应式控制台 + 容器内 BlueZ / btmon / tshark 工具链 + Python 辅助程序（D-Bus + Bleak + pyserial）**，以单个 Docker 容器交付。覆盖适配器与设备发现、SDP / GATT 识别、BR/EDR 有界协议负载、BLE 有界 GATT 读写与连接周期、GATT 安全审计、**nRF52840 独立空口 BLE 实时抓包与清洗**、历史 `.pcap` / `.btsnoop` 分析以及可校验的证据包归档。

> [!WARNING]
> **授权使用声明**：本项目具备主动蓝牙测试能力（SDP 服务搜索负载、L2CAP 信道循环、L2CAP Ping、GATT 读写与连接周期、GATT 审计、Fixture 写入）。**仅可在你拥有或已获得明确书面授权的蓝牙设备、目标与实验环境中使用。** 本项目不包含畸形帧 Fuzzing、任意链路层报文注入或射频干扰；所有负载均为有界正常协议操作。

## 核心亮点

- **单容器零外部依赖服务**：Go 标准库后端 + `go:embed` 内嵌 Vue 3 控制台，无数据库/消息队列；数据与证据持久化到 `/data` 卷，任务与任务日志保存在内存。
- **内置完整 Docker 工具链**：镜像内置 `bluez`、`btmon`、`sdptool`、`l2ping`、`hcitool`、`tshark`、`tcpdump`、`python3-dbus`、`python3-gi`、`python3-serial`、`bleak 3.0.2`、`usbutils`、`pciutils`、`jq` 与 `rfkill`；Compose 透传 `/dev:/dev`，热插拔 `/dev/ttyACM*` 串口嗅探器在容器内即插即用。
- **主动硬件识别、内置卡开关与智能推荐**：`BT_EXTERNAL_ONLY=true` 默认忽略宿主机板载/内置蓝牙，仅使用外置可插拔 USB Dongle，并支持免重启通过 `/api/v1/adapters/policy` 一键启用/隐藏内置蓝牙或指定默认主卡；总览页提供**已连接硬件设备全景卡片**（识别固件/用途/可执行入口）与**智能推荐测试方案**；自动识别 USB 串口 OTA 嗅探器（Nordic nRF Sniffer `1915:522a`、Ubertooth One `1d50:6002`、TI Sniffle）及待刷固件设备。
- **原生 nRF52840 空口 BLE 嗅探与实时清洗**：内置 `sniffer` 采集引擎（自动探测 `/dev/ttyACM*`，支持全信道广播扫描与指定 MAC 跟踪，输出 Wireshark 兼容 DLT 272 `.pcap`），配套 **250 ms 窗口实时解码/去重清洗监视器与活跃设备雷达**、**纯 Go 流式历史 `.pcap` 数据浏览器**以及 `tshark` 深度安全分析（明文 ATT / SMP 配对 / 射频质量）。
- **11 个功能页面 / 8 类有界测试用例**：测试流程（图形化操作与验证）、扫描与识别、BR/EDR（`br-sdp`、`br-channel`、`l2ping`）、BLE（`ble-read`、`ble-cycle`、`ble-write-command`、`ble-write`、`gatt-audit`）、**BLE Fixture 模式**、BTSnoop 抓包分析、证据与运行记录、任务中心、系统与工具链、硬件与适配器指南。控制台与 API 对每个用例明确标注 **DoS 压测 / 非 DoS 只读或连通性探测** 分类。
- **有界负载与硬上限**：所有负载受速率、持续时间、最大操作数、循环次数与任务超时多重约束；危险写操作需要显式确认（`confirm_fixture` / `confirm`）；不提供任意帧注入或恶意载荷模板。
- **适配器独占租约**：进程内 per-`hciN` 租约保证同一适配器同一时间只运行一个扫描、识别或测试任务，冲突返回 `409` 并显示占用任务。
- **证据包与完整性校验**：每次测试生成带 `plan.json`、`events.jsonl`、`worker.log`、`result.json`、`report.md`、`capture.btsnoop`、`manifest.json` 的运行目录；`verify` 复核 SHA-256 清单，`completed` 不夸大为目标 DoS 或业务影响结论。
- **HCI 抓包与离线分析**：可自动用 `btmon -i <adapter> -w capture.btsnoop` 按所选适配器记录主机—控制器 HCI 视角抓包（`btmon` 不可用或权限不足时自动降级为无抓包模式继续执行）；并对上传或运行内抓包解析 HCI 命令/事件、LE Meta、ATT/SMP 操作与时间范围；兼容 BlueZ monitor（datalink 2001）与标准 HCI H4（datalink 1001）等格式。
- **现代化响应式控制台**：桌面 / 平板 / 移动端自适应，中英双语、浅色 / 深色主题；侧边栏与顶栏实时同步 Sniffer / Fixture 状态，支持 `Ctrl+K` 命令面板、内联目标快选 chips、跨页一键跟踪抓包、证据一键「重新执行」与删除二次确认。
- **可选安全加固**：支持 `BT_API_TOKEN` 令牌鉴权（`Authorization: Bearer` 或 `X-API-Key`，`/api/v1/health` 豁免）、写请求同源校验（跨源返回 `403`）、路径白名单与上传大小限制。

## 功能特性

| 模块 | 能力 | 底层实现 |
| --- | --- | --- |
| 总览 | 运行状态、版本、适配器与快捷入口 | Go + 前端状态轮询 |
| 测试流程（操作与验证流程） | 图形化六步流程：环境与适配器 → 准备 Fixture/目标 → 执行测试 → HCI 抓包 → 校验证据清单 → 报告归档；支持 BLE / BR/EDR 路径切换、实时步骤状态、一键启动/停止 Fixture、扫描候选设备设为目标、场景跳转、SHA-256 校验与证据链路可视化 | 前端流程视图 + 现有系统 / Fixture / 扫描 / 运行 / 校验 API |
| 扫描与识别（Scan & Inspect） | 在指定适配器上执行 3–30 秒 BR/EDR / BLE / 双模发现（适配器传输能力不匹配时返回 `400`）；展示设备地址、名称、RSSI、厂商、传输类型、配对状态、Legacy Pairing 提示；持久化最近一次扫描；对目标执行 BR/EDR SDP 枚举（尽力通过 `hcitool` 解析远端设备名）或 BLE GATT 枚举（可选只读审计）并给出安全评级 | BlueZ D-Bus（Python helper）、`sdptool`、`hcitool`、Bleak |
| BR/EDR 经典蓝牙测试 | `br-sdp`：在 SDP PSM 1 上有界发送 ServiceSearch 并核对响应；`br-channel`：循环建立/保持/关闭到 SDP PSM 1 的 L2CAP 信道；`l2ping`：限次 L2CAP Echo 回显，统计 RTT 与丢包 | Python helper（原生 L2CAP/SDP socket）、`l2ping` |
| BLE 低功耗蓝牙测试 | `ble-read`：对已确认特征有界重复读取；`ble-cycle`：串行 LE 连接/保持/断开循环；`ble-write-command`：固定测试 Fixture 的 8 字节 `BTDS+seq` 无响应写与同链路探针；`ble-write`：带显式确认的通用有界 GATT 写入；`gatt-audit`：不配对只读 GATT 服务枚举与限次读取审计 | Bleak 3.0.2（Python helper） |
| BLE Fixture 模式 | 在选定适配器上一键启动/停止固定 BlueZ GATT Fixture（测试服务、写入/回读特征、探针特征、设备信息服务）与可连接广播；实时显示目标地址、写入计数与末次 `BTDS` 序号，供另一只适配器执行全部 BLE 正例 | BlueZ D-Bus（Python helper `fixture` 常驻子命令，`--parent-pid` 父进程存活检测）+ 适配器租约 |
| 抓包与空口嗅探（OTA Sniffer + BTSnoop） | **空口 BLE Sniffer**：实时抓包、250 ms 实时清洗报文流与活跃设备雷达、历史 `.pcap` 纯 Go 分页浏览/过滤/导出、`tshark` 深度分析与外部 `.pcap/.pcapng` 上传；**BTSnoop**：上传或分析运行内 `capture.btsnoop` 的 HCI 命令/事件、LE Meta、ATT/SMP 统计 | Python `sniffer` 子命令 + Go 流式 `.pcap` 解析器 + `tshark` + Go BTSnoop 解析器 |
| 证据与运行记录 | 列出历史运行与安全评级；查看 `result.json` / `plan.json` / 文件清单；Markdown 报告预览；文件下载（白名单）；SHA-256 清单校验；删除运行目录 | Go + 文件系统 |
| 任务中心 | 查看运行中/已完成任务、轮询增量日志、取消任务；任务内存保留最近 100 个 | Go 内存任务管理器 |
| 系统与工具链 | 版本、主机、内核、架构、UID、适配器列表与 `ignored_internal`、自动探测的串口 OTA 嗅探器 `sniffers`、硬件拓扑与逐用例能力矩阵 `capabilities`、抓包可用性、Python helper 与 Bleak 状态、11 项外部工具探测（缓存 20 秒）、存储路径 | 并发探测 + 缓存 + sysfs/USB 扫描 |
| 硬件与适配器指南 | L1–L3+ 硬件套装分级、CSR 4.0 / 蓝牙 5.0 / nRF52840（Zephyr HCI）角色矩阵、nRF52840 三固件对照与 LFCLK 避坑、串口嗅探器说明、适配器独占规则、USB 直通与宿主机 BlueZ 准备步骤 | 前端指南 + 实时检测数据 |

### 8 类有界测试项目分类（是否 DoS）

控制台与 API 对每个测试项目均明确标注了测试类型与是否属于 DoS 压测，避免混淆：

| 测试项目 | 传输层 | 是否 DoS | 分类标签 | 具体作用 |
| --- | --- | --- | --- | --- |
| `br-sdp` | BR/EDR | **是（有界 DoS）** | 有界 DoS · 协议负载压测 | 持续向 SDP PSM 1 发合法 `ServiceSearch` 请求（≤20/s，≤400 次），测时延退化/丢响应/断连 |
| `br-channel` | BR/EDR | **是（有界 DoS）** | 有界 DoS · 信道耗尽压测 | 反复建立/保持/释放 PSM 1 L2CAP 信道（1–10 轮），测连接槽位与资源回收 |
| `l2ping` | BR/EDR | **否（默认）** / Flood 可选 | 连通性 / 时延探测（可选 Flood 压测） | 默认测链路可达性、RTT 与丢包率；勾选 Flood（`-f`）时可作有界 Echo 洪泛压测 |
| `ble-read` | BLE | **是（有界 DoS）** | 有界 DoS · 读取负载压测 | 按速率重复读取已确认 GATT 特征（≤20/s，≤400 次），测响应退化 |
| `ble-cycle` | BLE | **是（有界 DoS）** | 有界 DoS · 连接耗尽压测 | 顺序建立/保持/断开 LE 连接（1–10 轮），测外设重广播与连接槽位回收 |
| `ble-write-command` | BLE | **是（有界 DoS）** | 有界 DoS · 无响应写洪泛压测 | 仅面向固定 Fixture 高速发 8 字节 `BTDS+seq` 无响应写（≤100 cmd/s）并做同链路探针 |
| `ble-write` | BLE | **是（有界 DoS）** | 有界写入压测 / 健壮性测试 | 向指定特征发固定载荷（有响应/无响应写，≤100/s，需确认），测写通道抗压 |
| `gatt-audit` | BLE | **否（非 DoS）** | 只读安全审计（非 DoS） | 不配对枚举 GATT 服务并对可读特征限次只读读取（≤128），排查未授权数据暴露 |

### 安全评级与发现等级

- 发现（`Finding`）等级：`pass`、`info`、`warn`、`high`。
- 运行安全评级（`security`）：任一 `high` → `fail`；否则任一 `warn` → `warn`；否则 `pass`（`info` 不影响评级）；未完成（`failed` / `timeout` / `interrupted`）的运行在 `GET /runs` 摘要中至少记为 `warn`，不会显示为通过。
- 内置发现包括：适配器可发现/可配对、设备 Legacy Pairing、SDP 高风险 Profile（HID、OBEX、PAN、SAP、MAP 等）、GATT HID 服务、GATT 可写特征、未配对可读特征、认证/加密要求生效、各测试用例完成/未完成/不完整等。

## 系统架构

```mermaid
flowchart LR
  Web["Vue 3 控制台<br/>(go:embed 内嵌)"] --> API["Go HTTP API /api/v1"]
  API --> BT["bluetooth.Manager<br/>适配器租约 / 扫描 / 识别 / 任务 / 证据"]
  API --> SYS["system.Service<br/>主机与工具链探测"]
  API --> JOBS["job.Manager<br/>内存任务队列"]
  BT --> JOBS
  BT --> Helper["Python Helper<br/>bt_helper.py (D-Bus + Bleak)"]
  BT --> SysTool["系统工具<br/>sdptool / l2ping / btmon / hcitool / tshark"]
  BT --> Sniffer["USB 串口 OTA 嗅探器<br/>/dev/ttyACM* (/dev:/dev 透传)"]
  Helper --> DBus["宿主 system D-Bus<br/>/run/dbus -> bluetoothd"]
  DBus --> HCI["宿主机蓝牙适配器<br/>hci0 / hci1"]
  SysTool --> HCI
  BT --> Data["/data 卷<br/>scans / evidence / captures"]
```

- **前后端一体**：Vue 3 构建产物通过 `go:embed all:dist` 内嵌进单一 Go 二进制，同一进程提供 SPA 与 `/api/v1`；`web/src/api.js` 统一封装 API 调用。
- **后端仅用 Go 标准库**：`go.mod` 无第三方依赖；外部命令通过 `internal/sysop` 以参数数组方式执行（不经 shell），支持超时、进程组中断与强制终止。
- **辅助程序协议**：同步操作（`adapters`、`scan`、`gatt-inspect`）返回单个 JSON 文档；有界负载（`br-sdp`、`br-channel`、`ble-read`、`ble-cycle`、`ble-write-command`、`ble-write`）与常驻 `fixture` 以 stdout 逐行 JSON 事件流输出、stderr 记录日志，退出码 `0` 完成、`2` 需继续（`needs_continuation`）、`130` 中断、其它为错误退出；helper 与 Fixture 通过 `--parent-pid` 检测 Go 父进程存活，父进程退出时自动结束并释放适配器。
- **适配器租约**：`bluetooth.Manager` 维护内存租约表，`scan` / `inspect` 在请求期间持有同步租约，测试任务在启动前获取并在任务结束时释放；同一 `hciN` 冲突返回 `409`。
- **证据流水线**：每个任务创建 `<BT_EVIDENCE_DIR>/<run_id>/` 目录，写入 `plan.json`、清空后续写入 `events.jsonl`、`worker.log`，执行结束后封装 `result.json`、`report.md` 与 `manifest.json`（SHA-256 清单）；任务内 HCI 抓包由 `btmon -i <adapter> -w` 限定到所选适配器，`btmon` 不可用或权限不足时自动降级为无抓包模式继续执行并在判读中记录。
- **主动硬件探测**：`bluetooth.Manager` 结合 BlueZ D-Bus、`/sys/class/bluetooth`、`btmgmt info` 与 `/sys/bus/usb/devices`，识别外置/内置控制器、传输模式、角色建议与串口 OTA 嗅探器。
- **存储分层**：最近扫描 `/data/scans/latest.json` 与运行证据 `/data/evidence/<run_id>` 持久化；任务快照和日志仅为内存态（每任务日志上限 512 KiB，ANSI 转义已清理）；`/data/captures` 为抓包预留路径。

详见 [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)。

## 硬件套装分级与选型（含固件对照）

- **主机**：x86_64 Linux（推荐 Ubuntu 22.04/24.04 宿主机；镜像固定基于 `ubuntu:24.04`），Docker 24+ 与 Docker Compose v2；宿主机需运行 `bluetoothd`，适配器未被 `rfkill` 阻塞。容器以 `network_mode: host`、`privileged: true` 运行，挂载 `/dev:/dev`、`/dev/bus/usb`、`/run/dbus` 与 `bt-data:/data`。
- **默认仅使用外置 USB Dongle（`BT_EXTERNAL_ONLY=true`）**：后端通过 sysfs（USB `removable=fixed` 与非 USB 总线）**自动忽略主机板载/内置蓝牙**（在 `ignored_internal` 中透明列出），并结合 `btmgmt info` 自动识别每块外接卡是 **双模（`dual`）** 还是 **仅 BLE（`ble-only`）**，进而自动分配主测卡与 Fixture 承载卡、控制各测试项是否可用（`capabilities` 字段给出逐用例可用性与推荐适配器）。
- **自动发现的串口 OTA 嗅探器**：nRF52840 Sniffer（`1915:522a`）、Ubertooth One（`1d50:6002`）与 TI CC1352/CC2652 Sniffle 等 USB 串口旁路抓包设备不会作为 `hciN` 出现，但会在 `/api/v1/adapters`、`/api/v1/system` 的 `sniffers` 字段与系统页/硬件页展示其 VID:PID 与 `/dev/ttyACM*` 端口；`/dev:/dev` 挂载保证容器内可直接访问热插拔的串口设备。

### 推荐硬件套装分级（按需选购 / 拿取）

| 套装档位 | 包含硬件（对应实物颜色/标识） | 刷什么固件 | 能跑哪些功能 |
| --- | --- | --- | --- |
| **L1 · 基础版（1 卡）** | 1 × **USB 双模蓝牙 5.x Dongle**（如 `V5.0` 双模卡；新购推荐 Realtek RTL8761B/BW） | 免刷（出厂标准 HCI 固件） | 只测外部目标：扫描、SDP/GATT 识别、全部 8 类 BR/EDR + BLE 用例（串行）+ `btmon` HCI 抓包 |
| **L2 · 标准自闭环版（2 卡，主推）** | L1 + 1 × **nRF52840 Dongle** | **Zephyr `hci_usb`**（枚举为 `2fe3:000b` 标准 `hciN`，纯 BLE） | **跑满 `Bluetooth_Test_Tool` 全部功能**：双模卡主测，nRF52840 专门承载内置「BLE Fixture 模式」，本机即可闭环压测 `ble-write-command` 等全部 BLE 用例 |
| **L3 · 专业空口抓包版（3 卡）** | L2 + 1 × **第 2 块 nRF52840 Dongle**（如 Nordic PCA10059） | **Nordic `nRF Sniffer for Bluetooth LE`** | L2 全部功能 + **独立空口 OTA 抓包**（配合 Wireshark 看丢包、重传、连接参数与配对加密；不作为 `hciN` 接入工具） |
| **L3+ · 完整实验室四件套（4 卡）** | L3 + 1 × **CSR 4.0 USB Dongle** | 免刷（出厂标准 HCI 固件） | L3 全部功能 + **BR/EDR 独立副卡**（可与 5.x 双模卡并行跑 BR/EDR 任务、老芯片兼容性对比，或临时充当 BR/EDR 被测对端） |

> **nRF52840 固件避坑**：同一块 nRF52840 只能刷一种固件——
> 1. **Zephyr `hci_usb`**（本工具 Fixture 必刷）：枚举为 `2fe3:000b` 标准 `hciN`（`ble-only`），直接被工具识别。未焊接外部 32.768 kHz 晶振的 nRF52840 兼容板需启用 `CONFIG_CLOCK_CONTROL_NRF_K32SRC_RC=y` 重新编译刷写；否则可能枚举为 `hciN` 且 `fixture_ready` 成功，但 `btmon` 看不到任何 TX/RX 广播报文。
> 2. **`nRF Sniffer for Bluetooth LE`**（空口抓包用）：仅出串口（`/dev/ttyACM*`）给 Wireshark extcap，**不会出现 `hciN`**，需单独一块板子；工具会在 `sniffers` 字段自动识别。
> 3. **`nRF52 Connectivity`**（不要刷）：仅供 nRF Connect 串口 API 使用，本工具无法识别。
>
> 详见 [docs/HARDWARE.md](docs/HARDWARE.md)（含 Zephyr `hci_usb` 编译/DFU 刷机配方、选型避坑与 USB 2.0 延长线防干扰建议）。

- **网络模式**：容器共享宿主机网络命名空间（蓝牙适配器与 HCI socket 位于宿主机网络命名空间），默认监听 `0.0.0.0:18081`（可通过 `BT_LISTEN` 修改）。
- **运行边界**：容器不修改宿主机内核、驱动或 `bluetoothd` 状态；不执行 `rfkill unblock` 或重启 `bluetoothd`；适配器上电由后端在正常扫描时按需完成。

## 快速开始

### 方式一：一键安装（推荐）

```bash
git clone https://github.com/addxemmm/Bluetooth_Test_Tool.git
cd Bluetooth_Test_Tool

# 默认官方源构建并启动，随后执行只读冒烟验证
bash scripts/install.sh

# 国内镜像源 + 自定义端口 + 开启 API 令牌鉴权
bash scripts/install.sh --mirror cn --port 18081 --token "<strong-random-token>"
```

`scripts/install.sh` 支持选项：`--mirror cn|official`、`--port <1-65535>`、`--token <secret>`、`--no-smoke`、`--force-env`、`-h/--help`。脚本会检查 Docker/Compose、尝试列出宿主机蓝牙适配器与 `/run/dbus/system_bus_socket`、按需从 `.env.example` 生成权限为 `600` 的 `.env`、构建并启动容器、等待 `/api/v1/health` 通过并运行 `scripts/smoke.sh`，也可通过 `make install` 调用。

### 方式二：Docker Compose 手动部署

```bash
git clone https://github.com/addxemmm/Bluetooth_Test_Tool.git
cd Bluetooth_Test_Tool

# 可选：复制配置模板并按需修改
cp .env.example .env

# 单命令构建并启动单容器（等价于先 build 再 up -d）
docker compose -f deploy/docker/docker-compose.yml --env-file .env up -d --build

# 访问控制台：http://<host>:18081
```

验证运行状态：

```bash
bash scripts/smoke.sh http://127.0.0.1:18081
# 如已配置 BT_API_TOKEN：
BT_API_TOKEN="<your-token>" bash scripts/smoke.sh http://127.0.0.1:18081
```

停止与卸载：

```bash
docker compose -f deploy/docker/docker-compose.yml --env-file .env down       # 停止，保留 bt-data 卷
docker compose -f deploy/docker/docker-compose.yml --env-file .env down -v    # 停止并删除 bt-data 卷
```

### 方式三：从 Windows 开发机远程部署到 Linux Docker 主机

典型流程：在 Windows 上维护源码与文档 → 通过 SSH 将源码同步到 Linux Docker 主机（默认 `<remote-dir>` 为 `/opt/bluetooth-test-tool`，也可使用 `/path/to/Bluetooth_Test_Tool`）→ 在远端构建并启动容器。

```powershell
# 先准备 Python 依赖（Windows 上）
pip install -r scripts/requirements.txt

# 密码方式：凭据只从环境变量读取，不写入仓库
$env:BT_REMOTE_HOST = "<host>"
$env:BT_REMOTE_USER = "<user>"
$env:BT_REMOTE_PASSWORD = "<password>"
python scripts/deploy_to_remote.py --remote-dir /opt/bluetooth-test-tool --up --smoke

# 或 SSH 密钥方式
python scripts/deploy_to_remote.py --host "<host>" --user "<user>" --key "~/.ssh/id_ed25519" `
  --remote-dir /opt/bluetooth-test-tool --up --smoke
```

脚本通过 SFTP 上传压缩源码（自动排除 `.git`、`.env*`、`node_modules`、`data/`、构建产物与 `*.btsnoop` 等），保留远端已有 `.env`，否则由 `.env.example` 结合本地转发的 `BT_*` / `TZ` 变量生成；`--up` 执行 `docker compose up -d --build` 并轮询健康检查（最长 120 秒），`--smoke` 在远端运行只读冒烟脚本；`--no-build` 在 `--up` 时跳过镜像构建（单独使用时仅同步源码），`--smoke` 需与 `--up` 同时使用。支持的环境变量：`BT_REMOTE_HOST`、`BT_REMOTE_PORT`、`BT_REMOTE_USER`、`BT_REMOTE_PASSWORD`、`BT_REMOTE_KEY`、`BT_REMOTE_KEY_PASSPHRASE`、`BT_REMOTE_KNOWN_HOSTS`、`BT_REMOTE_DIR`、`BT_REMOTE_BASE_URL`。详细步骤、升级/回滚与故障排查见 [docs/DEPLOY.md](docs/DEPLOY.md)。

## 使用指南

启动后打开控制台，左侧导航按工作流分组（总览 / 测试 / 证据 / 系统），支持桌面、平板与移动端；中英双语与浅色/深色主题可在界面切换。

典型工作流：**系统检查 → 扫描与识别 → BR/EDR 或 BLE 测试 → 任务中心/证据与运行记录 → 校验证据 → 抓包分析**。

| 页面 | 用途 |
| --- | --- |
| 总览 | 查看版本、运行状态、适配器与快捷入口 |
| 扫描与识别 | 选择一个空闲适配器执行 3–30 秒发现；查看设备列表、RSSI、厂商与风险发现；保存最近一次扫描；对选中目标执行 SDP 或 GATT 识别（自动/BR/EDR/BLE）并查看安全评级 |
| BR/EDR 经典蓝牙测试 | 配置并启动 `br-sdp`、`br-channel`、`l2ping`，查看目标、参数与当前适配器占用状态 |
| BLE 低功耗蓝牙测试 | 配置并启动 `ble-read`、`ble-cycle`、`ble-write-command`（需固定 Fixture 确认）、`ble-write`（需显式写入确认）、`gatt-audit` |
| BTSnoop 抓包分析 | 上传 `.btsnoop` 文件，或选择某次运行分析其 `capture.btsnoop`；查看 HCI 分类统计、Top 命令/事件、LE Meta、ATT/SMP 与时间范围 |
| 证据与运行记录 | 查看历史运行列表与评级、打开运行详情、预览/下载报告与文件、校验 `manifest.json`、删除运行 |
| 任务中心 | 查看全部任务或按 `kind` 过滤、轮询实时日志、取消运行中任务、查看最终结果 |
| 系统与工具链 | 查看主机/内核/工具链版本与可用性、Python helper 与 Bleak 状态、适配器详情、抓包可用性与存储路径 |
| 硬件与适配器指南 | 查看推荐硬件角色矩阵、USB 直通与宿主机 BlueZ 准备步骤 |

常用接口示例：

```bash
# 健康检查
curl -s http://127.0.0.1:18081/api/v1/health

# 查看适配器
curl -s http://127.0.0.1:18081/api/v1/adapters

# 8 秒双模扫描
curl -s -X POST http://127.0.0.1:18081/api/v1/scan \
  -H 'Content-Type: application/json' \
  -d '{"adapter":"hci0","transport":"both","duration":8}'

# 对目标执行 GATT 识别与只读审计
curl -s -X POST http://127.0.0.1:18081/api/v1/inspect \
  -H 'Content-Type: application/json' \
  -d '{"adapter":"hci0","address":"AA:BB:CC:DD:EE:FF","transport":"le","audit":true}'

# 启动一个有界 L2CAP Ping 任务（返回 202 与 job 快照）
curl -s -X POST http://127.0.0.1:18081/api/v1/tests/l2ping \
  -H 'Content-Type: application/json' \
  -d '{"adapter":"hci0","target":"AA:BB:CC:DD:EE:FF","count":10}'

# 查看任务列表 / 日志 / 取消任务
curl -s 'http://127.0.0.1:18081/api/v1/jobs?kind=l2ping'
curl -s 'http://127.0.0.1:18081/api/v1/jobs/<job-id>/log?offset=0'
curl -s -X DELETE http://127.0.0.1:18081/api/v1/jobs/<job-id>

# 查看运行列表与详情、校验证据、分析运行内抓包
curl -s http://127.0.0.1:18081/api/v1/runs
curl -s http://127.0.0.1:18081/api/v1/runs/<run-id>
curl -s -X POST http://127.0.0.1:18081/api/v1/runs/<run-id>/verify
curl -s -X POST http://127.0.0.1:18081/api/v1/analysis/btsnoop \
  -H 'Content-Type: application/json' -d '{"run_id":"<run-id>"}'
```

> 示例中的 `AA:BB:CC:DD:EE:FF` 仅为 MAC 占位符。所有主动测试请确认目标已获书面授权。如启用了 `BT_API_TOKEN`，除 `/api/v1/health` 外请在请求头添加 `Authorization: Bearer <token>` 或 `X-API-Key: <token>`。

完整接口定义见 [docs/API.md](docs/API.md)。

## 配置项

所有配置均通过环境变量提供；Docker Compose 通过项目根目录 `.env` 设置（模板见 [.env.example](.env.example)）。

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `BT_LISTEN` | `0.0.0.0:18081` | Web 控制台与 API 监听地址（Docker `HEALTHCHECK` 端口动态解析自此） |
| `BT_API_TOKEN` | 空（不鉴权） | 可选 API 令牌；非空时除 `GET /api/v1/health` 外请求需携带 `Authorization: Bearer <token>` 或 `X-API-Key: <token>`，否则 `401` |
| `BT_DATA_DIR` | `/data` | 数据根目录 |
| `BT_EVIDENCE_DIR` | `<BT_DATA_DIR>/evidence` | 证据运行目录（默认 `/data/evidence`） |
| `BT_CAPTURES_DIR` | `<BT_DATA_DIR>/captures` | 抓包目录（默认 `/data/captures`） |
| `BT_RUN_DIR` | `/run/bluetooth-test-tool` | 运行时目录（停止标记文件、上传临时文件等） |
| `BT_HELPER` | `/opt/bt-helper/bt_helper.py` | Python 辅助脚本路径 |
| `BT_HELPER_PYTHON` | `/opt/bt-helper/venv/bin/python` | 运行辅助脚本的 Python 解释器（容器内 venv，含 bleak 3.0.2 与系统 python3-dbus） |
| `BT_ENABLE_CAPTURE` | `true` | 是否在每个负载任务期间启动 `btmon -i <adapter> -w capture.btsnoop`；`0/false/no/off` 关闭；`btmon` 缺失、无权限或启动即退出时自动降级为无抓包模式继续任务（判读中记录原因，不生成 `capture.btsnoop`） |
| `BT_EXTERNAL_ONLY` | `true` | 默认仅使用外接可插拔 USB Dongle，自动忽略主机板载/内置蓝牙控制器（`removable=fixed` 或非 USB 总线）；设 `false` 可包含内置蓝牙 |
| `BT_DEFAULT_ADAPTER` | 空（自动） | 可选默认适配器（如 `hci1`）；留空时后端自动优先选择外置 BT 5.x 双模卡作为主测卡、外置 BLE-only（Zephyr `hci_usb`）作为 Fixture 承载卡 |
| `TZ` | `Asia/Shanghai` | 容器时区 |
| `BT_IMAGE` | `bluetooth-test-tool:0.1.0` | 构建/运行使用的镜像名 |
| `BT_UBUNTU_IMAGE` / `BT_GO_VERSION` / `BT_NODE_VERSION` | `ubuntu:24.04` / `1.22.12` / `20.19.0` | 构建基础镜像与工具链版本 |
| `BT_GO_MIRROR` / `BT_NODE_MIRROR` / `BT_NPM_REGISTRY` / `BT_PIP_INDEX_URL` | 官方源 | 构建阶段 Go / Node / npm / pip 下载源（`install.sh --mirror cn` 自动写入国内镜像） |
| `BT_VERSION` / `BT_REVISION` / `BT_SOURCE` | `0.1.0` / `unknown` / 仓库地址 | 镜像 OCI 标签元数据 |

固定运行参数（非环境变量）：单次 JSON 请求体上限 4 MiB；BTSnoop 上传上限 64 MiB（multipart 总限制 72 MiB）；任务保留上限 100 条；单任务日志上限 512 KiB；`adapters` helper 超时 10 秒、`scan` 超时 `duration + 20` 秒、`gatt-inspect` 超时 30 秒、helper 依赖探测 8 秒；优雅退出 `ShutdownGrace` 为 15 秒（HTTP 关闭与任务排空各自使用独立超时，Compose `stop_grace_period: 25s` 为其留出余量）。

## Docker 镜像内置工具链

镜像运行时阶段（`deploy/docker/Dockerfile`，基于 `ubuntu:24.04`）内置以下工具，无需在宿主机安装或额外装包：

| 工具 / 包 | 用途 |
| --- | --- |
| `bluez`（`bluetoothctl`、`btmgmt`、`btmon`、`sdptool`、`l2ping`、`hcitool`、`hciconfig`）、`bluez-tools` | 适配器管理、SDP 识别、L2CAP Ping、主机—控制器 HCI 抓包、远端设备名查询 |
| `tshark`、`tcpdump` | 抓包查看/转换与通用抓包（安装 `tshark` 时已预置非交互 debconf 设置，避免 setuid 提示） |
| `python3`、`python3-venv`、`python3-dbus`、`python3-gi`、`python3-serial` | Python helper 运行环境：D-Bus/BlueZ 绑定与串口设备访问（`/dev/ttyACM*`） |
| `bleak 3.0.2`（`/opt/bt-helper/venv`，`--system-site-packages`） | BLE GATT 扫描、识别、读写与 Fixture 负载 |
| `usbutils`、`pciutils`、`iproute2`、`procps`、`psmisc`、`rfkill`、`jq`、`curl`、`ca-certificates` | USB/PCI 设备排查、进程与网络诊断、JSON 处理、健康检查与 HTTPS |

Compose 将 `/dev:/dev`、`/dev/bus/usb:/dev/bus/usb` 与 `/run/dbus:/run/dbus` 挂载进容器，因此宿主机插入的 USB 蓝牙 Dongle、热插拔的 `/dev/ttyACM*` 串口嗅探器与 `bluetoothd` 的 system D-Bus socket 在容器内均可直接访问；`entrypoint.sh` 启动时会打印可见的 `hciN` 适配器、`/dev/ttyACM*`/`/dev/ttyUSB*` 串口设备与 `tshark` 版本。

## 数据与证据布局

| 路径 | 内容 | 生命周期 |
| --- | --- | --- |
| `/data/evidence/<run_id>/` | 每次运行的完整证据：`plan.json`、`events.jsonl`、`worker.log`、`result.json`、`report.md`、`capture.btsnoop`（启用抓包时）、`manifest.json` | 持久化（Docker 卷 `bt-data`），容器重启后仍可列出与校验 |
| `/data/scans/latest.json` | 最近一次扫描结果（原子写入 `latest.json.tmp` → 重命名） | 持久化，启动时自动恢复 |
| `/data/captures` | 抓包目录（预留，当前每任务抓包直接写入各自证据目录） | 持久化 |
| `/run/bluetooth-test-tool` | 运行时停止标记文件 `<run_id>.stop` 与上传临时文件 | 容器/进程临时，清理后重建 |
| 进程内存 | 任务快照（最多保留最近 100 个，含日志）、适配器租约表、系统探测缓存（20 秒） | 容器重启清空 |

`run_id` 格式为 `YYYYMMDD-HHMMSS-<4位十六进制>`；证据文件可通过 `/api/v1/runs/<id>/files/<name>` 白名单下载（仅允许上述 7 个文件名，`?inline=1` 内联显示）。请对重要测试及时备份 `bt-data` 卷或 `/data/evidence` 目录。详见 [docs/EVIDENCE.md](docs/EVIDENCE.md)。

## 限制与边界

- **仅限有界正常协议负载**：所有测试均为有界、限速、限时的正常协议操作；**不包含畸形帧 Fuzzing、任意链路层/基带报文注入、RF 干扰/阻塞或未授权配对攻击**。
- **`completed` 不等于目标 DoS 或业务影响**：测试完成只说明工具按预算完成了 API/协议交互；不能证明目标发生过 DoS、内存泄漏或业务不可用。`needs_continuation`、`failed`、`interrupted` 或 `timeout` 也可能由目标限速、环境干扰或工具解析边界导致。
- **L2CAP Ping 的语义**：`l2ping` 只验证目标对 L2CAP Echo 的响应，不代表上层 Profile 或业务可用性；部分设备会限速或忽略 Echo 请求。
- **Fixture 写入的语义**：`ble-write-command` 仅针对固定 UUID 服务 `9fbb0001-6284-4e2e-9c8e-3b7a2d546f10` 与特征 `9fbb0002-6284-4e2e-9c8e-3b7a2d546f10`；API 接受（`api_accepted`）**不等于**目标逐条接收或处理，工具不验证目标 ACK；末值回读（`readback_match`）只是最后一次写入值观测，不是累计计数。需要目标侧日志或独立空口抓包来确认接收。
- **通用写入的语义**：`ble-write` 由操作员指定特征、载荷与模式并要求显式确认；写入成功（`with` 模式下目标 GATT 响应确认）不等于业务处理成功；`without` 模式无响应确认。
- **GATT 审计为只读且不配对**：`gatt-audit` 在单次未配对连接上只读枚举与有限读取（默认最多 64 次，最大 128 次），不调用配对、不写入、不订阅；已有系统绑定可能影响结果；读取成功仅证明该连接可读，不代表可写或业务可控制。
- **SDP 负载的首段解析边界**：`br-sdp` 固定查询单个 UUID16（默认 `0x110B` Audio Sink），最多请求 16 条记录；遇到 SDP continuation 会以 `needs_continuation` 停止，这是当前实现边界而非目标故障。
- **HCI 抓包的视角**：`capture.btsnoop` 由 `btmon -i <adapter> -w` 记录并限定到所选适配器，属于**本机主机—控制器 HCI 视角**，不是独立空口抓包；无法看到未经过本机控制器的空口流量，也不能证明射频层面的到达情况。`btmon` 需要 root / `CAP_NET_ADMIN`；若启动阶段不可用（缺少 `btmon`、权限不足或立即退出），任务自动降级为无抓包模式并在判读中记录原因；若 `btmon` 启动后停止时未产出有效文件，该次运行仍会标记为 `failed`。
- **串口 OTA 嗅探器不是 `hciN`**：`sniffers` 中列出的 nRF Sniffer、Ubertooth One、TI Sniffle 仅用于独立空口旁路抓包，不能作为本工具的测试适配器；其抓包数据不自动进入证据目录，需自行通过 Wireshark/`tshark` 保存与归档。
- **BTSnoop 解析为启发式摘要**：解析器对 HCI 命令/事件按固定偏移提取操作码与 ATT/SMP CID，可能受分片、加密或非标准抓包影响；解析警告（`warnings`）需结合原始抓包判读。
- **证据校验只证明完整性**：`POST /runs/{id}/verify` 仅核对 `manifest.json` 中文件的 SHA-256 与大小、是否缺失/多余；`manifest.json` 自身不包含自哈希。校验通过不代表测试结论正确、空口到达或目标状态被证明。
- **适配器与硬件边界**：`nRF52840 Dongle` 只有运行 Zephyr `hci_usb` 固件时才以 `2fe3:000b` 作为宿主机 `hciN` 适配器出现并承载内置 BLE Fixture；第三方无外部 32.768 kHz 晶振的板子需以 `CONFIG_CLOCK_CONTROL_NRF_K32SRC_RC=y` 构建，否则可能出现“能枚举为 `hciN`、Fixture 显示 ready，但空口无任何广播/扫描流量”的现象。`nRF52 Connectivity` 串口固件不可作为 `hciN`。BLE 5 特性与 BR/EDR 行为取决于芯片、固件与内核；容器需要宿主 `bluetoothd` 与 D-Bus，不替代宿主机驱动配置。
- **内存态任务**：任务快照与日志不持久化，容器重启后清空；证据运行目录持久化在 `/data/evidence`。

## 常见问题（FAQ）

**Q1：为什么宿主机自带的板载蓝牙没有出现在适配器列表里？**
默认 `BT_EXTERNAL_ONLY=true` 会按 sysfs 位置自动忽略主机内置/板载控制器（USB `removable=fixed` 或非 USB 总线），并透过 `ignored_internal` 字段与系统页提示透明展示。插入外置可插拔 USB 蓝牙 Dongle 后刷新即可；如需临时使用板载蓝牙，在 `.env` 设置 `BT_EXTERNAL_ONLY=false` 后重建容器。

**Q2：第三方 nRF52840 兼容板已经枚举为 `hciN`，Fixture 也显示 `fixture_ready`，但另一只适配器扫描不到它或 `btmon` 看不到任何 TX/RX 广播报文？**
这是典型的 32.768 kHz 低频时钟（LFCLK）失配：第三方板子通常没有外部 32.768 kHz 晶振，而默认 Zephyr 配置可能按外部晶振工作，导致 BLE 射频定时不成立——蓝牙控制器自身看起来正常，但空口没有可用载波。重新编译刷写 Zephyr `hci_usb` 并在 `prj.conf`/overlay 中加入 `CONFIG_CLOCK_CONTROL_NRF_K32SRC_RC=y`（必要时搭配 `CONFIG_CLOCK_CONTROL_NRF_K32SRC_ACCURACY=2`）即可修复；官方带晶振的 PCA10059 板无需此项。完整构建/DFU 步骤见 [docs/HARDWARE.md](docs/HARDWARE.md)，排障步骤见 [docs/DEPLOY.md](docs/DEPLOY.md)。

**Q3：对 Android/MIUI 目标执行 `l2ping` 丢包 100%，但 ACL 连接是成功的，为什么？**
部分 Android/MIUI 蓝牙协议栈忽略 L2CAP Echo 请求（不回复），因此 `l2ping` 100% 丢包并不等于链路不通。请改用 `br-sdp`（SDP ServiceSearch）或 `br-channel`（L2CAP 信道建立）验证目标可达性与经典蓝牙服务，并结合 `btmon` 抓包确认 ACL 层已建立。

**Q4：`GET /api/v1/system` 显示 `capture_available=false`，任务还能跑吗？**
可以。`BT_ENABLE_CAPTURE=true` 但 `btmon` 缺失、进程非 root 或权限不足（缺少 `CAP_NET_ADMIN`/`CAP_NET_RAW`）时，任务会自动降级为无抓包模式继续执行，判读中记录降级原因；只是不生成 `capture.btsnoop`。容器部署时确认 `privileged: true` 且 `BT_ENABLE_CAPTURE=true` 即可。

**Q5：启动 Fixture 后提示 `400 adapter ... does not support BLE peripheral/advertising required for Fixture mode`？**
所选适配器不支持 BLE 外设/可连接广播（例如纯 BR/EDR 卡或部分仅主模式控制器）。选择刷入 Zephyr `hci_usb` 的 nRF52840（`transport_mode=ble-only`、`supports_peripheral=true`）或支持广播的双模卡。

## 开发与测试

前置条件：Go 1.22+、Node.js 20+（npm）、GNU Make（可选）；单元测试不需要蓝牙硬件。

```bash
# 前端构建（Vue 3 + Vite -> web/dist）
make web

# 复制前端到 internal/webui/dist 供 go:embed 使用，并编译 bin/bluetooth-test-tool
make build

# 格式化检查 + go vet + go test -race + 前端构建
make check

# 单独测试 / 静态检查
make test         # go test -race -count=1 ./...
make vet
make fmt

# 本地运行（Linux，需 root 或 CAP_NET_ADMIN/CAP_NET_RAW；Windows 不适用）
sudo scripts/run.sh

# 辅助脚本语法检查（无需硬件）
python3 -m py_compile deploy/helper/bt_helper.py
```

API 与蓝牙逻辑的单元测试使用 `internal/testutil.FakeRunner` 模拟 `python3` / `sdptool` / `btmon` / `l2ping` 等命令输出，不依赖真实适配器或 BlueZ。编码约定（Go 标准库、禁止 shell 拼接、有界输入、适配器租约、证据封装）见 [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md)。

## 目录结构

```text
Bluetooth_Test_Tool/
├── .github/
│   ├── ISSUE_TEMPLATE/         # Bug / Feature YAML 表单与 config.yml
│   ├── PULL_REQUEST_TEMPLATE.md
│   ├── dependabot.yml          # GitHub Actions 与 npm 依赖月度更新
│   └── workflows/ci.yml        # CI：前端构建、gofmt、vet、race 测试、Python/Shell 语法、构建
├── cmd/server/                 # 服务入口、依赖装配与优雅退出
├── internal/
│   ├── api/                    # /api/v1 路由（含 Fixture / Sniffer / 策略）、校验、同源与令牌鉴权
│   ├── bluetooth/              # 适配器分类与租约、扫描、识别、负载、Fixture、OTA Sniffer、.pcap/.btsnoop 解析、证据
│   ├── config/                 # 环境变量配置
│   ├── job/                    # 内存任务管理器（快照、日志、取消、超时）
│   ├── sysop/                  # 外部命令执行与进程组控制（无 shell）
│   ├── system/                 # 主机、适配器、嗅探器与 11 项工具链并发探测
│   ├── testutil/               # 测试用 Fake Runner
│   └── webui/                  # go:embed 前端资源、ETag/304、SPA 回退、CSP
├── web/                        # Vue 3 + Vite 响应式前端（11 个视图、TargetQuickPick、CommandPalette、i18n）
├── deploy/
│   ├── docker/                 # Dockerfile（多阶段）、docker-compose.yml、entrypoint.sh
│   └── helper/                 # bt_helper.py（D-Bus/Bleak/Sniffer）与 requirements.txt
├── scripts/                    # install.sh、doctor.sh、smoke.sh、build.sh、run.sh、check.sh、deploy_to_remote.py、README.md
├── docs/                       # 架构、API、部署、开发、硬件、证据、安全文档
├── Makefile / VERSION / version.go
├── .env.example / .dockerignore / .gitattributes / .gitignore
├── CHANGELOG.md / CODE_OF_CONDUCT.md / CONTRIBUTING.md / SECURITY.md / LICENSE
└── README.md
```

## 文档

- [docs/README.md](docs/README.md) — 文档索引
- [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) — 系统架构、包职责、helper 协议、租约模型、任务生命周期、证据与 btsnoop 解析
- [docs/API.md](docs/API.md) — REST API 参考（端点、请求字段、默认值与范围、响应、状态码、示例）
- [docs/DEPLOY.md](docs/DEPLOY.md) — Docker & Linux 部署手册：卷与参数原因、镜像工具链、`.env`/镜像源、远程发布、升级回滚、备份恢复、验证清单与实战排障手册
- [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md) — 本地开发、构建、测试与编码约定
- [docs/HARDWARE.md](docs/HARDWARE.md) — 硬件套装 L1–L3+、nRF52840 `hci_usb` 编译/刷机配方、串口 OTA 嗅探器、BLE Fixture 要求与 USB 直通
- [docs/EVIDENCE.md](docs/EVIDENCE.md) — 运行目录、状态、指标、发现等级、校验语义与判读边界
- [docs/SECURITY.md](docs/SECURITY.md) — 授权使用策略、有界测试配置与上限、API 安全、数据与披露
- [scripts/README.md](scripts/README.md) — 部署、体检、构建、测试与冒烟脚本速查
- [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) — 社区行为准则
- [SECURITY.md](SECURITY.md) — 安全策略摘要与漏洞报告入口
- [CONTRIBUTING.md](CONTRIBUTING.md) — 贡献指南与提交约定
- [CHANGELOG.md](CHANGELOG.md) — 版本变更记录

## 安全与授权

本项目用于授权的蓝牙安全测试、设备验证与实验评估，能够向目标发送有界 SDP/L2CAP/GATT 协议负载并执行 GATT 写入。**只能在拥有或已获得明确书面授权的设备与射频环境中使用**，使用者需自行确保测试活动符合当地法律法规与授权范围。

服务默认无登录鉴权，请部署在隔离实验室内网；跨网访问请置于带认证与访问控制的反向代理之后。可按需设置 `BT_API_TOKEN` 启用令牌鉴权（`/api/v1/health` 豁免）；非 GET/HEAD/OPTIONS 的 `/api/` 请求受同源校验保护，跨源请求返回 `403`。详细策略、硬上限与证据完整性说明见 [docs/SECURITY.md](docs/SECURITY.md) 与 [SECURITY.md](SECURITY.md)。

## 贡献与许可

欢迎通过 Issue 与 Pull Request 参与改进，提交前请阅读 [CONTRIBUTING.md](CONTRIBUTING.md) 与 [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) 并运行 `make check`。请勿提交 `.env`、`data/`、证据目录、抓包文件或任何真实凭证、私有地址与设备 MAC。本项目基于 [MIT License](LICENSE) 开源。
