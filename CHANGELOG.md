# 更新日志

本项目遵循语义化版本；格式参考 Keep a Changelog。

## [Unreleased]

### 新增

- 系统性前端 UX 与交互逻辑优化：
  - **全局实时状态感知**：侧边栏与顶栏实时同步显示运行中的 OTA Sniffer（含帧数）与 BLE Fixture 状态；顶栏目标 pill 点击直达对应测试页并附带一键清除（`×`）按钮；命令面板（`Ctrl+K`）新增「空口 Sniffer 跟踪」、清除目标、切换宿主机内置蓝牙与一键停止运行中 Sniffer/Fixture。
  - **跨页无缝联动与内联选目标**：新增可复用 `TargetQuickPick` 组件，在 `BR/EDR`、`BLE` 与 `Capture` 跟踪模式输入框下方提供一键候选设备 chips（含运行中 `BTFixture` 与按 RSSI 排序的最近扫描设备）；`ScanView` 表格/详情抽屉、`BleView`、`FixtureView` 均新增一键跳转到空口 Sniffer 跟踪抓包入口。
  - **抓包工作台易用性与防误删**：支持 `?tab=ota&target=...&addr_type=...&label=...` 路由预填跟踪模式；点击「查看数据」「深度分析」自动平滑滚动至对应面板；已保存 `.pcap` 删除增加 `ConfirmModal` 二次确认；实时流与历史浏览新增「重置筛选」、规范分页函数及分析报告一键跳转「浏览清洗报文」。
  - **总览精简与流程/记录闭环**：移除总览页冗余「快速入口」卡片，功能可用性矩阵改为默认折叠、含就绪/受限/不可用计数筛选与直达入口；`WorkflowView` 集成内置蓝牙一键启用与 Sniffer 入口；`RunsView` 新增状态筛选 chips、详情平滑滚动与「重新执行」预填跳转；`JobsView` 新增直达证据运行记录链接。
- 原生集成 Nordic nRF52840 独立空口 BLE Sniffer（`1915:522a`）：
  - `deploy/helper/bt_helper.py` 新增 `sniffer` 子命令：自动探测可用 `/dev/ttyACM*` 串口（1 Mbaud SLIP 协议，支持 `REQ_SCAN_CONT` 全信道广播扫描与 `REQ_FOLLOW` 指定 MAC 跟踪），实时统计帧数/广播/数据/CRC/设备数，生成 Wireshark 兼容 `.pcap`（`LINKTYPE_NORDIC_BLE = 272`）。
  - 后端新增 `sniffer.go`、`ota_analyze.go` 及 API（`GET /api/v1/sniffer`、`POST /api/v1/sniffer/start`、`POST /api/v1/sniffer/stop`、`GET /api/v1/sniffer/log`、`GET /api/v1/sniffer/captures`、`GET /api/v1/sniffer/captures/{id}/download`、`DELETE /api/v1/sniffer/captures/{id}`、`POST /api/v1/analysis/ota`），调用 `tshark` 深度解析广播设备、信道、PDU、协议、明文 ATT、SMP 配对与安全发现。
  - 前端 `/capture` 升级为「抓包与空口嗅探」双标签工作台，提供实时抓包启停、日志、历史 `.pcap` 管理/下载/删除、外部 `.pcap/.pcapng` 上传分析及一键设为目标/跟踪抓包。
  - 新增**实时抓包与数据清洗监视器**：原始帧（自动修正 Nordic nRF52 v3 协议 1 字节 `S1` 填充以消除 Wireshark/tshark `Malformed Packet` 与 MAC 偏移）无损落盘 `.pcap`，同时在 helper 热路径做 250 ms 窗口解码、Vendor/设备名解析、广播去重折叠与 `LL Empty` 过滤（4 Hz 批量输出），后端维护 600 帧环形缓冲并提供 `GET /api/v1/sniffer/feed` 增量过滤接口；界面提供「实时报文流」与「活跃设备雷达」、CRC/RSSI/关键帧/关键字过滤、暂停/清空、点击展开 Hex/ASCII 载荷与 JSON/CSV 导出。
  - 新增**历史空口抓包直接浏览与清洗**：后端纯 Go 流式解析器（`ota_pcap.go`）与 `GET /api/v1/sniffer/captures/{id}/packets` 分页接口；已保存抓包列表新增「查看数据」按钮，无需下载到 Wireshark 或等待 `tshark` 即可直接查看、清洗、搜索、分页、展开 Hex/ASCII 载荷并导出历史 `.pcap` 的报文与设备汇总。
- 运行时内置蓝牙策略与智能推荐测试：
  - 新增 `POST /api/v1/adapters/policy` 运行时接口（持久化至 `<DataDir>/adapter_policy.json`），支持免重启一键启用/隐藏宿主机内置蓝牙卡（`external_only`）以及手动指定/恢复默认主卡（`preferred_adapter`）；启用内置卡时仍保持外置 USB Dongle 优先推荐，并为内置卡标注「宿主机内置」徽章与外设干扰提示。
  - 后端新增 `CapabilitiesSummary.Recommendations`（智能推荐测试方案），结合当前可用外置/内置 HCI 卡、BLE Fixture 承载卡与空口 Sniffer 自动输出带预填参数与推荐理由的执行入口；总览页展示「智能推荐测试方案」卡片，`AdapterSelect` 支持一键启用内置蓝牙，`ScanView` 支持 `?adapter=` 与 `?transport=` 预填。
- 已连接硬件设备全景与固件/用途识别：
  - 后端为 `Adapter`、`SnifferDevice` 新增 `firmware_zh`/`firmware_en`、`purpose_zh`/`purpose_en`、`usage_hint_zh`/`usage_hint_en`、`warning_zh`/`warning_en`（`Adapter`）、`actions` 字段，并新增 `DiscoverOtherBluetoothUSB()` / `other_usb` 检测 Nordic DFU（`1915:521f`）与 Connectivity 串口固件（`1915:520f` / `1915:c00a`）；`CapabilitiesSummary` 新增 `sniffer_count`、`other_usb_count`。
  - 总览页首屏指标卡改为展示外接 USB 硬件总数（HCI + 空口 Sniffer + 待刷固件），新增「已连接硬件设备全景与使用指南」卡片网格展示每台设备的固件、作用、执行指引、告警提示与直达操作按钮（含折叠的已忽略内置控制器说明）；顶栏 pill、系统页与硬件页同步一致展示。
- 内置「BLE Fixture 模式」：新增 `GET /api/v1/fixture`、`POST /api/v1/fixture/start`、`POST /api/v1/fixture/stop`、`GET /api/v1/fixture/log`。Python helper 新增常驻 `fixture` 子命令，通过 BlueZ D-Bus 注册测试服务、设备信息服务与可连接广播；暴露 `9fbb0001…` 测试服务、`9fbb0002…` 写入/回读特征、`2a00` 探针特征，实时统计目标端 `WriteValue` 与 `BTDS+seq` 末次序号。
- 控制台新增「BLE Fixture 模式」页面与导航：适配器/名称配置、启动/停止、目标地址、UUID、写入统计与实时日志；可一键跳转 BLE 测试并预填目标地址与场景。Fixture 运行期间通过 `ble-fixture` 租约独占适配器，停止或 helper 退出时自动释放。
- 文档与测试补充：API、架构、硬件指南同步 Fixture 协议与租约说明；新增 Fixture 请求校验、状态与租约冲突测试。
- 图形化「测试流程（操作与验证流程）」页面与导航：六步流程轨道（环境与适配器 → 准备目标/Fixture → 执行测试 → HCI 抓包 → 校验清单 → 报告归档）、BLE / BR/EDR 路径切换、实时步骤状态与进度、Fixture 启停、最近扫描候选设为目标、场景预填跳转、证据链路可视化、SHA-256 清单校验与报告下载；总览页增加测试流程入口。
- 主动硬件能力检测与 USB 串口 OTA 嗅探器自动识别：`/api/v1/adapters` 与 `/api/v1/system` 新增 `external_only`、`ignored_internal`、`sniffers`（`SnifferDevice`：Nordic nRF Sniffer `1915:522a`、Ubertooth One `1d50:6002`、TI CC1352/CC2652 Sniffle）与 `capabilities`（`CapabilitiesSummary` + 逐用例 `FeatureCapability`，含 `is_dos`/`category`/`status`/`eligible_adapters`/`recommended_adapter`）；控制台总览、系统页、硬件页展示嗅探器与能力状态。
- 适配器响应字段扩展：`location`、`external`、`transport_mode`、`detected_role`、`supports_bredr`、`supports_le`、`supports_advertising`、`supports_peripheral`、`usb.removable`、`supported_settings`、`current_settings`；`POST /api/v1/inspect` 的 BR/EDR 路径 best-effort 通过 `hcitool -i <adapter> name <address>` 解析远端设备名。
- 传输能力校验：扫描、识别、8 类测试与 Fixture 启动前校验适配器 `supports_bredr` / `supports_le` / `supports_peripheral` / 上电状态与本地地址，不匹配返回 `400`（`field: adapter` 或 `transport`）。
- 控制台 DoS / 非 DoS 标签与硬件套装指南：8 类用例在 UI 与 API 均明确标注是否属于有界 DoS 压测；硬件页展示 L1 / L2 / L3 / L3+ 套装分级、nRF52840 Zephyr `hci_usb` 第三方无晶振板 LFCLK 避坑提示与串口嗅探器列表。

### 修复与完善

- 修复 `scan-both` 推荐适配器顺序：优先 `primary_br`（若为双模卡），否则选择首个双模卡，避免 BT 4.0 卡抢占 BT 5.x 双模主测卡。
- 修复 helper 工作负载错误格式：`_format_error` 对 `RuntimeError`、`ValueError`、`TimeoutError` 直接输出干净的错误文本，与 `gatt-audit` 格式一致。
- 配置 `BT_DEFAULT_ADAPTER` 时 `/api/v1/adapters` 同时将该适配器作为 `recommended` 与默认值，避免系统内置 `hci0` 抢占外部 USB 主测适配器；适配器选择与 Fixture 跳转优先避开被占用/承载 Fixture 的控制器。
- 默认适配器选择按传输层自动推荐（BR/EDR → `primary_br`、BLE → `primary_ble`、Fixture → `fixture_host`），未配置 `BT_DEFAULT_ADAPTER` 时不再一律回退 `hci0`。
- `btmon` 抓包限定到所选适配器（`btmon -i <adapter> -w capture.btsnoop`），多卡主机不再混入其它控制器流量；`btmon` 缺失、无权限或启动即退出时自动降级为无抓包模式继续执行并在判读中记录原因。
- 任务 helper 与常驻 Fixture 统一传入 `--parent-pid`，父进程退出时自动结束，防止孤儿进程残留；Go 服务关闭时 `ShutdownGrace`（默认 15 秒）为 HTTP 关闭与任务排空分别设置独立超时。
- 控制台启动时恢复最近扫描结果；总览、命令面板与扫描页共享最新扫描数据；系统页适配器表改用实时适配器轮询数据。
- BLE/BR 页面响应路由查询变化（场景、目标、适配器），修复同页跳转不更新表单的问题；BLE Fixture 目标自动填入固定写入/回读特征并显示提示。
- 测试流程页按路径校验目标传输类型，切换 BLE/BR/EDR 时不再把不兼容目标显示为当前路径已完成；目标卡片与候选设备、场景链接适配器预填同步修正。
- BR/EDR SDP 与 L2CAP 信道建立的连接超时从 3 秒提高到 8 秒，避免 CSR 等控制器首次 page scan 略超 3 秒时误判失败；同步调整 `br-channel` 任务超时。
- 运行详情页展示清单校验错误明细；硬件指南同步 nRF52840 Zephyr `hci_usb` / 内置 Fixture 角色与推荐组合。

### 部署与 Docker

- 运行时镜像新增 `tshark`（构建前通过 debconf 非交互关闭 setuid 提示）、`python3-serial`、`pciutils`、`jq`，与既有 `bluez`/`btmon`/`sdptool`/`l2ping`/`hcitool`/`tcpdump`/`python3-dbus`/`python3-gi`/`bleak 3.0.2`/`usbutils`/`rfkill` 组成完整蓝牙与抓包工具链；运行时 ENV 补充 `BT_EXTERNAL_ONLY=true`。
- Compose 新增 `/dev:/dev` 挂载，支持热插拔 `/dev/ttyACM*` / `/dev/ttyUSB*` 串口嗅探器在容器内直接使用；`entrypoint.sh` 启动时打印可见 `hciN` 适配器、串口设备与 `tshark` 版本。
- `scripts/smoke.sh` 只读检查新增 `/api/v1/runs` 与 `/api/v1/fixture` 端点。
- 文档体系升级：`README.md` 重新定位为面向公开分享的独立工具链说明；`docs/DEPLOY.md` 重写为完整 Docker & Linux 部署手册（卷与参数原因、内置工具链、`.env`/国内镜像、远程部署、升级/回滚、备份/恢复、验证清单与 7 类实战排障）；`docs/HARDWARE.md` 新增 Zephyr `hci_usb` 编译/DFU 配方（`CONFIG_CLOCK_CONTROL_NRF_K32SRC_RC=y`）与串口 OTA 嗅探器章节；`docs/API.md` 同步新字段、错误与 `capabilities`/`sniffers` schema；`ARCHITECTURE` / `DEVELOPMENT` / `EVIDENCE` / `docs/README.md` 与 `CHANGELOG.md` 全部对齐。

## [0.1.0] - 2026-12-29

首个公开版本：单容器交付的蓝牙 / BLE 安全测试与证据归档平台。

### 新增

- **后端（Go 1.22，仅标准库）**
  - 环境变量配置（`BT_LISTEN`、`BT_API_TOKEN`、`BT_DATA_DIR`、`BT_EVIDENCE_DIR`、`BT_CAPTURES_DIR`、`BT_RUN_DIR`、`BT_HELPER`、`BT_HELPER_PYTHON`、`BT_ENABLE_CAPTURE`、`BT_DEFAULT_ADAPTER`、`TZ`）。
  - 适配器枚举（BlueZ D-Bus + sysfs USB/驱动信息）、推荐/默认适配器与进程内 per-`hciN` 独占租约（冲突返回 `409`）。
  - 有界设备发现（`POST /scan`，`transport` 支持 `both`/`bredr`/`le`，3–30 秒），最近扫描结果原子持久化到 `<BT_DATA_DIR>/scans/latest.json`，启动恢复。
  - 设备识别（`POST /inspect`）：BR/EDR SDP 枚举（`sdptool --xml` 解析、高风险 Profile 发现）与 BLE GATT 枚举/可选只读审计（Bleak）；高风险 Profile/HID/可写特征/未配对读取等发现与安全评级。
  - 8 类有界测试任务（`POST /tests/*`，返回 `202` 与任务快照）：`br-sdp`、`br-channel`、`l2ping`、`ble-read`、`ble-cycle`、`ble-write-command`（固定 Fixture UUID、BTDS+序号、同链路探针、显式确认）、`ble-write`（通用有界写入、显式确认）、`gatt-audit`（未配对只读审计）。
  - 内存任务管理器：任务状态（`running`/`succeeded`/`failed`/`canceled`/`timeout`）、增量日志（上限 512 KiB、ANSI 清理）、取消、超时、优雅退出；保留最近 100 个任务。
  - 证据流水线：每次运行生成 `plan.json`、`events.jsonl`、`worker.log`、`result.json`、`report.md`、`capture.btsnoop`（启用抓包时）、`manifest.json`；运行列表/详情/报告/白名单文件下载/SHA-256 校验/删除。
  - HCI 抓包：每个负载任务可选 `btmon -w` 记录主机—控制器抓包，分析摘要写入结果与报告（失败仅警告，不误判为测试结论）。
  - BTSnoop 解析器：支持 datalink 1001/1002/1003/1004（HCI H4）与 2001（BlueZ monitor），统计 HCI 命令/事件/ACL/SCO/ISO、LE Meta、ATT/SMP 操作、时间范围与警告；提供上传与运行内抓包分析接口（上传上限 64 MiB）。
  - 系统与工具链探测：主机/内核/OS/UID、11 项工具版本、helper 与 Bleak 状态、适配器与抓包可用性（20 秒缓存）。
  - API 安全：可选令牌鉴权（`Authorization: Bearer` / `X-API-Key`、常量时间比较、`/health` 豁免）、写请求同源校验（跨源 `403`）、请求体/上传限制、路径与文件名白名单、安全响应头与 panic 恢复。
  - 内嵌 WebUI：`go:embed` 静态前端、SHA-256 ETag/304、SPA 回退与严格 CSP。
- **Python 辅助程序（`deploy/helper/bt_helper.py`）**
  - D-Bus/BlueZ 适配器与扫描（必要时上电并在结果标记 `powered_on`，停止发现并清理）。
  - Bleak 3.0.2 GATT 枚举与只读审计、有界读取/写入/连接周期/Fixture 写入负载；流式 JSON 事件协议、停止标记与信号处理；同步命令 JSON 返回。
- **Vue 3 前端（Vite 6）**
  - 9 个视图：总览、扫描与识别、BR/EDR 经典蓝牙测试、BLE 低功耗蓝牙测试、BTSnoop 抓包分析、证据与运行记录、任务中心、系统与工具链、硬件与适配器指南。
  - 响应式桌面/平板/移动端布局、中英双语、浅色/深色主题、共享状态与实时轮询、任务日志查看、证据报告与文件下载/校验、抓包上传与运行内分析。
- **部署与脚本**
  - 单容器多阶段 Dockerfile（Ubuntu 24.04、Node 20.19.0、Go 1.22.12、BlueZ、Python helper venv）与 Compose（`network_mode: host`、`privileged`、`/dev/bus/usb`、`/run/dbus`、`bt-data:/data`、健康检查、端口 18081）。
  - `scripts/install.sh`（镜像源/端口/令牌/冒烟选项、`.env` 生成与权限 600、健康轮询）。
  - `scripts/deploy_to_remote.py`（SSH/SFTP 源码同步、排除敏感/大文件、远端 `.env` 生成与保留、远端构建/启动/健康检查/冒烟、`--no-build`/`--up`/`--smoke`）。
  - `scripts/build.sh`、`scripts/run.sh`、`scripts/smoke.sh`、`Makefile`、`.env.example`、CI 工作流。
- **文档**
  - `README.md`、`docs/ARCHITECTURE.md`、`docs/API.md`、`docs/DEPLOY.md`、`docs/DEVELOPMENT.md`、`docs/HARDWARE.md`、`docs/EVIDENCE.md`、`docs/SECURITY.md`、`docs/README.md`、`SECURITY.md`、`CONTRIBUTING.md`。

### 已知边界

- 仅提供有界正常协议负载；不包含畸形帧 Fuzzing、任意链路层注入或 RF 干扰；`completed` 不代表目标 DoS 或业务影响。
- `l2ping` 仅验证 L2CAP Echo；`ble-write-command` 不验证目标 ACK；`gatt-audit` 为未配对只读；证据 `verify` 仅证明完整性。
- HCI 抓包为主机—控制器视角，非独立空口抓包。
- 任务与租约仅保存在内存，重启清空；证据与最近扫描持久化于 `/data`。
