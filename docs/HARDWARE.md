# 硬件与适配器指南

## 主动硬件检测与仅外置 USB 模式

- **默认仅使用外置 USB Dongle（`BT_EXTERNAL_ONLY=true`）**：后端通过 sysfs（`/sys/class/bluetooth/hciN/device`）自动判别控制器位置：USB 设备且 `removable=fixed` 或非 USB 总线（PCI/SDIO/UART/ACPI 板载蓝牙）会被归类为 `internal` 并自动忽略（在 `ignored_internal` 中透明展示），避免误占宿主机自带蓝牙；仅 `removable=removable` 等外接控制器参与测试。如需临时包含板载蓝牙，设置 `BT_EXTERNAL_ONLY=false`。
- **精确区分双模与纯 BLE**：BlueZ D-Bus `Adapter1` 对部分纯 BLE 控制器（如 Zephyr `hci_usb`）也会暴露通用 UUID；后端会结合 `btmgmt info` 的 `supported settings`（`br/edr` / `le` / `advertising`）准确识别每块卡为 `dual`、`ble-only` 或 `bredr-only`，并自动拦截不匹配的测试请求（例如对纯 BLE 卡发起 `br-sdp` 直接返回 `400`）。识别结果体现在 `/api/v1/adapters` 的 `location`、`external`、`transport_mode`、`detected_role`、`supports_bredr`、`supports_le`、`supports_advertising`、`supports_peripheral`、`supported_settings`、`current_settings` 与 `capabilities` 中。
- **主动发现 USB 串口 OTA 嗅探器**：后端只读扫描 `/sys/bus/usb/devices/*`，按 VID:PID 与 product 识别 nRF Sniffer（`1915:522a`）、Ubertooth One（`1d50:6002`）与 TI Sniffle，在 `sniffers` 字段中列出 VID:PID 与 `/dev/ttyACM*` 端口；它们不占用适配器租约，也不会作为 `hciN` 参与测试。

## 硬件套装分级方案（L1 / L2 / L3 / L3+）

按「精简到满配」分级配置，方便个人复用或团队分发：

| 档位 | 硬件组成（示例标识/颜色） | 固件要求 | 覆盖能力 |
| --- | --- | --- | --- |
| **L1 · 基础版（1 卡）** | 1 × 外置 **USB 双模蓝牙 5.x Dongle**（如 `V5.0` 双模卡；新购推荐 Realtek RTL8761B/BW） | 免刷（出厂标准 HCI 固件） | 测外部设备：扫描、SDP/GATT 识别、全部 8 类 BR/EDR + BLE 用例（串行）、`btmon` HCI 抓包 |
| **L2 · 标准自闭环版（2 卡，主推）** | L1 + 1 × **nRF52840 Dongle**（如**红色**板子） | **Zephyr `hci_usb`**（枚举为 `2fe3:000b`；第三方无外部 32.768 kHz 晶振板须加 `CONFIG_CLOCK_CONTROL_NRF_K32SRC_RC=y`） | **完整跑通 `Bluetooth_Test_Tool` 全部功能**：双模卡主测，红色 nRF52840 专职承载内置 BLE Fixture 做本机闭环测试 |
| **L3 · 专业空口抓包版（3 卡）** | L2 + 1 × **第 2 块 nRF52840 Dongle**（如**蓝色** PCA10059） | **Nordic `nRF Sniffer for Bluetooth LE`** | L2 全部能力 + **独立空口 OTA 抓包**（配合 Wireshark 分析重传、空口丢包、连接参数与加密流程） |
| **L3+ · 完整实验室四件套（4 卡）** | L3 + 1 × **CSR 4.0 USB Dongle** | 免刷（出厂标准 HCI 固件） | L3 全部能力 + **独立 BR/EDR 副卡**（可与 5.x 双模并行测 BR/EDR、兼容性对比或充当临时 BR/EDR 目标） |

> 常见颜色标记建议：用**不同颜色外壳/贴纸**区分角色（例如：**红色** nRF52840 = Zephyr `hci_usb` 控制器；**蓝色** nRF52840 = `nRF Sniffer` 空口抓包），避免插错固件。

## 适配器角色与独占

- 本工具通过宿主机 BlueZ 使用 **Linux `hciN` 控制器**。同一时间一块适配器只承载一个操作：扫描（`scan`）、识别（`inspect`）或一个测试任务（`br-*` / `l2ping` / `ble-*` / `gatt-audit`）。
- 独占由后端进程内租约保证（`GET /api/v1/adapters` 中 `busy_by` 显示占用任务）；冲突请求返回 `409`。租约按 `hciN` 字符串匹配，不跨进程/容器协调。
- 自动角色分配优先把外置 `ble-only`（Zephyr `hci_usb`）分配给 `fixture_host`，把外置 BT 5.x 双模分配给 `primary_br` / `primary_ble`；若显式配置 `BT_DEFAULT_ADAPTER` 且该控制器存在且未被排除，则优先使用它。
- 识别适配器优先看蓝牙地址、USB VID:PID、HCI 版本与驱动，而非仅看 `hci0`/`hci1` 编号——重启或更换 USB 端口后编号可能变化。
- 适配器上电：正常扫描时若适配器未上电，helper 会通过 BlueZ 设置 `Powered=true` 并在结果 `powered_on` 标记；测试完成后不自动关闭。BLE 测试要求适配器已上电（`powered=true`），BR 测试要求适配器有本地蓝牙地址。容器不会修改 `Discoverable` / `Pairable` / `rfkill` 状态。

## 推荐设备与角色

| 设备 | 建议角色 | 适用场景 | 注意事项 |
| --- | --- | --- | --- |
| Realtek / 通用 USB 蓝牙 5.0–5.3 适配器（外接，双模） | 双模主适配器（推荐） | 扫描、SDP/GATT 识别、全部 BR/EDR 与 BLE 用例（含 `ble-read`、`ble-write`、`ble-cycle`、`ble-write-command`、`gatt-audit`） | 默认开启 `BT_EXTERNAL_ONLY=true`，自动忽略主机内置/板载蓝牙，仅使用外接可插拔 USB Dongle（需设为 `BT_EXTERNAL_ONLY=false` 才允许使用板载蓝牙） |
| CSR 4.0 USB 适配器（可选） | BR/EDR 主力 | 设备发现、SDP 识别、`br-sdp`、`br-channel`、`l2ping` | BLE 能力取决于固件与内核，属于尽力而为；BLE 测试优先使用 5.x 双模适配器 |
| 通用蓝牙 5.0 USB 适配器（可选） | 双模主力 | BLE 扫描、GATT 识别与 BLE 负载，以及 BR/EDR 用例 | 需确认芯片在 Linux BlueZ 下被正确驱动（`btusb` 等）；任务期间独占 |
| nRF52840 Dongle（可选） | BLE Fixture 承载适配器 / 参考外设 | 刷入 Zephyr `hci_usb` 固件后作为标准 `hciN` BLE 控制器，可由本工具选择并承载内置 BLE Fixture；也可烧录参考外设/嗅探固件作为外部对端 | 状态取决于固件：Zephyr `hci_usb` 显示为 `2fe3:000b` 并参与 `/adapters` 与租约；`nRF52 Connectivity` 串口固件不会作为 `hciN` 出现 |

> 不要把需要 `nRF Connect` 的 `nRF52 Connectivity` 串口固件当作 `hciN` 控制器；刷入 **Zephyr `hci_usb` 固件** 后，nRF52840 Dongle 会被 BlueZ 识别为标准 `hciN` BLE 控制器，可由本工具选择并承载内置 BLE Fixture。本工具自身的抓包证据来自主机—控制器 HCI（`btmon -i <adapter> -w capture.btsnoop`），不是独立空口嗅探。

### nRF52840 三种固件区分与刷机要点

| 固件 | USB 表现 | 能否给 `Bluetooth_Test_Tool` 用？ | 刷机/使用要点 |
| --- | --- | --- | --- |
| **Zephyr `samples/bluetooth/hci_usb`** | `2fe3:000b`（ZEPHYR），生成标准 `hciN`（纯 BLE） | **可以（推荐）**，用于承载内置 BLE Fixture 或充当第 2 块 BLE 卡 | 按板载复位键进入 DFU Bootloader（红灯呼吸），用 nRF Connect Programmer 或 `nrfutil` 烧录；工具会自动识别为 `ble-only` / `ble-fixture-host`。**第三方无外部 32.768 kHz 晶振的板子**必须加入 `CONFIG_CLOCK_CONTROL_NRF_K32SRC_RC=y` 后重新构建刷写（见下文配方） |
| **Nordic `nRF Sniffer for Bluetooth LE`** | USB 串口（CDC），供 Wireshark extcap 使用 | **不能作为 `hciN`**，仅作独立空口旁路抓包 | 需单独准备第 2 块 nRF52840；抓包结果需在 Wireshark 中查看（工具内置仅支持 `.btsnoop`） |
| **`nRF52 Connectivity`** | Nordic 串口 API 设备 | **不能使用** | 仅用于 `pc-ble-driver` / nRF Connect 桌面工具，不要刷此固件当测试卡 |

### Zephyr `hci_usb` 编译与刷机配方（第三方无外部 32.768 kHz 晶振板）

**适用**：红色/第三方 nRF52840 Dongle 或自定义 nRF52840 板，板上**没有**外部 32.768 kHz 晶振。典型症状：刷默认 `hci_usb` 后能枚举为 `hciN`（`2fe3:000b`）、Fixture 显示 `fixture_ready`，但另一只适配器收不到任何广播/扫描报文，`btmon` 中 0 条 TX/RX LE Advertising Report——这是 LFCLK 晶振失配，不是蓝牙芯片或工具故障。

#### 1. 准备 Zephyr 工作区

```bash
python3 -m venv ~/zephyr-venv && source ~/zephyr-venv/bin/activate
pip install west
west init ~/zephyr-ws
cd ~/zephyr-ws
west update
west zephyr-export
```

（若使用 nRF Connect SDK，可用 `west init -m https://github.com/nrfconnect/sdk-nrf --mr <tag> ~/ncs-ws` 初始化，再在对应 `zephyr/` 或 `nrf/` 目录下执行同样的 `west build`；具体 SDK 版本以官方文档为准。）

#### 2. 添加 LFCLK RC 覆盖配置

新建 `nrf52840_rc.conf`（仅覆盖低频时钟源；USB/BT 配置由 `samples/bluetooth/hci_usb` 自带）：

```ini
# 第三方 nRF52840 板无外部 32.768 kHz 晶振：改用内部 RC 作为 LFCLK
CONFIG_CLOCK_CONTROL_NRF_K32SRC_RC=y
# 可选：提高 RC 校准精度（nRF52840 支持 0–2，按所用 Zephyr 版本确认）
CONFIG_CLOCK_CONTROL_NRF_K32SRC_ACCURACY=2
```

- **无外部晶振的第三方板**：需要以上 RC 覆盖。
- **官方 PCA10059（`nrf52840dongle/nrf52840`，带晶振）**：保持默认外部晶振 `CONFIG_CLOCK_CONTROL_NRF_K32SRC_XTAL=y`（板级配置已处理），无需追加 RC 覆盖。
- **自定义 board target**：把同样两行写入 `boards/<board>.conf`，或继续通过 `EXTRA_CONF_FILE` 注入。

#### 3. 构建 `hci_usb`

```bash
cd ~/zephyr-ws/zephyr
west build -b nrf52840dongle/nrf52840 samples/bluetooth/hci_usb -- \
  -DEXTRA_CONF_FILE="$PWD/../nrf52840_rc.conf"

# 核对最终配置确实生效（应看到 CONFIG_CLOCK_CONTROL_NRF_K32SRC_RC=y）
grep -E 'CONFIG_CLOCK_CONTROL_NRF_K32SRC_(RC|XTAL)|CONFIG_CLOCK_CONTROL_NRF_K32SRC_ACCURACY' build/zephyr/.config
```

构建产物位于 `build/zephyr/`：`zephyr.hex`；启用 DFU/OTA 输出时还会生成 `dfu_application.zip`（具体路径与文件名以构建日志为准）。

#### 4. 刷写（DFU / Programmer）

1. 按下 dongle 复位键进入 DFU Bootloader（红色 LED 呼吸）；`lsusb` 应出现 `1915:521f`（nRF52840 Open Bootloader）。
2. 方式一：`nrfutil` legacy DFU 串口刷写（使用构建产出的 DFU 包）：
   ```bash
   nrfutil dfu usb-serial -pkg build/zephyr/dfu_application.zip -p /dev/ttyACM0
   # Windows 下串口为 COMx；若不确定端口先执行 ls /dev/ttyACM*
   ```
3. 方式二：`nrfutil device` 直接烧录 `.hex`（与 nRF Connect Programmer 使用同一套底层）：
   ```bash
   nrfutil device program --firmware build/zephyr/zephyr.hex \
     --options chip_erase_mode=ERASE_RANGES_TOUCHED_BY_FIRMWARE
   ```
4. 方式三：使用 **nRF Connect Programmer** 桌面程序加载 `zephyr.hex`（或 DFU 包）并写入；写入完成后重新插拔或复位。

#### 5. 验证

```bash
lsusb | grep -i 2fe3:000b                      # Zephyr hci_usb 枚举
bluetoothctl list                              # 出现新的 hciN（如 hci1）
btmgmt -i hci1 info | grep -iE 'supported settings|advertising|le'
sleep 1
curl -s http://127.0.0.1:18081/api/v1/adapters \
  | jq '.adapters[] | {id, transport_mode, detected_role, supports_le, supports_advertising, supports_peripheral}'
# 预期：transport_mode="ble-only"，detected_role="ble-fixture-host"，supports_le/advertising/peripheral=true
```

随后在控制台启动内置 Fixture（选择该 `hciN`），用另一只适配器执行短扫描；应能发现 `BTFixture`，且带 `BT_ENABLE_CAPTURE=true` 的任务在 `capture.btsnoop` 中能看到 LE Advertising Report / ACL 流量。若仍静默：复核 `build/zephyr/.config` 中 `CONFIG_CLOCK_CONTROL_NRF_K32SRC_RC=y` 是否真正生效，并检查两块 dongle 的物理间距（见下文延长线建议）。

### USB 串口 OTA 嗅探器自动识别

`Bluetooth_Test_Tool` 只读扫描 `/sys/bus/usb/devices/*`（不打开串口、不抢占设备），按 VID:PID 与 product 识别外部旁路嗅探器，并把结果同时放入 `GET /api/v1/adapters` 与 `GET /api/v1/system` 的 `sniffers` 字段（无设备时为 `[]`，不会是 `null`）；控制台的总览、系统与工具链、硬件与适配器指南页面也会展示。

| 设备 | VID:PID / 匹配规则 | `kind` | 容器内串口 | 用途与注意 |
| --- | --- | --- | --- | --- |
| Nordic nRF Sniffer for Bluetooth LE（蓝色 nRF52840 PCA10059） | `1915:522a`，或 product 含 `nRF Sniffer` | `nrf-sniffer-ble` | 通常 `/dev/ttyACM0`（控制）+ `/dev/ttyACM1`（抓包数据），以实际枚举为准 | 独立 BLE 空口抓包，配合 Wireshark extcap；**不是 `hciN`**，不能用于扫描/测试 |
| Ubertooth One | `1d50:6002` | `ubertooth` | `/dev/ttyACM*` / `/dev/ttyUSB*`（视固件） | 2.4 GHz 空口嗅探/分析；独立旁路设备，不是 `hciN` |
| TI CC1352 / CC2652 Sniffle | VID `0451` 且 product 含 `CC1352`/`CC2652`，或 product 含 `sniffle` | `ti-sniffle` | `/dev/ttyACM*`（CDC ACM） | BLE 空口抓包（Sniffle 固件）；独立旁路设备，不是 `hciN` |

`SnifferDevice` 字段：`kind`、`name`、`vid`、`pid`、`product`、`manufacturer`、`serial`、`ports`（排序去重后的 `/dev/ttyACM*` 或 `/dev/ttyUSB*` 路径数组）、`note_zh`、`note_en`。

**容器内访问 `/dev/ttyACM*`**：

- Compose 已挂载 `/dev:/dev`，宿主机热插拔的 `/dev/ttyACM*`/`/dev/ttyUSB*` 会自动出现在容器内，无需重建容器；用 `docker exec bluetooth-test-tool ls -l /dev/ttyACM*` 验证。
- 镜像内置 `tshark`、`python3-serial`、`jq`，可在容器内执行 `tshark -D`、`tshark --version` 或串口脚本；`/api/v1/system` 的 `tools` 会报告 `tshark` 可用性。
- 工具**不会自动启动/停止嗅探抓包**，也不会把嗅探器输出写入证据目录。请在容器或宿主机用 Wireshark/`tshark` 自行抓包并归档。注意 Nordic nRF Sniffer 使用专有串口协议，Wireshark 通过 extcap（`nrf_sniffer_ble.py`）驱动，镜像**不捆绑 Nordic extcap**；可在宿主机 Wireshark 抓包后把 pcapng 用 `tshark -F btsnoop` 转换或另行分析。
- 若 `lsusb` 已看到设备但 `sniffers` 为空：确认宿主机 `cdc_acm` 驱动已加载、设备未被 ModemManager/brltty 占用，且容器挂载了 `/dev:/dev`。若 `ports` 为空但 `kind` 已识别，可能是设备固件未暴露 CDC ACM 串口或未刷对应 Sniffer 固件。

### 采购与物理摆放避坑

- **新购双模主卡**：优先选明确标注 **Realtek RTL8761B / RTL8761BU（BT 5.0）** 或 **RTL8761BW / RTL8851BU（BT 5.3）** 的外置 USB 适配器，Ubuntu 22.04/24.04 内核原生免驱最稳。
- **避开低价山寨「CSR 5.0 / 5.3」**：电商上十几元标称 CSR 5.x（USB ID 常为 `0a12:0001`）的多为改描述符兼容芯片，批次差异大，不建议作为团队标准采购型号；若仅做 BR/EDR 兼容备用，可选正版 **CSR8510 A10（BT 4.0）**。
- **USB 2.0 短延长线防干扰**：不要把两块蓝牙 dongle 和 USB 3.0 线缆紧贴插在同一组口上，建议配 20–50 cm USB 2.0 延长线适当拉开天线间距，能显著降低 2.4 GHz 干扰导致的建链超时与丢包。

### 角色分配建议

- 只有一块双模适配器（L1）：所有用例串行执行，测试期间等待任务结束。
- 双模 5.x + Zephyr nRF52840（L2 主推）：双模卡负责扫描、BR/EDR 与 BLE 主测，nRF52840 专职承载内置 BLE Fixture，插上即用零手动配置。
- 双模 5.x + Zephyr nRF52840 + Sniffer nRF52840（L3）：边跑测试边用蓝色 Sniffer + Wireshark 记录空口包，交叉核对丢包/重传/加密过程。
- 四件套（L3+）：多出的 CSR 4.0 用于 BR/EDR 独立副卡或临时 BR/EDR 目标对端。启动 BR/EDR 目标测试前确认目标处于可连接/可发现状态。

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
3. **直通到容器**：Compose 已配置 `network_mode: host`、`privileged: true`，挂载 `/dev:/dev`（热插拔 `/dev/ttyACM*`/`/dev/ttyUSB*` 串口嗅探器与 USB 设备节点）、`/dev/bus/usb:/dev/bus/usb`、`/run/dbus:/run/dbus` 与 `bt-data:/data`。容器内不运行 `bluetoothd`，不加载驱动；驱动与固件由宿主机内核负责。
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
