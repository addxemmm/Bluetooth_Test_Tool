# 更新日志

本项目遵循语义化版本；格式参考 Keep a Changelog。

## [Unreleased]

### 新增

- 内置「BLE Fixture 模式」：新增 `GET /api/v1/fixture`、`POST /api/v1/fixture/start`、`POST /api/v1/fixture/stop`、`GET /api/v1/fixture/log`。Python helper 新增常驻 `fixture` 子命令，通过 BlueZ D-Bus 注册测试服务、设备信息服务与可连接广播；暴露 `9fbb0001…` 测试服务、`9fbb0002…` 写入/回读特征、`2a00` 探针特征，实时统计目标端 `WriteValue` 与 `BTDS+seq` 末次序号。
- 控制台新增「BLE Fixture 模式」页面与导航：适配器/名称配置、启动/停止、目标地址、UUID、写入统计与实时日志；可一键跳转 BLE 测试并预填目标地址与场景。Fixture 运行期间通过 `ble-fixture` 租约独占适配器，停止或 helper 退出时自动释放。
- 文档与测试补充：API、架构、硬件指南同步 Fixture 协议与租约说明；新增 Fixture 请求校验、状态与租约冲突测试。
- 图形化「测试流程（操作与验证流程）」页面与导航：六步流程轨道（环境与适配器 → 准备目标/Fixture → 执行测试 → HCI 抓包 → 校验清单 → 报告归档）、BLE / BR/EDR 路径切换、实时步骤状态与进度、Fixture 启停、最近扫描候选设为目标、场景预填跳转、证据链路可视化、SHA-256 清单校验与报告下载；总览页增加测试流程入口。
 
 ### 修复与完善

- 配置 `BT_DEFAULT_ADAPTER` 时 `/api/v1/adapters` 同时将该适配器作为 `recommended` 与默认值，避免系统内置 `hci0` 抢占外部 USB 主测适配器；适配器选择与 Fixture 跳转优先避开被占用/承载 Fixture 的控制器。
- 控制台启动时恢复最近扫描结果；总览、命令面板与扫描页共享最新扫描数据；系统页适配器表改用实时适配器轮询数据。
- BLE/BR 页面响应路由查询变化（场景、目标、适配器），修复同页跳转不更新表单的问题；BLE Fixture 目标自动填入固定写入/回读特征并显示提示。
- 测试流程页按路径校验目标传输类型，切换 BLE/BR/EDR 时不再把不兼容目标显示为当前路径已完成；目标卡片与候选设备、场景链接适配器预填同步修正。
- BR/EDR SDP 与 L2CAP 信道建立的连接超时从 3 秒提高到 8 秒，避免 CSR 等控制器首次 page scan 略超 3 秒时误判失败；同步调整 `br-channel` 任务超时。
- 运行详情页展示清单校验错误明细；硬件指南同步 nRF52840 Zephyr `hci_usb` / 内置 Fixture 角色与推荐组合。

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
