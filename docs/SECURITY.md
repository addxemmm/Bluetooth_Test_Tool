# 安全策略与使用边界

## 授权使用

Bluetooth Test Tool 用于**获得明确书面授权**的蓝牙设备安全测试、设备验证与实验评估。使用者必须确保：

- 测试目标（包括其蓝牙控制器、外设与射频环境）归自己所有，或已取得目标所有者明确的书面授权；
- 测试活动符合当地法律法规、无线电管理规定与组织内部安全政策；
- 主动测试限定在授权的测试时间窗口与物理/射频范围内，并提前确认目标可恢复、不影响关键业务；
- 不将本工具用于未授权设备探测、拒绝服务、干扰他人无线通信或绕过访问控制。

本项目不提供任何形式的免责或合法性保证；使用者对测试行为及后果负责。

## 测试能力与硬上限

所有主动测试均为**有界正常协议负载**，参数在 API 归一化与 helper 两侧双重校验，并受任务墙钟超时约束。无畸形帧 Fuzzing、无任意链路层/基带报文注入、无 RF 干扰/阻塞、无爆破或口令猜测功能。

| 用例 | 协议范围 | 硬上限（请求归一化） | 任务超时 |
| --- | --- | --- | --- |
| `scan` | BlueZ BR/EDR / LE / 双模发现 | `duration` 3–30 秒；单适配器同步租约；helper 超时 `duration+20s` | 同步请求 |
| `inspect` | `sdptool` SDP 枚举或 Bleak GATT 枚举 + 只读审计 | `sdptool` 20s；GATT helper 30s、`--timeout 8`、审计最多 64 次读取；同步租约 | 同步请求 |
| `br-sdp` | SDP PSM 1 ServiceSearch | `rate` 0.1–20/s，`duration` 1–60s，`max_ops` 1–400，`uuid16` 0–65535；单 UUID16、最多 16 条记录 | `duration+45s` |
| `br-channel` | SDP PSM 1 L2CAP 建链/保持/关闭 | `cycles` 1–10，`hold` 1–5s，`gap` 3–30s；不发送业务数据、不强制 ACL 拆建 | `cycles×(3+hold+gap)+45s` |
| `l2ping` | L2CAP Echo 回显 | `count` 1–1000，`size` 44–1024 字节，`delay_ms` 0–5000，`timeout_ms` 100–10000 | `min(count×(delaySec+timeoutSec)+30s, 15min)` |
| `ble-read` | GATT 特征读取 | `rate` 0.1–20/s，`duration` 1–60s，`max_ops` 1–400；单特征、单连接 | `duration+70s` |
| `ble-cycle` | LE 连接/保持/断开循环 | `cycles` 1–10，`hold` 1–5s，`gap` 3–30s；串行执行 | `cycles×(10+10+hold+5+gap)+45s` |
| `ble-write-command` | 固定 Fixture 无响应写 + 同链路探针 | `rate` 0.1–100/s，`duration` 1–10s，`max_ops` 1–1000，`baseline` 0–60s，`recovery` 0–120s；**必须 `confirm_fixture=true`**；仅固定服务/特征 UUID | `duration+baseline+recovery+75s` |
| `ble-write` | 通用 GATT 写入 | `rate` 0.1–100/s，`duration` 1–30s，`max_ops` 1–1000，载荷 1–512 字节；**必须 `confirm=true`**；`mode` 仅 `with`/`without` | `duration+70s` |
| `gatt-audit` | 未配对只读 GATT 枚举与读取 | `max_reads` 1–128；不配对、不写入、不订阅 | 75s |

其它资源上限：

- JSON 请求体 4 MiB；BTSnoop 上传文件 64 MiB（multipart 总限制 72 MiB），临时文件在请求结束删除。
- 任务内存保留最近 100 个；单任务日志上限 512 KiB（超出截断）；helper 同步命令超时 8–30 秒。
- 写操作额外门槛：`ble-write-command` 与 `ble-write` 的确认字段缺失或不等于 `true` 时返回 `400`，不会启动任务。
- 流式负载在执行期间持续轮询停止标记并响应 SIGINT/SIGTERM；任务取消/超时后先写停止标记并等待最多 3 秒，然后终止进程组（`l2ping` 取消时先 SIGINT 等待 2 秒再强制终止）。

### 能力边界（安全结论解读）

- `completed` 代表工具在预算内按正常协议流程完成了操作，**不代表目标发生 DoS、资源耗尽或业务不可用**。
- `l2ping` 只反映 L2CAP Echo 回显；部分设备限速或忽略 Echo；不代表上层 Profile 可用性。
- `ble-write-command` 的 `api_accepted` 仅代表 API 提交被接受，**不验证目标 ACK**；`target_received`/`target_processed` 固定为 `not_verified`；末值回读不是累计计数；同链路探针只观察同一连接通信是否退化。
- `ble-write` 的 `target_acknowledged` 仅表示写入模式（`with` 等待 GATT 响应，`without` 无响应），不等于业务处理成功。
- `gatt-audit` 读取成功只证明当前未配对连接可读，不代表可写或业务可被未授权控制；已有系统绑定可能影响结果。
- `br-sdp` 遇到 continuation 会以 `needs_continuation` 停止，属于工具首段解析边界，不是目标故障。
- HCI 抓包（`btmon -w capture.btsnoop`）是主机—控制器 HCI 视角，不是独立空口抓包，无法证明射频到达或未经过本机适配器的流量。
- 证据 `verify` 只证明文件与 manifest 的 SHA-256 一致（完整性），不证明测试结论、空口到达或目标状态。详见 [EVIDENCE.md](EVIDENCE.md)。

## 适配器独占与运行安全

- 后端对每个 `hciN` 维护进程内独占租约：扫描、识别与测试任务在运行期间独占适配器，冲突请求返回 `409`，防止并发扫描/负载相互干扰或并发控制同一控制器。
- 测试请求启动前验证适配器存在；BR/EDR 负载要求本地蓝牙地址；BLE 负载要求适配器已上电；`BT_DEFAULT_ADAPTER` 仅影响默认选择，不绕过校验。
- 适配器租约不跨进程/跨容器协调；不要在多个实例或多个主机进程上同时控制同一适配器。
- 容器以 `privileged: true` 与宿主机网络命名空间运行，可访问宿主蓝牙适配器与 D-Bus，能力较强：仅部署在专用测试主机或受控实验环境，不要与不受信任的工作负载共享同一 Docker 守护进程或主机。
- 容器不修改宿主机内核/驱动，不执行 `rfkill unblock`，不启动/重启宿主机 `bluetoothd`；宿主机 BlueZ、D-Bus socket 与 USB 直通由管理员配置。
- 异常测试环境（未知外设、非授权目标、生产设备）不应执行写入类用例（`ble-write`、`ble-write-command`）；Fixture 用例只对实现指定 UUID 的测试外设使用。

## API 与访问控制

- **默认无登录鉴权**：面向隔离实验室内网设计。不要直接暴露在公网或多人共享网络；跨网访问请置于带认证、TLS 与访问控制的反向代理之后。
- **可选令牌**：设置 `BT_API_TOKEN` 后，除 `GET /api/v1/health` 外的 `/api/v1/*` 请求必须携带 `Authorization: Bearer <token>` 或 `X-API-Key: <token>`，使用常量时间比较，缺失/错误返回 `401`。令牌通过明文 HTTP 传输时可能被链路窃听，请配合 HTTPS 反向代理。
- **同源保护**：对 `/api/` 的非 GET/HEAD/OPTIONS 请求校验来源：`Sec-Fetch-Site: cross-site`、`Origin: null`、无法解析的 `Origin`、或 `Origin` 的主机/协议与请求不一致时返回 `403`。无 `Origin` 的 curl/脚本请求允许。支持 `X-Forwarded-Proto` 的第一值作为代理协议。该保护降低浏览器跨站请求伪造风险，不替代令牌认证。
- **CORS**：服务不发送允许跨源的 CORS 头，默认仅同源前端可交互。
- **上传与路径安全**：JSON 请求体 4 MiB 上限并拒绝尾随数据；BTSnoop 上传 64 MiB 上限；multipart 临时文件位于 `BT_RUN_DIR` 并在请求结束删除；运行 ID 必须匹配 `^\d{8}-\d{6}-[0-9a-f]{4}$`；证据文件只允许 7 个白名单文件名；manifest 条目拒绝路径分隔符与 `..`。
- **响应头与内容安全**：`/api/` 设置 `Cache-Control: no-store`、`X-Content-Type-Options: nosniff`、`Referrer-Policy: no-referrer`；WebUI 设置严格 CSP（`default-src 'self'`、`object-src 'none'`、`frame-ancestors 'self'` 等）、ETag/304 缓存与 SPA 回退。
- **错误处理**：API 统一错误 JSON，不返回堆栈；内部错误记录在服务端日志；panic 由中间件恢复为 500。
- **无用户/角色模型**：不提供多用户、权限分级或按操作者审计；令牌为单一共享密钥。如需要请通过外部代理或网络分段实现。

## 外部命令与注入防护

- Go 后端仅通过 `internal/sysop` 以参数数组直接执行外部命令（`python`、`sdptool`、`l2ping`、`btmon`），**不经过 shell 拼接**；`sysop.FormatCommand` 只用于展示。
- 参数校验：适配器 `^hci[0-9]{1,3}$`；MAC 正则 + 拒绝全 0/广播地址；特征选择器限制为 16/128 位 UUID 或 `0xHANDLE`；载荷为十六进制并限制 1–512 字节；数值参数有范围限制。
- Helper 以 `-u <script>` 调用并读取逐行 JSON；stdout 与 stderr 分离，stderr 仅作日志/错误摘要（截断到数百至数 KB 字符）。
- 停止标记文件位于 `BT_RUN_DIR`，名称由服务端生成的 `run_id` 派生，不接受用户可控路径。

## 数据、隐私与凭证处理

- **仓库中不含凭证**：`.env`、`.env.*`（除 `.env.example`）、`data/`、`runs/`、`*.btsnoop`、`*.pcap*`、`*.log` 均在 `.gitignore` 中排除；文档与示例仅使用 `<host>`、`<user>`、`AA:BB:CC:DD:EE:FF` 等占位符。不要提交真实 SSH 密码、API 令牌、私有 IP、设备 MAC 或个人主机信息。
- **部署脚本凭证**：`scripts/deploy_to_remote.py` 只从命令行参数或环境变量（`BT_REMOTE_PASSWORD`、`BT_REMOTE_KEY` 等）读取凭证，不写入仓库、不上传本地 `.env`；远端生成的 `.env` 权限设为 `600`。`scripts/install.sh` 写入令牌到权限 `600` 的 `.env`。
- **证据与抓包数据可能敏感**：运行目录与已保存的空口抓包（`ota-*.pcap`）可能包含目标设备 MAC、名称、厂商、SDP/GATT 服务与特征 UUID、读取到的特征值、HID/可写特征列表以及配对/加密协商与 ATT/SMP 元数据。OTA `.pcap` 上传限制为 64 MiB、抓包 ID 采用严格正则白名单防止路径穿越。请将 `/data/evidence`、`/data/captures` 与备份视为敏感测试数据，按组织数据分级限制访问、保留期限与销毁。
- **无自动清理**：运行证据持久化在 `bt-data` 卷直到通过 `DELETE /api/v1/runs/{id}` 或手动删除；任务日志与快照保存在内存并在进程退出后清空。BTSnoop 上传的临时文件在请求结束删除，不会留存。
- **日志**：服务端访问日志记录方法、路径、状态码与耗时；任务日志记录命令展示行、helper 事件摘要与 stderr（截断）；不主动记录 API 令牌。请仍将容器日志视为运维数据管理。
- **备份**：备份 `bt-data` 卷时使用加密存储与访问控制；不再需要的证据应同步从备份中清除。

## 漏洞与安全问题报告

如果你发现本项目的安全问题（如命令注入、路径穿越、鉴权绕过、证据完整性缺陷、不安全的默认配置等），请**不要公开提交 Issue**，而是通过以下方式私下报告：

- 请通过仓库的 GitHub Security Advisories 提交私有漏洞报告：<https://github.com/addxemmm/Bluetooth_Test_Tool/security/advisories/new>。

报告请包含：受影响版本/提交、复现步骤与最小化 PoC、影响评估与建议修复方向。请在获得修复或协调披露前保持信息保密。本项目按尽力而为原则响应，不提供正式 SLA。
