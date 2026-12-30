package bluetooth

import (
	"fmt"
	"regexp"
	"strings"
)

type btmgmtAdapterInfo struct {
	SupportedSettings map[string]bool
	CurrentSettings   map[string]bool
	Version           int
	Manufacturer      int
}

var btmgmtHeaderRe = regexp.MustCompile(`^(hci[0-9]{1,3}):`)

// parseBtmgmtInfo parses the text output of `btmgmt info` into per-adapter
// supported/current settings maps. Missing or malformed lines are ignored.
func parseBtmgmtInfo(output string) map[string]btmgmtAdapterInfo {
	out := map[string]btmgmtAdapterInfo{}
	current := ""
	lines := strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n")
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if m := btmgmtHeaderRe.FindStringSubmatch(line); len(m) == 2 {
			current = strings.ToLower(m[1])
			if _, ok := out[current]; !ok {
				out[current] = btmgmtAdapterInfo{
					SupportedSettings: map[string]bool{},
					CurrentSettings:   map[string]bool{},
				}
			}
			continue
		}
		if current == "" {
			continue
		}
		info := out[current]
		switch {
		case strings.HasPrefix(line, "supported settings:"):
			fields := strings.Fields(strings.TrimPrefix(line, "supported settings:"))
			for _, f := range fields {
				info.SupportedSettings[strings.ToLower(f)] = true
			}
		case strings.HasPrefix(line, "current settings:"):
			fields := strings.Fields(strings.TrimPrefix(line, "current settings:"))
			for _, f := range fields {
				info.CurrentSettings[strings.ToLower(f)] = true
			}
		}
		out[current] = info
	}
	return out
}

func settingsKeys(m map[string]bool) []string {
	if len(m) == 0 {
		return nil
	}
	ordered := []string{
		"powered", "connectable", "fast-connectable", "discoverable", "bondable",
		"link-security", "ssp", "br/edr", "le", "advertising", "secure-conn",
		"privacy", "static-addr", "phy-configuration", "wide-band-speech",
		"cis-central", "cis-peripheral", "hs", "debug-keys",
	}
	out := make([]string, 0, len(m))
	seen := map[string]bool{}
	for _, k := range ordered {
		if m[k] {
			out = append(out, k)
			seen[k] = true
		}
	}
	for k := range m {
		if !seen[k] {
			out = append(out, k)
		}
	}
	return out
}

func hasRole(roles []string, target string) bool {
	target = strings.ToLower(target)
	for _, r := range roles {
		if strings.ToLower(r) == target {
			return true
		}
	}
	return false
}

func isZephyrBLEOnly(a *Adapter) bool {
	if a == nil {
		return false
	}
	if a.USB != nil && strings.EqualFold(a.USB.VID, "2fe3") && strings.EqualFold(a.USB.PID, "000b") {
		return true
	}
	if a.USB != nil && strings.Contains(strings.ToLower(a.USB.Manufacturer), "zephyr") && (a.Class == "" || a.Class == "0x00000000") {
		return true
	}
	if a.Manufacturer == 1521 && (a.Class == "" || a.Class == "0x00000000") {
		return true
	}
	return false
}

// classifyAdapter populates transport capabilities and suggested role on a.
func classifyAdapter(a *Adapter, mgmt *btmgmtAdapterInfo) {
	if a == nil {
		return
	}
	if mgmt != nil && len(mgmt.SupportedSettings) > 0 {
		a.SupportedSettings = settingsKeys(mgmt.SupportedSettings)
		a.CurrentSettings = settingsKeys(mgmt.CurrentSettings)
		a.SupportsBREDR = mgmt.SupportedSettings["br/edr"]
		a.SupportsLE = mgmt.SupportedSettings["le"]
		a.SupportsAdvertising = mgmt.SupportedSettings["advertising"]
	} else {
		// Fallback when btmgmt info is unavailable (restricted env or unit tests).
		if isZephyrBLEOnly(a) {
			a.SupportsBREDR = false
			a.SupportsLE = true
			a.SupportsAdvertising = hasRole(a.Roles, "peripheral")
		} else {
			if a.Class != "" && a.Class != "0x00000000" {
				a.SupportsBREDR = true
			}
			a.SupportsLE = a.Version >= 6 || hasRole(a.Roles, "central") || hasRole(a.Roles, "peripheral")
			a.SupportsAdvertising = hasRole(a.Roles, "peripheral")
			// If neither class nor LE info gave a positive signal, assume unknown.
		}
	}
	a.SupportsPeripheral = a.SupportsLE && (a.SupportsAdvertising || hasRole(a.Roles, "peripheral"))

	switch {
	case a.SupportsBREDR && a.SupportsLE:
		a.TransportMode = "dual"
	case a.SupportsLE:
		a.TransportMode = "ble-only"
	case a.SupportsBREDR:
		a.TransportMode = "bredr-only"
	default:
		a.TransportMode = "unknown"
	}

	switch a.TransportMode {
	case "ble-only":
		if a.SupportsPeripheral {
			a.DetectedRole = "ble-fixture-host"
		} else {
			a.DetectedRole = "ble-controller"
		}
	case "dual":
		if a.Version >= 9 {
			a.DetectedRole = "dual-primary"
		} else {
			a.DetectedRole = "bredr-workhorse"
		}
	case "bredr-only":
		a.DetectedRole = "bredr-controller"
	default:
		a.DetectedRole = "unknown"
	}

	describeAdapterProfile(a, false)
}

func adapterVersionLabel(a *Adapter) (zh, en string) {
	v := strings.TrimSpace(a.VersionName)
	if v == "" && a.Version > 0 {
		v = hciVersionName(a.Version)
	}
	if v == "" {
		return "未知版本", "unknown"
	}
	return v, v
}

func adapterVendorLabel(vid string, manuf int) string {
	switch strings.ToLower(strings.TrimSpace(vid)) {
	case "0bda":
		return "Realtek"
	case "8087":
		return "Intel"
	case "0a5c":
		return "Broadcom"
	case "0a12":
		return "CSR"
	case "2fe3":
		return "Zephyr"
	case "1915":
		return "Nordic"
	}
	switch manuf {
	case 93:
		return "Realtek"
	case 2:
		return "Intel"
	case 15:
		return "Broadcom"
	case 10:
		return "CSR"
	case 76:
		return "Nordic"
	case 1521:
		return "Zephyr"
	}
	return ""
}

// describeAdapterProfile infers human-readable firmware identification, device
// purpose, usage guidance, caveats and suggested UI action keys for an adapter.
// When ignored is true, an onboard controller is described as excluded under
// external-only mode; when false, it is described as an active selectable card.
func describeAdapterProfile(a *Adapter, ignored bool) {
	if a == nil {
		return
	}
	vid, pid := "", ""
	if a.USB != nil {
		vid = strings.ToLower(strings.TrimSpace(a.USB.VID))
		pid = strings.ToLower(strings.TrimSpace(a.USB.PID))
	}
	verZH, verEN := adapterVersionLabel(a)
	vendor := adapterVendorLabel(vid, a.Manufacturer)

	a.WarningZH = ""
	a.WarningEN = ""

	switch {
	case a.Location == "internal" && ignored:
		if vendor != "" {
			a.FirmwareZH = fmt.Sprintf("板载 %s 标准双模 HCI 固件（BT %s）", vendor, verZH)
			a.FirmwareEN = fmt.Sprintf("Onboard %s standard HCI firmware (BT %s)", vendor, verEN)
		} else {
			a.FirmwareZH = fmt.Sprintf("宿主机内置蓝牙 HCI 固件（BT %s）", verZH)
			a.FirmwareEN = fmt.Sprintf("Host onboard Bluetooth HCI firmware (BT %s)", verEN)
		}
		a.PurposeZH = "宿主机自带内置蓝牙控制器；系统默认开启「仅外置 USB Dongle 模式」，自动避开此内置卡。"
		a.PurposeEN = "Host onboard Bluetooth controller; automatically excluded under external USB-only mode."
		a.UsageHintZH = "点击「启用内置蓝牙」即可立即纳入选择，无需重启容器；也可通过 BT_EXTERNAL_ONLY=false 默认启用。"
		a.UsageHintEN = "Click \"Enable onboard Bluetooth\" to make it selectable immediately without restarting; or set BT_EXTERNAL_ONLY=false by default."
		a.Actions = []string{"ignored"}
		return

	case a.Location == "internal" && !ignored:
		if vendor != "" {
			a.FirmwareZH = fmt.Sprintf("板载 %s 标准 HCI 固件（BT %s）", vendor, verZH)
			a.FirmwareEN = fmt.Sprintf("Onboard %s standard HCI firmware (BT %s)", vendor, verEN)
		} else {
			a.FirmwareZH = fmt.Sprintf("宿主机内置蓝牙 HCI 固件（BT %s）", verZH)
			a.FirmwareEN = fmt.Sprintf("Host onboard Bluetooth HCI firmware (BT %s)", verEN)
		}
		switch a.TransportMode {
		case "dual":
			a.PurposeZH = "宿主机内置双模蓝牙卡（已启用）：可执行扫描、SDP/GATT 识别、BR/EDR 与 BLE 测试；若同时插入外置 USB Dongle，系统仍优先推荐外置卡，可将本卡作为备用或第二张卡灵活选用。"
			a.PurposeEN = "Host onboard dual-mode adapter (enabled): runs scan, SDP/GATT inspection, BR/EDR and BLE tests. External USB dongles remain prioritized when attached; use this card as a backup or secondary adapter."
			a.Actions = []string{"workflow", "scan", "br", "ble"}
		case "ble-only":
			a.PurposeZH = "宿主机内置纯 BLE 蓝牙卡（已启用）：可执行 BLE 扫描、GATT 识别/测试与 Fixture 外设（如支持广播）；不支持 BR/EDR 经典蓝牙。"
			a.PurposeEN = "Host onboard BLE-only adapter (enabled): runs BLE scan, GATT inspection/tests and Fixture peripheral (if advertising supported); BR/EDR is not supported."
			if a.SupportsPeripheral {
				a.Actions = []string{"ble", "fixture", "scan"}
			} else {
				a.Actions = []string{"ble", "scan"}
			}
		case "bredr-only":
			a.PurposeZH = "宿主机内置纯 BR/EDR 蓝牙卡（已启用）：可执行经典蓝牙扫描、SDP/L2CAP 测试与 l2ping；不支持 BLE。"
			a.PurposeEN = "Host onboard BR/EDR-only adapter (enabled): runs classic scan, SDP/L2CAP tests and l2ping; BLE is not supported."
			a.Actions = []string{"br", "scan"}
		default:
			a.PurposeZH = "宿主机内置蓝牙卡（已启用）：传输能力待确认，请先上电并检查 btmgmt info。"
			a.PurposeEN = "Host onboard Bluetooth adapter (enabled): transport capabilities pending; power on and inspect btmgmt info."
			a.Actions = []string{"scan"}
		}
		a.UsageHintZH = "怎么用：可在扫描或任意测试页的适配器下拉框直接选择此卡执行，或与外置 USB Dongle 配合做双卡分担 / Fixture 闭环。"
		a.UsageHintEN = "How to use: select this card directly from the adapter dropdown on any page, or pair it with an external USB dongle for dual-adapter / Fixture loopback."
		a.WarningZH = "提示：此卡为宿主机板载蓝牙，高频压测或启动 Fixture 时可能短暂影响宿主机自身已配对的蓝牙外设（耳机/键鼠）。"
		a.WarningEN = "Note: this is the host onboard adapter; heavy stress tests or Fixture hosting may briefly affect Bluetooth peripherals paired to the host."

	case isZephyrBLEOnly(a):
		a.FirmwareZH = fmt.Sprintf("Zephyr hci_usb 固件（纯 BLE 控制器，BT %s）", verZH)
		a.FirmwareEN = fmt.Sprintf("Zephyr hci_usb firmware (BLE-only controller, BT %s)", verEN)
		a.PurposeZH = "BLE 专用控制器 / 内置 BLE Fixture 靶机卡：专职承载「BLE Fixture 模式」提供固定 GATT 外设供双模主卡做闭环测试，也可单独执行 BLE 扫描与 GATT 测试；不支持 BR/EDR 经典蓝牙。"
		a.PurposeEN = "Dedicated BLE controller / built-in BLE Fixture host: hosts the built-in BLE Fixture peripheral for loopback testing with your primary dongle, or runs BLE-only scans and GATT tests; BR/EDR is not supported."
		a.UsageHintZH = "怎么用：进入「BLE Fixture 模式」选择此卡启动靶机，再使用双模主测卡执行 ble-read / ble-write / ble-write-command 闭环压测；或直接作为 BLE 扫描/测试卡使用。"
		a.UsageHintEN = "How to use: open BLE Fixture Mode to host the fixture on this adapter, then run ble-read / ble-write / ble-write-command from your dual-mode primary adapter."
		a.WarningZH = "第三方 nRF52840（红板）若未焊接外部 32.768 kHz 晶振，启动 Fixture 后对端可能收到 0 条广播；此时需改刷启用 CONFIG_CLOCK_CONTROL_NRF_K32SRC_RC=y 的 Zephyr hci_usb 固件。"
		a.WarningEN = "If a 3rd-party nRF52840 (red board) lacks an external 32.768 kHz crystal, peers may receive 0 advertisements; reflash Zephyr hci_usb with CONFIG_CLOCK_CONTROL_NRF_K32SRC_RC=y."
		if a.SupportsPeripheral {
			a.Actions = []string{"fixture", "ble", "scan"}
		} else {
			a.Actions = []string{"ble", "scan"}
		}

	case a.TransportMode == "dual" && a.Version >= 9:
		switch {
		case vid == "0a12" && pid == "0001":
			a.FirmwareZH = fmt.Sprintf("标准双模 HCI USB 固件（BT %s，通用 0a12:0001 双模方案）", verZH)
			a.FirmwareEN = fmt.Sprintf("Standard dual-mode HCI USB firmware (BT %s, generic 0a12:0001)", verEN)
		case vid == "0bda":
			a.FirmwareZH = fmt.Sprintf("Realtek 标准双模 HCI USB 固件（BT %s）", verZH)
			a.FirmwareEN = fmt.Sprintf("Realtek dual-mode HCI USB firmware (BT %s)", verEN)
		case vid == "8087":
			a.FirmwareZH = fmt.Sprintf("Intel 标准双模 HCI USB 固件（BT %s）", verZH)
			a.FirmwareEN = fmt.Sprintf("Intel dual-mode HCI USB firmware (BT %s)", verEN)
		case vid == "0a5c":
			a.FirmwareZH = fmt.Sprintf("Broadcom 标准双模 HCI USB 固件（BT %s）", verZH)
			a.FirmwareEN = fmt.Sprintf("Broadcom dual-mode HCI USB firmware (BT %s)", verEN)
		default:
			a.FirmwareZH = fmt.Sprintf("标准双模 HCI USB 固件（BT %s）", verZH)
			a.FirmwareEN = fmt.Sprintf("Standard dual-mode HCI USB firmware (BT %s)", verEN)
		}
		a.PurposeZH = "全能主力测试卡（BR/EDR + BLE 双模）：负责设备双模扫描、SDP/GATT 识别、全部经典蓝牙与 BLE 主动安全测试，并支持 btmon HCI 抓包取证。"
		a.PurposeEN = "Primary dual-mode test adapter (BR/EDR + BLE): runs dual-mode discovery, SDP/GATT inspection, all classic BR/EDR and BLE tests, and btmon HCI evidence capture."
		a.UsageHintZH = "怎么用：作为默认主测卡进入「测试流程」或「扫描与识别」发现目标后，直接执行 BR/EDR（SDP/L2CAP/l2ping）与 BLE（GATT 读写/审计/Fixture 闭环压测）。"
		a.UsageHintEN = "How to use: use as default primary adapter in Test Workflow or Scan & Inspect, then run BR/EDR and BLE test suites."
		a.Actions = []string{"workflow", "scan", "br", "ble"}

	case a.TransportMode == "dual" && a.Version < 9:
		if vid == "0a12" || a.Manufacturer == 10 {
			a.FirmwareZH = fmt.Sprintf("CSR8510 标准双模 HCI USB 固件（BT %s，经典蓝牙 4.0）", verZH)
			a.FirmwareEN = fmt.Sprintf("CSR8510 standard HCI USB firmware (BT %s, Classic 4.0)", verEN)
		} else {
			a.FirmwareZH = fmt.Sprintf("标准双模 HCI USB 固件（BT %s）", verZH)
			a.FirmwareEN = fmt.Sprintf("Standard dual-mode HCI USB firmware (BT %s)", verEN)
		}
		a.PurposeZH = "经典蓝牙（BR/EDR）主力/副卡（兼容基础 BLE 4.0）：擅长 BR/EDR 扫描、SDP 枚举/压测、L2CAP 生命周期与 l2ping；BLE 5.x 新特性受限于 BT 4.0 硬件规范。"
		a.PurposeEN = "Classic BR/EDR workhorse / secondary adapter (basic BLE 4.0): ideal for BR/EDR scan, SDP load, L2CAP lifecycle and l2ping; BLE 5.x features are limited by BT 4.0."
		a.UsageHintZH = "怎么用：在「BR/EDR 经典蓝牙测试」中作为主卡或副卡执行 SDP / L2CAP / l2ping，也可与 BT 5.x 主卡并行分担测试任务。"
		a.UsageHintEN = "How to use: run SDP, L2CAP and l2ping in BR/EDR Tests or split workloads alongside a BT 5.x dual-mode dongle."
		a.Actions = []string{"br", "scan", "ble"}

	case a.TransportMode == "ble-only":
		a.FirmwareZH = fmt.Sprintf("纯 BLE HCI USB 固件（BT %s）", verZH)
		a.FirmwareEN = fmt.Sprintf("BLE-only HCI USB firmware (BT %s)", verEN)
		a.PurposeZH = "仅支持低功耗蓝牙（BLE）的外部控制器：可用于 BLE 扫描、GATT 识别/读写/审计与 Fixture 外设（如支持广播），不支持 BR/EDR 经典蓝牙。"
		a.PurposeEN = "External BLE-only controller: usable for BLE scan, GATT inspection/read/write/audit and Fixture peripheral (if advertising supported); BR/EDR is not supported."
		a.UsageHintZH = "怎么用：进入「BLE 低功耗蓝牙测试」或「BLE Fixture 模式」选用此卡。"
		a.UsageHintEN = "How to use: select this adapter in BLE Tests or BLE Fixture Mode."
		if a.SupportsPeripheral {
			a.Actions = []string{"ble", "fixture", "scan"}
		} else {
			a.Actions = []string{"ble", "scan"}
		}

	case a.TransportMode == "bredr-only":
		a.FirmwareZH = fmt.Sprintf("仅 BR/EDR 经典蓝牙 HCI 固件（BT %s）", verZH)
		a.FirmwareEN = fmt.Sprintf("BR/EDR-only classic Bluetooth HCI firmware (BT %s)", verEN)
		a.PurposeZH = "仅支持经典蓝牙（BR/EDR）的外部控制器：可用于经典蓝牙扫描、SDP 枚举/压测、L2CAP 信道测试与 l2ping，不支持 BLE。"
		a.PurposeEN = "External BR/EDR-only controller: usable for classic scan, SDP enumeration/load, L2CAP lifecycle and l2ping; BLE is not supported."
		a.UsageHintZH = "怎么用：进入「BR/EDR 经典蓝牙测试」选用此卡。"
		a.UsageHintEN = "How to use: select this adapter in BR/EDR Tests."
		a.Actions = []string{"br", "scan"}

	default:
		a.FirmwareZH = fmt.Sprintf("未知 HCI 固件（BT %s）", verZH)
		a.FirmwareEN = fmt.Sprintf("Unknown HCI firmware (BT %s)", verEN)
		a.PurposeZH = "已枚举为 hciN 控制器，但传输能力尚未识别完整；请先上电并检查 btmgmt info。"
		a.PurposeEN = "Enumerated as an hciN controller, but transport capabilities are incomplete; power it on and inspect btmgmt info."
		a.UsageHintZH = "怎么用：先前往「系统与工具链」核对适配器状态，再尝试在「扫描与识别」中验证。"
		a.UsageHintEN = "How to use: check adapter status in System & Toolchain, then verify in Scan & Inspect."
		a.Actions = []string{"scan"}
	}

	if !a.Powered {
		powerWarnZH := "适配器当前未上电（Powered=false），请先在宿主机执行 bluetoothctl power on 或 rfkill unblock bluetooth。"
		powerWarnEN := "Adapter is currently powered off (Powered=false); run bluetoothctl power on or rfkill unblock bluetooth on the host."
		if a.WarningZH != "" {
			a.WarningZH = powerWarnZH + " " + a.WarningZH
			a.WarningEN = powerWarnEN + " " + a.WarningEN
		} else {
			a.WarningZH = powerWarnZH
			a.WarningEN = powerWarnEN
		}
	}
}

func firstMatching(adapters []Adapter, fn func(Adapter) bool) string {
	for _, a := range adapters {
		if fn(a) {
			return a.ID
		}
	}
	return ""
}

func eligibleIDs(adapters []Adapter, fn func(Adapter) bool) []string {
	out := make([]string, 0)
	for _, a := range adapters {
		if fn(a) {
			out = append(out, a.ID)
		}
	}
	return out
}

func pickFirstFreeOrAny(adapters []Adapter, ids []string) string {
	byID := map[string]Adapter{}
	for _, a := range adapters {
		byID[a.ID] = a
	}
	for _, id := range ids {
		if a, ok := byID[id]; ok && a.Powered && a.BusyBy == nil {
			return id
		}
	}
	for _, id := range ids {
		if a, ok := byID[id]; ok && a.Powered {
			return id
		}
	}
	if len(ids) > 0 {
		return ids[0]
	}
	return ""
}

// EvaluateCapabilities derives the hardware topology, non-overlapping role
// recommendations, and per-feature availability matrix from live adapters and
// toolchain availability.
func EvaluateCapabilities(
	adapters []Adapter,
	configuredDefault string,
	captureAvail bool,
	captureErr string,
	helperAvail bool,
	helperErr string,
	toolAvail map[string]bool,
) CapabilitiesSummary {
	summary := CapabilitiesSummary{
		Features: map[string]FeatureCapability{},
	}
	configured := strings.ToLower(strings.TrimSpace(configuredDefault))

	var leIDs, poweredLEIDs, brIDs, dualIDs, periphIDs, poweredPeriphIDs []string
	for _, a := range adapters {
		if a.SupportsBREDR && a.SupportsLE {
			summary.DualCount++
			dualIDs = append(dualIDs, a.ID)
		}
		if a.SupportsBREDR {
			summary.BREDRCount++
			brIDs = append(brIDs, a.ID)
		}
		if a.SupportsLE {
			summary.LECount++
			leIDs = append(leIDs, a.ID)
			if a.Powered {
				poweredLEIDs = append(poweredLEIDs, a.ID)
			}
			if !a.SupportsBREDR {
				summary.BLEOnlyCount++
			}
		}
		if a.SupportsPeripheral {
			periphIDs = append(periphIDs, a.ID)
			if a.Powered {
				poweredPeriphIDs = append(poweredPeriphIDs, a.ID)
			}
		}
	}

	// Pick FixtureHost first: strongly prefer an external dedicated BLE-only
	// peripheral (e.g., nRF52840 Zephyr hci_usb) so dual-mode dongles stay free.
	fixtureHost := firstMatching(adapters, func(a Adapter) bool {
		return a.External && a.TransportMode == "ble-only" && a.SupportsPeripheral && a.Powered && a.BusyBy == nil
	})
	if fixtureHost == "" {
		fixtureHost = firstMatching(adapters, func(a Adapter) bool {
			return a.TransportMode == "ble-only" && a.SupportsPeripheral && a.Powered && a.BusyBy == nil
		})
	}
	if fixtureHost == "" {
		fixtureHost = firstMatching(adapters, func(a Adapter) bool {
			return a.External && a.TransportMode == "ble-only" && a.SupportsPeripheral && a.Powered
		})
	}
	if fixtureHost == "" {
		fixtureHost = firstMatching(adapters, func(a Adapter) bool {
			return a.TransportMode == "ble-only" && a.SupportsPeripheral && a.Powered
		})
	}
	if fixtureHost == "" {
		fixtureHost = firstMatching(adapters, func(a Adapter) bool {
			return a.TransportMode == "ble-only" && a.SupportsPeripheral
		})
	}
	if fixtureHost == "" && len(periphIDs) >= 2 {
		// No dedicated BLE-only controller: reserve the primary external dual-mode
		// dongle for active testing, preferring an onboard/secondary card as FixtureHost.
		primaryCandidate := configured
		if primaryCandidate == "" {
			primaryCandidate = firstMatching(adapters, func(a Adapter) bool {
				return a.External && a.TransportMode == "dual" && a.Version >= 9 && a.Powered && a.BusyBy == nil
			})
		}
		if primaryCandidate == "" {
			primaryCandidate = firstMatching(adapters, func(a Adapter) bool {
				return a.External && a.TransportMode == "dual" && a.Powered && a.BusyBy == nil
			})
		}
		if primaryCandidate == "" {
			primaryCandidate = firstMatching(adapters, func(a Adapter) bool {
				return a.External && a.SupportsLE && a.Powered && a.BusyBy == nil
			})
		}
		fixtureHost = firstMatching(adapters, func(a Adapter) bool {
			return !a.External && a.SupportsPeripheral && a.ID != primaryCandidate && a.Powered && a.BusyBy == nil
		})
		if fixtureHost == "" {
			fixtureHost = firstMatching(adapters, func(a Adapter) bool {
				return a.SupportsPeripheral && a.ID != primaryCandidate && a.Powered && a.BusyBy == nil
			})
		}
		if fixtureHost == "" {
			fixtureHost = firstMatching(adapters, func(a Adapter) bool {
				return a.SupportsPeripheral && a.ID != primaryCandidate
			})
		}
	}
	if fixtureHost == "" && len(periphIDs) > 0 {
		fixtureHost = pickFirstFreeOrAny(adapters, periphIDs)
	}
	summary.FixtureHost = fixtureHost

	// Pick PrimaryBLE: prefer configured default if LE-capable; else free powered
	// external BT 5.0+ dual-mode excluding FixtureHost; then any external LE;
	// then internal equivalents.
	primaryBLE := ""
	if configured != "" {
		primaryBLE = firstMatching(adapters, func(a Adapter) bool {
			return a.ID == configured && a.SupportsLE
		})
	}
	if primaryBLE == "" {
		primaryBLE = firstMatching(adapters, func(a Adapter) bool {
			return a.External && a.TransportMode == "dual" && a.Version >= 9 && a.ID != fixtureHost && a.Powered && a.BusyBy == nil
		})
	}
	if primaryBLE == "" {
		primaryBLE = firstMatching(adapters, func(a Adapter) bool {
			return a.TransportMode == "dual" && a.Version >= 9 && a.ID != fixtureHost && a.Powered && a.BusyBy == nil
		})
	}
	if primaryBLE == "" {
		primaryBLE = firstMatching(adapters, func(a Adapter) bool {
			return a.External && a.SupportsLE && a.ID != fixtureHost && a.Powered && a.BusyBy == nil
		})
	}
	if primaryBLE == "" {
		primaryBLE = firstMatching(adapters, func(a Adapter) bool {
			return a.SupportsLE && a.ID != fixtureHost && a.Powered && a.BusyBy == nil
		})
	}
	if primaryBLE == "" {
		primaryBLE = firstMatching(adapters, func(a Adapter) bool {
			return a.External && a.SupportsLE && a.ID != fixtureHost && a.Powered
		})
	}
	if primaryBLE == "" {
		primaryBLE = firstMatching(adapters, func(a Adapter) bool {
			return a.SupportsLE && a.ID != fixtureHost && a.Powered
		})
	}
	if primaryBLE == "" {
		primaryBLE = pickFirstFreeOrAny(adapters, leIDs)
	}
	summary.PrimaryBLE = primaryBLE

	// Pick PrimaryBR: prefer configured default if BR/EDR-capable; else free powered
	// external BT 5.0+ dual-mode, then internal BT 5.0+ dual-mode, then any external
	// BR/EDR adapter, then any BR/EDR adapter.
	primaryBR := ""
	if configured != "" {
		primaryBR = firstMatching(adapters, func(a Adapter) bool {
			return a.ID == configured && a.SupportsBREDR
		})
	}
	if primaryBR == "" {
		primaryBR = firstMatching(adapters, func(a Adapter) bool {
			return a.External && a.TransportMode == "dual" && a.Version >= 9 && a.Powered && a.BusyBy == nil
		})
	}
	if primaryBR == "" {
		primaryBR = firstMatching(adapters, func(a Adapter) bool {
			return a.TransportMode == "dual" && a.Version >= 9 && a.Powered && a.BusyBy == nil
		})
	}
	if primaryBR == "" {
		primaryBR = firstMatching(adapters, func(a Adapter) bool {
			return a.External && a.SupportsBREDR && a.Powered && a.BusyBy == nil
		})
	}
	if primaryBR == "" {
		primaryBR = firstMatching(adapters, func(a Adapter) bool {
			return a.SupportsBREDR && a.Powered && a.BusyBy == nil
		})
	}
	if primaryBR == "" {
		primaryBR = pickFirstFreeOrAny(adapters, brIDs)
	}
	summary.PrimaryBR = primaryBR

	// Topology classification.
	switch {
	case len(adapters) == 0:
		summary.Topology = "none"
		summary.SummaryZH = "未检测到任何 BlueZ hciN 适配器；扫描与主动测试均不可用，仅可离线分析 .btsnoop 与历史证据。"
		summary.SummaryEN = "No BlueZ hciN adapter detected; discovery and active tests are unavailable. Offline .btsnoop and evidence review still work."
	case summary.BREDRCount == 0 && summary.LECount > 0:
		summary.Topology = "ble-only"
		summary.SummaryZH = fmt.Sprintf("检测到 %d 块仅 BLE 适配器（无 BR/EDR 控制器）；BLE 功能可用，所有 BR/EDR 用例不可用。", summary.LECount)
		summary.SummaryEN = fmt.Sprintf("Detected %d BLE-only adapter(s) with no BR/EDR controller; BLE features are usable while BR/EDR scenarios are unavailable.", summary.LECount)
	case summary.LECount == 0 && summary.BREDRCount > 0:
		summary.Topology = "bredr-only"
		summary.SummaryZH = fmt.Sprintf("检测到 %d 块仅 BR/EDR 适配器（无 LE 控制器）；经典蓝牙功能可用，所有 BLE 与 Fixture 用例不可用。", summary.BREDRCount)
		summary.SummaryEN = fmt.Sprintf("Detected %d BR/EDR-only adapter(s) with no LE controller; BR/EDR features are usable while BLE and Fixture scenarios are unavailable.", summary.BREDRCount)
	case summary.DualCount == 1 && summary.LECount == 1:
		summary.Topology = "single-dual"
		summary.SummaryZH = "检测到 1 块双模适配器；可串行运行全部 BR/EDR 与 BLE 用例。内置 BLE Fixture 启动后会占用该唯一适配器，需外接第 2 块 LE 适配器或外部外设才能跑 Fixture 闭环压测。"
		summary.SummaryEN = "Detected 1 dual-mode adapter; all BR/EDR and BLE cases run serially. Built-in BLE Fixture occupies the sole adapter, so a 2nd LE adapter or external peripheral is required for loopback testing."
	case summary.DualCount >= 1 && summary.BLEOnlyCount >= 1:
		summary.Topology = "dual-plus-fixture"
		summary.SummaryZH = fmt.Sprintf("检测到完整组合：%d 块双模 + %d 块专用 BLE 控制器（推荐 %s 主测 BR/EDR、%s 主测 BLE、%s 承载内置 BLE Fixture）。", summary.DualCount, summary.BLEOnlyCount, summary.PrimaryBR, summary.PrimaryBLE, summary.FixtureHost)
		summary.SummaryEN = fmt.Sprintf("Full lab topology detected: %d dual-mode + %d dedicated BLE controller(s) (recommended: %s for BR/EDR, %s for BLE, %s for built-in BLE Fixture).", summary.DualCount, summary.BLEOnlyCount, summary.PrimaryBR, summary.PrimaryBLE, summary.FixtureHost)
	default:
		summary.Topology = "multi-dual"
		summary.SummaryZH = fmt.Sprintf("检测到 %d 块蓝牙适配器（%d 块双模）；支持主测与 Fixture 分卡运行（推荐 %s 主测 BR/EDR、%s 主测 BLE、%s 承载 Fixture）。", len(adapters), summary.DualCount, summary.PrimaryBR, summary.PrimaryBLE, summary.FixtureHost)
		summary.SummaryEN = fmt.Sprintf("Detected %d adapters (%d dual-mode); supports splitting primary testing and Fixture across controllers (BR/EDR: %s, BLE: %s, Fixture: %s).", len(adapters), summary.DualCount, summary.PrimaryBR, summary.PrimaryBLE, summary.FixtureHost)
	}

	toolOK := func(name string) bool {
		if toolAvail == nil {
			return true
		}
		v, exists := toolAvail[name]
		if !exists {
			return true
		}
		return v
	}

	addFeature := func(f FeatureCapability) {
		if f.EligibleAdapters == nil {
			f.EligibleAdapters = []string{}
		}
		summary.Features[f.ID] = f
	}

	helperOK := helperAvail
	if !helperAvail && helperErr == "" && toolAvail == nil {
		// When called from /api/v1/adapters (without running the slow helper import probe),
		// assume helper availability is unknown rather than falsely blocking features.
		helperOK = true
	}

	// Discovery & inspection features.
	// scan-both runs on a dual-mode controller; prefer the PrimaryBR pick when it
	// is dual-mode so a BT 5.x dual-primary adapter wins over an older 4.0 dongle.
	scanBothRec := pickFirstFreeOrAny(adapters, dualIDs)
	if summary.PrimaryBR != "" {
		for _, id := range dualIDs {
			if id == summary.PrimaryBR {
				scanBothRec = summary.PrimaryBR
				break
			}
		}
	}
	addFeature(FeatureCapability{
		ID:                 "scan-both",
		TitleZH:            "双模设备扫描 (Both)",
		TitleEN:            "Dual-mode Scan (Both)",
		Category:           "discovery",
		CategoryZH:         "信息收集（非 DoS）",
		CategoryEN:         "Discovery (Non-DoS)",
		IsDoS:              false,
		Transport:          "Dual",
		Available:          len(dualIDs) > 0 && helperOK,
		Status:             boolStatus(len(dualIDs) > 0 && helperOK, "ready", "unavailable"),
		ReasonZH:           joinReason(len(dualIDs) == 0, "需要至少 1 块支持 BR/EDR + LE 的双模适配器", !helperOK, "Python helper 不可用: "+helperErr),
		ReasonEN:           joinReason(len(dualIDs) == 0, "Requires at least 1 dual-mode (BR/EDR + LE) adapter", !helperOK, "Python helper unavailable: "+helperErr),
		EligibleAdapters:   dualIDs,
		RecommendedAdapter: scanBothRec,
	})
	addFeature(FeatureCapability{
		ID:                 "scan-bredr",
		TitleZH:            "经典蓝牙扫描 (BR/EDR)",
		TitleEN:            "Classic Scan (BR/EDR)",
		Category:           "discovery",
		CategoryZH:         "信息收集（非 DoS）",
		CategoryEN:         "Discovery (Non-DoS)",
		IsDoS:              false,
		Transport:          "BR/EDR",
		Available:          len(brIDs) > 0 && helperOK,
		Status:             boolStatus(len(brIDs) > 0 && helperOK, "ready", "unavailable"),
		ReasonZH:           joinReason(len(brIDs) == 0, "未检测到支持 BR/EDR 的适配器", !helperOK, "Python helper 不可用: "+helperErr),
		ReasonEN:           joinReason(len(brIDs) == 0, "No BR/EDR-capable adapter detected", !helperOK, "Python helper unavailable: "+helperErr),
		EligibleAdapters:   brIDs,
		RecommendedAdapter: summary.PrimaryBR,
	})
	addFeature(FeatureCapability{
		ID:                 "scan-le",
		TitleZH:            "BLE 广播扫描",
		TitleEN:            "BLE Advertising Scan",
		Category:           "discovery",
		CategoryZH:         "信息收集（非 DoS）",
		CategoryEN:         "Discovery (Non-DoS)",
		IsDoS:              false,
		Transport:          "BLE",
		Available:          len(leIDs) > 0 && helperOK,
		Status:             boolStatus(len(leIDs) > 0 && helperOK, "ready", "unavailable"),
		ReasonZH:           joinReason(len(leIDs) == 0, "未检测到支持 BLE 的适配器", !helperOK, "Python helper 不可用: "+helperErr),
		ReasonEN:           joinReason(len(leIDs) == 0, "No BLE-capable adapter detected", !helperOK, "Python helper unavailable: "+helperErr),
		EligibleAdapters:   leIDs,
		RecommendedAdapter: summary.PrimaryBLE,
	})
	addFeature(FeatureCapability{
		ID:                 "inspect-bredr",
		TitleZH:            "SDP 服务枚举",
		TitleEN:            "SDP Service Enumeration",
		Category:           "discovery",
		CategoryZH:         "信息收集 / 安全检查（非 DoS）",
		CategoryEN:         "Discovery / Inspection (Non-DoS)",
		IsDoS:              false,
		Transport:          "BR/EDR",
		Available:          len(brIDs) > 0 && toolOK("sdptool"),
		Status:             boolStatus(len(brIDs) > 0 && toolOK("sdptool"), "ready", "unavailable"),
		ReasonZH:           joinReason(len(brIDs) == 0, "未检测到支持 BR/EDR 的适配器", !toolOK("sdptool"), "缺少 sdptool 工具"),
		ReasonEN:           joinReason(len(brIDs) == 0, "No BR/EDR-capable adapter detected", !toolOK("sdptool"), "sdptool binary not found"),
		EligibleAdapters:   brIDs,
		RecommendedAdapter: summary.PrimaryBR,
	})
	addFeature(FeatureCapability{
		ID:                 "inspect-le",
		TitleZH:            "GATT 服务枚举",
		TitleEN:            "GATT Service Enumeration",
		Category:           "discovery",
		CategoryZH:         "信息收集 / 安全检查（非 DoS）",
		CategoryEN:         "Discovery / Inspection (Non-DoS)",
		IsDoS:              false,
		Transport:          "BLE",
		Available:          len(leIDs) > 0 && helperOK,
		Status:             boolStatus(len(leIDs) > 0 && helperOK, "ready", "unavailable"),
		ReasonZH:           joinReason(len(leIDs) == 0, "未检测到支持 BLE 的适配器", !helperOK, "Python helper 不可用: "+helperErr),
		ReasonEN:           joinReason(len(leIDs) == 0, "No BLE-capable adapter detected", !helperOK, "Python helper unavailable: "+helperErr),
		EligibleAdapters:   leIDs,
		RecommendedAdapter: summary.PrimaryBLE,
	})

	// Built-in BLE Fixture & loopback.
	fixtureReady := len(periphIDs) > 0 && helperOK
	addFeature(FeatureCapability{
		ID:                 "ble-fixture",
		TitleZH:            "内置 BLE Fixture 模式",
		TitleEN:            "Built-in BLE Fixture Mode",
		Category:           "fixture",
		CategoryZH:         "测试靶机 / 外设夹具（非 DoS）",
		CategoryEN:         "Test Fixture / Peripheral (Non-DoS)",
		IsDoS:              false,
		Transport:          "BLE",
		Available:          fixtureReady,
		Status:             boolStatus(fixtureReady, "ready", "unavailable"),
		ReasonZH:           joinReason(len(periphIDs) == 0, "未检测到支持 BLE 广播/外设模式的适配器", !helperOK, "Python helper 不可用: "+helperErr),
		ReasonEN:           joinReason(len(periphIDs) == 0, "No BLE peripheral/advertising-capable adapter detected", !helperOK, "Python helper unavailable: "+helperErr),
		EligibleAdapters:   periphIDs,
		RecommendedAdapter: summary.FixtureHost,
	})
	loopbackOK := fixtureReady && len(leIDs) >= 2
	loopbackStatus := "unavailable"
	loopbackReasonZH := ""
	loopbackReasonEN := ""
	switch {
	case loopbackOK:
		loopbackStatus = "ready"
	case fixtureReady && len(leIDs) == 1:
		loopbackStatus = "degraded"
		loopbackReasonZH = "当前仅有 1 块 BLE 适配器：启动 Fixture 后会被占用，需再接 1 块 LE 适配器（如 nRF52840）或使用外部对端"
		loopbackReasonEN = "Only 1 BLE adapter present: starting Fixture occupies it; attach a 2nd LE adapter or use an external peer"
	default:
		loopbackReasonZH = "需要至少 2 块支持 BLE 的适配器（其中至少 1 块支持外设广播）"
		loopbackReasonEN = "Requires at least 2 BLE adapters (at least 1 peripheral/advertising-capable)"
	}
	addFeature(FeatureCapability{
		ID:                 "ble-fixture-loopback",
		TitleZH:            "Fixture + BLE 客户端双卡闭环",
		TitleEN:            "Fixture + BLE Client Loopback",
		Category:           "fixture",
		CategoryZH:         "闭环验证环境",
		CategoryEN:         "Loopback Environment",
		IsDoS:              false,
		Transport:          "BLE",
		Available:          loopbackOK,
		Status:             loopbackStatus,
		ReasonZH:           loopbackReasonZH,
		ReasonEN:           loopbackReasonEN,
		EligibleAdapters:   leIDs,
		RecommendedAdapter: summary.FixtureHost,
	})

	// HCI capture capability.
	addFeature(FeatureCapability{
		ID:                 "hci-capture",
		TitleZH:            "HCI 抓包 (btmon)",
		TitleEN:            "HCI Capture (btmon)",
		Category:           "capture",
		CategoryZH:         "辅助取证（非 DoS）",
		CategoryEN:         "Evidence Capture (Non-DoS)",
		IsDoS:              false,
		Transport:          "System",
		Available:          captureAvail,
		Status:             boolStatus(captureAvail, "ready", "degraded"),
		ReasonZH:           condString(!captureAvail, firstNonEmptyString(captureErr, "btmon 抓包不可用，任务将自动降级为无抓包模式")),
		ReasonEN:           condString(!captureAvail, firstNonEmptyString(captureErr, "btmon capture unavailable; jobs will run without HCI capture")),
		EligibleAdapters:   eligibleIDs(adapters, func(Adapter) bool { return true }),
		RecommendedAdapter: summary.PrimaryBR,
	})

	// Bounded test scenarios from catalog.
	for id, tc := range Cases {
		fc := FeatureCapability{
			ID:         id,
			TitleZH:    tc.TitleZH,
			TitleEN:    tc.TitleEN,
			Category:   tc.Category,
			CategoryZH: tc.CategoryZH,
			CategoryEN: tc.CategoryEN,
			IsDoS:      tc.IsDoS,
			Transport:  tc.Transport,
		}
		switch id {
		case "br-sdp", "br-channel":
			withAddr := eligibleIDs(adapters, func(a Adapter) bool { return a.SupportsBREDR && a.Address != "" })
			ok := len(withAddr) > 0 && helperOK
			fc.Available = ok
			fc.Status = boolStatus(ok, "ready", "unavailable")
			fc.EligibleAdapters = withAddr
			fc.RecommendedAdapter = summary.PrimaryBR
			fc.ReasonZH = joinReason(len(withAddr) == 0, "需要至少 1 块支持 BR/EDR 且有本地地址的适配器", !helperOK, "Python helper 不可用: "+helperErr)
			fc.ReasonEN = joinReason(len(withAddr) == 0, "Requires at least 1 BR/EDR adapter with a local address", !helperOK, "Python helper unavailable: "+helperErr)
		case "l2ping":
			ok := len(brIDs) > 0 && toolOK("l2ping")
			fc.Available = ok
			fc.Status = boolStatus(ok, "ready", "unavailable")
			fc.EligibleAdapters = brIDs
			fc.RecommendedAdapter = summary.PrimaryBR
			fc.ReasonZH = joinReason(len(brIDs) == 0, "需要至少 1 块支持 BR/EDR 的适配器", !toolOK("l2ping"), "缺少 l2ping 工具")
			fc.ReasonEN = joinReason(len(brIDs) == 0, "Requires at least 1 BR/EDR adapter", !toolOK("l2ping"), "l2ping binary not found")
		case "ble-read", "ble-cycle", "ble-write", "gatt-audit":
			ok := len(poweredLEIDs) > 0 && helperOK
			status := "unavailable"
			reasonZH := ""
			reasonEN := ""
			switch {
			case ok:
				status = "ready"
			case len(leIDs) > 0 && helperOK && len(poweredLEIDs) == 0:
				status = "degraded"
				reasonZH = "检测到 BLE 适配器但未上电，请先执行 bluetoothctl power on"
				reasonEN = "BLE adapter detected but powered off; power it on first"
			default:
				reasonZH = joinReason(len(leIDs) == 0, "需要至少 1 块支持 BLE 的适配器", !helperOK, "Python helper 不可用: "+helperErr)
				reasonEN = joinReason(len(leIDs) == 0, "Requires at least 1 BLE adapter", !helperOK, "Python helper unavailable: "+helperErr)
			}
			fc.Available = ok
			fc.Status = status
			fc.EligibleAdapters = leIDs
			fc.RecommendedAdapter = summary.PrimaryBLE
			fc.ReasonZH = reasonZH
			fc.ReasonEN = reasonEN
		case "ble-write-command":
			ok := len(poweredLEIDs) > 0 && helperOK
			status := "unavailable"
			reasonZH := ""
			reasonEN := ""
			switch {
			case ok && loopbackOK:
				status = "ready"
			case ok && !loopbackOK:
				status = "ready"
				reasonZH = "当前仅 1 块 LE 适配器：可压测外部 Fixture 外设，不能与内置 Fixture 同机闭环"
				reasonEN = "Only 1 LE adapter present: usable against an external Fixture peripheral, not built-in loopback"
			case len(leIDs) > 0 && helperOK && len(poweredLEIDs) == 0:
				status = "degraded"
				reasonZH = "检测到 BLE 适配器但未上电，请先执行 bluetoothctl power on"
				reasonEN = "BLE adapter detected but powered off; power it on first"
			default:
				reasonZH = joinReason(len(leIDs) == 0, "需要至少 1 块支持 BLE 的适配器", !helperOK, "Python helper 不可用: "+helperErr)
				reasonEN = joinReason(len(leIDs) == 0, "Requires at least 1 BLE adapter", !helperOK, "Python helper unavailable: "+helperErr)
			}
			fc.Available = ok
			fc.Status = status
			fc.EligibleAdapters = leIDs
			fc.RecommendedAdapter = summary.PrimaryBLE
			fc.ReasonZH = reasonZH
			fc.ReasonEN = reasonEN
		}
		_ = poweredPeriphIDs
		addFeature(fc)
	}
	return summary
}

// EnrichCapabilitiesRecommendations computes a prioritized list of smart test
// recommendations tailored to the currently active/ignored adapters and sniffers.
func EnrichCapabilitiesRecommendations(caps *CapabilitiesSummary, adapters, ignoredInternal []Adapter, sniffers []SnifferDevice) {
	if caps == nil {
		return
	}
	recs := []RecommendedTest{}
	priority := 1

	add := func(r RecommendedTest) {
		r.Priority = priority
		priority++
		recs = append(recs, r)
	}

	if len(adapters) == 0 {
		if len(ignoredInternal) > 0 {
			ig := ignoredInternal[0]
			add(RecommendedTest{
				ID:            "enable-internal",
				TitleZH:       "启用本机内置蓝牙卡立即开始测试",
				TitleEN:       "Enable onboard Bluetooth to start testing",
				ReasonZH:      fmt.Sprintf("当前未接入外置 USB Dongle，但检测到 %d 个宿主机内置蓝牙控制器（如 %s）；无需重启容器，点击即可启用并开放全部对应功能。", len(ignoredInternal), ig.ID),
				ReasonEN:      fmt.Sprintf("No external USB dongle detected, but %d host onboard controller(s) found (e.g. %s); enable with one click without restarting.", len(ignoredInternal), ig.ID),
				Category:      "hardware",
				CategoryZH:    "硬件策略（一键启用）",
				CategoryEN:    "Hardware Policy",
				IsDoS:         false,
				Route:         "/",
				Adapter:       ig.ID,
				ActionLabelZH: "一键启用内置蓝牙",
				ActionLabelEN: "Enable onboard BT",
			})
		} else {
			add(RecommendedTest{
				ID:            "hardware-setup",
				TitleZH:       "接入外置 USB 蓝牙适配器",
				TitleEN:       "Attach an external USB Bluetooth adapter",
				ReasonZH:      "未检测到任何可用蓝牙控制器；请参考硬件选型与直通指南接入 1 块 BT 5.x 双模卡或 nRF52840。",
				ReasonEN:      "No Bluetooth controller detected; follow the hardware guide to attach a BT 5.x dual-mode dongle or nRF52840.",
				Category:      "hardware",
				CategoryZH:    "硬件准备",
				CategoryEN:    "Hardware Setup",
				IsDoS:         false,
				Route:         "/hardware",
				ActionLabelZH: "查看硬件指南",
				ActionLabelEN: "Hardware guide",
			})
		}
		add(RecommendedTest{
			ID:            "offline-capture",
			TitleZH:       "离线分析 .btsnoop HCI 抓包",
			TitleEN:       "Analyze .btsnoop HCI captures offline",
			ReasonZH:      "即使没有可用蓝牙适配器，仍可直接上传历史 .btsnoop 文件或查看证据报告。",
			ReasonEN:      "Even without an active controller, you can upload historical .btsnoop captures and inspect saved evidence.",
			Category:      "capture",
			CategoryZH:    "辅助取证（非 DoS）",
			CategoryEN:    "Capture Analysis (Non-DoS)",
			IsDoS:         false,
			Route:         "/capture",
			ActionLabelZH: "打开抓包分析",
			ActionLabelEN: "Open capture analyzer",
		})
		caps.Recommendations = recs
		return
	}

	// 1. Best discovery scan for the attached hardware.
	if f, ok := caps.Features["scan-both"]; ok && f.Available {
		ad := firstNonEmptyString(f.RecommendedAdapter, caps.PrimaryBR, caps.PrimaryBLE)
		add(RecommendedTest{
			ID:            "rec-scan-both",
			TitleZH:       "双模设备扫描与目标识别",
			TitleEN:       "Dual-mode scan & target discovery",
			ReasonZH:      fmt.Sprintf("已具备双模控制器（推荐 %s），一次扫描可同时发现周边 BR/EDR 与 BLE 设备并自动识别厂商与服务能力。", ad),
			ReasonEN:      fmt.Sprintf("Dual-mode controller ready (recommended: %s); discover nearby BR/EDR and BLE targets in one scan.", ad),
			Category:      "discovery",
			CategoryZH:    "信息收集（非 DoS）",
			CategoryEN:    "Discovery (Non-DoS)",
			IsDoS:         false,
			Route:         "/scan",
			Transport:     "both",
			Adapter:       ad,
			ActionLabelZH: "开始双模扫描",
			ActionLabelEN: "Run dual scan",
		})
	} else if f, ok := caps.Features["scan-le"]; ok && f.Available {
		ad := firstNonEmptyString(f.RecommendedAdapter, caps.PrimaryBLE)
		add(RecommendedTest{
			ID:            "rec-scan-le",
			TitleZH:       "BLE 周边设备扫描与 GATT 识别",
			TitleEN:       "BLE scan & GATT discovery",
			ReasonZH:      fmt.Sprintf("当前可用硬件支持 BLE（推荐 %s），先扫描发现目标后再执行 GATT 审计或读写测试。", ad),
			ReasonEN:      fmt.Sprintf("BLE-capable adapter ready (recommended: %s); scan nearby targets before GATT audit or stress tests.", ad),
			Category:      "discovery",
			CategoryZH:    "信息收集（非 DoS）",
			CategoryEN:    "Discovery (Non-DoS)",
			IsDoS:         false,
			Route:         "/scan",
			Transport:     "le",
			Adapter:       ad,
			ActionLabelZH: "开始 BLE 扫描",
			ActionLabelEN: "Run BLE scan",
		})
	} else if f, ok := caps.Features["scan-bredr"]; ok && f.Available {
		ad := firstNonEmptyString(f.RecommendedAdapter, caps.PrimaryBR)
		add(RecommendedTest{
			ID:            "rec-scan-bredr",
			TitleZH:       "BR/EDR 经典蓝牙扫描与 SDP 识别",
			TitleEN:       "BR/EDR scan & SDP discovery",
			ReasonZH:      fmt.Sprintf("当前可用硬件支持 BR/EDR（推荐 %s），可先扫描周围经典蓝牙设备并枚举 SDP 服务。", ad),
			ReasonEN:      fmt.Sprintf("BR/EDR-capable adapter ready (recommended: %s); discover classic targets and enumerate SDP services.", ad),
			Category:      "discovery",
			CategoryZH:    "信息收集（非 DoS）",
			CategoryEN:    "Discovery (Non-DoS)",
			IsDoS:         false,
			Route:         "/scan",
			Transport:     "bredr",
			Adapter:       ad,
			ActionLabelZH: "开始 BR/EDR 扫描",
			ActionLabelEN: "Run BR/EDR scan",
		})
	}

	// 2. Classic BR/EDR bounded load test when supported.
	if f, ok := caps.Features["br-sdp"]; ok && f.Available {
		ad := firstNonEmptyString(f.RecommendedAdapter, caps.PrimaryBR)
		secondBR := ""
		for _, id := range f.EligibleAdapters {
			if id != ad {
				secondBR = id
				break
			}
		}
		reasonZH := fmt.Sprintf("使用 %s 对授权经典蓝牙目标执行 SDP ServiceSearch 有界负载压测，同步验证协议栈稳定性与 btmon HCI 抓包。", ad)
		reasonEN := fmt.Sprintf("Run bounded SDP ServiceSearch load with %s against authorized BR/EDR targets with btmon evidence.", ad)
		if secondBR != "" {
			reasonZH = fmt.Sprintf("检测到 %d 张 BR/EDR 卡（主卡 %s、副卡 %s），可优先用 %s 执行 SDP 压测，或双卡并行对比兼容性。", caps.BREDRCount, ad, secondBR, ad)
			reasonEN = fmt.Sprintf("Detected %d BR/EDR adapters (primary %s, secondary %s); run SDP load on %s or compare across both.", caps.BREDRCount, ad, secondBR, ad)
		}
		add(RecommendedTest{
			ID:               "rec-br-sdp",
			TitleZH:          "BR/EDR 经典蓝牙 SDP / L2CAP 安全压测",
			TitleEN:          "BR/EDR SDP / L2CAP bounded stress test",
			ReasonZH:         reasonZH,
			ReasonEN:         reasonEN,
			Category:         "dos-load",
			CategoryZH:       "有界 DoS · 协议负载压测",
			CategoryEN:       "Bounded DoS · Load Test",
			IsDoS:            true,
			Route:            "/br",
			Case:             "br-sdp",
			Adapter:          ad,
			SecondaryAdapter: secondBR,
			ActionLabelZH:    "去跑 BR/EDR 压测",
			ActionLabelEN:    "Open BR/EDR test",
		})
	}

	// 3. Non-DoS BLE GATT audit when supported.
	if f, ok := caps.Features["gatt-audit"]; ok && f.Available {
		ad := firstNonEmptyString(f.RecommendedAdapter, caps.PrimaryBLE)
		add(RecommendedTest{
			ID:            "rec-gatt-audit",
			TitleZH:       "BLE 未配对 GATT 安全审计（只读非 DoS）",
			TitleEN:       "BLE unauthenticated GATT audit (read-only)",
			ReasonZH:      fmt.Sprintf("使用 %s 对目标 BLE 设备做无配对只读审计，快速排查敏感特征明文暴露与缺失认证风险。", ad),
			ReasonEN:      fmt.Sprintf("Use %s for a read-only unauthenticated GATT audit to spot exposed readable characteristics.", ad),
			Category:      "security-audit",
			CategoryZH:    "只读安全审计（非 DoS）",
			CategoryEN:    "Read-only Audit (Non-DoS)",
			IsDoS:         false,
			Route:         "/ble",
			Case:          "gatt-audit",
			Adapter:       ad,
			ActionLabelZH: "去跑 GATT 审计",
			ActionLabelEN: "Run GATT audit",
		})
	}

	// 4. BLE Fixture loopback (2+ BLE adapters) or standalone Fixture host.
	if f, ok := caps.Features["ble-fixture-loopback"]; ok && f.Available && caps.FixtureHost != "" && caps.PrimaryBLE != "" {
		add(RecommendedTest{
			ID:               "rec-fixture-loopback",
			TitleZH:          "双卡本机 BLE Fixture 闭环压测",
			TitleEN:          "Dual-adapter BLE Fixture loopback test",
			ReasonZH:         fmt.Sprintf("已检测到双 BLE 组合：由 %s 承载内置 BLE Fixture 靶机，再由 %s 发起 ble-write-command / ble-read 闭环验证，无需外部靶机。", caps.FixtureHost, caps.PrimaryBLE),
			ReasonEN:         fmt.Sprintf("Dual-BLE topology ready: host the built-in BLE Fixture on %s and run ble-write-command / ble-read from %s.", caps.FixtureHost, caps.PrimaryBLE),
			Category:         "dos-load",
			CategoryZH:       "有界 DoS · 闭环验证",
			CategoryEN:       "Bounded DoS · Loopback",
			IsDoS:            true,
			Route:            "/fixture",
			Case:             "ble-write-command",
			Adapter:          caps.FixtureHost,
			SecondaryAdapter: caps.PrimaryBLE,
			ActionLabelZH:    "去配置 Fixture 闭环",
			ActionLabelEN:    "Open Fixture loopback",
		})
	} else if f, ok := caps.Features["ble-fixture"]; ok && f.Available && caps.FixtureHost != "" {
		add(RecommendedTest{
			ID:            "rec-fixture-host",
			TitleZH:       "启动内置 BLE Fixture 供外部设备连测",
			TitleEN:       "Start built-in BLE Fixture for external peers",
			ReasonZH:      fmt.Sprintf("当前具备可广播外设卡（%s），可启动固定 GATT Fixture 供手机或另一台测试机连接验证。", caps.FixtureHost),
			ReasonEN:      fmt.Sprintf("Peripheral-capable adapter %s is ready to host a fixed GATT Fixture for external phones or peers.", caps.FixtureHost),
			Category:      "fixture",
			CategoryZH:    "测试靶机（非 DoS）",
			CategoryEN:    "Test Fixture (Non-DoS)",
			IsDoS:         false,
			Route:         "/fixture",
			Adapter:       caps.FixtureHost,
			ActionLabelZH: "启动 BLE Fixture",
			ActionLabelEN: "Open BLE Fixture",
		})
	}

	// 5. Standalone OTA Sniffer companion workflow.
	if len(sniffers) > 0 {
		sn := sniffers[0]
		port := ""
		if len(sn.Ports) > 0 {
			port = sn.Ports[0]
		}
		reasonZH := fmt.Sprintf("检测到独立空口嗅探器 %s（%s）；可在平台内直接一键启动空口抓包并由 tshark 深度解析广播、ATT 明文与 SMP 配对流程。", sn.Name, firstNonEmptyString(strings.Join(sn.Ports, ", "), "serial"))
		reasonEN := fmt.Sprintf("Standalone OTA sniffer %s detected (%s); start live capture directly in the platform with automatic tshark analysis.", sn.Name, firstNonEmptyString(strings.Join(sn.Ports, ", "), "serial"))
		add(RecommendedTest{
			ID:            "rec-ota-sniffer",
			TitleZH:       "开启独立空口 Sniffer 实时抓包与分析",
			TitleEN:       "Start standalone OTA Sniffer capture & analysis",
			ReasonZH:      reasonZH,
			ReasonEN:      reasonEN,
			Category:      "capture",
			CategoryZH:    "辅助取证（非 DoS）",
			CategoryEN:    "Evidence Capture (Non-DoS)",
			IsDoS:         false,
			Route:         "/capture",
			SnifferPort:   port,
			ActionLabelZH: "开启空口抓包",
			ActionLabelEN: "Start OTA capture",
		})
	}

	caps.Recommendations = recs
}

func boolStatus(ok bool, trueVal, falseVal string) string {
	if ok {
		return trueVal
	}
	return falseVal
}

func condString(cond bool, s string) string {
	if cond {
		return s
	}
	return ""
}

func joinReason(c1 bool, r1 string, c2 bool, r2 string) string {
	var parts []string
	if c1 && r1 != "" {
		parts = append(parts, r1)
	}
	if c2 && r2 != "" {
		parts = append(parts, r2)
	}
	return strings.Join(parts, "；")
}
