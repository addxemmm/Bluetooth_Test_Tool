package bluetooth

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/addxemmm/bluetooth-test-tool/internal/sysop"
)

const (
	// FixtureServiceUUID is the fixed test service exposed by the built-in BLE
	// fixture. It matches the workload used by ble-write-command.
	FixtureServiceUUID = "9fbb0001-6284-4e2e-9c8e-3b7a2d546f10"
	// FixtureCharacteristicUUID is the fixture's command/write/readback
	// characteristic.
	FixtureCharacteristicUUID = "9fbb0002-6284-4e2e-9c8e-3b7a2d546f10"
	// FixtureProbeUUID is the fixture's same-link communication probe.
	FixtureProbeUUID = "00002a00-0000-1000-8000-00805f9b34fb"
	// FixtureDefaultName is the default advertising name.
	FixtureDefaultName = "BTFixture"
	// FixturePresetStandard is the built-in preset exposed by the API.
	FixturePresetStandard = "standard"

	fixtureLogLimit     = 96 * 1024
	fixtureReadyTimeout = 15 * time.Second
)

// FixtureRequest configures POST /api/v1/fixture/start.
type FixtureRequest struct {
	Adapter string `json:"adapter"`
	Name    string `json:"name"`
}

// Normalize validates and applies defaults to a fixture request.
func (r *FixtureRequest) Normalize(defaultAdapter string) error {
	adapter, err := NormalizeAdapter(firstNonEmpty(r.Adapter, defaultAdapter))
	if err != nil {
		return invalid("adapter", "%v", err)
	}
	r.Adapter = adapter
	r.Name = strings.TrimSpace(r.Name)
	if r.Name == "" {
		r.Name = FixtureDefaultName
	}
	if len([]byte(r.Name)) > 20 {
		return invalid("name", "must be at most 20 bytes")
	}
	for _, ch := range r.Name {
		if ch < 0x20 || ch > 0x7e {
			return invalid("name", "must contain printable ASCII characters")
		}
	}
	return nil
}

// FixtureStatus is the current state of the built-in BLE fixture. The fixture
// is intentionally in-memory only; it is not persisted across server restarts.
type FixtureStatus struct {
	Running            bool       `json:"running"`
	Preset             string     `json:"preset"`
	Adapter            string     `json:"adapter,omitempty"`
	Address            string     `json:"address,omitempty"`
	Name               string     `json:"name,omitempty"`
	ServiceUUID        string     `json:"service_uuid"`
	CharacteristicUUID string     `json:"characteristic_uuid"`
	ProbeUUID          string     `json:"probe_uuid"`
	StartedAt          *time.Time `json:"started_at,omitempty"`
	StoppedAt          *time.Time `json:"stopped_at,omitempty"`
	Writes             int        `json:"writes"`
	LastSeq            uint32     `json:"last_seq"`
	LastPayloadHex     string     `json:"last_payload_hex,omitempty"`
	LastWriteAt        *time.Time `json:"last_write_at,omitempty"`
	Error              string     `json:"error,omitempty"`
}

func defaultFixtureStatus() FixtureStatus {
	return FixtureStatus{
		Preset:             FixturePresetStandard,
		Name:               FixtureDefaultName,
		ServiceUUID:        FixtureServiceUUID,
		CharacteristicUUID: FixtureCharacteristicUUID,
		ProbeUUID:          FixtureProbeUUID,
	}
}

type fixtureRun struct {
	mu            sync.Mutex
	status        FixtureStatus
	cmd           *exec.Cmd
	done          chan struct{}
	ready         chan error
	readyOnce     sync.Once
	leaseID       string
	logBuf        []byte
	stderrTail    string
	stopRequested bool
}

func (r *fixtureRun) signalReady(err error) {
	r.readyOnce.Do(func() { r.ready <- err })
}

func (r *fixtureRun) appendLogLocked(line string) {
	r.logBuf = append(r.logBuf, []byte(line+"\n")...)
	if len(r.logBuf) > fixtureLogLimit {
		r.logBuf = r.logBuf[len(r.logBuf)-fixtureLogLimit:]
	}
}

func (r *fixtureRun) appendLog(line string) {
	r.mu.Lock()
	r.appendLogLocked(line)
	r.mu.Unlock()
}

func (r *fixtureRun) snapshot() FixtureStatus {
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
	if r.status.LastWriteAt != nil {
		v := *r.status.LastWriteAt
		st.LastWriteAt = &v
	}
	return st
}

func (r *fixtureRun) isRunning() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.status.Running
}

// FixtureStatus returns the current or last fixture state.
func (m *Manager) FixtureStatus() FixtureStatus {
	m.fixtureMu.Lock()
	run := m.fixture
	m.fixtureMu.Unlock()
	if run == nil {
		return defaultFixtureStatus()
	}
	return run.snapshot()
}

// FixtureLog returns the tail of the fixture process log.
func (m *Manager) FixtureLog() string {
	m.fixtureMu.Lock()
	run := m.fixture
	m.fixtureMu.Unlock()
	if run == nil {
		return ""
	}
	run.mu.Lock()
	defer run.mu.Unlock()
	return string(run.logBuf)
}

// StartFixture starts the built-in BLE GATT fixture on an adapter. The adapter
// is leased for the fixture lifetime so scans/tests must use another adapter.
func (m *Manager) StartFixture(ctx context.Context, req FixtureRequest) (FixtureStatus, error) {
	if err := req.Normalize(m.DefaultAdapter()); err != nil {
		return FixtureStatus{}, err
	}
	if err := m.helperAvailable(); err != nil {
		return FixtureStatus{}, &UpstreamError{Message: "Bluetooth helper is not installed", Err: err}
	}

	m.fixtureMu.Lock()
	if m.fixtureStarting || (m.fixture != nil && m.fixture.isRunning()) {
		st := defaultFixtureStatus()
		if m.fixture != nil {
			st = m.fixture.snapshot()
		}
		m.fixtureMu.Unlock()
		msg := "BLE fixture is already running"
		if st.Adapter != "" {
			msg = fmt.Sprintf("BLE fixture is already running on %s (%s)", st.Adapter, st.Address)
		}
		return FixtureStatus{}, &ConflictError{Message: msg}
	}
	m.fixtureStarting = true
	m.fixtureMu.Unlock()
	defer func() {
		m.fixtureMu.Lock()
		m.fixtureStarting = false
		m.fixtureMu.Unlock()
	}()

	ad, err := m.validateAdapter(ctx, req.Adapter)
	if err != nil {
		return FixtureStatus{}, err
	}
	if !ad.SupportsLE || !ad.SupportsPeripheral {
		return FixtureStatus{}, invalid("adapter", "adapter %s (%s) does not support BLE peripheral/advertising required for Fixture mode", ad.ID, ad.TransportMode)
	}

	leaseID := newLeaseID()
	if err := m.AcquireLease(ad.ID, leaseID, "ble-fixture", "BLE 测试 Fixture"); err != nil {
		return FixtureStatus{}, err
	}

	now := time.Now().UTC()
	run := &fixtureRun{
		ready:   make(chan error, 1),
		done:    make(chan struct{}),
		leaseID: leaseID,
		status: FixtureStatus{
			Running:            true,
			Preset:             FixturePresetStandard,
			Adapter:            ad.ID,
			Address:            ad.Address,
			Name:               req.Name,
			ServiceUUID:        FixtureServiceUUID,
			CharacteristicUUID: FixtureCharacteristicUUID,
			ProbeUUID:          FixtureProbeUUID,
			StartedAt:          &now,
		},
	}
	args := []string{"-u", m.cfg.HelperPath, "fixture", "--adapter", req.Adapter, "--name", req.Name, "--parent-pid", strconv.Itoa(os.Getpid())}
	cmd := sysop.NewManagedCommand(m.cfg.HelperPython, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		m.ReleaseLease(ad.ID, leaseID)
		return FixtureStatus{}, &UpstreamError{Message: "failed to create fixture stdout pipe", Err: err}
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		m.ReleaseLease(ad.ID, leaseID)
		return FixtureStatus{}, &UpstreamError{Message: "failed to create fixture stderr pipe", Err: err}
	}
	if err := cmd.Start(); err != nil {
		m.ReleaseLease(ad.ID, leaseID)
		return FixtureStatus{}, &UpstreamError{Message: "failed to start Bluetooth fixture helper", Err: err}
	}
	run.mu.Lock()
	run.cmd = cmd
	run.mu.Unlock()

	m.fixtureMu.Lock()
	m.fixture = run
	m.fixtureMu.Unlock()

	go m.monitorFixture(run, cmd, stdout, stderr)

	timer := time.NewTimer(fixtureReadyTimeout)
	defer timer.Stop()
	var readyErr error
	select {
	case readyErr = <-run.ready:
	case <-timer.C:
		readyErr = fmt.Errorf("timed out after %s waiting for Bluetooth fixture", fixtureReadyTimeout)
	case <-ctx.Done():
		readyErr = ctx.Err()
	}
	if readyErr != nil {
		m.stopFixtureRun(run, 4*time.Second)
		run.signalReady(readyErr)
		msg := readyErr.Error()
		if !errors.Is(readyErr, context.Canceled) && !errors.Is(readyErr, context.DeadlineExceeded) {
			return FixtureStatus{}, &UpstreamError{Message: msg}
		}
		return FixtureStatus{}, readyErr
	}
	return m.FixtureStatus(), nil
}

func (m *Manager) monitorFixture(run *fixtureRun, cmd *exec.Cmd, stdout, stderr interface{ Read([]byte) (int, error) }) {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
		for sc.Scan() {
			raw := strings.TrimRight(sc.Text(), "\r")
			if raw == "" {
				continue
			}
			if ev, ok := parseFixtureEvent(raw); ok {
				m.handleFixtureEvent(run, ev)
			} else {
				run.appendLog(raw)
			}
		}
	}()
	go func() {
		defer wg.Done()
		sc := bufio.NewScanner(stderr)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			line := strings.TrimRight(sc.Text(), "\r")
			if line == "" {
				continue
			}
			run.mu.Lock()
			run.stderrTail = truncate(run.stderrTail+"\n"+line, 4000)
			run.appendLogLocked("[stderr] " + line)
			run.mu.Unlock()
		}
	}()
	wg.Wait()
	waitErr := cmd.Wait()

	run.mu.Lock()
	run.status.Running = false
	if run.status.StoppedAt == nil {
		stopped := time.Now().UTC()
		run.status.StoppedAt = &stopped
	}
	stopRequested := run.stopRequested
	errText := run.status.Error
	stderrTail := strings.TrimSpace(run.stderrTail)
	if waitErr != nil && !stopRequested && errText == "" {
		if stderrTail != "" {
			errText = stderrTail
		} else {
			var exitErr *exec.ExitError
			if errors.As(waitErr, &exitErr) {
				errText = fmt.Sprintf("fixture helper exited with status %d", exitErr.ExitCode())
			} else {
				errText = waitErr.Error()
			}
		}
		run.status.Error = truncate(errText, 600)
	}
	stopped := run.status.StoppedAt
	adapter := run.status.Adapter
	run.mu.Unlock()

	m.ReleaseLease(adapter, run.leaseID)
	if waitErr != nil && !stopRequested {
		run.signalReady(errors.New(firstNonEmptyString(errText, waitErr.Error())))
	} else if errText != "" {
		run.signalReady(errors.New(errText))
	} else {
		run.signalReady(errors.New("fixture helper exited before becoming ready"))
	}
	if stopped != nil {
		run.appendLog(fmt.Sprintf("%s fixture_process_exit exit_error=%v", stopped.Format("15:04:05.000"), waitErr != nil && !stopRequested))
	}
	close(run.done)
}

func parseFixtureEvent(raw string) (map[string]any, bool) {
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var ev map[string]any
	if err := dec.Decode(&ev); err != nil || ev == nil {
		return nil, false
	}
	if eventString(ev, "event") == "" {
		return nil, false
	}
	return ev, true
}

func (m *Manager) handleFixtureEvent(run *fixtureRun, ev map[string]any) {
	event := eventString(ev, "event")
	line := time.Now().UTC().Format("15:04:05.000") + " " + formatHelperEvent(ev)
	switch event {
	case "fixture_ready":
		run.mu.Lock()
		addr := strings.TrimSpace(eventString(ev, "address"))
		if addr != "" && !isZeroAddress(addr) {
			run.status.Address = addr
		}
		if name := strings.TrimSpace(eventString(ev, "name")); name != "" {
			run.status.Name = name
		}
		if svc := eventString(ev, "service_uuid"); svc != "" {
			run.status.ServiceUUID = svc
		}
		if chr := eventString(ev, "characteristic_uuid"); chr != "" {
			run.status.CharacteristicUUID = chr
		}
		if probe := eventString(ev, "probe_uuid"); probe != "" {
			run.status.ProbeUUID = probe
		}
		run.status.Running = true
		run.status.Error = ""
		run.appendLogLocked(line)
		run.mu.Unlock()
		run.signalReady(nil)
	case "fixture_error":
		msg := strings.TrimSpace(eventString(ev, "error"))
		if msg == "" {
			msg = "fixture helper reported an error"
		}
		run.mu.Lock()
		run.status.Error = truncate(msg, 600)
		run.appendLogLocked(line)
		run.mu.Unlock()
		run.signalReady(errors.New(msg))
	case "fixture_write":
		count := eventInt(ev, "count")
		now := time.Now().UTC()
		valueHex := eventString(ev, "value_hex")
		run.mu.Lock()
		if count <= 0 {
			count = run.status.Writes + 1
		}
		run.status.Writes = count
		run.status.LastPayloadHex = valueHex
		run.status.LastWriteAt = &now
		if _, ok := ev["sequence"]; ok {
			if seq := eventInt(ev, "sequence"); seq >= 0 {
				run.status.LastSeq = uint32(seq)
			}
		}
		run.appendLogLocked(line)
		run.mu.Unlock()
	default:
		run.appendLog(line)
	}
}

func (m *Manager) stopFixtureRun(run *fixtureRun, graceful time.Duration) FixtureStatus {
	if run == nil {
		return defaultFixtureStatus()
	}
	run.mu.Lock()
	cmd := run.cmd
	run.stopRequested = true
	running := run.status.Running
	run.mu.Unlock()
	if running && cmd != nil {
		sysop.InterruptProcess(cmd)
		select {
		case <-run.done:
		case <-time.After(graceful):
			sysop.KillProcess(cmd)
			select {
			case <-run.done:
			case <-time.After(2 * time.Second):
			}
		}
	}
	return run.snapshot()
}

// StopFixture stops the running fixture (if any) and returns its final state.
func (m *Manager) StopFixture() FixtureStatus {
	m.fixtureMu.Lock()
	run := m.fixture
	m.fixtureMu.Unlock()
	if run == nil {
		return defaultFixtureStatus()
	}
	return m.stopFixtureRun(run, 4*time.Second)
}

// Close stops the fixture helper and any active OTA sniffer during server shutdown.
func (m *Manager) Close() {
	m.fixtureMu.Lock()
	run := m.fixture
	m.fixtureMu.Unlock()
	if run != nil {
		m.stopFixtureRun(run, 3*time.Second)
	}
	m.snifferMu.Lock()
	srun := m.sniffer
	m.snifferMu.Unlock()
	if srun != nil {
		m.stopSnifferRun(srun, 3*time.Second)
	}
}

func isZeroAddress(addr string) bool {
	switch strings.ToUpper(strings.TrimSpace(addr)) {
	case "", "00:00:00:00:00:00", "FF:FF:FF:FF:FF:FF":
		return true
	default:
		return false
	}
}
