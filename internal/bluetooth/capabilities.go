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

	// Pick FixtureHost first: strongly prefer a dedicated BLE-only peripheral
	// (e.g., nRF52840 Zephyr hci_usb) so dual-mode dongles stay free for testing.
	fixtureHost := firstMatching(adapters, func(a Adapter) bool {
		return a.TransportMode == "ble-only" && a.SupportsPeripheral && a.Powered && a.BusyBy == nil
	})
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
		// Avoid stealing the configured default adapter when another peripheral exists.
		fixtureHost = firstMatching(adapters, func(a Adapter) bool {
			return a.SupportsPeripheral && a.ID != configured && a.Powered && a.BusyBy == nil
		})
		if fixtureHost == "" {
			fixtureHost = firstMatching(adapters, func(a Adapter) bool {
				return a.SupportsPeripheral && a.ID != configured
			})
		}
	}
	if fixtureHost == "" && len(periphIDs) > 0 {
		fixtureHost = pickFirstFreeOrAny(adapters, periphIDs)
	}
	summary.FixtureHost = fixtureHost

	// Pick PrimaryBLE: prefer configured default if LE-capable; else free powered
	// BT 5.0+ dual-mode excluding FixtureHost; else any LE adapter excluding FixtureHost.
	primaryBLE := ""
	if configured != "" {
		primaryBLE = firstMatching(adapters, func(a Adapter) bool {
			return a.ID == configured && a.SupportsLE
		})
	}
	if primaryBLE == "" {
		primaryBLE = firstMatching(adapters, func(a Adapter) bool {
			return a.TransportMode == "dual" && a.Version >= 9 && a.ID != fixtureHost && a.Powered && a.BusyBy == nil
		})
	}
	if primaryBLE == "" {
		primaryBLE = firstMatching(adapters, func(a Adapter) bool {
			return a.SupportsLE && a.ID != fixtureHost && a.Powered && a.BusyBy == nil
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
	// BT 5.0+ dual-mode, else any powered BR/EDR adapter (e.g., CSR 4.0).
	primaryBR := ""
	if configured != "" {
		primaryBR = firstMatching(adapters, func(a Adapter) bool {
			return a.ID == configured && a.SupportsBREDR
		})
	}
	if primaryBR == "" {
		primaryBR = firstMatching(adapters, func(a Adapter) bool {
			return a.TransportMode == "dual" && a.Version >= 9 && a.Powered && a.BusyBy == nil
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
