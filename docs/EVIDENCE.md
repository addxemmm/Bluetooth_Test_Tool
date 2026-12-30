# 证据与运行记录

每次有界测试任务在 `<BT_EVIDENCE_DIR>/<run_id>/`（容器默认 `/data/evidence/<run_id>/`）生成一个自包含的运行目录。`run_id` 格式为 `YYYYMMDD-HHMMSS-<4 位十六进制>`。任务在内存中结束后可通过 `result.run_id` 找到对应目录；目录持久化在 `bt-data` 卷中，容器重启后仍可通过「证据与运行记录」查询与校验。

## 运行目录文件

| 文件 | 生成时机 | 内容 |
| --- | --- | --- |
| `plan.json` | 任务创建时（获取适配器租约前） | 测试计划：请求字段（规范化后）、`run_id`、`case`、`schema_version: 1`、`created_at`、`tool_version`，以及附加字段：`adapter_address`（BR/EDR 用例）、`capture`（是否启用抓包）、`limits`（用例上限说明）、`l2ping_delay_s` / `l2ping_timeout_s` / `l2ping_args`（`l2ping`）、`payload_bytes`（`ble-write`）、`fixture_service` / `fixture_characteristic`（`ble-write-command`）。写入是原子替换（`.tmp` → 重命名） |
| `events.jsonl` | 任务创建时创建为空文件；执行期间追加 | 每行一个 JSON 事件（含 `event`、通常含 `utc` 与 `monotonic_ns`）。流式 helper 负载与 `l2ping` 写入；`gatt-audit` 不追加（可能为空文件） |
| `worker.log` | 流式 helper 负载或 `l2ping` 启动时创建并追加 | 底层过程原始 stdout 行与带 `[stderr]` 前缀的 stderr 行（ANSI 未在此处理；任务日志会清理）。`gatt-audit` 使用同步 helper，不生成该文件 |
| `result.json` | 任务封装证据时 | 结构化测试结果 `TestResult`（状态、目标、耗时、指标、发现、判读、抓包摘要、错误、版本、`data` 等） |
| `report.md` | 任务封装证据时 | 人类可读 Markdown 报告（计划、摘要、发现、HCI 抓包摘要、判读边界、证据文件说明） |
| `capture.btsnoop` | `BT_ENABLE_CAPTURE=true`、`btmon -i <adapter> -w <path>` 正常启动并产出 ≥16 字节文件时 | 所选适配器的主机—控制器 HCI 抓包（btsnoop 格式）；分析成功后 `result.capture="capture.btsnoop"` 并写入 `result.capture_summary`。若 `btmon` 缺失、无权限或启动即退出，任务自动降级为无抓包模式继续执行，不生成该文件，并在 `result.interpretation` 记录降级原因 |
| `manifest.json` | 任务封装证据时（最后写入） | SHA-256 清单：`{run_id, algorithm:"sha256", created_at, files:[{name, size, sha256}]}`，列出除自身外的所有普通文件 |

说明：

- `manifest.json` 不包含自哈希；API 在 `GET /runs/{id}` 的 `files` 中会实时计算并返回 `manifest.json` 自身的 SHA-256。
- `*.tmp` 文件不会进入 manifest，校验时也忽略。
- 若 `sealRun` 自身失败，运行可能缺少 `result.json`/`report.md`/`manifest.json` 中的一个或多个；`GET /runs` 会跳过缺少有效 `result.json` 的目录。
- **抓包降级与失败的区别**：`btmon` 在任务启动阶段不可用（未安装、无 root/`CAP_NET_ADMIN`、`BT_ENABLE_CAPTURE=false` 或 250 ms 宽限期内提前退出）时，任务不失败，正常完成工作负载并继续封装证据（无 `capture.btsnoop`），`result.interpretation` 追加“HCI 抓包未启用或不可用（…），本次任务已降级为无抓包模式继续执行。”；若 `btmon` 已成功启动但在任务结束时未产出 ≥16 字节文件，则该次运行标记为 `failed` 并在 `result.error` 记录抓包错误。
- `btmon -i <adapter>` 将抓包限定到任务所选适配器，因此多适配器主机上的 `capture.btsnoop` 不包含其它控制器或外部串口 OTA 嗅探器（nRF Sniffer/Ubertooth/TI Sniffle）的流量；外部嗅探器的抓包不会自动写入运行目录。
- 任务在获取租约前创建目录；若租约冲突（`409`）或任务启动失败，目录会被删除。
- 运行文件下载仅允许上述 7 个文件名（`GET /runs/{id}/files/<name>`）；其它名称返回 `400`。

## 运行状态值

`result.status`（以及 `result.json.status`、任务 `result.status`）取值：

| 状态 | 含义 | 典型触发 |
| --- | --- | --- |
| `completed` | 正常工作负载按预算结束 | helper `worker_end status=completed` 或退出码 0；`l2ping` 退出码 0；`gatt-audit` 成功完成 |
| `needs_continuation` | 工作负载遇到需要后续分页/继续的情况，正常停止而非错误 | 仅 `br-sdp`：SDP 响应对当前首段解析实现返回 continuation（helper 退出码 2） |
| `failed` | 工作负载或抓包失败 | helper 退出码非 0 / `worker_end status=error_stop|failed|interrupted`、`l2ping` 非零退出、`l2ping` 缺失、抓包失败、证据封装失败、基线探针不健康、目标缺失等 |
| `interrupted` | 任务被取消/中断 | 用户取消（`DELETE /jobs/{id}`）或任务 context 被取消且工作负载尚未结束、helper 收到 SIGINT/退出码 130 |
| `timeout` | 任务超过墙钟超时 | 任务 context `DeadlineExceeded`，工作负载未能在超时内结束 |

映射细节：

- 流式 helper 读取最后一个 `worker_end` 事件作为状态；若无该事件则按退出码：`0` → `completed`、`2` → `needs_continuation`、`130` → `interrupted`、其它 → `error_stop`（最终记为 `failed`）。
- 即使 helper 报告 `completed`，若任务 context 已超时/取消、抓包停止失败或 helper 运行错误，最终状态会被覆盖为 `timeout`/`interrupted`/`failed`。
- `needs_continuation` 不视为错误：任务快照通常为 `succeeded`，但运行结果为 `needs_continuation`，发现标记为 `info`。
- `gatt-audit` 成功固定为 `completed`；任何同步 helper 错误都会转为 `failed`。
- 状态为 `failed` 时 `result.error` 记录错误信息；其他状态下若发现/判读需要说明也可能出现 `error` 字段（例如 `needs_continuation` 的 `worker_end` 详情写入判读）。
- 容器重启或服务崩溃可能导致运行中的任务未能封装证据，此时目录可能不完整，`/api/v1/jobs` 也不再有该任务记录。

## 结果结构（`result.json`）

| 字段 | 说明 |
| --- | --- |
| `run_id` / `case` / `kind` / `title` | 运行 ID、用例标识与中文标题 |
| `status` | 上述运行状态 |
| `target` / `adapter` | 目标 MAC 与适配器 ID |
| `started_at` / `finished_at` / `duration_ms` | 起止时间（UTC）与耗时 |
| `metrics` | 用例特定指标（见下节） |
| `findings` | 发现数组（`id`、`severity`、`title`、`detail`、`remediation`、`evidence`） |
| `capture` | 值为 `capture.btsnoop` 时表示抓包可用（否则省略） |
| `capture_summary` | `HCIResult` 解析摘要（抓包分析成功时） |
| `data` | 附加数据：`gatt-audit` 包含 `gatt`（完整服务/特征/读取审计） |
| `interpretation` | 判读边界说明数组 |
| `error` | 失败/异常说明（可省略） |
| `version` | 工具版本 |

## 各用例指标（`metrics`）

### `br-sdp`（SDP ServiceSearch 负载）

| 字段 | 说明 |
| --- | --- |
| `attempted` | 提交的 ServiceSearch 尝试次数（优先取 `summary` 事件，否则计 `sdp_attempt`） |
| `completed` | 完成次数（优先取 `summary`，否则计 `sdp_response`） |
| `error_responses` | 收到 SDP ErrorResponse（`sdp_response` 且 `pdu=1`）的次数 |
| `latency_ms` | `{samples, min, avg, max, p95}`（来自 `sdp_response` 的 `latency_ms`，保留 2 位小数） |
| `configured_rate` | 配置速率（`summary` 存在时） |
| `submission_window_s` | 配置窗口（`summary` 存在时） |
| `elapsed_s` | 实际经过秒数（`summary` 存在时） |
| `completed_in_window` | 在提交窗口内完成的次数（`summary` 存在时） |

### `br-channel`（L2CAP 信道生命周期）

| 字段 | 说明 |
| --- | --- |
| `cycles_requested` | 计划循环数（`plan.cycles`；若为 0 则取 `channel_attempt` 次数） |
| `cycles_completed` | `channel_connected` 事件数 |
| `attempts` | `channel_attempt` 事件数 |

### `l2ping`（L2CAP Ping 回显）

| 字段 | 说明 |
| --- | --- |
| `count_requested` | 请求次数 |
| `replies_received` | 解析到的回显响应数 |
| `loss_pct` | 按请求数计算的丢包百分比（保留 2 位小数，非负） |
| `rtt_ms` | `{samples, min, avg, max}`（样本为解析到的 RTT；无响应时只有 `samples: 0`） |
| `size_bytes` | 回显载荷大小 |
| `exit_code` | `l2ping` 退出码 |

### `ble-read`（GATT 特征读取负载）

| 字段 | 说明 |
| --- | --- |
| `attempted` / `completed` | 读尝试/完成次数（优先 `summary`，否则计 `att_read_attempt` / `att_read_returned`） |
| `latency_ms` | `{samples, min, avg, max, p95}`（来自 `att_read_returned`） |
| `configured_rate` / `elapsed_s` / `completed_in_window` | `summary` 存在时 |

注意：API 完成次数不等于 ATT 报文数（长值可能分片），读取可能触发目标侧副作用。

### `ble-cycle`（LE 连接生命周期）

| 字段 | 说明 |
| --- | --- |
| `cycles_requested` | 计划循环数（`plan.cycles`；为 0 时取 `le_cycle_start` 次数） |
| `cycles_completed` | `le_cycle_end` 事件数 |
| `attempts` | `le_cycle_start` 事件数 |

### `ble-write-command`（固定 Fixture 无响应写）

| 字段 | 说明 |
| --- | --- |
| `attempted` / `api_accepted` | 提交次数 / API 接受次数（优先 `write_command_summary`，否则计事件） |
| `accepted_payload_bytes` | 被接受载荷字节数（`api_accepted × 8`） |
| `target_received` / `target_processed` | 固定为 `"not_verified"`；工具不验证目标 ACK |
| `baseline_samples` / `load_slow` / `load_errors` / `recovery_samples` / `recovery_errors` | 探针样本统计（来自 `communication_probe_summary`） |
| `readback_match` | 布尔值（`write_fixture_readback` 事件存在时）：最后一次写入值是否与回读一致；不是累计计数 |
| `configured_rate` / `elapsed_s` / `end_reason` | `write_command_summary` 存在时；`end_reason` 为 `probe_stop` / `max_ops` / `submission_window_elapsed` |

事件流另包含 `accepted_in_window`、`drained`、`drain_elapsed_s`、`submission_window_s`、`load_samples`、目标特征句柄/属性等细节，可在 `events.jsonl` 查看。

### `ble-write`（通用 GATT 有界写入）

`summary` 事件存在时：

| 字段 | 说明 |
| --- | --- |
| `attempted` / `completed` / `errors` | 尝试/成功/失败次数 |
| `bytes_sent` | 成功写入字节总数 |
| `mode` | `with` 或 `without` |
| `target_acknowledged` | 字符串 `"true"`（`with` 模式等待 GATT 响应）或 `"false"`（`without` 无响应） |
| `latency_ms` | `{samples, min, avg, max, p95}`（来自 `write_result`） |

无 `summary` 时回退为 `attempted`（`write_attempt` 计数）、`completed`（`write_result` 计数）与 `latency_ms`。

### `gatt-audit`（只读 GATT 审计）

| 字段 | 说明 |
| --- | --- |
| `connected` | 固定 `true`（成功完成时） |
| `services` / `characteristics` | 枚举到的服务数与特征总数 |
| `readable_checked` | 执行读取审计的特征数（`read_audit` 长度） |
| `readable_access_ok` / `read_errors` | 读取成功/失败次数 |
| `auth_required_failures` | 读取错误文本包含 auth/encrypt/insufficient/not permitted/not authorized 的次数 |
| `max_reads` | 配置的最大读取数 |

完整 GATT 明细保存在 `result.data.gatt`（`connected`、`services[]`、`read_audit[]`）。

### 延迟统计口径

`latency_ms` 的 `samples` 为有效样本数；存在样本时包含 `min`、`avg`、`max`、`p95`（最近秩法：排序后取 `ceil(0.95*n)-1` 位置），均保留 2 位小数；无样本时仅 `samples: 0`。`l2ping` 使用 `rtt_ms`（无 `p95`）。

## 发现等级与安全评级

- `severity` 取值：`pass`、`info`、`warn`、`high`。
- 运行级 `security`（`GET /runs` 的摘要字段、`inspect` 的 `security`）：任一 `high` → `fail`；否则任一 `warn` → `warn`；否则 `pass`（`info` 不降级）。对于 `status` 为 `failed` / `timeout` / `interrupted` 的运行，`GET /runs` 摘要不会返回 `pass`，最少提升为 `warn`（即使没有结构化发现），以免失败运行在列表中被误读为通过。

### 各用例发现 ID

| 用例 | 发现 ID 与等级 | 条件 |
| --- | --- | --- |
| `br-sdp` | `BR-SDP-COMPLETED`（pass） | `attempted>0` 且 `completed>=attempted` 且 `error_responses=0` |
| | `BR-SDP-CONTINUATION`（info） | 状态为 `needs_continuation`（首段解析遇到 continuation） |
| | `BR-SDP-INCOMPLETE`（warn） | 其它情况（包括失败/超时/存在错误响应） |
| `br-channel` | `BR-CHANNEL-COMPLETED`（pass） | `cycles_requested>0` 且 `cycles_completed>=cycles_requested` |
| | `BR-CHANNEL-INCOMPLETE`（warn） | 其它情况 |
| `l2ping` | `L2PING-OK`（pass） | 收到响应且丢包率 0% |
| | `L2PING-PARTIAL`（warn） | 收到部分响应（丢包率 >0%） |
| | `L2PING-NO-REPLY`（warn） | 未收到任何响应 |
| `ble-read` | `BLE-READ-COMPLETED`（pass） | `completed>0` 且（`attempted=0` 或 `completed>=attempted`） |
| | `BLE-READ-INCOMPLETE`（warn） | 其它情况 |
| `ble-cycle` | `BLE-CYCLE-COMPLETED`（pass） | `cycles_requested>0` 且 `cycles_completed>=cycles_requested` |
| | `BLE-CYCLE-INCOMPLETE`（warn） | 其它情况 |
| `ble-write-command` | `BLE-WRITE-COMMAND-COMPLETED`（pass） | `api_accepted>0` 且 `load_errors=0` 且 `load_slow=0` |
| | `BLE-WRITE-COMMAND-WARN`（warn） | 其它情况 |
| `ble-write` | `BLE-WRITE-COMPLETED`（pass） | `completed>0` 且 `errors=0` |
| | `BLE-WRITE-WARN`（warn） | 其它情况 |
| `gatt-audit` | `GATT-HID-SERVICE`（high） | 存在 HID over GATT 服务（`0x1812`） |
| | `GATT-WRITABLE`（warn） | 存在属性含 `write`（含 write-without-response）的特征；只说明存在写面，不代表未认证可写 |
| | `GATT-READ-WITHOUT-PAIRING`（info） | 审计中至少有 1 次未配对读取成功 |
| | `GATT-AUTH-ENFORCED`（pass） | 有读取错误包含认证/加密/权限关键字 |
| | `GATT-AUDIT-NO-READ`（info） | 没有可读特征或未执行读取 |
| | `GATT-BASELINE`（pass） | 未发现 HID/写面等且无其它发现 |
| | `GATT-NO-SERVICES`（info） | 未枚举到任何 GATT 服务 |

各用例完成/未完成发现由 `status` 与指标共同决定：例如 `ble-read` 在 `failed`/`timeout` 状态下通常产生 `warn` 发现，而非 `pass`。扫描与识别（非运行证据）另有适配器可发现/可配对、Legacy Pairing、SDP 高风险 Profile（如 HID、SAP 为 `high`；OBEX、PAN、SPP、MAP 等为 `warn`）等发现。

## 报告与判读边界

`report.md` 由 `result` 与 `plan` 生成，章节固定为：

1. 测试计划与参数（`plan.json` 键值，按键排序）
2. 执行摘要（`metrics` 键值，按键排序）
3. 安全发现（按 `findings` 顺序，输出等级标题、说明、证据、建议；无发现时说明“未产生结构化发现”）
4. HCI 抓包摘要（仅 `capture_summary` 存在时：文件、包数/字节/格式/版本/datalink、分类计数、时间范围、Top HCI Commands / Top HCI Events / LE Meta Events / ATT 操作 / SMP 操作各最多 10 行、警告）
5. 判读边界（`interpretation` 条目 + 固定的“证据包只证明文件与 manifest 一致”声明）
6. 证据文件（指向 `manifest.json` 与 `verify` 接口）

`interpretation` 由工作负载在 `sealRun` 前写入，包含通用说明与用例特定说明。通用说明要点：

- 本次为有界正常协议负载/探测，不含畸形帧注入、任意链路层控制报文或射频干扰；`completed` 不代表目标 DoS 或业务不可用。
- 速率是 API/提交调度预算，不是实测空口 PPS；实际完成数可能低于预算。
- `capture.btsnoop` 是本机主机—控制器 HCI 视角（`btmon -i <adapter> -w` 按所选适配器采集），不是独立空口抓包；若因 `btmon` 不可用而自动降级为无抓包模式，判读中会记录降级原因；未安排独立业务探针或外部空口嗅探时保留证据缺口。
- `verify` / 证据清单只证明文件与 SHA-256 一致，不证明空口到达、目标内部状态或业务无故障。

用例特定说明摘录：

- `br-sdp`：ServiceSearch 固定查询单个 UUID16，最多请求 16 条记录；continuation 以 `needs_continuation` 停止，不代表目标故障。
- `br-channel`：只循环 SDP PSM 1 的 L2CAP 建链/保持/关闭，不发送业务数据，也不强制 ACL 拆建。
- `l2ping`：只验证 L2CAP Echo 响应，不代表上层 Profile/业务可用；部分设备会限速或忽略 Echo。
- `ble-read`：读取可能触发目标副作用；API 完成不等于 ATT 报文数（长值可能分片）。
- `ble-cycle`：串行执行，不等同于并发连接槽位耗尽，也不保证每次 API 调用对应一次空口建链。
- `ble-write-command`：无响应写只保证 API 入队/接受；目标逐条接收与处理需参考外设日志或独立空口抓包验证；末值回读不是累计计数；同链路探针共享连接与适配器，仅观察通信是否退化。
- `ble-write`：通用写入载荷由操作员指定并需显式确认，请确保特征属于授权范围。
- `gatt-audit`：只做一次未配对连接的只读枚举与有限读取，不调用配对、不写入、不订阅；已有系统绑定可能影响结果。

## 校验（verify）语义

`POST /api/v1/runs/{id}/verify` 调用 `verifyManifest`，返回 `{ok, checked, errors}`：

1. 读取 `manifest.json`：缺失 → `ok=false`，错误 `manifest.json is missing`；非法 JSON → `ok=false` 并给出解析错误。
2. 核对 `manifest.run_id` 与请求的 `run_id` 一致，否则记录不匹配错误。
3. 对清单每个条目：
   - 文件名校验：必须是纯文件名（`filepath.Base(name) == name` 且不含 `..`），否则记为 `unsafe manifest entry`；
   - 文件必须存在；大小必须与清单一致；重新计算 SHA-256 必须与清单一致；
   - `checked` 为清单条目数（无论通过与否）。
4. 扫描运行目录中未列入清单的普通文件（排除 `manifest.json` 与 `*.tmp`）：若有，记为 `file is not listed in manifest` 并使 `ok=false`。
5. `ok=true` 仅当 `errors` 为空；`errors` 为字符串数组。

重要限制：

- `manifest.json` **不包含自身哈希**，因此无法通过清单证明 `manifest.json` 未被重写；`GET /runs/{id}` 返回的 `files` 中 `manifest.json` 的 SHA-256 是读取时的实时值。
- 校验只证明**证据目录内文件与清单记录一致**（完整性/未被意外修改）；它不证明：测试结论正确、空口报文到达目标、目标内部状态或业务无故障、抓包未被删除（若 `capture.btsnoop` 原本缺失且未列入清单，校验可通过但无抓包证据）。
- 删除或修改文件、添加额外文件都会导致校验失败；删除整个运行目录会使 `GET /runs/{id}` 返回 `404`。
- 证据文件下载受白名单限制（7 个文件名）；不要将 `manifest.json`、`report.md` 等当作独立可信证明对外发布而不说明上述边界。
