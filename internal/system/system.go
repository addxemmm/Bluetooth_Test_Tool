// Package system probes host information, installed Bluetooth tools and
// helper runtime status for the overview and system pages.
package system

import (
	"context"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/addxemmm/bluetooth-test-tool/internal/bluetooth"
	"github.com/addxemmm/bluetooth-test-tool/internal/config"
	"github.com/addxemmm/bluetooth-test-tool/internal/sysop"
)

// ToolInfo describes one external tool.
type ToolInfo struct {
	Name      string `json:"name"`
	Available bool   `json:"available"`
	Path      string `json:"path"`
	Version   string `json:"version"`
	Required  bool   `json:"required"`
}

// Routes exposes the configured storage locations.
type Routes struct {
	DataDir     string `json:"data_dir"`
	EvidenceDir string `json:"evidence_dir"`
	CapturesDir string `json:"captures_dir"`
}

// Snapshot is the complete system information payload.
type Snapshot struct {
	Version            string                        `json:"version"`
	Hostname           string                        `json:"hostname"`
	OS                 string                        `json:"os"`
	Kernel             string                        `json:"kernel"`
	Arch               string                        `json:"arch"`
	UID                int                           `json:"uid"`
	CaptureAvailable   bool                          `json:"capture_available"`
	CaptureError       string                        `json:"capture_error"`
	Helper             bluetooth.HelperStatus        `json:"helper"`
	Tools              []ToolInfo                    `json:"tools"`
	Adapters           []bluetooth.Adapter           `json:"adapters"`
	IgnoredInternal    []bluetooth.Adapter           `json:"ignored_internal,omitempty"`
	Sniffers           []bluetooth.SnifferDevice     `json:"sniffers"`
	OtherUSB           []bluetooth.OtherUSBDevice    `json:"other_usb"`
	ExternalOnly       bool                          `json:"external_only"`
	PreferredAdapter   string                        `json:"preferred_adapter,omitempty"`
	AdapterError       string                        `json:"adapter_error,omitempty"`
	RecommendedAdapter string                        `json:"recommended_adapter"`
	Capabilities       bluetooth.CapabilitiesSummary `json:"capabilities"`
	Routes             Routes                        `json:"routes"`
}

type toolSpec struct {
	name     string
	required bool
	args     []string
}

var toolSpecs = []toolSpec{
	{"bluetoothctl", true, []string{"--version"}},
	{"btmgmt", true, []string{"--version"}},
	{"btmon", true, []string{"--version"}},
	{"sdptool", true, []string{"--help"}},
	{"l2ping", true, []string{"-h"}},
	{"python3", true, []string{"--version"}},
	{"hciconfig", false, []string{"--help"}},
	{"lsusb", false, []string{"--version"}},
	{"tcpdump", false, []string{"--version"}},
	{"tshark", false, []string{"--version"}},
	{"ip", false, []string{"-V"}},
}

// Service provides cached system/tool probing.
type Service struct {
	cfg     config.Config
	runner  sysop.Runner
	version string
	bt      *bluetooth.Manager

	mu       sync.Mutex
	cached   []ToolInfo
	helper   bluetooth.HelperStatus
	cachedAt time.Time
}

// New constructs the system service.
func New(cfg config.Config, runner sysop.Runner, version string, bt *bluetooth.Manager) *Service {
	if runner == nil {
		runner = sysop.ExecRunner{}
	}
	return &Service{cfg: cfg, runner: runner, version: version, bt: bt}
}

const cacheTTL = 20 * time.Second

// Info collects host, tool and adapter information.
func (s *Service) Info(ctx context.Context) Snapshot {
	s.mu.Lock()
	fresh := time.Since(s.cachedAt) < cacheTTL && s.cached != nil
	tools := s.cached
	helper := s.helper
	s.mu.Unlock()

	if !fresh {
		tools, helper = s.probeTools(ctx)
		s.mu.Lock()
		s.cached = tools
		s.helper = helper
		s.cachedAt = time.Now()
		s.mu.Unlock()
	}

	host, _ := os.Hostname()
	osName := readOSName()
	kernel := strings.TrimSpace(readFileString("/proc/sys/kernel/osrelease"))
	snap := Snapshot{
		Version: s.version, Hostname: host, OS: osName, Kernel: kernel,
		Arch: runtime.GOARCH, UID: os.Getuid(),
		Helper: helper, Tools: tools,
		Routes: Routes{DataDir: s.cfg.DataDir, EvidenceDir: s.cfg.EvidenceDir, CapturesDir: s.cfg.CapturesDir},
	}
	if avail, msg := s.bt.CaptureStatus(); avail {
		snap.CaptureAvailable = true
	} else {
		snap.CaptureError = msg
	}
	toolAvail := make(map[string]bool, len(tools))
	for _, t := range tools {
		toolAvail[t.Name] = t.Available
	}
	policy := s.bt.AdapterPolicy()
	snap.ExternalOnly = policy.ExternalOnly
	snap.PreferredAdapter = policy.PreferredAdapter
	if list, err := s.bt.Adapters(ctx); err == nil {
		snap.Adapters = list.Adapters
		snap.IgnoredInternal = list.IgnoredInternal
		snap.Sniffers = list.Sniffers
		if snap.Sniffers == nil {
			snap.Sniffers = bluetooth.DiscoverSniffers()
		}
		snap.OtherUSB = list.OtherUSB
		if snap.OtherUSB == nil {
			snap.OtherUSB = bluetooth.DiscoverOtherBluetoothUSB()
		}
		snap.ExternalOnly = list.ExternalOnly
		snap.PreferredAdapter = list.PreferredAdapter
		snap.RecommendedAdapter = list.Recommended
		configuredPref := list.PreferredAdapter
		if configuredPref == "" {
			configuredPref = s.cfg.DefaultAdapter
		}
		snap.Capabilities = bluetooth.EvaluateCapabilities(
			list.Adapters,
			configuredPref,
			snap.CaptureAvailable,
			snap.CaptureError,
			helper.Available,
			helper.Error,
			toolAvail,
		)
		snap.Capabilities.ExternalOnly = list.ExternalOnly
		snap.Capabilities.IgnoredInternalCount = len(list.IgnoredInternal)
		snap.Capabilities.SnifferCount = len(snap.Sniffers)
		snap.Capabilities.OtherUSBCount = len(snap.OtherUSB)
		if list.ExternalOnly && len(list.Adapters) == 0 && len(list.IgnoredInternal) > 0 {
			snap.Capabilities.SummaryZH = list.Capabilities.SummaryZH
			snap.Capabilities.SummaryEN = list.Capabilities.SummaryEN
		}
		bluetooth.EnrichCapabilitiesRecommendations(&snap.Capabilities, snap.Adapters, snap.IgnoredInternal, snap.Sniffers)
	} else {
		snap.AdapterError = err.Error()
		snap.Adapters = []bluetooth.Adapter{}
		snap.Sniffers = bluetooth.DiscoverSniffers()
		snap.OtherUSB = bluetooth.DiscoverOtherBluetoothUSB()
		snap.Capabilities = bluetooth.EvaluateCapabilities(
			nil,
			s.cfg.DefaultAdapter,
			snap.CaptureAvailable,
			snap.CaptureError,
			helper.Available,
			helper.Error,
			toolAvail,
		)
		snap.Capabilities.ExternalOnly = policy.ExternalOnly
		snap.Capabilities.SnifferCount = len(snap.Sniffers)
		snap.Capabilities.OtherUSBCount = len(snap.OtherUSB)
		bluetooth.EnrichCapabilitiesRecommendations(&snap.Capabilities, snap.Adapters, snap.IgnoredInternal, snap.Sniffers)
	}
	if snap.Sniffers == nil {
		snap.Sniffers = []bluetooth.SnifferDevice{}
	}
	if snap.OtherUSB == nil {
		snap.OtherUSB = []bluetooth.OtherUSBDevice{}
	}
	return snap
}

// Tools forces a fresh tool probe (used by tests).
func (s *Service) Tools(ctx context.Context) []ToolInfo {
	tools, _ := s.probeTools(ctx)
	return tools
}

func (s *Service) probeTools(ctx context.Context) ([]ToolInfo, bluetooth.HelperStatus) {
	out := make([]ToolInfo, len(toolSpecs))
	var wg sync.WaitGroup
	for i, spec := range toolSpecs {
		wg.Add(1)
		go func(i int, spec toolSpec) {
			defer wg.Done()
			out[i] = s.probeTool(ctx, spec)
		}(i, spec)
	}
	var helper bluetooth.HelperStatus
	wg.Add(1)
	go func() {
		defer wg.Done()
		helper = s.bt.HelperStatus(ctx)
	}()
	wg.Wait()
	return out, helper
}

func (s *Service) probeTool(ctx context.Context, spec toolSpec) ToolInfo {
	info := ToolInfo{Name: spec.name, Required: spec.required}
	path, err := s.runner.LookPath(spec.name)
	if err != nil {
		return info
	}
	info.Available = true
	info.Path = path
	res, err := s.runner.Run(ctx, 2*time.Second, nil, spec.name, spec.args...)
	if err == nil {
		info.Version = summarizeVersion(spec.name, res.Combined)
	}
	return info
}

func summarizeVersion(name, output string) string {
	lines := strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(strings.ToLower(line), "usage:") {
			continue
		}
		if strings.HasPrefix(line, "l2ping:") {
			if strings.Contains(line, "L2CAP ping") {
				return "l2ping (BlueZ)"
			}
			continue
		}
		return truncate(line, 120)
	}
	return ""
}

func truncate(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	return s[:max] + "…"
}

func readOSName() string {
	data, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return runtime.GOOS
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "PRETTY_NAME=") {
			v := strings.TrimSpace(strings.TrimPrefix(line, "PRETTY_NAME="))
			v = strings.Trim(v, `"`)
			if v != "" {
				return v
			}
		}
	}
	return runtime.GOOS
}

func readFileString(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}
