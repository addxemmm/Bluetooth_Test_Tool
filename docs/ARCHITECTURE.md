# 系统架构

Bluetooth Test Tool 是单进程、单容器交付的蓝牙安全测试平台：Go 后端提供 `/api/v1` 与内嵌前端，Python 辅助程序通过宿主 D-Bus/BlueZ 与 Bleak 执行蓝牙操作，`btmon`、`sdptool`、`l2ping`、`hcitool` 与 `tshark` 等作为系统工具由 Go 后端或容器内工具链直接调用。镜像内置完整蓝牙/抓包工具链（`bluez`、`btmon`、`tshark`、`tcpdump`、`python3-dbus`、`python3-gi`、`python3-serial`、`bleak 3.0.2`、`usbutils`、`pciutils`、`jq`、`rfkill`），Compose 透传 `/dev:/dev` 以支持热插拔串口嗅探器。

## 总体结构

```mermaid
flowchart TB
  subgraph Browser["浏览器"]
    UI["Vue 3 SPA<br/>11 个视图 / 中英双语 / 主题"]
  end

  subgraph Go["Go 进程 (bluetooth-test-tool)"]
    WebUI["internal/webui<br/>go:embed + ETag + SPA 回退 + CSP"]
    API["internal/api<br/>路由 / 鉴权 / 同源 / 校验 / 错误映射"]
    BTM["internal/bluetooth.Manager<br/>租约 / 扫描 / 识别 / 负载 / 证据 / btsnoop<br/>适配器分类 / capabilities / sniffers"]
    JOB["internal/job.Manager<br/>内存任务 / 日志 / 取消 / 超时"]
    SYS["internal/system.Service<br/>工具链与 helper 探测（20s 缓存）"]
    EXEC["internal/sysop<br/>无 shell 命令执行 / 进程组控制"]
    CFG["internal/config<br/>环境变量"]
  end

  subgraph Host["宿主机 / 容器运行环境"]
    Helper["Python helper<br/>bt_helper.py<br/>python3-dbus + Bleak 3.0.2"]
    Tools["sdptool / l2ping / btmon -i / hcitool / tshark"]
    DBus["host bluetoothd<br/>/run/dbus"]
    HCI["hci0 / hci1 控制器"]
    Sniffer["USB 串口 OTA 嗅探器<br/>/dev/ttyACM*（/dev:/dev 透传）"]
    Data["/data<br/>scans / evidence / captures"]
  end

  UI --> WebUI --> API
  API --> BTM
  API --> SYS
  BTM --> JOB
  SYS --> BTM
  BTM --> EXEC
  SYS --> EXEC
  EXEC --> Helper
  EXEC --> Tools
  Helper --> DBus --> HCI
  Tools --> HCI
  BTM --> Sniffer
  BTM --> Data
```

- 端口与进程：一个 Go 进程同时服务静态前端与 `/api/v1`；无数据库、无消息队列、无后台守护进程。
- 前端构建：Vite 输出到 `web/dist`，`make build` / Dockerfile 将其复制到 `internal/webui/dist`，由 `//go:embed all:dist` 打包进二进制。
- 宿主机集成：容器使用 `network_mode: host`、`privileged: true`，挂载 `/dev:/dev`（热插拔 `/dev/ttyACM*`/`/dev/ttyUSB*` 串口嗅探器与设备节点）、`/dev/bus/usb`、`/run/dbus` 与 `bt-data:/data`。容器内不启动也不重启 `bluetoothd`，不修改 `rfkill` 状态。默认 `BT_EXTERNAL_ONLY=true`，仅使用外置可插拔 USB Dongle。

## 包职责

| 包 | 职责 |
| --- | --- |
| `cmd/server` | 装配配置、Job 管理器、蓝牙管理器、系统服务、API 与 WebUI；监听 HTTP；SIGINT/SIGTERM 时先取消基础 context 并关闭 HTTP 服务器，再 `bt.Close()` 与 `jobs.Shutdown`；HTTP 关闭与任务排空各自使用独立的 `ShutdownGrace`（默认 15 秒）超时，Compose 的 `stop_grace_period: 25s` 提供外层余量 |
| `internal/api` | 注册 `/api/v1` 路由（含 Fixture、OTA Sniffer 与运行时适配器策略）；统一中间件（路径规范化、`X-Content-Type-Options: nosniff`、`Referrer-Policy: no-referrer`、`Cache-Control: no-store`、写请求同源校验、可选令牌鉴权、panic 恢复与访问日志）；JSON 解码（4 MiB 上限、拒绝尾随数据）；领域错误到 HTTP 状态码映射 |
| `internal/bluetooth` | 配置与版本；适配器枚举、USB sysfs 位置判定（`external`/`internal`）、运行时策略持久化（`adapter_policy.json`）与 `btmgmt info` 传输能力分类；`hciN` 适配器租约；硬件拓扑、智能推荐与逐用例能力矩阵（`EvaluateCapabilities`）；USB 串口 OTA 嗅探器与待刷设备只读扫描（`DiscoverSniffers` / `DiscoverOtherBluetoothUSB`）；nRF52840 空口 Sniffer 管理、600 帧实时清洗缓冲（`sniffer.go`）、`tshark` 深度分析（`ota_analyze.go`）与纯 Go 流式 DLT 272 `.pcap` 解析器（`ota_pcap.go`）；扫描、SDP/GATT 识别与发现；8 类有界负载、Fixture 托管、`btmon -i <adapter> -w` 抓包与降级；证据目录、报告、manifest 与校验；BTSnoop 解析 |
| `internal/job` | 内存任务管理器：最多保留 100 个已完成任务；每个任务带 context 超时/取消；日志最多 512 KiB，清理 ANSI 转义；快照安全序列化；`Shutdown` 拒绝新任务并等待运行中任务结束 |
| `internal/sysop` | `Runner` 接口及 `ExecRunner`：以参数数组直接执行外部命令（不经 shell）、超时控制、Linux 进程组中断（SIGINT）与强制终止（SIGKILL）；`ManagedCommand` 创建独立进程组 |
| `internal/config` | 读取 `BT_*` 环境变量并设置默认值；确定目录；`EnvPort` 从监听地址解析端口供健康检查使用 |
| `internal/system` | 探测主机、内核、OS、UID、11 项工具（`bluetoothctl`、`btmgmt`、`btmon`、`sdptool`、`l2ping`、`python3` 为必需，其余为可选）、Python helper 与 Bleak 版本、适配器列表与 `ignored_internal`、串口嗅探器 `sniffers`、`capabilities`、抓包可用性；结果缓存 20 秒 |
| `internal/webui` | 提供内嵌前端静态文件（预计算 Content-Type 与 SHA-256 ETag，支持 `If-None-Match`/304）、SPA 回退与内容安全策略；将 `/api/` 转发给 API handler |
| `internal/testutil` | 测试用 `FakeRunner`，按命令名/完整命令行返回预设输出并记录调用 |
| `deploy/helper` | `bt_helper.py`：适配器/扫描/GATT 同步命令、6 个流式负载子命令、常驻 `fixture` 子命令与 nRF52840 `sniffer` 采集清洗子命令（均支持 `--parent-pid`）；`requirements.txt` 固定 `bleak==3.0.2`（`python3-dbus`、`python3-gi`、`python3-serial` 来自系统包） |
| `web` | Vue 3 + Vue Router 4 + Vite 6 控制台；`api.js` 封装所有 API；`store.js` 管理共享状态、适配器/嗅探器/Fixture/Target 状态与轮询；`i18n.js` 中英文；11 个视图（总览、测试流程、扫描与识别、BR/EDR、BLE、BLE Fixture、抓包与空口嗅探、证据与运行、任务中心、系统与工具链、硬件与适配器指南） |

## 前后端边界

- 前端仅通过同源 `/api/v1` 与后端通信，不直接访问 D-Bus 或系统工具。`ApiError` 保留 HTTP 状态码、业务码与响应体。
- 后端返回 JSON 错误统一为 `{"code": status*100+1, "message": "..."}`；校验错误额外包含 `"field"`。
- 前端构建依赖不参与 Go 编译；Go 端构建仅依赖标准库。`internal/webui/dist` 若未构建则前端不可用，但 API 仍可工作。
- 前端视图：总览、测试流程（操作与验证流程）、扫描与识别、BR/EDR 测试、BLE 测试、BLE Fixture 模式、BTSnoop 抓包分析、证据与运行记录、任务中心、系统与工具链、硬件与适配器指南。
- 测试流程页以六步图形化流程展示：环境与适配器、准备测试目标（BLE Fixture 或 BR/EDR 目标）、执行测试场景、HCI 抓包与结果、SHA-256 清单校验、报告与运行记录；按 BLE / BR/EDR 路径聚合现有适配器、Fixture、扫描、任务与运行 API 的实时状态，并可执行启动/停止 Fixture、设置目标、跳转测试、校验清单等操作。

## Python 辅助程序协议

入口：`<BT_HELPER_PYTHON> -u <BT_HELPER> <subcommand> [args...]`（`PYTHONUNBUFFERED=1`）。stdout 只承载协议输出，日志/第三方库信息写入 stderr；启动 locale/编码由 Python 默认处理，输出 `ensure_ascii=False` 的 UTF-8 JSON。

### 同步子命令（单个 JSON 文档）

| 子命令 | 参数 | 结果 |
| --- | --- | --- |
| `adapters` | 无 | `{ok, error, adapters:[...]}`；Go 端超时 10 秒 |
| `scan` | `--adapter`（默认 `hci0`）、`--transport both\|le\|bredr`、`--duration`（秒） | `{ok, error, adapter, transport, duration_ms, powered_on, devices:[...]}`；Go 端超时 `duration + 20` 秒 |
| `gatt-inspect` | `--adapter`、`--address`、`--audit`、`--max-reads`（默认 64）、`--timeout`（默认 8 秒） | `{ok, error, stage, address, adapter, name, services:[...], read_audit:[...], audit}`；Go 端超时 30 秒 |

Go 端 `runHelperSync` 行为：先检查 helper 脚本与解释器文件存在；执行后若 stdout 为空则用 stderr 生成错误；若 JSON 含 `ok=false` 且 `error` 非空则返回 `UpstreamError`；退出码非 0 也返回 `UpstreamError`；否则把原始 stdout 交回调用方解析。

### 流式子命令（逐行 JSON 事件）

`br-sdp`、`br-channel`、`ble-read`、`ble-cycle`、`ble-write-command`、`ble-write` 以逐行 JSON 写入 stdout，每行至少包含 `event`，通常包含 `utc` 与 `monotonic_ns`。所有流式负载必需 `--stop-file <path>`；Go 端同时传入隐藏参数 `--parent-pid <go-pid>`，helper 在循环/等待中检查 `os.getppid()` 是否仍等于该值，父进程异常退出时自动结束，避免孤儿进程残留。

- Go 端 `runHelperWorkload` 同时读取 stdout/stderr：含 `event` 的 JSON 行追加到 `events.jsonl` 并以可读格式镜像到任务日志；非 JSON 行与 stderr 写入 `worker.log`（stderr 行带 `[stderr]` 前缀）并镜像到任务日志。
- `fixture` 是常驻流式子命令，不使用 `--stop-file`：在指定适配器注册 BlueZ GATT Application（`LEAdvertisingManager1.RegisterAdvertisement` 与 `GattManager1.RegisterApplication`），输出 `fixture_start`、`fixture_gatt_registered`、`fixture_ready`、`fixture_write`、`fixture_error`、`fixture_stopped` 事件。Go `Manager` 读取事件更新 Fixture 状态/写入计数并保留最近 96 KiB 日志；同样传入 `--parent-pid <go-pid>`，父进程退出时 helper 自动结束；SIGINT/SIGTERM 停止，进程退出时自动释放适配器租约。
- 最后一个 `worker_end` 事件给出 `status`（`completed` / `needs_continuation` / `interrupted` / `error_stop`）与 `error`/`detail`。
- 退出码约定：`0` → `completed`；`2` → `needs_continuation`；`130` → `interrupted`；其它非零 → `error_stop`。
- 取消机制：当任务 context 被取消（用户取消或超时）时，Go 端写入 stop 文件并等待最多 3 秒让 helper 优雅退出；超时则终止进程组。helper 在每次循环/等待中轮询 stop 文件、父进程存活（`--parent-pid`）与信号（SIGINT/SIGTERM）。
- 速率是提交/API 调度预算而非空口实测 PPS；helper 不追赶突发（slow 后不回补）。

## 适配器租约模型

- 租约保存在 `bluetooth.Manager.leases`（`map[adapterID]*LeaseInfo`），字段：`job_id`、`kind`、`title`、`since`。仅在进程内存中，重启清空。
- 内置 BLE Fixture：`POST /api/v1/fixture/start` 校验适配器后以 `kind=ble-fixture` 获取租约，常驻 helper 退出或 `POST /api/v1/fixture/stop` 时释放；Fixture 运行期间其它操作不能占用同一适配器。同一时刻只允许一个内置 Fixture。
- 触发点：
  - `scan` 与 `inspect`：请求开始时 `AcquireLease(adapter, "sync-<8hex>", kind, title)`，请求结束 `defer ReleaseLease`；整个同步请求期间独占适配器。
  - 测试任务：`beginJob` 先生成 `run_id` 并创建证据目录、写入 `plan.json`，再获取租约（`jobID` 暂用 `sync-<8hex>`），随后启动任务并 `UpdateLeaseJob` 关联真实 job ID；若租约获取失败会删除刚创建的证据目录。任务 goroutine 结束时 `defer ReleaseLease(adapter, "")` 释放。
- 冲突：同一 `adapter` 已有租约时返回 `ConflictError`，API 映射为 `409`，消息形如 `adapter hci0 is busy with <title> (<holder-job-id>)`；测试启动失败时清理已创建的证据目录。
- 可见性：`GET /adapters` 为每个适配器附带 `busy_by`（`LeaseInfo`，空闲为 `null`）；推荐适配器优先级：`BT_DEFAULT_ADAPTER`（存在于列表时）→ 已上电且空闲的双模 BT 5.x（`version>=9`）→ 已上电且空闲的双模 → 已上电且空闲 → 列表首个适配器；`default` 与 `recommended` 一致（`BT_DEFAULT_ADAPTER` 不存在时回退推荐值；列表为空且 `BT_EXTERNAL_ONLY=false` 时为 `hci0`）。
- 限制：租约为进程内、per-ID 字符串匹配，不跨进程/跨容器协调，也不替代宿主机 `bluetoothd` 自身状态管理。

### 适配器分类、能力矩阵与串口嗅探器

- **位置判定**：`Adapters()` 读取 `/sys/class/bluetooth/<id>` 的 USB 祖先节点与驱动名，得出 `usb{vid,pid,product,manufacturer,serial,removable}`、`driver` 与 `location`（`external` / `internal` / `unknown`）。USB 设备且 `removable=fixed` 或非 USB 总线（PCI/SDIO/UART/ACPI）判为 `internal`。`BT_EXTERNAL_ONLY=true` 时 `internal` 控制器不进入 `adapters`，而是放入 `ignored_internal`。
- **传输能力**：解析 `btmgmt info` 的 supported/current settings（`supported_settings` / `current_settings`），据此填充 `supports_bredr`、`supports_le`、`supports_advertising`、`supports_peripheral`、`transport_mode`（`dual` / `ble-only` / `bredr-only` / `unknown`）与 `detected_role`（`dual-primary` / `bredr-workhorse` / `ble-fixture-host` / `ble-controller` / `bredr-controller` / `unknown`）；无 `btmgmt` 时用角色/Class/厂商启发式回退。扫描、识别、测试与 Fixture 在启动前校验对应能力，不匹配返回 `400`。
- **能力矩阵**：`EvaluateCapabilities` 根据当前适配器、`BT_DEFAULT_ADAPTER`、抓包可用性与工具链可用性，输出 `topology`、`primary_br` / `primary_ble` / `fixture_host` 与 `features`（`scan-*`、`inspect-*`、`ble-fixture*`、`hci-capture` 及 8 个用例的 `available` / `status` / `is_dos` / `category` / `eligible_adapters` / `recommended_adapter`）。`GET /api/v1/adapters` 与 `GET /api/v1/system` 均返回该结构。
- **串口嗅探器**：`DiscoverSniffers()` 只读扫描 `/sys/bus/usb/devices/*`（跳过接口目录），按 VID:PID 与 product 识别 `nrf-sniffer-ble`（`1915:522a`）、`ubertooth`（`1d50:6002`）与 `ti-sniffle`，收集 `<usbDir>/<iface>/tty/*` 或 `ttyUSB*` 下的 `/dev/ttyACM*` / `/dev/ttyUSB*` 端口（排序去重），返回非空切片（无设备时为 `[]`）。结果写入 `AdapterList.sniffers` 与 `Snapshot.sniffers`；嗅探器不进入 `adapters`、不参与租约。

## 任务生命周期

`job.Manager` 维护每个任务的状态机：`running` → `succeeded` | `failed` | `canceled` | `timeout`。若启动的 run 返回 `nil` 则 `succeeded`；context 超时且 `Spec.SuccessOnTimeout=false` → `timeout`；context 被取消 → `canceled`；其它错误 → `failed`。

测试请求处理流程：

1. API 解码 JSON（4 MiB 上限）并调用 `bluetooth.Manager.Start*`。
2. `Start*` 校验并归一化参数（默认值、范围、MAC/适配器/特征格式、必要的 `confirm` 标志）。
3. 查询适配器列表并验证 `adapter` 存在；BR/EDR 负载要求 `supports_bredr=true` 且本地蓝牙地址非空；BLE 负载要求 `supports_le=true` 且 `Powered=true`；不满足返回 `400`。未指定 `adapter` 时按 `BT_DEFAULT_ADAPTER` → 传输层推荐（`primary_br` / `primary_ble` / `fixture_host`）→ `recommended` → `hci0` 解析默认适配器。
4. `beginJob`：生成 `run_id` 与证据目录，写 `plan.json`（含请求字段、`run_id`、`case`、`schema_version: 1`、`created_at`、`tool_version` 及额外计划字段如 `adapter_address`、`capture`、`limits`）；获取适配器租约（失败则删除证据目录并返回 `409`）；`jobs.StartE` 启动 goroutine（使用 `context.Background()` 与独立超时，不随 HTTP 请求取消）。
5. API 立即返回 `202` 与 `{"job": Snapshot}`。
6. goroutine 内：如启用抓包先启动 `btmon -i <adapter> -w <evidence-dir>/capture.btsnoop`（启动失败则降级为无抓包并在判读中记录）；执行 helper 流式负载或 `l2ping`；停止抓包并解析 btsnoop；归并指标、发现与判读；封装证据（写 `result.json`、`report.md`、`manifest.json`）。
7. 任务结束时更新 `exit_code`、`result`、`error` 与最终状态；结果中内嵌工作负载状态（`run_id`、`status`、`metrics`、`findings`、`capture_summary`、`report_url`、`evidence_dir`、`files` 等）。

任务快照 `Snapshot` 字段：

| 字段 | 说明 |
| --- | --- |
| `id` | 12 位十六进制随机任务 ID |
| `kind` / `title` | 用例标识（如 `l2ping`）与中文标题 |
| `command` | 展示用命令行（参数已格式化为可读形式，不执行 shell） |
| `status` | `running` / `succeeded` / `failed` / `canceled` / `timeout` |
| `started_at` / `ended_at` | 起止时间（`ended_at` 仅结束后出现） |
| `elapsed_ms` | 已运行或总耗时 |
| `exit_code` | 底层工具退出码（如有记录） |
| `error` | 失败/取消错误信息 |
| `result` | 结果映射（含证据运行信息） |
| `log_bytes` | 当前保留日志字节数（上限 524288） |
| `truncated` | 日志超过上限被截断时为 `true` |

工作负载结果状态（`result.status` 与 `result.json.status`）取值：`completed`、`needs_continuation`、`failed`、`interrupted`、`timeout`。注意 `needs_continuation` 与 `interrupted`/`timeout` 的映射：`needs_continuation` 返回 `nil` 错误，因此任务快照为 `succeeded`；`timeout` 时任务为 `timeout`；`interrupted` 由取消导致时任务为 `canceled`。

任务日志：`Job.Write` 清除 ANSI 转义、把 `\r` 归一为 `\n`，最多保留 512 KiB（超出追加 `[log truncated]` 并置 `truncated`）。`GET /jobs/{id}/log?offset=N` 从字节偏移 N 返回增量 chunk 与 `next_offset`。

## HCI 抓包流程

当 `BT_ENABLE_CAPTURE=true` 时，每个负载任务（`br-*`、`l2ping`、`ble-*`、`gatt-audit`）在开始执行前尝试启动 `btmon -i <adapter> -w <evidence-dir>/capture.btsnoop`（限定到任务所选适配器，避免多卡场景混入其它控制器的 HCI 流量）：

1. 若 `btmon` 缺失、进程无权限或启动后 250 ms 宽限期内提前退出，`startHCICapture` 返回错误，任务**不失败**，而是降级为无抓包模式继续执行，并在任务日志与 `interpretation` 中记录降级原因（不产生 `capture.btsnoop`）。
2. 负载结束后向 `btmon` 发送 SIGINT 让 btsnoop 缓冲区落盘，最多等待 3 秒；未退出则强制终止进程组。
3. 校验抓包文件存在且不小于 16 字节（btsnoop 头）；不满足则视为抓包失败（运行标记为 `failed` 并在 `result.error` 记录）。
4. 调用 `AnalyzeBTSnoopFile` 生成 `capture_summary` 附加到 `TestResult` 与报告中；解析失败仅追加判读警告（`HCI 抓包分析未完成: ...`），不单独使工作负载失败。
5. `gatt-audit` 等同步 helper 执行期间同样在外部包一层 `btmon -i <adapter> -w` 抓包，并遵循相同的启动失败降级规则。

## 证据与 manifest 流水线

1. `newRunPaths` 创建 `/data/evidence/<run_id>/`，写 `plan.json` 并创建空 `events.jsonl`。
2. 执行期间：流式 helper 或 `l2ping` 写 `worker.log`、`events.jsonl`；`btmon` 写 `capture.btsnoop`。
3. `sealRun`：
   - 生成 `report.md`（6 节：计划与参数、执行摘要、安全发现、HCI 抓包摘要（可选）、判读边界、证据文件）；
   - 原子写入 `result.json`（先写 `.tmp` 再重命名）；
   - 遍历运行目录中所有普通文件（排除 `manifest.json` 与 `*.tmp`），计算 SHA-256 与大小，按文件名排序写入 `manifest.json`（含 `run_id`、`algorithm: "sha256"`、`created_at`、`files[]`）；
   - 返回文件列表时追加 `manifest.json` 自身的 SHA-256（`manifest.json` 不包含自哈希）。
4. 校验 `verifyManifest`：读取 `manifest.json`，核对 `run_id` 与目录名、文件名安全性（禁止路径分隔符与 `..`）、每个条目是否存在/大小一致/SHA-256 一致；再检查目录内是否存在未列入清单的普通文件（排除 `manifest.json` 与 `*.tmp`）。
5. 运行查询：`GET /runs` 只读取每个 `<valid-run-id>/result.json`（目录名需匹配 `^\d{8}-\d{6}-[0-9a-f]{4}$`），损坏或缺失的目录跳过；`GET /runs/{id}` 返回 result、plan、文件列表（全部普通文件的实时 SHA-256）与 manifest 校验状态。
6. 文件访问：`RunFilePath` 只允许 7 个白名单文件名（`plan.json`、`events.jsonl`、`result.json`、`report.md`、`manifest.json`、`worker.log`、`capture.btsnoop`），其它名称返回 `400`。

## BTSnoop 解析器行为

实现位于 `internal/bluetooth/btsnoop.go`，输入为 `io.Reader`（上传临时文件或运行内抓包文件）。

### 文件头（16 字节，大端）

| 偏移 | 字段 | 解析 |
| --- | --- | --- |
| 0–7 | magic | 必须为 `btsnoop\0`，否则报错 `not a btsnoop capture (missing btsnoop magic)` |
| 8–11 | version | 非 `1` 时添加警告并继续尽力解析 |
| 12–15 | datalink | 支持 `1001`、`1002`、`1003`、`1004`、`2001`；其它值添加警告并按 HCI H4 处理 |

### 记录（24 字节头，大端）

每条记录头字段：`orig_len`(4)、`incl_len`(4)、`flags`(4)、`drops`(4)、`timestamp`(8)。`incl_len > 1<<22` 时警告并停止；头部或载荷截断时警告并停止（保留已解析部分）。

- **datalink 1001（及 1002/1003/1004，按 H4 处理）**：载荷首字节是 HCI 包类型：`0x01` 命令、`0x02` ACL、`0x03` SCO、`0x04` 事件、`0x05` ISO，其它计入 `other` 与 `invalid`。
- **datalink 2001（BlueZ monitor）**：`flags` 低 16 位是 monitor opcode，高 16 位是控制器 index；opcode 映射为 HCI 类型字节并前置到载荷：
  - `2` → `0x01` 命令；`3` → `0x04` 事件；`4/5` → `0x02` ACL TX/RX；`6/7` → `0x03` SCO TX/RX；`18/19` → `0x05` ISO TX/RX；`22/23` → `0xFF` Vendor TX/RX；
  - 其它 opcode（控制/索引/注释记录）被跳过，不计入包数。

### 包分类与计数

- `0x01` 命令：opcode 取载荷字节 `[1:3]`（小端），查表命名（未收录显示 `Opcode 0xXXXX`）。
- `0x04` 事件：code 为字节 `1`，查表命名；当 code=`0x3E`（LE Meta Event）且载荷长度 ≥4 时，以字节 `3` 作为子事件查表。
- `0x02` ACL：当载荷长度 ≥10 时按固定偏移读取 L2CAP CID（字节 `[7:9]`，小端）与首字节 opcode（字节 `9`）：CID `0x0004` 归入 ATT 操作统计，CID `0x0006` 归入 SMP 操作统计。该偏移假设 ACL 为未分片单包，属于启发式摘要。
- 其余类型直接计数：SCO、ISO、Other。

### 时间戳与输出

- 时间戳按启发式格式转换：`60e15..80e15` 视为公元 0 年起的微秒；`1e15..10e15` 视为 Unix 微秒；`>= 1<<62` 视为 `(秒 << 32) | 微秒`；其余按 Unix 微秒处理，输出 RFC3339Nano（UTC）。
- `TopCommands`、`TopEvents`、`LEMeta`、`ATTOps`、`SMPOps` 按次数降序、名称升序排序，各保留前 20 项。
- 警告包含：不支持的版本、非常规 datalink、记录头/载荷截断、非法 `incl_len`、抓包无数据包、未知或截断的 HCI 类型计数。
- 结果结构 `HCIResult`：`ok`、`format`、`version`、`datalink`、`packets`、`bytes`、`hci{commands,events,acl,sco,iso,other}`、`top_commands`、`top_events`、`le_meta`、`att_ops`、`smp_ops`、`first_ts`、`last_ts`、`warnings`。对 HCI 类型为 `0xFF`（Vendor）的包计入 `other`（与普通未知类型相同）。

## 安全控制要点

- 外部命令全部以参数数组执行，不经 shell；helper 参数仅接受经验证的类型（MAC、`hciN`、UUID/句柄正则、十六进制载荷、有界数值）。
- 写操作硬门槛：`ble-write-command` 必须 `confirm_fixture=true`；`ble-write` 必须 `confirm=true` 且载荷 1–512 字节。
- 请求体与上传大小上限；multipart 临时文件创建在 `BT_RUN_DIR` 并在请求结束删除；运行 ID 与文件名正则/白名单校验防止路径穿越。
- 写请求同源校验：拒绝 `Sec-Fetch-Site: cross-site`、`Origin: null` 及 Origin 主机/scheme 与请求不一致的请求（`403`）；支持 `X-Forwarded-Proto`。
- API 令牌使用常量时间比较；仅 `/api/v1/health` 豁免。
- 详见 [SECURITY.md](SECURITY.md) 与仓库根目录 [SECURITY.md](../SECURITY.md)。
