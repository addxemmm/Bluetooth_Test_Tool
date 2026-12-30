package bluetooth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/addxemmm/bluetooth-test-tool/internal/config"
	"github.com/addxemmm/bluetooth-test-tool/internal/job"
	"github.com/addxemmm/bluetooth-test-tool/internal/sysop"
)

// Manager coordinates adapters, scans, inspections, jobs and evidence.
type Manager struct {
	cfg     config.Config
	runner  sysop.Runner
	jobs    *job.Manager
	version string

	mu               sync.Mutex
	leases           map[string]*LeaseInfo
	lastScan         *ScanResult
	externalOnly     bool
	preferredAdapter string

	fixtureMu       sync.Mutex
	fixture         *fixtureRun
	fixtureStarting bool

	snifferMu       sync.Mutex
	sniffer         *snifferRun
	snifferStarting bool

	adaptersMu       sync.Mutex
	adaptersCache    []Adapter
	adaptersCachedAt time.Time
}

// NewManager constructs a Manager and restores the persisted last scan.
func NewManager(cfg config.Config, runner sysop.Runner, jobs *job.Manager, version string) *Manager {
	if runner == nil {
		runner = sysop.ExecRunner{}
	}
	m := &Manager{
		cfg: cfg, runner: runner, jobs: jobs, version: version,
		leases:       map[string]*LeaseInfo{},
		externalOnly: cfg.ExternalOnly,
	}
	m.loadLastScan()
	m.loadAdapterPolicy()
	return m
}

// Config returns the effective configuration.
func (m *Manager) Config() config.Config { return m.cfg }

// Runner returns the command runner used by the manager.
func (m *Manager) Runner() sysop.Runner { return m.runner }

// DefaultAdapter returns the configured default adapter, falling back to hci0.
func (m *Manager) DefaultAdapter() string {
	if m.cfg.DefaultAdapter != "" {
		return m.cfg.DefaultAdapter
	}
	return "hci0"
}

func (m *Manager) helperEnv() []string {
	return []string{"PYTHONUNBUFFERED=1"}
}

func (m *Manager) helperArgs(args ...string) []string {
	return append([]string{"-u", m.cfg.HelperPath}, args...)
}

func (m *Manager) helperAvailable() error {
	if _, err := os.Stat(m.cfg.HelperPath); err != nil {
		return fmt.Errorf("helper script %s not found: %w", m.cfg.HelperPath, err)
	}
	if _, err := os.Stat(m.cfg.HelperPython); err != nil {
		return fmt.Errorf("helper python %s not found: %w", m.cfg.HelperPython, err)
	}
	return nil
}

// runHelperSync executes a helper subcommand that returns one JSON document.
func (m *Manager) runHelperSync(ctx context.Context, timeout time.Duration, args ...string) ([]byte, error) {
	if err := m.helperAvailable(); err != nil {
		return nil, &UpstreamError{Message: "Bluetooth helper is not installed", Err: err}
	}
	res, err := m.runner.Run(ctx, timeout, m.helperEnv(), m.cfg.HelperPython, m.helperArgs(args...)...)
	if err != nil {
		return nil, &UpstreamError{Message: "failed to run Bluetooth helper", Err: err}
	}
	out := strings.TrimSpace(res.Stdout)
	if out == "" {
		msg := strings.TrimSpace(res.Stderr)
		if msg == "" {
			msg = fmt.Sprintf("helper exited with status %d", res.ExitCode)
		}
		return nil, &UpstreamError{Message: "Bluetooth helper returned no output", Err: errors.New(truncate(msg, 600))}
	}
	var probe struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal([]byte(out), &probe); err == nil && !probe.OK && probe.Error != "" {
		return nil, &UpstreamError{Message: probe.Error}
	}
	if res.ExitCode != 0 {
		msg := strings.TrimSpace(res.Stderr)
		if msg == "" {
			msg = truncate(out, 600)
		}
		return nil, &UpstreamError{Message: fmt.Sprintf("Bluetooth helper exited with status %d", res.ExitCode), Err: errors.New(msg)}
	}
	return []byte(out), nil
}

// ---- Adapter leases -----------------------------------------------------

// AcquireLease reserves an adapter for one operation or job.
func (m *Manager) AcquireLease(adapter, jobID, kind, title string) error {
	adapter = strings.ToLower(strings.TrimSpace(adapter))
	m.mu.Lock()
	defer m.mu.Unlock()
	if cur, ok := m.leases[adapter]; ok && cur != nil {
		holder := cur.Title
		if holder == "" {
			holder = cur.Kind
		}
		return &ConflictError{
			Message: fmt.Sprintf("adapter %s is busy with %s (%s)", adapter, holder, cur.JobID),
			Lease:   cloneLease(cur),
		}
	}
	m.leases[adapter] = &LeaseInfo{JobID: jobID, Kind: kind, Title: title, Since: time.Now().UTC()}
	return nil
}

// InvalidateAdaptersCache clears the short adapter discovery cache.
func (m *Manager) InvalidateAdaptersCache() {
	m.adaptersMu.Lock()
	m.adaptersCachedAt = time.Time{}
	m.adaptersMu.Unlock()
}

// UpdateLeaseJob attaches the real job ID to a lease acquired before the
// asynchronous job was started.
func (m *Manager) UpdateLeaseJob(adapter, leaseID, jobID string) {
	adapter = strings.ToLower(strings.TrimSpace(adapter))
	m.mu.Lock()
	defer m.mu.Unlock()
	if cur, ok := m.leases[adapter]; ok && cur != nil && cur.JobID == leaseID && jobID != "" {
		cur.JobID = jobID
	}
}

// ReleaseLease releases an adapter lease if it belongs to jobID (or unconditionally when jobID is empty).
func (m *Manager) ReleaseLease(adapter, jobID string) {
	adapter = strings.ToLower(strings.TrimSpace(adapter))
	m.mu.Lock()
	defer m.mu.Unlock()
	if cur, ok := m.leases[adapter]; ok {
		if jobID == "" || cur.JobID == jobID {
			delete(m.leases, adapter)
		}
	}
}

func (m *Manager) leaseFor(adapter string) *LeaseInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	return cloneLease(m.leases[strings.ToLower(adapter)])
}

func cloneLease(l *LeaseInfo) *LeaseInfo {
	if l == nil {
		return nil
	}
	c := *l
	return &c
}

// ---- Adapters -----------------------------------------------------------

type helperAdapter struct {
	ID                  string   `json:"id"`
	Path                string   `json:"path"`
	Address             string   `json:"address"`
	Name                string   `json:"name"`
	Alias               string   `json:"alias"`
	Class               string   `json:"class"`
	Powered             bool     `json:"powered"`
	Discoverable        bool     `json:"discoverable"`
	Pairable            bool     `json:"pairable"`
	Discovering         bool     `json:"discovering"`
	DiscoverableTimeout int      `json:"discoverable_timeout"`
	PairableTimeout     int      `json:"pairable_timeout"`
	Modalias            string   `json:"modalias"`
	Version             int      `json:"version"`
	Manufacturer        int      `json:"manufacturer"`
	UUIDs               []string `json:"uuids"`
	Roles               []string `json:"roles"`
}

type helperAdaptersResponse struct {
	OK       bool            `json:"ok"`
	Error    string          `json:"error"`
	Adapters []helperAdapter `json:"adapters"`
}

// AdapterList is the response wrapper for GET /adapters.
type AdapterList struct {
	Adapters         []Adapter           `json:"adapters"`
	IgnoredInternal  []Adapter           `json:"ignored_internal,omitempty"`
	Sniffers         []SnifferDevice     `json:"sniffers"`
	OtherUSB         []OtherUSBDevice    `json:"other_usb"`
	ExternalOnly     bool                `json:"external_only"`
	PreferredAdapter string              `json:"preferred_adapter,omitempty"`
	Recommended      string              `json:"recommended"`
	Default          string              `json:"default"`
	Capabilities     CapabilitiesSummary `json:"capabilities"`
}

func (m *Manager) adapterPolicyFile() string {
	if m.cfg.DataDir == "" {
		return ""
	}
	return filepath.Join(m.cfg.DataDir, "adapter_policy.json")
}

func (m *Manager) loadAdapterPolicy() {
	path := m.adapterPolicyFile()
	if path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var p AdapterPolicy
	if err := json.Unmarshal(data, &p); err != nil {
		return
	}
	m.mu.Lock()
	m.externalOnly = p.ExternalOnly
	if norm, err := NormalizeAdapter(p.PreferredAdapter); err == nil {
		m.preferredAdapter = norm
	} else {
		m.preferredAdapter = ""
	}
	m.mu.Unlock()
}

func (m *Manager) saveAdapterPolicy(p AdapterPolicy) {
	path := m.adapterPolicyFile()
	if path == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err == nil {
		_ = os.Rename(tmp, path)
	}
}

func (m *Manager) effectivePolicy() (externalOnly bool, preferred string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.externalOnly, m.preferredAdapter
}

// AdapterPolicy returns the active runtime adapter policy.
func (m *Manager) AdapterPolicy() AdapterPolicy {
	extOnly, pref := m.effectivePolicy()
	return AdapterPolicy{ExternalOnly: extOnly, PreferredAdapter: pref}
}

// SetAdapterPolicy updates the runtime external-only / preferred adapter policy,
// persists it under DataDir, invalidates the cache, and returns the fresh list.
func (m *Manager) SetAdapterPolicy(ctx context.Context, upd AdapterPolicyUpdate) (AdapterList, error) {
	var newPref *string
	if upd.PreferredAdapter != nil {
		trimmed := strings.TrimSpace(*upd.PreferredAdapter)
		if trimmed == "" {
			empty := ""
			newPref = &empty
		} else {
			norm, err := NormalizeAdapter(trimmed)
			if err != nil {
				return AdapterList{}, invalid("preferred_adapter", "%v", err)
			}
			newPref = &norm
		}
	}

	m.mu.Lock()
	extOnly := m.externalOnly
	pref := m.preferredAdapter
	if upd.ExternalOnly != nil {
		extOnly = *upd.ExternalOnly
	}
	if newPref != nil {
		pref = *newPref
	}
	m.externalOnly = extOnly
	m.preferredAdapter = pref
	m.mu.Unlock()

	m.InvalidateAdaptersCache()
	list, err := m.Adapters(ctx)
	if err != nil {
		m.saveAdapterPolicy(AdapterPolicy{ExternalOnly: extOnly, PreferredAdapter: pref})
		return AdapterList{}, err
	}

	// If switching back to external-only hides the pinned internal adapter, clear it.
	if extOnly && pref != "" {
		stillVisible := false
		for _, a := range list.Adapters {
			if a.ID == pref {
				stillVisible = true
				break
			}
		}
		if !stillVisible {
			pref = ""
			m.mu.Lock()
			m.preferredAdapter = ""
			m.mu.Unlock()
			m.saveAdapterPolicy(AdapterPolicy{ExternalOnly: extOnly, PreferredAdapter: ""})
			m.InvalidateAdaptersCache()
			return m.Adapters(ctx)
		}
	}

	m.saveAdapterPolicy(AdapterPolicy{ExternalOnly: extOnly, PreferredAdapter: pref})
	return list, nil
}

const adaptersCacheTTL = 2 * time.Second

// Adapters enumerates Bluetooth controllers known to BlueZ, enriches them with
// btmgmt capabilities and sysfs USB metadata, and computes feature availability.
func (m *Manager) Adapters(ctx context.Context) (AdapterList, error) {
	m.adaptersMu.Lock()
	fresh := m.adaptersCache != nil && time.Since(m.adaptersCachedAt) < adaptersCacheTTL
	var base []Adapter
	if fresh {
		base = make([]Adapter, len(m.adaptersCache))
		copy(base, m.adaptersCache)
	}
	m.adaptersMu.Unlock()

	if !fresh {
		out, err := m.runHelperSync(ctx, 10*time.Second, "adapters")
		if err != nil {
			return AdapterList{}, err
		}
		var resp helperAdaptersResponse
		if err := json.Unmarshal(out, &resp); err != nil {
			return AdapterList{}, &UpstreamError{Message: "invalid adapters output from helper", Err: err}
		}
		// Best-effort btmgmt info probe: distinguishes BLE-only (e.g. Zephyr hci_usb)
		// from dual-mode controllers where BlueZ D-Bus UUIDs look identical.
		var mgmtMap map[string]btmgmtAdapterInfo
		if mgmtRes, mgmtErr := m.runner.Run(ctx, 2*time.Second, nil, "btmgmt", "info"); mgmtErr == nil && mgmtRes.ExitCode == 0 {
			mgmtMap = parseBtmgmtInfo(mgmtRes.Combined)
		}
		base = make([]Adapter, 0, len(resp.Adapters))
		for _, ha := range resp.Adapters {
			a := Adapter{
				ID: ha.ID, Path: ha.Path, Address: ha.Address, Name: ha.Name, Alias: ha.Alias,
				Class: ha.Class, Powered: ha.Powered, Discoverable: ha.Discoverable, Pairable: ha.Pairable,
				Discovering: ha.Discovering, Version: ha.Version, VersionName: hciVersionName(ha.Version),
				Manufacturer: ha.Manufacturer, ManufacturerName: manufacturerName(ha.Manufacturer),
				UUIDs: nonNilStrings(ha.UUIDs), Roles: nonNilStrings(ha.Roles), Modalias: ha.Modalias,
			}
			a.USB, a.Driver, a.Location = readAdapterSysfs(ha.ID)
			a.External = a.Location != "internal"
			var mgmt *btmgmtAdapterInfo
			if info, ok := mgmtMap[strings.ToLower(ha.ID)]; ok {
				infoCopy := info
				mgmt = &infoCopy
			}
			classifyAdapter(&a, mgmt)
			base = append(base, a)
		}
		sort.SliceStable(base, func(i, j int) bool { return adapterIndex(base[i].ID) < adapterIndex(base[j].ID) })

		m.adaptersMu.Lock()
		m.adaptersCache = make([]Adapter, len(base))
		copy(m.adaptersCache, base)
		m.adaptersCachedAt = time.Now()
		m.adaptersMu.Unlock()
	}

	allAdapters := make([]Adapter, len(base))
	for i := range base {
		allAdapters[i] = base[i]
		allAdapters[i].BusyBy = m.leaseFor(allAdapters[i].ID)
	}
	externalOnly, preferred := m.effectivePolicy()
	var adapters []Adapter
	var ignoredInternal []Adapter
	if externalOnly {
		adapters = make([]Adapter, 0, len(allAdapters))
		for _, a := range allAdapters {
			if a.Location == "internal" {
				describeAdapterProfile(&a, true)
				ignoredInternal = append(ignoredInternal, a)
				continue
			}
			adapters = append(adapters, a)
		}
	} else {
		adapters = allAdapters
	}

	recommended := ""
	configured := ""
	rawConfigured := firstNonEmpty(preferred, m.cfg.DefaultAdapter)
	if rawConfigured != "" {
		if norm, err := NormalizeAdapter(rawConfigured); err == nil {
			configured = norm
		}
	}
	configuredFound := false
	for _, a := range adapters {
		if configured != "" && a.ID == configured {
			configuredFound = true
			break
		}
	}
	if configuredFound {
		// An explicitly configured or pinned default adapter wins over auto-ranking.
		recommended = configured
	} else {
		// External USB dongles always rank ahead of host onboard controllers.
		pick := func(fn func(Adapter) bool) string {
			for _, a := range adapters {
				if fn(a) {
					return a.ID
				}
			}
			return ""
		}
		recommended = pick(func(a Adapter) bool {
			return a.External && a.Powered && a.BusyBy == nil && a.TransportMode == "dual" && a.Version >= 9
		})
		if recommended == "" {
			recommended = pick(func(a Adapter) bool {
				return a.External && a.Powered && a.BusyBy == nil && a.TransportMode == "dual"
			})
		}
		if recommended == "" {
			recommended = pick(func(a Adapter) bool {
				return a.External && a.Powered && a.BusyBy == nil
			})
		}
		if recommended == "" {
			recommended = pick(func(a Adapter) bool {
				return a.Powered && a.BusyBy == nil && a.TransportMode == "dual" && a.Version >= 9
			})
		}
		if recommended == "" {
			recommended = pick(func(a Adapter) bool {
				return a.Powered && a.BusyBy == nil && a.TransportMode == "dual"
			})
		}
		if recommended == "" {
			recommended = pick(func(a Adapter) bool {
				return a.Powered && a.BusyBy == nil
			})
		}
		if recommended == "" {
			recommended = pick(func(a Adapter) bool { return a.External })
		}
		if recommended == "" && len(adapters) > 0 {
			recommended = adapters[0].ID
		}
	}
	for i := range adapters {
		adapters[i].Recommended = adapters[i].ID == recommended
	}
	def := recommended
	if configuredFound {
		def = configured
	}
	if def == "" && !externalOnly {
		def = "hci0"
	}
	capAvail, capErr := m.CaptureStatus()
	sniffers := DiscoverSniffers()
	otherUSB := DiscoverOtherBluetoothUSB()
	caps := EvaluateCapabilities(adapters, configured, capAvail, capErr, false, "", nil)
	caps.SnifferCount = len(sniffers)
	caps.OtherUSBCount = len(otherUSB)
	applyExternalOnlySummary(&caps, externalOnly, len(adapters), len(ignoredInternal))
	EnrichCapabilitiesRecommendations(&caps, adapters, ignoredInternal, sniffers)
	return AdapterList{
		Adapters:         adapters,
		IgnoredInternal:  ignoredInternal,
		Sniffers:         sniffers,
		OtherUSB:         otherUSB,
		ExternalOnly:     externalOnly,
		PreferredAdapter: preferred,
		Recommended:      recommended,
		Default:          def,
		Capabilities:     caps,
	}, nil
}

// DefaultAdapterFor returns the best default adapter for a transport when the
// caller omitted `adapter`, falling back to DefaultAdapter().
func (m *Manager) DefaultAdapterFor(ctx context.Context, transport string) string {
	_, preferred := m.effectivePolicy()
	targetPref := firstNonEmpty(preferred, m.cfg.DefaultAdapter)
	list, err := m.Adapters(ctx)
	if err != nil {
		return firstNonEmpty(targetPref, m.DefaultAdapter())
	}
	if targetPref != "" {
		for _, a := range list.Adapters {
			if a.ID != targetPref {
				continue
			}
			switch strings.ToLower(transport) {
			case "bredr":
				if a.SupportsBREDR {
					return a.ID
				}
			case "le":
				if a.SupportsLE {
					return a.ID
				}
			case "peripheral":
				if a.SupportsPeripheral {
					return a.ID
				}
			default:
				return a.ID
			}
		}
	}
	switch strings.ToLower(transport) {
	case "bredr":
		if list.Capabilities.PrimaryBR != "" {
			return list.Capabilities.PrimaryBR
		}
	case "le":
		if list.Capabilities.PrimaryBLE != "" {
			return list.Capabilities.PrimaryBLE
		}
	case "peripheral":
		if list.Capabilities.FixtureHost != "" {
			return list.Capabilities.FixtureHost
		}
	}
	if list.Recommended != "" {
		return list.Recommended
	}
	return m.DefaultAdapter()
}

func adapterIndex(id string) int {
	n := 0
	for _, r := range id {
		if r >= '0' && r <= '9' {
			n = n*10 + int(r-'0')
		}
	}
	return n
}

func applyExternalOnlySummary(caps *CapabilitiesSummary, externalOnly bool, externalCount, ignoredCount int) {
	caps.ExternalOnly = externalOnly
	caps.IgnoredInternalCount = ignoredCount
	if externalOnly && externalCount == 0 && ignoredCount > 0 {
		caps.SummaryZH = fmt.Sprintf("仅检测到 %d 个主机内置蓝牙控制器，已按「仅外置 USB Dongle 模式」自动忽略；可一键点击「启用内置蓝牙」立即使用，或插入外置 USB 蓝牙 dongle 后刷新。", ignoredCount)
		caps.SummaryEN = fmt.Sprintf("Only %d onboard Bluetooth controller(s) detected and ignored (external USB-only mode); click \"Enable onboard Bluetooth\" to use immediately or plug in an external USB dongle.", ignoredCount)
	}
}

func classifyLocationFromSysfs(usbFound bool, removable string) string {
	if !usbFound {
		return "internal"
	}
	switch strings.ToLower(strings.TrimSpace(removable)) {
	case "fixed":
		return "internal"
	case "removable":
		return "external"
	default:
		return "unknown"
	}
}

func readAdapterSysfs(id string) (*USBInfo, string, string) {
	base := filepath.Join("/sys/class/bluetooth", id)
	deviceLink := filepath.Join(base, "device")
	target, err := filepath.EvalSymlinks(deviceLink)
	if err != nil {
		return nil, "", "unknown"
	}
	driver := ""
	cur := target
	for depth := 0; depth < 8 && cur != "/" && cur != "." && cur != ""; depth++ {
		if driver == "" {
			if link, err := filepath.EvalSymlinks(filepath.Join(cur, "driver")); err == nil {
				driver = filepath.Base(link)
			}
		}
		vid := readTrimmed(filepath.Join(cur, "idVendor"))
		pid := readTrimmed(filepath.Join(cur, "idProduct"))
		if vid != "" && pid != "" {
			removable := readTrimmed(filepath.Join(cur, "removable"))
			return &USBInfo{
				VID: vid, PID: pid,
				Product:      readTrimmed(filepath.Join(cur, "product")),
				Manufacturer: readTrimmed(filepath.Join(cur, "manufacturer")),
				Serial:       readTrimmed(filepath.Join(cur, "serial")),
				Removable:    removable,
			}, driver, classifyLocationFromSysfs(true, removable)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return nil, driver, classifyLocationFromSysfs(false, "")
}

func readTrimmed(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// classifySnifferUSB maps a USB VID/PID/product string to a known external
// over-the-air capture device. Such devices are serial sniffers, not hciN
// controllers, so they must never be recommended as Bluetooth adapters.
func classifySnifferUSB(vid, pid, product, manufacturer string) (SnifferDevice, bool) {
	vid = strings.ToLower(strings.TrimSpace(vid))
	pid = strings.ToLower(strings.TrimSpace(pid))
	prod := strings.ToLower(strings.TrimSpace(product))
	switch {
	case (vid == "1915" && pid == "522a") || strings.Contains(prod, "nrf sniffer"):
		return SnifferDevice{
			Kind:        "nrf-sniffer-ble",
			Name:        "Nordic nRF Sniffer for Bluetooth LE",
			NoteZH:      "这是 OTA 空口抓包串口设备（不是 hciN 控制器），供 Wireshark/tshark 的 nrf_sniffer_ble extcap 使用。",
			NoteEN:      "This is an over-the-air capture serial device (not an hciN controller) used by the Wireshark/tshark nrf_sniffer_ble extcap.",
			FirmwareZH:  "Nordic nRF Sniffer for Bluetooth LE（空口抓包串口固件）",
			FirmwareEN:  "Nordic nRF Sniffer for Bluetooth LE (OTA capture serial firmware)",
			PurposeZH:   "独立空口旁路嗅探器（不是 hciN 蓝牙适配器）：被动抓取真实空口 BLE 广播、连接建立、重传与加密握手，与主动测试卡物理隔离、零干扰。",
			PurposeEN:   "Standalone over-the-air BLE sniffer (not an hciN adapter): passively captures real RF advertising, connections, retransmissions and pairing with zero interference.",
			UsageHintZH: "怎么用：可直接前往「抓包与空口嗅探」页点击「开始空口抓包」（支持全信道扫描或跟踪指定 BLE MAC），自动保存 .pcap 并调用 tshark 深度分析，也可下载到 Wireshark 中查看。",
			UsageHintEN: "How to use: open Capture & OTA Sniffer to start live capture (all-channel scan or follow a specific BLE MAC), auto-save .pcap, analyze via tshark, or download for Wireshark.",
			Actions:     []string{"capture", "hardware"},
		}, true
	case vid == "1d50" && pid == "6002":
		return SnifferDevice{
			Kind:        "ubertooth",
			Name:        "Great Scott Gadgets Ubertooth One",
			NoteZH:      "这是外置蓝牙空口嗅探器（不是 hciN 控制器），配合 Ubertooth 工具与 Wireshark 使用。",
			NoteEN:      "This is an external Bluetooth over-the-air sniffer (not an hciN controller).",
			FirmwareZH:  "Ubertooth Bluetooth 空口抓包固件",
			FirmwareEN:  "Ubertooth Bluetooth OTA capture firmware",
			PurposeZH:   "外置蓝牙空口嗅探器（不是 hciN 控制器）：用于旁路观察经典蓝牙/BLE 空口帧。",
			PurposeEN:   "External Bluetooth OTA sniffer (not an hciN controller) for passive air-interface observation.",
			UsageHintZH: "怎么用：使用 ubertooth-btle / ubertooth-rx 等工具配合 Wireshark 进行空口抓包，不参与 hciN 测试下拉框。",
			UsageHintEN: "How to use: capture with ubertooth-btle / ubertooth-rx and Wireshark; it does not appear in hciN test dropdowns.",
			Actions:     []string{"capture", "hardware"},
		}, true
	case strings.Contains(prod, "sniffle") ||
		(vid == "0451" && (strings.Contains(prod, "cc1352") || strings.Contains(prod, "cc2652"))):
		return SnifferDevice{
			Kind:        "ti-sniffle",
			Name:        "TI CC1352/CC2652 Sniffle",
			NoteZH:      "这是外置 BLE 空口嗅探器（不是 hciN 控制器），配合 Sniffle 固件与 Wireshark 使用。",
			NoteEN:      "This is an external BLE over-the-air sniffer (not an hciN controller).",
			FirmwareZH:  "TI Sniffle（BLE 空口抓包固件）",
			FirmwareEN:  "TI Sniffle (BLE OTA capture firmware)",
			PurposeZH:   "外置 BLE 空口嗅探器（不是 hciN 控制器）：被动抓取 BLE 广播、连接参数与链路层报文。",
			PurposeEN:   "External BLE OTA sniffer (not an hciN controller) for passive capture of BLE advertising, connection parameters and link-layer packets.",
			UsageHintZH: "怎么用：通过下方串口使用 sniffle_extcap / Wireshark 进行空口抓包，不出现在 hciN 下拉框中。",
			UsageHintEN: "How to use: attach sniffle_extcap / Wireshark to its serial port for OTA capture; it does not appear in hciN dropdowns.",
			Actions:     []string{"capture", "hardware"},
		}, true
	}
	return SnifferDevice{}, false
}

// classifyOtherBluetoothUSB identifies known non-HCI Nordic Bluetooth USB
// modes (DFU bootloader or Connectivity serial firmware) so users immediately
// understand why the dongle is absent from BlueZ hciN adapters.
func classifyOtherBluetoothUSB(vid, pid, product, manufacturer string) (OtherUSBDevice, bool) {
	vid = strings.ToLower(strings.TrimSpace(vid))
	pid = strings.ToLower(strings.TrimSpace(pid))
	prod := strings.ToLower(strings.TrimSpace(product))
	if _, isSniffer := classifySnifferUSB(vid, pid, product, manufacturer); isSniffer {
		return OtherUSBDevice{}, false
	}
	switch {
	case vid == "1915" && pid == "521f":
		return OtherUSBDevice{
			Kind:        "nrf-dfu",
			Name:        "Nordic nRF52840 Dongle (DFU Bootloader)",
			FirmwareZH:  "Nordic Open DFU Bootloader（待刷写固件模式，非 HCI / 非 Sniffer）",
			FirmwareEN:  "Nordic Open DFU Bootloader (flashing mode, not HCI / not Sniffer)",
			PurposeZH:   "处于固件烧录引导模式：目前既不能作为 hciN 控制器测试，也不能作为空口 Sniffer 抓包。",
			PurposeEN:   "In firmware flashing bootloader mode: currently unusable as either an hciN controller or an OTA sniffer.",
			UsageHintZH: "怎么用：用 nRF Connect Programmer / nrfutil 刷入 Zephyr hci_usb（作为 BLE Fixture 靶机卡）或 Nordic nRF Sniffer for BLE（作为空口抓包卡）。",
			UsageHintEN: "How to use: flash Zephyr hci_usb (for BLE Fixture host) or Nordic nRF Sniffer for BLE (for OTA capture) via nRF Connect Programmer or nrfutil.",
			WarningZH:   "此设备尚未运行可用业务固件，刷写前无法参与测试或抓包。",
			WarningEN:   "This device is waiting for firmware and cannot run tests or captures until flashed.",
		}, true
	case (vid == "1915" && (pid == "520f" || pid == "c00a")) ||
		(vid == "1915" && strings.Contains(prod, "connectivity")):
		return OtherUSBDevice{
			Kind:        "nrf-connectivity",
			Name:        "Nordic nRF52 Connectivity (Serial Firmware)",
			FirmwareZH:  "Nordic nRF52 Connectivity 串口固件（非标准 hciN 控制器）",
			FirmwareEN:  "Nordic nRF52 Connectivity serial firmware (not a standard hciN controller)",
			PurposeZH:   "这是 Nordic 私有串口协议固件，BlueZ 不会将其识别为 hciN 蓝牙适配器。",
			PurposeEN:   "Uses Nordic's proprietary serial connectivity protocol, so BlueZ does not expose it as an hciN adapter.",
			UsageHintZH: "怎么用：如需接入本平台作为 BLE Fixture 靶机卡，请重刷 Zephyr hci_usb（2fe3:000b）；如需空口抓包，请重刷 nRF Sniffer for BLE（1915:522a）。",
			UsageHintEN: "How to use: reflash Zephyr hci_usb (2fe3:000b) to use it as a BLE Fixture host, or nRF Sniffer for BLE (1915:522a) for OTA capture.",
			WarningZH:   "Connectivity 固件无法直接被本平台当作 hciN 适配器调用。",
			WarningEN:   "Connectivity firmware cannot be used directly as an hciN adapter by this tool.",
		}, true
	}
	return OtherUSBDevice{}, false
}

// discoverSnifferPorts collects ttyACM/ttyUSB device names exposed by the USB
// device's interfaces in sysfs, returned as sorted, deduplicated /dev paths.
func discoverSnifferPorts(usbDir string) []string {
	ports := []string{}
	seen := map[string]bool{}
	add := func(name string) {
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		ports = append(ports, "/dev/"+name)
	}
	entries, err := os.ReadDir(usbDir)
	if err != nil {
		return ports
	}
	for _, entry := range entries {
		if !strings.Contains(entry.Name(), ":") {
			continue
		}
		ifaceDir := filepath.Join(usbDir, entry.Name())
		if ttyEntries, err := os.ReadDir(filepath.Join(ifaceDir, "tty")); err == nil {
			for _, tty := range ttyEntries {
				add(tty.Name())
			}
		}
		if ifaceEntries, err := os.ReadDir(ifaceDir); err == nil {
			for _, sub := range ifaceEntries {
				name := sub.Name()
				if strings.HasPrefix(name, "ttyACM") || strings.HasPrefix(name, "ttyUSB") {
					add(name)
				}
			}
		}
	}
	sort.Strings(ports)
	return ports
}

// DiscoverSniffers scans read-only sysfs for attached USB serial OTA sniffers
// (nRF Sniffer, Ubertooth, TI Sniffle). It always returns a non-nil slice.
func DiscoverSniffers() []SnifferDevice {
	out := []SnifferDevice{}
	entries, err := os.ReadDir("/sys/bus/usb/devices")
	if err != nil {
		return out
	}
	for _, entry := range entries {
		if strings.Contains(entry.Name(), ":") {
			continue
		}
		usbDir := filepath.Join("/sys/bus/usb/devices", entry.Name())
		vid := readTrimmed(filepath.Join(usbDir, "idVendor"))
		pid := readTrimmed(filepath.Join(usbDir, "idProduct"))
		if vid == "" || pid == "" {
			continue
		}
		product := readTrimmed(filepath.Join(usbDir, "product"))
		manufacturer := readTrimmed(filepath.Join(usbDir, "manufacturer"))
		dev, ok := classifySnifferUSB(vid, pid, product, manufacturer)
		if !ok {
			continue
		}
		dev.VID = strings.ToLower(vid)
		dev.PID = strings.ToLower(pid)
		dev.Product = product
		dev.Manufacturer = manufacturer
		dev.Serial = readTrimmed(filepath.Join(usbDir, "serial"))
		dev.Ports = discoverSnifferPorts(usbDir)
		out = append(out, dev)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		pi, pj := "", ""
		if len(out[i].Ports) > 0 {
			pi = out[i].Ports[0]
		}
		if len(out[j].Ports) > 0 {
			pj = out[j].Ports[0]
		}
		return pi < pj
	})
	return out
}

// DiscoverOtherBluetoothUSB scans read-only sysfs for known non-HCI Bluetooth
// USB dongles (such as DFU bootloaders or Nordic Connectivity serial firmware).
// It always returns a non-nil slice.
func DiscoverOtherBluetoothUSB() []OtherUSBDevice {
	out := []OtherUSBDevice{}
	entries, err := os.ReadDir("/sys/bus/usb/devices")
	if err != nil {
		return out
	}
	for _, entry := range entries {
		if strings.Contains(entry.Name(), ":") {
			continue
		}
		usbDir := filepath.Join("/sys/bus/usb/devices", entry.Name())
		vid := readTrimmed(filepath.Join(usbDir, "idVendor"))
		pid := readTrimmed(filepath.Join(usbDir, "idProduct"))
		if vid == "" || pid == "" {
			continue
		}
		product := readTrimmed(filepath.Join(usbDir, "product"))
		manufacturer := readTrimmed(filepath.Join(usbDir, "manufacturer"))
		dev, ok := classifyOtherBluetoothUSB(vid, pid, product, manufacturer)
		if !ok {
			continue
		}
		dev.VID = strings.ToLower(vid)
		dev.PID = strings.ToLower(pid)
		dev.Product = product
		dev.Manufacturer = manufacturer
		dev.Serial = readTrimmed(filepath.Join(usbDir, "serial"))
		dev.Ports = discoverSnifferPorts(usbDir)
		out = append(out, dev)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Serial < out[j].Serial
	})
	return out
}

func hciVersionName(v int) string {
	names := map[int]string{
		0: "1.0b", 1: "1.1", 2: "1.2", 3: "2.0", 4: "2.1", 5: "3.0", 6: "4.0", 7: "4.1",
		8: "4.2", 9: "5.0", 10: "5.1", 11: "5.2", 12: "5.3", 13: "5.4", 14: "6.0",
	}
	if name, ok := names[v]; ok {
		return name
	}
	return fmt.Sprintf("HCI %d", v)
}

func manufacturerName(code int) string {
	names := map[int]string{
		0: "Ericsson", 2: "Intel", 10: "Cambridge Silicon Radio", 15: "Broadcom",
		29: "Qualcomm", 30: "Qualcomm", 93: "Realtek Semiconductor",
		5: "Texas Instruments", 6: "Toshiba", 13: "Cypress", 76: "Nordic Semiconductor",
		1521: "Zephyr / Linux Foundation",
	}
	if name, ok := names[code]; ok {
		return name
	}
	return fmt.Sprintf("Manufacturer 0x%04x", code)
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

// HelperStatus reports whether the Python helper and its dependencies load.
type HelperStatus struct {
	Available bool   `json:"available"`
	Path      string `json:"path"`
	Version   string `json:"version"`
	Error     string `json:"error"`
}

// HelperStatus checks the helper runtime and Bleak version.
func (m *Manager) HelperStatus(ctx context.Context) HelperStatus {
	st := HelperStatus{Path: m.cfg.HelperPath}
	if err := m.helperAvailable(); err != nil {
		st.Error = err.Error()
		return st
	}
	const probe = "import importlib.metadata, dbus, bleak; print(importlib.metadata.version('bleak'))"
	res, err := m.runner.Run(ctx, 8*time.Second, m.helperEnv(), m.cfg.HelperPython, "-c", probe)
	if err != nil {
		st.Error = err.Error()
		return st
	}
	if res.ExitCode != 0 {
		msg := strings.TrimSpace(res.Stderr)
		if msg == "" {
			msg = strings.TrimSpace(res.Stdout)
		}
		if msg == "" {
			msg = fmt.Sprintf("probe exited with status %d", res.ExitCode)
		}
		st.Error = truncate(msg, 400)
		return st
	}
	st.Available = true
	st.Version = "bleak " + strings.TrimSpace(res.Stdout)
	return st
}

// CaptureStatus reports whether HCI capture (btmon) can be attempted.
func (m *Manager) CaptureStatus() (bool, string) {
	if !m.cfg.EnableCapture {
		return false, "HCI capture disabled by BT_ENABLE_CAPTURE"
	}
	if _, err := m.runner.LookPath("btmon"); err != nil {
		return false, "btmon not found on PATH"
	}
	if os.Geteuid() != 0 {
		// btmon requires CAP_NET_ADMIN; containers run as root, local dev may not.
		return false, "btmon requires root/CAP_NET_ADMIN (container runs as root)"
	}
	return true, ""
}

// ---- Last scan persistence ---------------------------------------------

func (m *Manager) scanFile() string {
	return filepath.Join(m.cfg.DataDir, "scans", "latest.json")
}

func (m *Manager) loadLastScan() {
	data, err := os.ReadFile(m.scanFile())
	if err != nil {
		return
	}
	var res ScanResult
	if err := json.Unmarshal(data, &res); err != nil {
		return
	}
	if res.Devices == nil {
		res.Devices = []Device{}
	}
	m.mu.Lock()
	m.lastScan = &res
	m.mu.Unlock()
}

func (m *Manager) storeLastScan(res *ScanResult) {
	if res == nil {
		return
	}
	m.mu.Lock()
	m.lastScan = res
	m.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(m.scanFile()), 0o755); err != nil {
		return
	}
	data, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return
	}
	tmp := m.scanFile() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err == nil {
		_ = os.Rename(tmp, m.scanFile())
	}
}

// LastScan returns the most recent scan, or an empty result.
func (m *Manager) LastScan() ScanResult {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.lastScan == nil {
		return ScanResult{Devices: []Device{}, Findings: []Finding{}}
	}
	return *m.lastScan
}

func (m *Manager) findCachedDevice(address string) *Device {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.lastScan == nil {
		return nil
	}
	for i := range m.lastScan.Devices {
		if strings.EqualFold(m.lastScan.Devices[i].Address, address) {
			d := m.lastScan.Devices[i]
			return &d
		}
	}
	return nil
}

// ---- IDs ----------------------------------------------------------------

func newRunID(now time.Time) string {
	var b [2]byte
	_, _ = rand.Read(b[:])
	return now.Format("20060102-150405") + "-" + hex.EncodeToString(b[:])
}

func newLeaseID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "sync-" + hex.EncodeToString(b[:])
}

// ---- Misc ---------------------------------------------------------------

func truncate(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	return s[:max] + "…"
}
