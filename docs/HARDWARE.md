# 硬件与适配器指南

## 适配器角色与独占

- 本工具通过宿主机 BlueZ 使用 **Linux `hciN` 控制器**。同一时间一块适配器只承载一个操作：扫描（`scan`）、识别（`inspect`）或一个测试任务（`br-*` / `l2ping` / `ble-*` / `gatt-audit`）。
- 独占由后端进程内租约保证（`GET /api/v1/adapters` 中 `busy_by` 显示占用任务）；冲突请求返回 `409`。租约按 `hciN` 字符串匹配，不跨进程/容器协调。
- 同时接入两块适配器时可为两块分别启动任务（每块仍一次一个任务）；未配置默认适配器时推荐值为首个“已上电且空闲”的控制器，配置了 `BT_DEFAULT_ADAPTER` 且该控制器存在时则优先推荐它，也可手动选择另一块空闲适配器。
- 识别适配器优先看蓝牙地址、USB VID:PID、HCI 版本与驱动，而非仅看 `hci0`/`hci1` 编号——重启或更换 USB 端口后编号可能变化。可用 `BT_DEFAULT_ADAPTER` 固定默认适配器。
- `/api/v1/adapters` 的 `default` 取 `BT_DEFAULT_ADAPTER`（若存在），否则取推荐值，列表为空时为 `hci0`；配置的默认适配器存在时，`recommended` 与对应的 `Adapter.recommended=true` 会指向它。未配置时 `recommended` 为首个已上电且空闲适配器（否则列表首个）。
- 适配器上电：正常扫描时若适配器未上电，helper 会通过 BlueZ 设置 `Powered=true` 并在结果 `powered_on` 标记；测试完成后不自动关闭。BLE 测试要求适配器已上电（`powered=true`），BR 测试要求适配器有本地蓝牙地址。容器不会修改 `Discoverable` / `Pairable` / `rfkill` 状态。

## 推荐设备与角色

| 设备 | 建议角色 | 适用场景 | 注意事项 |
| --- | --- | --- | --- |
| Realtek / 通用 USB 蓝牙 5.0–5.3 适配器（外接，双模） | 双模主适配器（推荐） | 扫描、SDP/GATT 识别、全部 BR/EDR 与 BLE 用例（含 `ble-read`、`ble-write`、`ble-cycle`、`ble-write-command`、`gatt-audit`） | 默认开启 `BT_EXTERNAL_ONLY=true`，自动忽略主机内置/板载蓝牙，仅使用外接可插拔 USB Dongle（需设为 `BT_EXTERNAL_ONLY=false` 才允许使用板载蓝牙） |
| CSR 4.0 USB 适配器（可选） | BR/EDR 主力 | 设备发现、SDP 识别、`br-sdp`、`br-channel`、`l2ping` | BLE 能力取决于固件与内核，属于尽力而为；BLE 测试优先使用 5.x 双模适配器 |
| 通用蓝牙 5.0 USB 适配器（可选） | 双模主力 | BLE 扫描、GATT 识别与 BLE 负载，以及 BR/EDR 用例 | 需确认芯片在 Linux BlueZ 下被正确驱动（`btusb` 等）；任务期间独占 |
| nRF52840 Dongle（可选） | BLE Fixture 承载适配器 / 参考外设 | 刷入 Zephyr `hci_usb` 固件后作为标准 `hciN` BLE 控制器，可由本工具选择并承载内置 BLE Fixture；也可烧录参考外设/嗅探固件作为外部对端 | 状态取决于固件：Zephyr `hci_usb` 显示为 `2fe3:000b` 并参与 `/adapters` 与租约；`nRF52 Connectivity` 串口固件不会作为 `hciN` 出现 |

> 不要把需要 `nRF Connect` 的 `nRF52 Connectivity` 串口固件当作 `hciN` 控制器；刷入 **Zephyr `hci_usb` 固件** 后，nRF52840 Dongle 会被 BlueZ 识别为标准 `hciN` BLE 控制器，可由本工具选择并承载内置 BLE Fixture。本工具自身的抓包证据来自主机—控制器 HCI（`btmon -w capture.btsnoop`），不是独立空口嗅探。

### 角色分配建议

- 只有一块双模适配器（如 Realtek 5.3）：所有用例串行执行，测试期间等待任务结束。
- Realtek 5.3 + CSR 4.0：可让 Realtek 承担 BLE 与通用任务、CSR 承担 BR/EDR 任务，以提高并行度；仍可用另一块继续单任务测试。注意每块适配器一次只能运行一个任务，且两块适配器可能同时被扫描/测速影响空口环境。
- 目标外设与测试适配器保持合理距离、避免 2.4 GHz 强干扰（WiFi 2.4G、微波炉等）；必要时用 nRF52840 参考外设固件 + 串口日志核对目标侧接收计数。
- 本实验室典型 USB 组合：CSR 4.0 作为主测适配器（可通过 `BT_DEFAULT_ADAPTER` 固定）；nRF52840（Zephyr `hci_usb`）作为内置 BLE Fixture 承载适配器；CSR 5.x/第二只经典 dongle 或外部授权手机作为 BR/EDR 目标。启动 BR/EDR 目标测试前确认目标处于可连接/可发现状态。

## 内置 BLE Fixture 模式

「BLE Fixture 模式」页面与 `/api/v1/fixture*` 会在选定适配器上运行 BlueZ GATT Application + 广播，默认名称 `BTFixture`，暴露：

- 测试服务 `9fbb0001-6284-4e2e-9c8e-3b7a2d546f10`
- 写入/回读特征 `9fbb0002-6284-4e2e-9c8e-3b7a2d546f10`（`read` / `write` / `write-without-response`；`WriteValue` 更新回读值并记录 `BTDS+seq`）
- 探针特征 `00002a00-0000-1000-8000-00805f9b34fb`（`read`）
- 设备信息服务 `0000180a-0000-1000-8000-00805f9b34fb`（Manufacturer / Model / Firmware Revision 只读）

使用方式：在「BLE Fixture 模式」选择承载适配器（推荐刷 Zephyr `hci_usb` 的 nRF52840）并启动；另一只适配器（如 CSR 4.0）在「BLE 低功耗蓝牙测试」中选择 Fixture 页面显示的目标地址。Fixture 期间所选承载适配器被 `ble-fixture` 租约独占，停止即释放。状态与 API 字段见 [API.md](API.md)。

## BLE Fixture 服务要求（`ble-write-command`）

`ble-write-command` 只针对固定测试 Fixture 设计。目标设备必须作为可连接的 BLE 外设（connectable advertising），在单次连接中暴露以下 GATT 结构：

| 角色 | UUID | 要求 |
| --- | --- | --- |
| 测试服务 | `9fbb0001-6284-4e2e-9c8e-3b7a2d546f10` | 必须存在；包含下述测试特征 |
| 测试写入/回读特征 | `9fbb0002-6284-4e2e-9c8e-3b7a2d546f10` | 必须同时支持 `write-without-response` 与 `read`；`max_write_without_response_size` ≥ 8 字节（未声明时按 20 字节处理） |
| 同链路探针特征 | `00002a00-0000-1000-8000-00805f9b34fb`（Device Name，0x2A00） | 必须可读；用于基线、负载期与恢复期的同链路通信探针 |

### 协议与行为

- 负载阶段向测试特征发送 8 字节无响应写：ASCII `BTDS`（`42 54 44 53`）+ 小端 `uint32` 序号（从 1 递增），序号按提交次数递增。
- 开始负载前先对探针特征做一次不计时的预热读取（日志 `probe_warmup`，用于让新建连接的链路与协议栈稳定），随后在 `baseline` 窗口（默认 5 秒）读取基线；基线样本必须**全部 ok** 才会启动命令负载，否则任务失败。预热读取失败不会直接终止，但基线仍需全部 ok。
- 负载期间以约 1 秒间隔读取探针特征（单次超时 1 秒，慢样本阈值 250 ms）；连续 2 个慢样本或任一错误会停止继续发送负载（`end_reason=probe_stop`），随后进入恢复期探针（`recovery`，默认 10 秒）。
- 负载结束后对测试特征做一次读取回读（`write_fixture_readback`），比较值是否等于最后一次写入载荷（`readback_match`）。**这是末值观测，不是累计接收计数**；Fixture 若将最后一次写入值保存在可读特征中，`readback_match=true`。
- 探针只证明同一连接上的通信是否退化（`scope=same_link_communication_only`），**不证明整机 DoS 或目标业务不可用**（`whole_device_dos=not_determined`）。
- 目标特征若要求认证/加密/配对才能写或读，基线/回读会失败并导致任务失败；本用例不发起配对流程。
- 工具不验证目标 ACK：`api_accepted` 只代表 Bleak API 提交被接受，`target_received` / `target_processed` 固定为 `not_verified`。要确认目标逐条接收与处理，请使用参考外设固件在目标侧记录接收计数/末值，或使用独立空口 BLE 抓包与目标日志交叉核对。

### 参考外设实现建议

- 优先使用本工具内置 Fixture 模式（Zephyr HCI 的 nRF52840 作为承载适配器）；也可使用烧录专用外设固件的 nRF52840，将测试特征设为可读、可无响应写且返回最后写入值，并在目标侧记录每条 `BTDS+seq` 的接收计数与最终值，供测试后核对。
- Device Name 特征一般由协议栈自动暴露；确保其特征属性包含 `read` 且能被未配对连接读取。
- 若使用自定义外设，请确保 8 字节写入不超过协商 MTU 下的无响应写最大长度（默认 20 字节）。

## USB 直通与宿主机准备

1. **宿主机 BlueZ 正常运行**：`systemctl status bluetooth`；若使用 D-Bus 会话/系统总线，确认 `/run/dbus/system_bus_socket` 存在。
2. **接入 USB 适配器并解除阻塞**：`rfkill list`、`bluetoothctl list`、`btmgmt info`、`lsusb`、`ls -l /sys/class/bluetooth/`；必要时执行 `rfkill unblock bluetooth` 与 `bluetoothctl power on`。`hci0`/`hci1` 编号可能变化，结合地址与 USB VID:PID 识别。
3. **直通到容器**：Compose 已配置 `network_mode: host`、`privileged: true`，挂载 `/dev/bus/usb:/dev/bus/usb`、`/run/dbus:/run/dbus` 与 `bt-data:/data`。容器内不运行 `bluetoothd`，不加载驱动；驱动与固件由宿主机内核负责。
4. **验证**：打开「系统与工具链」或调用 `/api/v1/system`，确认 `adapters` 列出目标 `hciN`、`powered=true`、USB VID/PID 与版本符合预期，`helper.available=true`，需要抓包时 `capture_available=true`。
5. **短扫描验证**：在「扫描与识别」选择适配器与传输层（Both / BR/EDR / BLE），时长 3–30 秒，确认能发现附近设备；再对授权目标做 `inspect`。

### 权限与能力说明

- `privileged: true` 与 root 主要是为了 `btmon`（`CAP_NET_ADMIN`/`CAP_NET_RAW`）与原始 HCI/L2CAP 操作；本地直接运行需 `sudo scripts/run.sh` 或等效 capability。
- `BT_ENABLE_CAPTURE=false` 可关闭抓包以避免 `btmon` 权限/环境问题，但任务不再生成 `capture.btsnoop`。
- 容器共享宿主机网络命名空间与内核；不修改或替换宿主机内核、驱动或 `bluetoothd` 配置。

## 安全与授权

- 所有主动测试（`br-sdp`、`br-channel`、`l2ping`、`ble-read`、`ble-cycle`、`ble-write-command`、`ble-write`、`gatt-audit`）**仅可在你拥有或已获得明确书面授权的设备与射频环境中执行**。
- `ble-write` 使用操作员指定的特征与载荷，必须显式 `confirm=true`；`ble-write-command` 仅面向上述固定 Fixture UUID，必须 `confirm_fixture=true`，不要对生产设备或未知外设运行。
- 写入/读取可能触发目标侧副作用（如状态改变、日志记录、功耗变化）；测试前确认目标可恢复并避免在关键业务时段执行。
- nRF52840 参考外设/嗅探仅用于授权环境；嗅探固件捕获的空口数据同样可能包含敏感信息，请按证据数据管理要求保存与删除。
- 发现异常或漏洞请遵循 [SECURITY.md](SECURITY.md) 与仓库根目录 [SECURITY.md](../SECURITY.md)。
