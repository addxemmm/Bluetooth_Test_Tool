package bluetooth

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/addxemmm/bluetooth-test-tool/internal/sysop"
)

const (
	snifferLogLimit     = 96 * 1024
	snifferReadyTimeout = 12 * time.Second
)

var (
	ttyPortRe      = regexp.MustCompile(`^/dev/tty(ACM|USB)[0-9]{1,3}$`)
	otaCaptureIDRe = regexp.MustCompile(`^ota-[0-9]{8}-[0-9]{6}-[0-9a-f]{4}$`)
)

// SnifferStartRequest configures POST /api/v1/sniffer/start.
type SnifferStartRequest struct {
	Port     string `json:"port"`
	Target   string `json:"target"`
	AddrType string `json:"addr_type"`
	Duration int    `json:"duration"`
	Label    string `json:"label"`
}

// Normalize validates and populates defaults on a sniffer start request.
func (r *SnifferStartRequest) Normalize() error {
	r.Port = strings.TrimSpace(r.Port)
	if r.Port != "" && !ttyPortRe.MatchString(r.Port) {
		return invalid("port", "must look like /dev/ttyACM0 or /dev/ttyUSB0")
	}
	r.Target = strings.TrimSpace(r.Target)
	if r.Target != "" {
		mac, err := NormalizeMAC(r.Target)
		if err != nil {
			return invalid("target", "%v", err)
		}
		r.Target = mac
	}
	r.AddrType = strings.ToLower(strings.TrimSpace(r.AddrType))
	if r.AddrType == "" {
		r.AddrType = "public"
	}
	if r.AddrType != "public" && r.AddrType != "random" {
		return invalid("addr_type", "must be public or random")
	}
	if r.Duration == 0 {
		r.Duration = 30
	}
	if r.Duration < 5 || r.Duration > 600 {
		return invalid("duration", "must be between 5 and 600 seconds")
	}
	r.Label = strings.TrimSpace(r.Label)
	if len([]rune(r.Label)) > 80 {
		return invalid("label", "must be at most 80 characters")
	}
	return nil
}

// SnifferStatus describes the active or most recent OTA BLE sniffer capture.
type SnifferStatus struct {
	Running       bool       `json:"running"`
	CaptureID     string     `json:"capture_id,omitempty"`
	Port          string     `json:"port,omitempty"`
	Baud          int        `json:"baud,omitempty"`
	Target        string     `json:"target,omitempty"`
	AddrType      string     `json:"addr_type,omitempty"`
	Duration      int        `json:"duration,omitempty"`
	Label         string     `json:"label,omitempty"`
	OutputFile    string     `json:"output_file,omitempty"`
	StartedAt     *time.Time `json:"started_at,omitempty"`
	StoppedAt     *time.Time `json:"stopped_at,omitempty"`
	Packets       int        `json:"packets"`
	AdvPackets    int        `json:"adv_packets"`
	DataPackets   int        `json:"data_packets"`
	CRCOK         int        `json:"crc_ok"`
	CRCErr        int        `json:"crc_err"`
	UniqueDevices int        `json:"unique_devices"`
	Bytes         int64      `json:"bytes"`
	Error         string     `json:"error,omitempty"`
}

// OTACaptureSummary describes one persisted OTA BLE .pcap capture file.
type OTACaptureSummary struct {
	ID            string    `json:"id"`
	Filename      string    `json:"filename"`
	Bytes         int64     `json:"bytes"`
	CreatedAt     time.Time `json:"created_at"`
	Port          string    `json:"port,omitempty"`
	Target        string    `json:"target,omitempty"`
	AddrType      string    `json:"addr_type,omitempty"`
	Label         string    `json:"label,omitempty"`
	Duration      int       `json:"duration,omitempty"`
	Packets       int       `json:"packets"`
	AdvPackets    int       `json:"adv_packets"`
	DataPackets   int       `json:"data_packets"`
	CRCOK         int       `json:"crc_ok"`
	CRCErr        int       `json:"crc_err"`
	UniqueDevices int       `json:"unique_devices"`
}

type snifferRun struct {
	mu            sync.Mutex
	status        SnifferStatus
	cmd           *exec.Cmd
	stopFile      string
	outPath       string
	done          chan struct{}
	ready         chan error
	readyOnce     sync.Once
	logBuf        []byte
	stderrTail    string
	stopRequested bool
}

func (r *snifferRun) signalReady(err error) {
	r.readyOnce.Do(func() { r.ready <- err })
}

func (r *snifferRun) appendLogLocked(line string) {
	r.logBuf = append(r.logBuf, []byte(line+"\n")...)
	if len(r.logBuf) > snifferLogLimit {
		r.logBuf = r.logBuf[len(r.logBuf)-snifferLogLimit:]
	}
}

func (r *snifferRun) appendLog(line string) {
	r.mu.Lock()
	r.appendLogLocked(line)
	r.mu.Unlock()
}

func (r *snifferRun) snapshot() SnifferStatus {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := r.status
	if r.status.StartedAt != nil {
		v := *r.status.StartedAt
		st.StartedAt = &v
	}
	if r.status.StoppedAt != nil {
		v := *r.status.StoppedAt
		st.StoppedAt = &v
	}
	return st
}

func (r *snifferRun) isRunning() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.status.Running
}

// SnifferStatus returns the current or last OTA sniffer capture state.
func (m *Manager) SnifferStatus() SnifferStatus {
	m.snifferMu.Lock()
	run := m.sniffer
	m.snifferMu.Unlock()
	if run == nil {
		return SnifferStatus{}
	}
	return run.snapshot()
}

// SnifferLog returns the buffered log tail of the current or last sniffer run.
func (m *Manager) SnifferLog() string {
	m.snifferMu.Lock()
	run := m.sniffer
	m.snifferMu.Unlock()
	if run == nil {
		return ""
	}
	run.mu.Lock()
	defer run.mu.Unlock()
	return string(run.logBuf)
}

// StartSniffer spawns the Python helper sniffer subcommand and waits for readiness.
func (m *Manager) StartSniffer(ctx context.Context, req SnifferStartRequest) (SnifferStatus, error) {
	if err := req.Normalize(); err != nil {
		return SnifferStatus{}, err
	}
	if err := m.helperAvailable(); err != nil {
		return SnifferStatus{}, &UnsupportedError{Message: "Bluetooth helper is not available: " + err.Error()}
	}

	sniffers := DiscoverSniffers()
	var candidatePorts []string
	for _, s := range sniffers {
		if s.Kind == "nrf-sniffer-ble" {
			candidatePorts = append(candidatePorts, s.Ports...)
		}
	}
	if req.Port == "" && len(candidatePorts) == 0 {
		return SnifferStatus{}, &UnsupportedError{Message: "no external Nordic nRF Sniffer (1915:522a) detected; plug it in and try again"}
	}

	m.snifferMu.Lock()
	if m.snifferStarting || (m.sniffer != nil && m.sniffer.isRunning()) {
		m.snifferMu.Unlock()
		return SnifferStatus{}, &ConflictError{Message: "OTA sniffer capture is already running"}
	}
	m.snifferStarting = true
	m.snifferMu.Unlock()
	defer func() {
		m.snifferMu.Lock()
		m.snifferStarting = false
		m.snifferMu.Unlock()
	}()

	if err := os.MkdirAll(m.cfg.CapturesDir, 0o755); err != nil {
		return SnifferStatus{}, err
	}
	if err := os.MkdirAll(m.cfg.RunDir, 0o755); err != nil {
		return SnifferStatus{}, err
	}

	now := time.Now().UTC()
	captureID := "ota-" + newRunID(now)
	filename := captureID + ".pcap"
	outPath := filepath.Join(m.cfg.CapturesDir, filename)
	stopFile := filepath.Join(m.cfg.RunDir, captureID+".stop")

	args := []string{
		"sniffer",
		"--output", outPath,
		"--duration", strconv.Itoa(req.Duration),
		"--stop-file", stopFile,
		"--parent-pid", strconv.Itoa(os.Getpid()),
		"--addr-type", req.AddrType,
	}
	if req.Port != "" {
		args = append(args, "--port", req.Port)
	}
	if len(candidatePorts) > 0 {
		args = append(args, "--ports", strings.Join(candidatePorts, ","))
	}
	if req.Target != "" {
		args = append(args, "--target", req.Target)
	}

	cmd := sysop.NewManagedCommand(m.cfg.HelperPython, m.helperArgs(args...)...)
	cmd.Env = append(os.Environ(), m.helperEnv()...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return SnifferStatus{}, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return SnifferStatus{}, err
	}
	if err := cmd.Start(); err != nil {
		return SnifferStatus{}, &UpstreamError{Message: "failed to start OTA sniffer helper", Err: err}
	}

	run := &snifferRun{
		status: SnifferStatus{
			Running:    true,
			CaptureID:  captureID,
			Port:       req.Port,
			Target:     req.Target,
			AddrType:   req.AddrType,
			Duration:   req.Duration,
			Label:      req.Label,
			OutputFile: filename,
			StartedAt:  &now,
		},
		cmd:      cmd,
		stopFile: stopFile,
		outPath:  outPath,
		done:     make(chan struct{}),
		ready:    make(chan error, 1),
	}
	run.appendLog(fmt.Sprintf("[sniffer] starting %s (duration=%ds target=%q)", captureID, req.Duration, req.Target))

	m.snifferMu.Lock()
	m.sniffer = run
	m.snifferMu.Unlock()

	var ioWG sync.WaitGroup
	ioWG.Add(2)
	go func() {
		defer ioWG.Done()
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			m.handleSnifferEvent(run, sc.Text())
		}
	}()
	go func() {
		defer ioWG.Done()
		sc := bufio.NewScanner(stderr)
		sc.Buffer(make([]byte, 32*1024), 256*1024)
		for sc.Scan() {
			line := sc.Text()
			run.mu.Lock()
			run.stderrTail = truncate(strings.TrimSpace(run.stderrTail+"\n"+line), 800)
			run.appendLogLocked("[stderr] " + line)
			run.mu.Unlock()
		}
	}()

	go func() {
		ioWG.Wait()
		waitErr := cmd.Wait()
		_ = os.Remove(stopFile)
		stoppedAt := time.Now().UTC()
		run.mu.Lock()
		run.status.Running = false
		run.status.StoppedAt = &stoppedAt
		if fi, statErr := os.Stat(outPath); statErr == nil {
			run.status.Bytes = fi.Size()
		}
		if waitErr != nil && !run.stopRequested && run.status.Error == "" {
			if run.stderrTail != "" {
				run.status.Error = run.stderrTail
			} else {
				run.status.Error = waitErr.Error()
			}
		}
		errMsg := run.status.Error
		st := run.status
		run.mu.Unlock()

		// Persist metadata sidecar if a capture file was produced.
		if st.Bytes > 0 {
			m.saveOTACaptureMeta(OTACaptureSummary{
				ID:            st.CaptureID,
				Filename:      st.OutputFile,
				Bytes:         st.Bytes,
				CreatedAt:     now,
				Port:          st.Port,
				Target:        st.Target,
				AddrType:      st.AddrType,
				Label:         st.Label,
				Duration:      st.Duration,
				Packets:       st.Packets,
				AdvPackets:    st.AdvPackets,
				DataPackets:   st.DataPackets,
				CRCOK:         st.CRCOK,
				CRCErr:        st.CRCErr,
				UniqueDevices: st.UniqueDevices,
			})
		}

		if errMsg != "" {
			run.signalReady(errors.New(errMsg))
		} else {
			run.signalReady(errors.New("sniffer exited before reporting ready"))
		}
		close(run.done)
	}()

	select {
	case err := <-run.ready:
		if err != nil {
			return SnifferStatus{}, &UpstreamError{Message: "OTA sniffer failed to start", Err: err}
		}
		return run.snapshot(), nil
	case <-time.After(snifferReadyTimeout):
		m.stopSnifferRun(run, 3*time.Second)
		return SnifferStatus{}, &UpstreamError{Message: "OTA sniffer timed out waiting for UART frames"}
	case <-ctx.Done():
		m.stopSnifferRun(run, 3*time.Second)
		return SnifferStatus{}, ctx.Err()
	}
}

func (m *Manager) handleSnifferEvent(run *snifferRun, line string) {
	var ev map[string]any
	if err := json.Unmarshal([]byte(line), &ev); err != nil {
		run.appendLog(line)
		return
	}
	event, _ := ev["event"].(string)
	switch event {
	case "sniffer_ready":
		run.mu.Lock()
		if p, ok := ev["port"].(string); ok && p != "" {
			run.status.Port = p
		}
		if b := eventInt(ev, "baud"); b > 0 {
			run.status.Baud = b
		}
		run.appendLogLocked(fmt.Sprintf("[ready] port=%s baud=%d output=%s", run.status.Port, run.status.Baud, run.status.OutputFile))
		run.mu.Unlock()
		run.signalReady(nil)
	case "sniffer_stats":
		run.mu.Lock()
		run.status.Packets = eventInt(ev, "packets")
		run.status.AdvPackets = eventInt(ev, "adv_packets")
		run.status.DataPackets = eventInt(ev, "data_packets")
		run.status.CRCOK = eventInt(ev, "crc_ok")
		run.status.CRCErr = eventInt(ev, "crc_err")
		run.status.UniqueDevices = eventInt(ev, "unique_devices")
		if b, ok := ev["bytes"].(float64); ok {
			run.status.Bytes = int64(b)
		}
		run.mu.Unlock()
	case "sniffer_stopped":
		reason, _ := ev["reason"].(string)
		run.appendLog(fmt.Sprintf("[stopped] reason=%s packets=%d", reason, eventInt(ev, "packets")))
	case "sniffer_error":
		errMsg, _ := ev["error"].(string)
		run.mu.Lock()
		run.status.Error = errMsg
		run.appendLogLocked("[error] " + errMsg)
		run.mu.Unlock()
		if errMsg != "" {
			run.signalReady(errors.New(errMsg))
		}
	default:
		run.appendLog(line)
	}
}

func (m *Manager) stopSnifferRun(run *snifferRun, graceful time.Duration) SnifferStatus {
	if run == nil {
		return SnifferStatus{}
	}
	run.mu.Lock()
	cmd := run.cmd
	stopFile := run.stopFile
	run.stopRequested = true
	running := run.status.Running
	run.mu.Unlock()
	if running {
		if stopFile != "" {
			_ = os.WriteFile(stopFile, []byte("stop\n"), 0o644)
		}
		if cmd != nil {
			sysop.InterruptProcess(cmd)
		}
		select {
		case <-run.done:
		case <-time.After(graceful):
			if cmd != nil {
				sysop.KillProcess(cmd)
			}
			select {
			case <-run.done:
			case <-time.After(2 * time.Second):
			}
		}
	}
	return run.snapshot()
}

// StopSniffer stops any running OTA sniffer capture and returns final state.
func (m *Manager) StopSniffer() SnifferStatus {
	m.snifferMu.Lock()
	run := m.sniffer
	m.snifferMu.Unlock()
	if run == nil {
		return SnifferStatus{}
	}
	return m.stopSnifferRun(run, 5*time.Second)
}

func (m *Manager) saveOTACaptureMeta(meta OTACaptureSummary) {
	if m.cfg.CapturesDir == "" || !otaCaptureIDRe.MatchString(meta.ID) {
		return
	}
	path := filepath.Join(m.cfg.CapturesDir, meta.ID+".meta.json")
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err == nil {
		_ = os.Rename(tmp, path)
	}
}

// ListOTACaptures lists saved ota-*.pcap captures sorted newest first.
func (m *Manager) ListOTACaptures() ([]OTACaptureSummary, error) {
	out := []OTACaptureSummary{}
	entries, err := os.ReadDir(m.cfg.CapturesDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return out, nil
		}
		return nil, err
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".pcap") {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ".pcap")
		if !otaCaptureIDRe.MatchString(id) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		summary := OTACaptureSummary{
			ID:        id,
			Filename:  entry.Name(),
			Bytes:     info.Size(),
			CreatedAt: info.ModTime().UTC(),
		}
		metaPath := filepath.Join(m.cfg.CapturesDir, id+".meta.json")
		if data, err := os.ReadFile(metaPath); err == nil {
			var meta OTACaptureSummary
			if json.Unmarshal(data, &meta) == nil {
				meta.ID = id
				meta.Filename = entry.Name()
				meta.Bytes = info.Size()
				if meta.CreatedAt.IsZero() {
					meta.CreatedAt = info.ModTime().UTC()
				}
				summary = meta
			}
		}
		out = append(out, summary)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out, nil
}

// OTACaptureFilePath validates capture ID and returns the full .pcap path.
func (m *Manager) OTACaptureFilePath(id string) (string, error) {
	id = strings.TrimSpace(id)
	if !otaCaptureIDRe.MatchString(id) {
		return "", invalid("capture_id", "invalid OTA capture ID")
	}
	path := filepath.Join(m.cfg.CapturesDir, id+".pcap")
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", os.ErrNotExist
		}
		return "", err
	}
	return path, nil
}

// DeleteOTACapture removes a saved OTA capture and its metadata sidecar.
func (m *Manager) DeleteOTACapture(id string) error {
	id = strings.TrimSpace(id)
	if !otaCaptureIDRe.MatchString(id) {
		return invalid("capture_id", "invalid OTA capture ID")
	}
	st := m.SnifferStatus()
	if st.Running && st.CaptureID == id {
		return &ConflictError{Message: "cannot delete capture while sniffer is actively writing to it"}
	}
	pcapPath := filepath.Join(m.cfg.CapturesDir, id+".pcap")
	if err := os.Remove(pcapPath); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(m.cfg.CapturesDir, id+".meta.json"))
	return nil
}
