package bluetooth

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

type helperScanResponse struct {
	OK         bool     `json:"ok"`
	Error      string   `json:"error"`
	Adapter    string   `json:"adapter"`
	Transport  string   `json:"transport"`
	DurationMs int64    `json:"duration_ms"`
	PoweredOn  bool     `json:"powered_on"`
	Devices    []Device `json:"devices"`
}

var companyNames = map[int]string{
	0x0002: "Intel",
	0x0006: "Microsoft",
	0x000A: "Cambridge Silicon Radio",
	0x000D: "Texas Instruments",
	0x000F: "Broadcom",
	0x001D: "Qualcomm",
	0x0046: "MediaTek",
	0x004C: "Apple",
	0x0059: "Nordic Semiconductor",
	0x0075: "Samsung",
	0x00E0: "Google",
	0x00F0: "Xiaomi",
	0x0131: "Huawei",
	0x02E5: "Espressif",
}

// Scan runs bounded BR/EDR and/or LE discovery on one adapter.
func (m *Manager) Scan(ctx context.Context, req ScanRequest) (ScanResult, error) {
	if err := req.Normalize(m.DefaultAdapter()); err != nil {
		return ScanResult{}, err
	}
	adapters, err := m.Adapters(ctx)
	if err != nil {
		return ScanResult{}, err
	}
	var selected *Adapter
	for i := range adapters.Adapters {
		if adapters.Adapters[i].ID == req.Adapter {
			selected = &adapters.Adapters[i]
			break
		}
	}
	if selected == nil {
		return ScanResult{}, invalid("adapter", "adapter %s was not found (available: %s)", req.Adapter, adapterIDs(adapters.Adapters))
	}
	switch req.Transport {
	case "bredr":
		if !selected.SupportsBREDR {
			return ScanResult{}, invalid("adapter", "adapter %s (%s) does not support BR/EDR scanning; choose a dual-mode or BR/EDR adapter", selected.ID, selected.TransportMode)
		}
	case "le":
		if !selected.SupportsLE {
			return ScanResult{}, invalid("adapter", "adapter %s (%s) does not support BLE scanning; choose a dual-mode or BLE adapter", selected.ID, selected.TransportMode)
		}
	case "both":
		if !selected.SupportsBREDR || !selected.SupportsLE {
			return ScanResult{}, invalid("transport", "adapter %s (%s) is not dual-mode; choose transport=%s or pick a dual-mode adapter", selected.ID, selected.TransportMode, condString(selected.SupportsLE, "le")+condString(selected.SupportsBREDR && !selected.SupportsLE, "bredr"))
		}
	}
	leaseID := newLeaseID()
	if err := m.AcquireLease(req.Adapter, leaseID, "scan", "设备发现"); err != nil {
		return ScanResult{}, err
	}
	defer m.ReleaseLease(req.Adapter, leaseID)

	started := time.Now()
	out, err := m.runHelperSync(ctx, time.Duration(req.Duration+20)*time.Second,
		"scan", "--adapter", req.Adapter, "--transport", req.Transport, "--duration", fmt.Sprintf("%d", req.Duration))
	if err != nil {
		return ScanResult{}, err
	}
	var resp helperScanResponse
	if err := json.Unmarshal(out, &resp); err != nil {
		return ScanResult{}, &UpstreamError{Message: "invalid scan output from helper", Err: err}
	}
	now := time.Now().UTC()
	devices := make([]Device, 0, len(resp.Devices))
	for _, d := range resp.Devices {
		devices = append(devices, m.enrichDevice(d, now))
	}
	sort.SliceStable(devices, func(i, j int) bool {
		a, b := devices[i], devices[j]
		if (a.DisplayName != "") != (b.DisplayName != "") {
			return a.DisplayName != ""
		}
		ar, br := -999, -999
		if a.RSSI != nil {
			ar = *a.RSSI
		}
		if b.RSSI != nil {
			br = *b.RSSI
		}
		if ar != br {
			return ar > br
		}
		return a.Address < b.Address
	})
	res := ScanResult{
		Adapter: req.Adapter, Transport: req.Transport,
		DurationMs: time.Since(started).Milliseconds(),
		ScannedAt:  now, Devices: devices,
		Summary:  summarizeDevices(devices),
		Findings: scanFindings(*selected, devices, req.Transport),
	}
	m.storeLastScan(&res)
	return res, nil
}

func adapterIDs(list []Adapter) string {
	if len(list) == 0 {
		return "none"
	}
	ids := make([]string, 0, len(list))
	for _, a := range list {
		ids = append(ids, a.ID)
	}
	return strings.Join(ids, ", ")
}

func (m *Manager) enrichDevice(d Device, seen time.Time) Device {
	d.Address = strings.ToUpper(strings.TrimSpace(d.Address))
	d.Transport = strings.ToLower(strings.TrimSpace(d.Transport))
	if d.Transport == "" {
		d.Transport = classifyTransport(d)
	}
	if d.DisplayName == "" {
		d.DisplayName = displayNameFor(d)
	}
	if d.UUIDs == nil {
		d.UUIDs = []string{}
	}
	if d.ManufacturerData == nil {
		d.ManufacturerData = map[string]string{}
	}
	if d.ServiceData == nil {
		d.ServiceData = map[string]string{}
	}
	d.HasRSSI = d.RSSI != nil
	d.LastSeen = seen
	if d.Transport == "" {
		d.Transport = classifyTransport(d)
	}
	d.LEEvidence = d.Transport == "le" || d.Transport == "dual"
	d.BRedrEvidence = d.Transport == "bredr" || d.Transport == "dual"
	if len(d.CompanyIDs) == 0 {
		ids := make([]string, 0, len(d.ManufacturerData))
		for key := range d.ManufacturerData {
			ids = append(ids, normalizeCompanyKey(key))
		}
		sort.Strings(ids)
		d.CompanyIDs = ids
	}
	if d.Vendor == "" {
		for _, key := range d.CompanyIDs {
			var id int
			if _, err := fmt.Sscanf(strings.TrimPrefix(strings.ToLower(key), "0x"), "%x", &id); err == nil {
				if name, ok := companyNames[id]; ok {
					d.Vendor = name
					break
				}
			}
		}
	}
	return d
}

func normalizeCompanyKey(key string) string {
	key = strings.ToLower(strings.TrimSpace(key))
	key = strings.TrimPrefix(key, "0x")
	if len(key) >= 4 {
		key = key[len(key)-4:]
	}
	return "0x" + key
}

func displayNameFor(d Device) string {
	if strings.TrimSpace(d.Name) != "" {
		return strings.TrimSpace(d.Name)
	}
	alias := strings.TrimSpace(d.Alias)
	if alias == "" {
		return ""
	}
	// BlueZ defaults Alias to the MAC with dashes; treat that as unnamed.
	dashed := strings.ReplaceAll(strings.ToUpper(d.Address), ":", "-")
	if strings.EqualFold(alias, dashed) {
		return ""
	}
	return alias
}

func classifyTransport(d Device) string {
	le := d.HasRSSI || d.RSSI != nil || d.TxPower != nil || len(d.ManufacturerData) > 0 || len(d.ServiceData) > 0 || d.AdvertisingFlags != "" || d.AddressType != ""
	br := d.Class != "" || d.Icon != ""
	if le && br {
		return "dual"
	}
	if le {
		return "le"
	}
	if br {
		return "bredr"
	}
	return "unknown"
}

func summarizeDevices(devices []Device) ScanSummary {
	s := ScanSummary{Total: len(devices)}
	for _, d := range devices {
		switch d.Transport {
		case "le":
			s.LE++
		case "bredr":
			s.BRedr++
		case "dual":
			s.Dual++
		default:
			s.Unknown++
		}
		if d.DisplayName != "" {
			s.Named++
		}
		if d.Paired || d.Bonded {
			s.Paired++
		}
	}
	return s
}

func adapterFindings(a Adapter) []Finding {
	var out []Finding
	if a.Discoverable {
		out = append(out, Finding{
			ID: "ADAPTER-DISCOVERABLE", Severity: "warn",
			Title:       "适配器处于可发现状态",
			Detail:      fmt.Sprintf("控制器 %s (%s) 当前可被附近设备发现（Discoverable=true）。", a.ID, a.Address),
			Remediation: "仅在测试窗口内临时开启可发现/可配对，测试结束后恢复为不可发现。",
			Evidence:    "bluez: Adapter1.Discoverable=true",
		})
	}
	if a.Pairable {
		out = append(out, Finding{
			ID: "ADAPTER-PAIRABLE", Severity: "warn",
			Title:       "适配器处于可配对状态",
			Detail:      fmt.Sprintf("控制器 %s (%s) 当前允许配对（Pairable=true）。", a.ID, a.Address),
			Remediation: "关闭长期可配对状态，避免测试主机被未授权设备配对。",
			Evidence:    "bluez: Adapter1.Pairable=true",
		})
	}
	return out
}

func scanFindings(a Adapter, devices []Device, transport string) []Finding {
	out := adapterFindings(a)
	var legacy []string
	for _, d := range devices {
		if d.LegacyPairing {
			name := d.DisplayName
			if name == "" {
				name = d.Address
			}
			legacy = append(legacy, fmt.Sprintf("%s (%s)", name, d.Address))
		}
	}
	if len(legacy) > 0 {
		ev := strings.Join(legacy, ", ")
		if len(legacy) > 8 {
			ev = strings.Join(legacy[:8], ", ") + fmt.Sprintf(" 等 %d 台", len(legacy))
		}
		out = append(out, Finding{
			ID: "DEVICE-LEGACY-PAIRING", Severity: "warn",
			Title:       fmt.Sprintf("%d 台设备声明支持 Legacy Pairing", len(legacy)),
			Detail:      "BlueZ 的 Device1.LegacyPairing 属性为 true，说明目标未使用（或不支持）Bluetooth 2.1+ Secure Simple Pairing 安全配对流程，可能回退到较弱的传统配对。",
			Remediation: "确认这些设备是否必须保留在测试范围内；优先要求目标升级到 SSP + Secure Connections。",
			Evidence:    ev,
		})
	}
	if len(devices) == 0 {
		out = append(out, Finding{
			ID: "SCAN-NO-DEVICES", Severity: "info",
			Title:       "本次扫描未发现设备",
			Detail:      fmt.Sprintf("在 %s 传输与限时窗口内未观察到设备；目标可能未广播、距离过远或扫描窗口过短。", transport),
			Remediation: "确认目标处于可发现/广播状态并延长扫描窗口后重试。",
		})
	}
	if len(out) == 0 {
		out = append(out, Finding{
			ID: "SCAN-BASELINE", Severity: "pass",
			Title:       "扫描完成，未发现适配器暴露项",
			Detail:      fmt.Sprintf("适配器 %s 不可发现、不可配对；本次未观察到声明 Legacy Pairing 的设备。", a.ID),
			Remediation: "继续对目标设备做 SDP/GATT 探测与认证配对核查。",
		})
	}
	return out
}
