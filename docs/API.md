# REST API 参考

- 基础路径：`/api/v1`
- 请求与响应编码：JSON（`Content-Type: application/json; charset=utf-8`），文件上传为 `multipart/form-data`，报告/文件下载为原始内容。
- 所有 `/api/` 响应带 `Cache-Control: no-store`、`X-Content-Type-Options: nosniff`、`Referrer-Policy: no-referrer`。
- 写请求（非 GET/HEAD/OPTIONS）受同源校验：`Sec-Fetch-Site: cross-site`、`Origin: null`、或 `Origin` 的主机/scheme 与请求不一致时返回 `403`（反向代理场景可提供 `X-Forwarded-Proto`）。curl 不发送 `Origin`，默认通过。
- 若设置 `BT_API_TOKEN`，除 `GET /api/v1/health` 外的 `/api/v1/*` 请求需要 `Authorization: Bearer <token>` 或 `X-API-Key: <token>`，否则返回 `401`。令牌比较使用常量时间。
- 请求体 JSON 上限 4 MiB；必须为单个 JSON 文档（拒绝尾随数据）；`Content-Type` 不强制校验，但需为合法 JSON。

## 错误模型

```json
{"code": 40001, "message": "duration: must be between 3 and 30 seconds", "field": "duration"}
```

`code = HTTP 状态码 * 100 + 1`；字段校验错误额外包含 `field`。

| HTTP | code | 含义 |
| --- | --- | --- |
| 400 | 40001 | 参数校验失败、无效 JSON、无效 run id、未知证据文件名、BTSnoop 分析失败；适配器传输能力不匹配（如对 `ble-only` 卡发起 BR/EDR 测试、对非双模卡发起 `scan transport=both`、对不支持外设/广播的卡启动 Fixture）返回 `field: adapter` 或 `field: transport` |
| 401 | 40101 | 已启用 `BT_API_TOKEN` 但缺失/错误令牌 |
| 403 | 40301 | 写请求跨源被阻止 |
| 404 | 40401 | 资源不存在（任务、运行目录/文件、未知 `/api/` 路径）；方法不匹配由 `ServeMux` 返回 405 |
| 408 | 40801 | 请求 context 被取消（`context.Canceled`） |
| 409 | 40901 | 适配器租约冲突（同一 `hciN` 正被扫描/识别/任务占用） |
| 413 | 41301 | BTSnoop 上传超过 64 MiB 限制 |
| 500 | 50001 | 内部错误（详细错误记录在服务端日志） |
| 501 | 50101 | 运行环境缺少能力（如 `btmon` 不可用）；注意测试任务内的缺失通常在任务 `error` 中体现 |
| 502 | 50201 | 上游失败：Python helper 缺失/无输出/非零退出/返回 `ok=false`、BlueZ/D-Bus 错误、`sdptool`/`l2ping` 失败 |
| 504 | 50401 | 请求 context 超时（`context.DeadlineExceeded`） |

未知 `/api/` 路径返回 `404 {"code":40401,"message":"API endpoint not found"}`。panic 被中间件恢复为 500（若响应尚未写出）。

## 数据约定

- **适配器 ID**：`^hci[0-9]{1,3}$`，自动转小写。
- **MAC 地址**：`AA:BB:CC:DD:EE:FF`（大小写不敏感，返回时大写）；拒绝 `00:00:00:00:00:00` 与 `FF:FF:FF:FF:FF:FF`。
- **特征选择器**：16 位 UUID（4 位十六进制，可带 `0x`）、128 位 UUID（`xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx`）或句柄（`0x` + 1–4 位十六进制）。
- **默认适配器**：请求未提供 `adapter` 时，优先使用 `BT_DEFAULT_ADAPTER`；未配置时按传输层取能力推荐（`bredr` → `capabilities.primary_br`，`le` → `capabilities.primary_ble`，`fixture` → `capabilities.fixture_host`），否则取 `/adapters` 的 `recommended`，最后回退 `hci0`。
- **适配器传输能力**：`transport_mode` 为 `dual`（BR/EDR + LE）、`ble-only`、`bredr-only` 或 `unknown`；不匹配的扫描、识别、测试与 Fixture 请求返回 `400`（见各端点说明）。
- **时间**：均以 UTC 返回（RFC3339 / RFC3339Nano）。

## 端点总览

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/health` | 健康检查（免令牌） |
| GET | `/api/v1/system` | 主机、工具链、helper、适配器、嗅探器、能力矩阵与路径信息 |
| GET | `/api/v1/adapters` | BlueZ 适配器列表、推荐/默认适配器、`ignored_internal`、`sniffers`、`other_usb` 与 `capabilities`（含 `recommendations`） |
| POST | `/api/v1/adapters/policy` | 运行时切换 `external_only`（是否启用宿主机内置蓝牙）或指定/重置 `preferred_adapter` 默认主卡，持久化到 `<DataDir>/adapter_policy.json` |
| POST | `/api/v1/scan` | 同步执行有界设备发现 |
| GET | `/api/v1/scan/latest` | 最近一次扫描结果 |
| POST | `/api/v1/inspect` | 同步执行 SDP 或 GATT 识别 |
| POST | `/api/v1/tests/br-sdp` | 启动 SDP ServiceSearch 负载任务 |
| POST | `/api/v1/tests/br-channel` | 启动 L2CAP 信道生命周期任务 |
| POST | `/api/v1/tests/l2ping` | 启动 l2ping 任务 |
| POST | `/api/v1/tests/ble-read` | 启动 GATT 特征读取负载任务 |
| POST | `/api/v1/tests/ble-cycle` | 启动 LE 连接生命周期任务 |
| POST | `/api/v1/tests/ble-write-command` | 启动固定 Fixture 无响应写任务 |
| POST | `/api/v1/tests/ble-write` | 启动通用 GATT 有界写入任务 |
| POST | `/api/v1/tests/gatt-audit` | 启动只读 GATT 安全审计任务 |
| GET | `/api/v1/fixture` | 获取内置 BLE Fixture 状态 |
| POST | `/api/v1/fixture/start` | 在指定适配器启动内置 BLE Fixture |
| POST | `/api/v1/fixture/stop` | 停止内置 BLE Fixture |
| GET | `/api/v1/fixture/log` | 获取内置 BLE Fixture 日志尾部 |
| GET | `/api/v1/jobs` | 任务列表（可按 `kind` 过滤） |
| GET | `/api/v1/jobs/{id}` | 任务快照 |
| GET | `/api/v1/jobs/{id}/log` | 任务日志增量读取 |
| DELETE | `/api/v1/jobs/{id}` | 取消运行中任务 |
| GET | `/api/v1/runs` | 历史证据运行列表 |
| GET | `/api/v1/runs/{id}` | 证据运行详情 |
| GET | `/api/v1/runs/{id}/report` | Markdown 报告 |
| GET | `/api/v1/runs/{id}/files/{name}` | 白名单证据文件下载 |
| POST | `/api/v1/runs/{id}/verify` | 校验 manifest 完整性 |
| DELETE | `/api/v1/runs/{id}` | 删除证据运行目录 |
| POST | `/api/v1/analysis/btsnoop` | 上传抓包或分析运行内抓包 |
| GET | `/api/v1/sniffer` | 获取独立空口 BLE Sniffer 状态、已检测设备与 `tshark_available` |
| POST | `/api/v1/sniffer/start` | 启动 nRF52840 空口 BLE 抓包（自动探测串口，支持全信道扫描或跟踪指定 MAC，输出 Wireshark 兼容 `.pcap`） |
| POST | `/api/v1/sniffer/stop` | 停止运行中的空口 BLE 抓包并写入元数据 |
| GET | `/api/v1/sniffer/log` | 获取空口 Sniffer 日志尾部 |
| GET | `/api/v1/sniffer/feed` | 增量获取实时解码并清洗后的空口报文流与活跃设备雷达（支持 `after`、`hide_crc_err`、`min_rssi`、`category`、`hide_unnamed`、`q`、`limit`） |
| GET | `/api/v1/sniffer/captures` | 列出已保存的 `ota-*.pcap` 空口抓包文件 |
| GET | `/api/v1/sniffer/captures/{id}/packets` | 纯 Go 快速解析并分页浏览历史 `.pcap`（DLT 272）清洗后报文与设备汇总（支持 `hide_crc_err`、`dedup`、`min_rssi`、`category`、`hide_unnamed`、`q`、`offset`、`limit`） |
| GET | `/api/v1/sniffer/captures/{id}/download` | 下载 `.pcap`（`LINKTYPE_NORDIC_BLE = 272`） |
| DELETE | `/api/v1/sniffer/captures/{id}` | 删除指定空口抓包（运行中拒绝 `409`） |
| POST | `/api/v1/analysis/ota` | 调用 `tshark` 深度分析已保存或上传的 `.pcap` / `.pcapng` 空口抓包（输出信道/PDU/协议/ATT/SMP 统计、广播设备表与安全发现） |

---

## 系统与适配器

### `GET /api/v1/health`

无需令牌。响应 `200`：

```json
{"status": "ok", "version": "0.1.0", "time": "2026-01-01T00:00:00.000Z"}
```

### `GET /api/v1/system`

返回主机与工具链快照（工具与 helper 探测结果缓存 20 秒；适配器状态实时查询，helper 失败时 `adapter_error` 非空且 `adapters=[]`，同时仍返回可用的 `sniffers` 与 `capabilities`）。响应 `200`：

| 字段 | 说明 |
| --- | --- |
| `version` | 工具版本（`VERSION` / `version.go`） |
| `hostname` / `os` / `kernel` / `arch` / `uid` | 主机与进程信息（`os` 来自 `/etc/os-release` 的 `PRETTY_NAME`） |
| `capture_available` / `capture_error` | 是否可尝试 `btmon` 抓包（`BT_ENABLE_CAPTURE`、`btmon` 存在、root/UID 0）；不可用时给出原因。为 `false` 时负载任务会自动降级为无抓包模式继续执行并记录降级原因，不会因此失败 |
| `helper` | `{available, path, version, error}`，探测 `import dbus, bleak` 并读取 bleak 版本（超时 8 秒） |
| `tools` | `[{name, available, path, version, required}]`；必需工具：`bluetoothctl`、`btmgmt`、`btmon`、`sdptool`、`l2ping`、`python3`；可选：`hciconfig`、`lsusb`、`tcpdump`、`tshark`、`ip` |
| `adapters` | 适配器数组（同 `/adapters` 元素结构） |
| `ignored_internal` | 因 `BT_EXTERNAL_ONLY=true` 被忽略的主机板载/内置适配器数组（`location=internal`；省略时表示无） |
| `external_only` | 当前是否启用“仅外置 USB Dongle”模式（`BT_EXTERNAL_ONLY`） |
| `adapter_error` | 适配器枚举失败信息（仅失败时出现；此时 `adapters=[]`） |
| `sniffers` | 自动探测到的 USB 串口 OTA 嗅探器数组（`SnifferDevice`，见下）；无设备时为 `[]`（非 `null`） |
| `recommended_adapter` | 推荐适配器 ID（同 `/adapters` 的 `recommended`；可能为 `""`） |
| `capabilities` | 硬件拓扑、逐用例可用性与推荐适配器矩阵（`CapabilitiesSummary`，见下） |
| `routes` | `{data_dir, evidence_dir, captures_dir}` |

### `GET /api/v1/adapters`

通过 Python helper 的 `adapters` 子命令读取 BlueZ 适配器，合并 `/sys/class/bluetooth/<id>` sysfs 的 USB 信息与驱动名、`btmgmt info` 的 supported/current settings，并附加传输能力、角色建议、租约占用状态与串口 OTA 嗅探器列表。响应 `200`：

```json
{
  "adapters": [
    {
      "id": "hci0",
      "path": "/org/bluez/hci0",
      "address": "AA:BB:CC:DD:EE:FF",
      "name": "host-name",
      "alias": "host-name",
      "class": "0x000c0100",
      "powered": true,
      "discoverable": false,
      "pairable": false,
      "discovering": false,
      "version": 12,
      "version_name": "5.3",
      "manufacturer": 93,
      "manufacturer_name": "Realtek Semiconductor",
      "uuids": [],
      "roles": ["central", "peripheral"],
      "modalias": "usb:v<VID>p<PID>...",
      "usb": {
        "vid": "<vid>",
        "pid": "<pid>",
        "product": "<product>",
        "manufacturer": "<manufacturer>",
        "serial": "",
        "removable": "removable"
      },
      "driver": "btusb",
      "location": "external",
      "external": true,
      "supports_bredr": true,
      "supports_le": true,
      "supports_advertising": true,
      "supports_peripheral": true,
      "transport_mode": "dual",
      "detected_role": "dual-primary",
      "firmware_zh": "Realtek 标准双模 HCI USB 固件（BT 5.3）",
      "firmware_en": "Realtek dual-mode HCI USB firmware (BT 5.3)",
      "purpose_zh": "全能主力测试卡（BR/EDR + BLE 双模）：...",
      "purpose_en": "Primary dual-mode test adapter (BR/EDR + BLE): ...",
      "usage_hint_zh": "怎么用：...",
      "usage_hint_en": "How to use: ...",
      "warning_zh": "",
      "warning_en": "",
      "actions": ["workflow", "scan", "br", "ble"],
      "supported_settings": ["powered", "connectable", "discoverable", "bondable", "br/edr", "le", "advertising", "static-addr"],
      "current_settings": ["powered", "connectable", "bondable", "le", "advertising"],
      "busy_by": null,
      "recommended": true
    }
  ],
  "ignored_internal": [
    {
      "id": "hci1",
      "address": "AA:BB:CC:DD:EE:FF",
      "name": "onboard-controller",
      "location": "internal",
      "external": false,
      "transport_mode": "dual",
      "detected_role": "dual-primary",
      "powered": true,
      "busy_by": null,
      "recommended": false
    }
  ],
  "external_only": true,
  "sniffers": [
    {
      "kind": "nrf-sniffer-ble",
      "name": "Nordic nRF Sniffer for Bluetooth LE",
      "vid": "1915",
      "pid": "522a",
      "product": "nRF Sniffer for Bluetooth LE",
      "manufacturer": "Nordic Semiconductor ASA",
      "ports": ["/dev/ttyACM0", "/dev/ttyACM1"],
      "note_zh": "这是 OTA 空口抓包串口设备（不是 hciN 控制器），供 Wireshark/tshark 的 nrf_sniffer_ble extcap 使用。",
      "note_en": "This is an over-the-air capture serial device (not an hciN controller) used by the Wireshark/tshark nrf_sniffer_ble extcap.",
      "firmware_zh": "Nordic nRF Sniffer for Bluetooth LE（空口抓包串口固件）",
      "firmware_en": "Nordic nRF Sniffer for Bluetooth LE (OTA capture serial firmware)",
      "purpose_zh": "独立空口旁路嗅探器（不是 hciN 蓝牙适配器）：...",
      "purpose_en": "Standalone over-the-air BLE sniffer (not an hciN adapter): ...",
      "usage_hint_zh": "怎么用：...",
      "usage_hint_en": "How to use: ...",
      "actions": ["capture", "hardware"]
    }
  ],
  "other_usb": [],
  "recommended": "hci0",
  "default": "hci0",
  "capabilities": {
    "topology": "dual-plus-fixture",
    "summary_zh": "检测到完整组合：1 块双模 + 1 块专用 BLE 控制器（推荐 hci0 主测 BR/EDR、hci0 主测 BLE、hci2 承载内置 BLE Fixture）。",
    "summary_en": "Full lab topology detected: 1 dual-mode + 1 dedicated BLE controller(s) (recommended: hci0 for BR/EDR, hci0 for BLE, hci2 for built-in BLE Fixture).",
    "external_only": true,
    "ignored_internal_count": 1,
    "primary_br": "hci0",
    "primary_ble": "hci0",
    "fixture_host": "hci2",
    "dual_count": 1,
    "bredr_count": 1,
    "le_count": 2,
    "ble_only_count": 1,
    "sniffer_count": 1,
    "other_usb_count": 0,
    "recommendations": [
      {
        "id": "rec-scan-both",
        "priority": 1,
        "title_zh": "双模设备扫描与目标识别",
        "title_en": "Dual-mode scan & target discovery",
        "category": "discovery",
        "is_dos": false,
        "route": "/scan",
        "transport": "both",
        "adapter": "hci0"
      }
    ],
    "features": {
      "scan-both": {
        "id": "scan-both",
        "title_zh": "双模设备扫描 (Both)",
        "title_en": "Dual-mode Scan (Both)",
        "category": "discovery",
        "category_zh": "信息收集（非 DoS）",
        "category_en": "Discovery (Non-DoS)",
        "is_dos": false,
        "transport": "Dual",
        "available": true,
        "status": "ready",
        "eligible_adapters": ["hci0"],
        "recommended_adapter": "hci0"
      },
      "br-sdp": {
        "id": "br-sdp",
        "title_zh": "BR/EDR · SDP 服务搜索负载",
        "title_en": "BR/EDR · SDP ServiceSearch Load",
        "category": "dos-bounded",
        "category_zh": "有界 DoS · 协议负载压测",
        "category_en": "Bounded DoS · Protocol Load",
        "is_dos": true,
        "transport": "BR/EDR",
        "available": true,
        "status": "ready",
        "eligible_adapters": ["hci0"],
        "recommended_adapter": "hci0"
      },
      "ble-fixture-loopback": {
        "id": "ble-fixture-loopback",
        "title_zh": "Fixture + BLE 客户端双卡闭环",
        "title_en": "Fixture + BLE Client Loopback",
        "category": "fixture",
        "category_zh": "闭环验证环境",
        "category_en": "Loopback Environment",
        "is_dos": false,
        "transport": "BLE",
        "available": true,
        "status": "ready",
        "eligible_adapters": ["hci0", "hci2"],
        "recommended_adapter": "hci2"
      }
    }
  }
}
```

**适配器字段说明（`Adapter`）**：

| 字段 | 说明 |
| --- | --- |
| `id` / `path` / `address` / `name` / `alias` / `class` | 控制器 ID（`hciN`）、BlueZ 对象路径、蓝牙地址、名称、别名与 Class |
| `powered` / `discoverable` / `pairable` / `discovering` | BlueZ `Adapter1` 当前状态 |
| `version` / `version_name` / `manufacturer` / `manufacturer_name` / `uuids` / `roles` / `modalias` | HCI 版本、厂商与 BlueZ 能力信息（原始字段） |
| `usb` | `{vid, pid, product, manufacturer, serial, removable?}`；来自 sysfs USB 信息（`removable` 为 sysfs 原值，非 USB 时可能省略或为 `null`） |
| `driver` | 绑定的内核驱动名（如 `btusb`） |
| `location` | `external` / `internal` / `unknown`（由 sysfs USB `removable=fixed` 与非 USB 总线判定） |
| `external` | `location != "internal"`；`BT_EXTERNAL_ONLY=true` 时仅保留 `external` 控制器参与测试 |
| `transport_mode` | `dual`（BR/EDR + LE）/ `ble-only` / `bredr-only` / `unknown` |
| `detected_role` | 建议角色：`dual-primary`、`bredr-workhorse`、`ble-fixture-host`、`ble-controller`、`bredr-controller`、`unknown` |
| `supports_bredr` / `supports_le` | 是否支持经典蓝牙 / BLE（来自 `btmgmt info` 的 `supported settings`，无 `btmgmt` 时启发式回退） |
| `supports_advertising` / `supports_peripheral` | 是否支持 LE 广播 / BLE 外设能力（`SupportsLE && (SupportsAdvertising || roles 含 peripheral)`） |
| `supported_settings` / `current_settings` | `btmgmt info` 解析出的 supported/current settings 名称数组（为空时省略） |
| `busy_by` | 空闲为 `null`；占用时为 `{"job_id","kind","title","since"}` |
| `recommended` | 是否为当前推荐主适配器 |

**列表级字段**：

- `external_only`：当前是否启用仅外置 USB 模式（`BT_EXTERNAL_ONLY`）。
- `ignored_internal`：仅当 `BT_EXTERNAL_ONLY=true` 且存在 `location=internal` 的控制器时出现（`omitempty`）。
- `recommended`：优先 `BT_DEFAULT_ADAPTER`（存在于列表时）；否则依次选择“已上电且空闲的双模 BT 5.x（`version>=9`）”→“已上电且空闲的双模”→“已上电且空闲”→ 列表首个适配器；列表为空时为 `""`。
- `default`：优先 `BT_DEFAULT_ADAPTER`（存在于列表时），否则同 `recommended`；列表为空且 `BT_EXTERNAL_ONLY=false` 时为 `hci0`，`BT_EXTERNAL_ONLY=true` 时可为 `""`。
- 适配器按 `hciN` 数字升序排列。helper 失败返回 `502`。适配器枚举结果缓存 2 秒（含租约状态刷新）。

**`SnifferDevice`（`sniffers[]` 元素）**：

```json
{
  "kind": "nrf-sniffer-ble",
  "name": "Nordic nRF Sniffer for Bluetooth LE",
  "vid": "1915",
  "pid": "522a",
  "product": "nRF Sniffer for Bluetooth LE",
  "manufacturer": "Nordic Semiconductor ASA",
  "ports": ["/dev/ttyACM0", "/dev/ttyACM1"],
  "note_zh": "这是 OTA 空口抓包串口设备（不是 hciN 控制器），供 Wireshark/tshark 的 nrf_sniffer_ble extcap 使用。",
  "note_en": "This is an over-the-air capture serial device (not an hciN controller) used by the Wireshark/tshark nrf_sniffer_ble extcap."
}
```

| 字段 | 说明 |
| --- | --- |
| `kind` | `nrf-sniffer-ble`（`1915:522a` 或 product 含 `nRF Sniffer`）、`ubertooth`（`1d50:6002`）、`ti-sniffle`（VID `0451` 且 product 含 `CC1352`/`CC2652`，或 product 含 `sniffle`） |
| `name` / `vid` / `pid` / `product` / `manufacturer` / `serial` | 设备标识与 USB 描述符信息（`vid`/`pid` 小写十六进制；`product`/`manufacturer`/`serial` 为空时省略；`serial` 非空时出现） |
| `ports` | 该 USB 设备下发现的 `/dev/ttyACM*` / `/dev/ttyUSB*` 串口路径（排序、去重；无串口时为 `[]`） |
| `note_zh` / `note_en` | 双语提示：说明它是旁路空口抓包设备而非 `hciN` 控制器 |

`sniffers` 由只读扫描 `/sys/bus/usb/devices/*` 得出，不打开串口；无设备或非 Linux 环境返回 `[]`（`null` 不会出现）。设备需通过 Compose 的 `/dev:/dev` 挂载才能在容器内访问对应串口。

**`CapabilitiesSummary`**：

| 字段 | 说明 |
| --- | --- |
| `topology` | `none` / `ble-only` / `bredr-only` / `single-dual` / `dual-plus-fixture` / `multi-dual` |
| `summary_zh` / `summary_en` | 当前拓扑的中英文可读摘要（含角色推荐或“仅检测到内置蓝牙已忽略”提示） |
| `external_only` / `ignored_internal_count` | 是否仅外置模式，以及被忽略的内置控制器数量 |
| `primary_br` / `primary_ble` / `fixture_host` | 推荐的主测 BR/EDR 卡、主测 BLE 卡与 Fixture 承载卡（可省略） |
| `dual_count` / `bredr_count` / `le_count` / `ble_only_count` | 各类适配器数量 |
| `features` | 以特性 ID 为键的 `FeatureCapability` 映射，包含 `scan-both`、`scan-bredr`、`scan-le`、`inspect-bredr`、`inspect-le`、`ble-fixture`、`ble-fixture-loopback`、`hci-capture` 与 8 个测试用例 ID（`br-sdp`、`br-channel`、`l2ping`、`ble-read`、`ble-cycle`、`ble-write-command`、`ble-write`、`gatt-audit`） |

**`FeatureCapability`**：

| 字段 | 说明 |
| --- | --- |
| `id` | 特性/用例 ID |
| `title_zh` / `title_en` | 双语标题 |
| `category` / `category_zh` / `category_en` | 分类标识与双语标签（如 `dos-bounded`、`discovery`、`fixture`、`capture`） |
| `is_dos` | 是否属于有界 DoS 压测（`true` 表示压测类；只读审计、连通性探测、扫描识别与 Fixture 为 `false`） |
| `transport` | `BR/EDR` / `BLE` / `Dual` / `System` 等 |
| `available` | 当前硬件与工具链下是否可用 |
| `status` | `ready` / `degraded` / `unavailable`（例如仅 1 块 BLE 卡时 `ble-fixture-loopback` 为 `degraded`；未上电的 BLE 适配器会使 BLE 用例为 `degraded`；`hci-capture` 不可用时为 `degraded`） |
| `reason_zh` / `reason_en` | 不可用或降级的中英文原因（可省略） |
| `eligible_adapters` | 可用于该特性的适配器 ID 数组（无则 `[]`） |
| `recommended_adapter` | 推荐适配器 ID（可省略） |

---

## 内置 BLE Fixture

Fixture 模式在该适配器上运行 BlueZ GATT Application + BLE Advertisement，暴露固定测试服务，供另一只适配器运行 `ble-read`、`ble-write`、`ble-cycle`、`gatt-audit`、`ble-write-command` 等 BLE 正例。它是进程内运行的服务而非测试任务，不生成证据目录；启动后该适配器会被 `ble-fixture` 租约占用，其它操作选择同一适配器返回 `409`。

固定 GATT 结构：

- 服务 `9fbb0001-6284-4e2e-9c8e-3b7a2d546f10`
- 写入/回读特征 `9fbb0002-6284-4e2e-9c8e-3b7a2d546f10`（`read`、`write`、`write-without-response`）
- 同链路探针特征 `00002a00-0000-1000-8000-00805f9b34fb`（`read`）
- 设备信息服务 `0000180a-0000-1000-8000-00805f9b34fb`（Manufacturer/Model/Firmware 只读特征）

### `GET /api/v1/fixture`

返回当前或最后一次 Fixture 状态（`200`）。未启动时 `running=false` 且 UUID 字段仍返回固定默认值：

```json
{
  "running": true,
  "preset": "standard",
  "adapter": "hci2",
  "address": "AA:BB:CC:DD:EE:FF",
  "name": "BTFixture",
  "service_uuid": "9fbb0001-6284-4e2e-9c8e-3b7a2d546f10",
  "characteristic_uuid": "9fbb0002-6284-4e2e-9c8e-3b7a2d546f10",
  "probe_uuid": "00002a00-0000-1000-8000-00805f9b34fb",
  "started_at": "2026-12-29T11:00:00Z",
  "stopped_at": null,
  "writes": 12,
  "last_seq": 12,
  "last_payload_hex": "425444530c000000",
  "last_write_at": "2026-12-29T11:00:03Z"
}
```

`writes` / `last_seq` / `last_payload_hex` 来自 Fixture 目标端实际收到的 `WriteValue`；`last_seq` 解析 `BTDS + uint32le` 负载的第 5–8 字节。`error` 在启动或运行失败时出现。

### `POST /api/v1/fixture/start`

请求：

| 字段 | 类型 | 默认 | 约束 |
| --- | --- | --- | --- |
| `adapter` | string | 默认适配器 | `hciN` 且必须存在，且 `supports_le=true`、`supports_peripheral=true`（否则 `400 field: adapter`）；建议使用独立的 BLE 适配器（如 nRF52840 Zephyr HCI） |
| `name` | string | `BTFixture` | 1–20 字节可打印 ASCII |

成功返回 `200` 与 Fixture 状态（已完成 GATT 注册与广播）；适配器已被扫描/Fixture 占用返回 `409`；helper/D-Bus 失败返回 `502`。

### `POST /api/v1/fixture/stop`

优雅停止 Fixture helper 并释放适配器租约，返回最终状态（`200`）。未运行时也返回 `200` 与 `running=false`。

### `GET /api/v1/fixture/log`

返回 `200`：`{"chunk": "<最近 96 KiB 日志>", "status": <FixtureStatus>}`。

---

## 扫描与识别

### `POST /api/v1/scan`

同步执行设备发现，期间持有该适配器的同步租约。请求字段：

| 字段 | 类型 | 默认 | 约束 |
| --- | --- | --- | --- |
| `adapter` | string | 默认适配器 | `hciN` 且必须存在 |
| `transport` | string | `both` | `both` / `bredr` / `le` |
| `duration` | int | `8` | `3`–`30` 秒 |

响应 `200` 为 `ScanResult`：

| 字段 | 说明 |
| --- | --- |
| `adapter` / `transport` | 实际使用的适配器与传输层 |
| `duration_ms` | 实际耗时毫秒 |
| `scanned_at` | 完成时间（UTC） |
| `devices` | 设备数组（见下） |
| `summary` | `{total, le, bredr, dual, unknown, named, paired}` |
| `findings` | 发现数组（`{id, severity, title, detail, remediation, evidence}`） |

设备 `Device` 字段：`address`、`name`、`alias`、`display_name`、`address_type`、`transport`（`le`/`bredr`/`dual`/`unknown`）、`le_evidence`、`bredr_evidence`、`rssi`（可空）、`has_rssi`、`tx_power`、`class`、`icon`、`paired`、`bonded`、`trusted`、`blocked`、`connected`、`legacy_pairing`、`services_resolved`、`uuids`、`manufacturer_data`（`{"0x004c":"..."}`）、`service_data`、`advertising_flags`、`appearance`、`vendor`、`company_ids`、`last_seen`。结果按“有名称优先、RSSI 降序、地址升序”排序，并原子持久化到 `<BT_DATA_DIR>/scans/latest.json`。

发现类型：`ADAPTER-DISCOVERABLE`（warn）、`ADAPTER-PAIRABLE`（warn）、`DEVICE-LEGACY-PAIRING`（warn）、`SCAN-NO-DEVICES`（info）、`SCAN-BASELINE`（pass）。

错误：`400`（参数/适配器不存在/`transport` 非法/适配器传输能力不匹配）、`409`（适配器被占用）、`502`（helper/BlueZ 失败）。传输能力校验：`transport=bredr` 要求 `supports_bredr=true`（否则 `400 field: adapter`）；`transport=le` 要求 `supports_le=true`（否则 `400 field: adapter`）；`transport=both` 要求同时支持 BR/EDR 与 LE，即 `transport_mode=dual`（否则 `400 field: transport`，消息会建议可用的 `transport=le` 或 `bredr`）。

```bash
curl -s -X POST http://127.0.0.1:18081/api/v1/scan \
  -H 'Content-Type: application/json' \
  -d '{"adapter":"hci0","transport":"both","duration":8}'
```

### `GET /api/v1/scan/latest`

返回最近一次扫描的 `ScanResult`（服务启动时从 `<BT_DATA_DIR>/scans/latest.json` 恢复）。从未扫描时返回 `{"adapter":"","transport":"","duration_ms":0,"scanned_at":"0001-01-01T00:00:00Z","devices":[],"summary":{...零值},"findings":[]}`。响应 `200`。始终是完整 `ScanResult` 对象，不包裹在其它字段中。

### `POST /api/v1/inspect`

同步识别目标设备；期间持有适配器租约。请求字段：

| 字段 | 类型 | 默认 | 约束 |
| --- | --- | --- | --- |
| `adapter` | string | 默认适配器 | `hciN` 且必须存在 |
| `address` | string | 必填 | 合法单播 MAC |
| `transport` | string | `auto` | `auto` / `bredr` / `le` |
| `audit` | bool | `false`（前端默认 `true`） | 仅 BLE 使用：是否对可读特征做最多 64 次只读审计 |

- `transport=auto` 的判定：若最近一次扫描缓存中存在该地址且其传输类型为 `bredr` 或 `dual`，选择 `bredr`；否则（含 `le` 或未知）选择 `le`。
- `transport=bredr` 要求所选适配器 `supports_bredr=true`，`transport=le` 要求 `supports_le=true`，否则返回 `400 field: adapter`（消息说明适配器的 `transport_mode` 并提示选择双模/对应模式适配器）。
- BR/EDR 路径（`transport=bredr`）在 `name` 为空时会尽力通过 `hcitool -i <adapter> name <address>`（超时 3 秒）解析远端设备名；`hcitool` 缺失、超时或输出无效时静默忽略，不会导致 `inspect` 失败。

响应 `200` 为 `InspectResult`：

| 字段 | 说明 |
| --- | --- |
| `address` / `adapter` / `transport` | 目标与所用路径 |
| `name` | 设备名（来自扫描缓存、GATT 路径，或 BR/EDR 路径下尽力通过 `hcitool -i <adapter> name <address>` 解析；`hcitool` 失败/超时不影响结果） |
| `sdp` | BR/EDR 结果：`{services:[{name, handle, classes:[{uuid, name, uuid16}], psm, rfcomm_channel, protocol}], raw?, warning?}` |
| `gatt` | BLE 结果：`{connected, services:[{uuid, description, handle, characteristics:[{uuid, description, handle, properties, max_write_without_response_size, descriptors}]}], read_audit:[{uuid, handle, service_uuid, ok, value_hex, error}]}` |
| `findings` | 发现数组（含适配器可发现/可配对，以及 SDP/GATT 发现） |
| `security` | `pass` / `warn` / `fail`（任一 `high` → `fail`，否则任一 `warn` → `warn`，否则 `pass`） |
| `inspected_at` | 时间（UTC） |

- BR/EDR 使用 `sdptool -i <adapter> browse --xml <address>`（20 秒超时），最多解析 256 条 XML 记录；对 HID、OBEX、PAN、SAP、MAP、SPP 等高风险 Profile 生成发现（warn/high），无命中时 `SDP-BASELINE`（pass），无记录时 `SDP-NO-SERVICES`（info）。
- BLE 使用 helper `gatt-inspect --adapter <adapter> --address <address> --timeout 8 [--audit --max-reads 64]`（Go 端 30 秒超时），只读、不配对、不写入、不订阅。发现包括 `GATT-HID-SERVICE`（high）、`GATT-WRITABLE`（warn）、`GATT-READ-WITHOUT-PAIRING`（info）、`GATT-AUTH-ENFORCED`（pass）、`GATT-AUDIT-NO-READ`（info）、`GATT-BASELINE`（pass）、`GATT-NO-SERVICES`（info）。

错误：`400`（参数/适配器不存在/适配器传输能力不匹配）、`409`（适配器占用）、`502`（`sdptool` 失败/目标无响应/helper 失败）。`sdptool` 报告 `failed to connect`、`host is down` 或 `connection refused` 时统一返回 `502`。

```bash
curl -s -X POST http://127.0.0.1:18081/api/v1/inspect \
  -H 'Content-Type: application/json' \
  -d '{"adapter":"hci0","address":"AA:BB:CC:DD:EE:FF","transport":"le","audit":true}'
```

---

## 有界测试任务

所有 `POST /api/v1/tests/<case>` 成功时返回 `202 Accepted` 与 `{"job": Snapshot}`；任务异步执行并占用指定适配器直到结束。参数校验失败、适配器不存在或传输能力不匹配返回 `400`（`field: adapter`）；适配器已被占用返回 `409`。BR/EDR 用例（`br-sdp`、`br-channel`、`l2ping`）要求适配器 `supports_bredr=true` 且有本地蓝牙地址；BLE 用例（`ble-read`、`ble-cycle`、`ble-write-command`、`ble-write`、`gatt-audit`）要求适配器 `supports_le=true` 且已上电（`powered=true`）；不满足时返回 `400`，消息包含适配器的 `transport_mode` 并提示改选双模/对应模式的适配器。

### `POST /api/v1/tests/br-sdp`

在 SDP PSM 1 上有界发送 ServiceSearch 请求并核对响应。请求字段：

| 字段 | 类型 | 默认 | 约束 |
| --- | --- | --- | --- |
| `adapter` | string | 默认适配器 | 必须存在且有本地地址 |
| `target` | string | 必填 | 单播 MAC |
| `rate` | float | `10` | `0.1`–`20` 次/秒 |
| `duration` | float | `10` | `1`–`60` 秒 |
| `max_ops` | int | `100` | `1`–`400` |
| `uuid16` | int | `4363`（`0x110B`） | `0`–`65535` |

任务超时 `duration + 45` 秒。固定查询单个 UUID16、最多请求 16 条记录；遇到 SDP continuation 以 `needs_continuation` 结束（退出码 2）。

```bash
curl -s -X POST http://127.0.0.1:18081/api/v1/tests/br-sdp \
  -H 'Content-Type: application/json' \
  -d '{"adapter":"hci0","target":"AA:BB:CC:DD:EE:FF","rate":10,"duration":10,"max_ops":100,"uuid16":4363}'
```

### `POST /api/v1/tests/br-channel`

循环建立、保持并本地关闭到 SDP PSM 1 的 L2CAP 信道（不发送业务数据）。请求字段：

| 字段 | 类型 | 默认 | 约束 |
| --- | --- | --- | --- |
| `adapter` | string | 默认适配器 | 必须存在且有本地地址 |
| `target` | string | 必填 | 单播 MAC |
| `cycles` | int | `5` | `1`–`10` |
| `hold` | float | `2` | `1`–`5` 秒 |
| `gap` | float | `3` | `3`–`30` 秒 |

任务超时 `cycles × (3 + hold + gap) + 45` 秒（下限保护）。

### `POST /api/v1/tests/l2ping`

调用系统 `l2ping` 执行限次 L2CAP Echo。请求字段：

| 字段 | 类型 | 默认 | 约束 |
| --- | --- | --- | --- |
| `adapter` | string | 默认适配器 | 必须存在 |
| `target` | string | 必填 | 单播 MAC |
| `count` | int | `10` | `1`–`1000` |
| `size` | int | `44` | `44`–`1024` 字节 |
| `delay_ms` | int \| null | `200` | `0`–`5000` 毫秒；`flood=true` 时强制为 0 |
| `timeout_ms` | int | `1000` | `100`–`10000` 毫秒 |
| `flood` | bool | `false` | 传 `-f`（洪泛模式，忽略延迟） |
| `verify` | bool | `false` | 传 `-v` |

实际命令：`l2ping -i <adapter> -s <size> -c <count> -t <ceil(timeout_ms/1000)> [-f | -d <ceil(delay_ms/1000)>] [-v] <target>`。任务墙钟超时 `count × (delaySec + timeoutSec) + 30` 秒，封顶 15 分钟。`l2ping` 缺失时任务失败（`error: l2ping is not installed in this environment`），并非同步 501。

```bash
curl -s -X POST http://127.0.0.1:18081/api/v1/tests/l2ping \
  -H 'Content-Type: application/json' \
  -d '{"adapter":"hci0","target":"AA:BB:CC:DD:EE:FF","count":10,"size":44,"delay_ms":200,"timeout_ms":1000,"flood":false,"verify":false}'
```

### `POST /api/v1/tests/ble-read`

在已确认的 GATT 特征上有界重复读取。请求字段：

| 字段 | 类型 | 默认 | 约束 |
| --- | --- | --- | --- |
| `adapter` | string | 默认适配器 | 已上电且存在 |
| `target` | string | 必填 | 单播 MAC |
| `characteristic` | string | 必填 | 16/128 位 UUID 或 `0xHANDLE` |
| `rate` | float | `10` | `0.1`–`20` 次/秒 |
| `duration` | float | `10` | `1`–`60` 秒 |
| `max_ops` | int | `100` | `1`–`400` |

任务超时 `duration + 70` 秒。

### `POST /api/v1/tests/ble-cycle`

串行执行 LE 连接、保持与主动断开循环。请求字段：

| 字段 | 类型 | 默认 | 约束 |
| --- | --- | --- | --- |
| `adapter` | string | 默认适配器 | 已上电且存在 |
| `target` | string | 必填 | 单播 MAC |
| `cycles` | int | `5` | `1`–`10` |
| `hold` | float | `2` | `1`–`5` 秒 |
| `gap` | float | `3` | `3`–`30` 秒 |

任务超时 `cycles × (10 + 10 + hold + 5 + gap) + 45` 秒。

### `POST /api/v1/tests/ble-write-command`

针对固定测试 Fixture 的有界无响应写：服务 `9fbb0001-6284-4e2e-9c8e-3b7a2d546f10`，特征 `9fbb0002-6284-4e2e-9c8e-3b7a2d546f10`（需支持 `write-without-response` 与 `read`）；每次写入 8 字节 `BTDS` + 小端 uint32 序号；同时通过探针特征 `00002a00-0000-1000-8000-00805f9b34fb`（Device Name，需可读）做同链路通信观察。请求字段：

| 字段 | 类型 | 默认 | 约束 |
| --- | --- | --- | --- |
| `adapter` | string | 默认适配器 | 已上电且存在 |
| `target` | string | 必填 | 单播 MAC |
| `rate` | float | `100` | `0.1`–`100` 次/秒 |
| `duration` | float | `10` | `1`–`10` 秒 |
| `max_ops` | int | `1000` | `1`–`1000` |
| `baseline` | float | `5` | `0`–`60` 秒（基线探针窗口） |
| `recovery` | float | `10` | `0`–`120` 秒（恢复探针窗口） |
| `confirm_fixture` | bool | 必填 `true` | 未确认返回 `400 field: confirm_fixture` |
| `target_acknowledged` | — | 不验证 | 目标 ACK 不由本工具确认 |

任务超时 `duration + baseline + recovery + 75` 秒。基线探针必须全部 `ok` 才会开始负载，否则任务失败。测试特征缺失/属性不符/`max_write_without_response_size < 8` 或探针缺失时任务失败。`api_accepted` 仅代表 API 提交被接受，不等于目标接收或处理；`readback_match` 为最后一次写入值回读，不是累计计数。

### `POST /api/v1/tests/ble-write`

通用有界 GATT 写入，需显式确认。请求字段：

| 字段 | 类型 | 默认 | 约束 |
| --- | --- | --- | --- |
| `adapter` | string | 默认适配器 | 已上电且存在 |
| `target` | string | 必填 | 单播 MAC |
| `characteristic` | string | 必填 | 16/128 位 UUID 或 `0xHANDLE`；需支持所选写入模式 |
| `payload_hex` | string | 必填 | 非空偶数长度十六进制，解码后 1–512 字节（规范化时去首尾空白并转小写） |
| `mode` | string | `without` | `with`（有响应写）或 `without`（无响应写，检查 `max_write_without_response_size`） |
| `rate` | float | `5` | `0.1`–`100` 次/秒 |
| `duration` | float | `5` | `1`–`30` 秒 |
| `max_ops` | int | `25` | `1`–`1000` |
| `confirm` | bool | 必填 `true` | 未确认返回 `400 field: confirm` |

任务超时 `duration + 70` 秒。注意 `payload_hex` 校验按解码后字节数 ≤512；非十六进制或空返回 `400`。

### `POST /api/v1/tests/gatt-audit`

不发起配对，枚举 GATT 服务并对可声明为可读的特征做限次读取审计。请求字段：

| 字段 | 类型 | 默认 | 约束 |
| --- | --- | --- | --- |
| `adapter` | string | 默认适配器 | 已上电且存在 |
| `target` | string | 必填 | 单播 MAC |
| `max_reads` | int | `64` | `1`–`128` |

任务超时 75 秒；内部调用 helper `gatt-inspect --audit --max-reads <max_reads>`（Go 端 30 秒超时）。结果 `data.gatt` 携带完整服务与读取审计明细。

---

## 任务

### `GET /api/v1/jobs?kind=<kind>`

返回内存中的任务快照，按最新优先排序（`kind` 可选，按用例过滤）。响应 `200`：

```json
{"jobs": [{"id": "a1b2c3d4e5f6", "kind": "l2ping", "status": "succeeded", "...": "..."}]}
```

任务最多保留最近 100 个；重启清空。

### 任务快照 `Snapshot`

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | string | 12 位十六进制任务 ID |
| `kind` | string | 用例名（如 `br-sdp`、`ble-read`、`l2ping`） |
| `title` | string | 中文标题 |
| `command` | string | 展示用命令（参数格式化，不执行 shell） |
| `status` | string | `running` / `succeeded` / `failed` / `canceled` / `timeout` |
| `started_at` | string | 开始时间 |
| `ended_at` | string（可省略） | 结束时间；仅任务结束后出现 |
| `elapsed_ms` | int | 已运行时或总耗时（毫秒） |
| `exit_code` | int | 退出码（如记录） |
| `error` | string（可省略） | 错误/取消原因 |
| `result` | object（可省略） | 结果映射，结束后包含 `run_id`、`status`、`case`、`kind`、`title`、`target`、`adapter`、`metrics`、`findings`、`plan`、`capture`、`capture_summary`、`report_url`、`evidence_dir`、`files` 等；`gatt-audit` 还含 `gatt` |
| `log_bytes` | int | 当前保留日志字节数（上限 524288） |
| `truncated` | bool（可省略） | 日志被截断时为 `true` |

工作负载结果状态（`result.status` / `result.json.status`）：`completed`、`needs_continuation`、`failed`、`interrupted`、`timeout`。`needs_continuation` 时任务快照可为 `succeeded`（工作负载正常返回退出码 2）；超时对应任务 `timeout`；用户取消对应任务 `canceled`。

### `GET /api/v1/jobs/{id}`

返回 `200 {"job": Snapshot}`；不存在返回 `404`。

### `GET /api/v1/jobs/{id}/log?offset=N`

`offset` 为字节偏移（非负整数，缺失或非法时按 0 处理；超过日志长度时截到末尾）。响应 `200`：

```json
{
  "chunk": "15:04:05.000 l2ping_start ...\n",
  "next_offset": 1234,
  "status": "running",
  "job": {"id": "...", "log_bytes": 1234, "...": "..."}
}
```

日志已清除 ANSI 转义序列，回车归一化为换行；单任务保留上限 512 KiB，超出后追加 `[log truncated]` 且不再增长。任务不存在返回 `404`。

### `DELETE /api/v1/jobs/{id}`

请求取消运行中任务。响应 `200`：

```json
{"ok": true, "job": {"id": "...", "status": "running", "...": "..."}}
```

`ok` 表示任务存在且调用时仍在运行（已触发取消）；任务不存在返回 `404`；已完成任务返回 `{"ok": false, "job": ...}`。取消后后台会写停止标记文件并等待 helper/子进程退出，任务最终转为 `canceled`（或 `timeout`）。

---

## 证据与运行

`run_id` 格式固定为 `YYYYMMDD-HHMMSS-<4 位十六进制>`；不匹配时返回 `400 field: id`。

### `GET /api/v1/runs`

扫描 `<BT_EVIDENCE_DIR>` 下合法命名的运行目录并读取 `result.json`（损坏/缺失的目录跳过），按 `started_at` 降序、ID 降序排列。响应 `200`：

```json
{
  "runs": [
    {
      "id": "20260101-120000-ab12",
      "case": "l2ping",
      "kind": "l2ping",
      "title": "BR/EDR · L2CAP Ping 回显",
      "status": "completed",
      "target": "AA:BB:CC:DD:EE:FF",
      "adapter": "hci0",
      "created_at": "2026-01-01T12:00:00Z",
      "duration_ms": 3210,
      "capture": "capture.btsnoop",
      "findings_count": 1,
      "security": "pass",
      "report_url": "/api/v1/runs/20260101-120000-ab12/report"
    }
  ]
}
```

`security` 由 `findings` 评级（任一 `high` → `fail`，否则任一 `warn` → `warn`，否则 `pass`）；若 `status` 为 `failed` / `timeout` / `interrupted`，即使没有结构化发现也至少返回 `warn`，避免失败运行在列表中被误读为通过。

### `GET /api/v1/runs/{id}`

返回 `200` 运行详情 `RunDetail`：

| 字段 | 说明 |
| --- | --- |
| `id` | 运行 ID |
| `result` | `result.json` 完整内容（`run_id`、`case`、`kind`、`status`、`title`、`target`、`adapter`、`started_at`、`finished_at`、`duration_ms`、`metrics`、`findings`、`plan`、`capture`、`capture_summary`、`data`、`interpretation`、`error`、`version`） |
| `plan` | `plan.json` 内容（读取失败时为空对象） |
| `files` | 目录下全部普通文件的实时列表 `[{name, size, sha256}]`，按名称排序 |
| `manifest_ok` | manifest 校验是否通过 |
| `manifest_errors` | 校验错误数组（仅失败时出现） |

运行目录或 `result.json` 不存在返回 `404`。

### `GET /api/v1/runs/{id}/report`

以 `text/markdown; charset=utf-8`、`Content-Disposition: inline; filename="report.md"` 返回 `report.md`。缺失返回 `404`。

### `GET /api/v1/runs/{id}/files/{name}`

只允许以下白名单文件名：`plan.json`、`events.jsonl`、`result.json`、`report.md`、`manifest.json`、`worker.log`、`capture.btsnoop`；其它名称返回 `400 field: name`；文件不存在返回 `404`。`Content-Type` 按扩展名：`.json` 为 `application/json`，`.md` 为 `text/markdown`，`.jsonl`/`.log` 为 `text/plain`，其余 `application/octet-stream`。默认 `Content-Disposition: attachment`；`?inline=1` 时改为 `inline`。

```bash
curl -s -o report.md http://127.0.0.1:18081/api/v1/runs/20260101-120000-ab12/files/report.md
```

### `POST /api/v1/runs/{id}/verify`

复核 `manifest.json`。请求体不参与处理（可为空或任意内容）。`run_id` 格式非法返回 `400 field: id`；否则通常返回 `200`：

```json
{"ok": true, "checked": 5, "errors": []}
```

- `checked`：清单中条目数量（`manifest.json` 本身不在清单内）。
- 失败条件：`manifest.json` 缺失（含运行目录不存在时返回 `200 {"ok":false,"errors":["manifest.json is missing"]}`）/非法 JSON、`run_id` 不匹配、条目文件名不安全、文件缺失、大小不符、SHA-256 不符、目录内存在未列入清单的普通文件（排除 `manifest.json` 与 `*.tmp`）。
- 校验只证明文件内容与清单一致（完整性），不证明测试结论、空口到达或目标状态。

```bash
curl -s -X POST http://127.0.0.1:18081/api/v1/runs/20260101-120000-ab12/verify \
  -H 'Content-Type: application/json' -d '{}'
```

### `DELETE /api/v1/runs/{id}`

删除该运行的证据目录（`os.RemoveAll`）。响应 `200 {"ok": true}`；不存在的运行目录返回 `404`。

---

## BTSnoop 分析

### `POST /api/v1/analysis/btsnoop`

根据 `Content-Type` 分两种模式：

**1. 上传分析（`multipart/form-data`）**：表单字段 `file` 为 `.btsnoop` 文件。请求体总限制 64 MiB + 8 MiB，文件大小超过 64 MiB 返回 `413`；临时文件创建在 `BT_RUN_DIR` 并在请求结束删除。解析失败返回 `400`（消息前缀 `capture analysis failed: `）。响应 `200` 为 `HCIResult`（见下）。

```bash
curl -s -X POST http://127.0.0.1:18081/api/v1/analysis/btsnoop \
  -F 'file=@capture.btsnoop'
```

**2. 运行内抓包分析（JSON）**：请求体 `{"run_id": "<run-id>"}`，分析该运行目录下的 `capture.btsnoop`。`run_id` 为空返回 `400`；运行或文件不存在返回 `404`/`400`；解析失败返回 `400 capture analysis failed: ...`。响应 `200` 为 `HCIResult`。

```bash
curl -s -X POST http://127.0.0.1:18081/api/v1/analysis/btsnoop \
  -H 'Content-Type: application/json' -d '{"run_id":"20260101-120000-ab12"}'
```

### `HCIResult`

```json
{
  "ok": true,
  "format": "btsnoop",
  "version": 1,
  "datalink": 2001,
  "packets": 1234,
  "bytes": 98765,
  "hci": {"commands": 40, "events": 80, "acl": 1100, "sco": 0, "iso": 0, "other": 0},
  "top_commands": [{"name": "LE Set Scan Enable", "count": 4}],
  "top_events": [{"name": "Command Complete", "count": 40}],
  "le_meta": [{"name": "LE Advertising Report", "count": 200}],
  "att_ops": [{"name": "Read Request", "count": 50}],
  "smp_ops": [],
  "first_ts": "2026-01-01T12:00:00.123Z",
  "last_ts": "2026-01-01T12:00:08.456Z",
  "warnings": []
}
```

解析细节与 datalink 1001/2001 行为见 [ARCHITECTURE.md](ARCHITECTURE.md#btsnoop-解析器行为) 与 [EVIDENCE.md](EVIDENCE.md)。

---

## 完整示例：启动一次 Fixture 写入并校验证据

```bash
BASE=http://127.0.0.1:18081

# 1) 启动任务（返回 202；记录 job.id）
JOB=$(curl -s -X POST "$BASE/api/v1/tests/ble-write-command" \
  -H 'Content-Type: application/json' \
  -d '{"adapter":"hci0","target":"AA:BB:CC:DD:EE:FF","rate":100,"duration":10,"max_ops":1000,"baseline":5,"recovery":10,"confirm_fixture":true}' \
  | python3 -c 'import json,sys; print(json.load(sys.stdin)["job"]["id"])')

# 2) 轮询任务状态直到结束
curl -s "$BASE/api/v1/jobs/$JOB"

# 3) 任务结束后从 result 中取 run_id
curl -s "$BASE/api/v1/jobs/$JOB" | python3 -c 'import json,sys; print(json.load(sys.stdin)["job"]["result"]["run_id"])'

# 4) 查看运行详情与报告、校验证据
curl -s "$BASE/api/v1/runs/<run-id>"
curl -s "$BASE/api/v1/runs/<run-id>/report"
curl -s -X POST "$BASE/api/v1/runs/<run-id>/verify" -H 'Content-Type: application/json' -d '{}'
```

启用令牌时在每个请求添加 `-H "Authorization: Bearer <token>"`；健康检查示例：`curl -s "$BASE/api/v1/health"`。
