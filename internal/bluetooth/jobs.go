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
	"strconv"
	"strings"
	"time"

	"github.com/addxemmm/bluetooth-test-tool/internal/job"
	"github.com/addxemmm/bluetooth-test-tool/internal/sysop"
)

func formatFloat(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func planFromRequest(v any, extra map[string]any) map[string]any {
	plan := map[string]any{}
	data, err := json.Marshal(v)
	if err == nil {
		_ = json.Unmarshal(data, &plan)
	}
	for k, val := range extra {
		plan[k] = val
	}
	return plan
}

func (m *Manager) validateAdapter(ctx context.Context, id string) (Adapter, error) {
	list, err := m.Adapters(ctx)
	if err != nil {
		return Adapter{}, err
	}
	for _, a := range list.Adapters {
		if a.ID == id {
			return a, nil
		}
	}
	return Adapter{}, invalid("adapter", "adapter %s was not found (available: %s)", id, adapterIDs(list.Adapters))
}

type jobRunFunc func(ctx context.Context, j *job.Job, p *runPaths, plan map[string]any) (map[string]any, error)

// beginJob creates the evidence directory and lease, then starts the job.
func (m *Manager) beginJob(ctx context.Context, kind, title, adapter string, req any, extra map[string]any,
	spec job.Spec, command string, run jobRunFunc) (job.Snapshot, error) {
	plan := planFromRequest(req, extra)
	now := time.Now().UTC()
	p, err := m.newRunPaths(kind, plan, now)
	if err != nil {
		return job.Snapshot{}, err
	}
	command = strings.ReplaceAll(command, "<run>", p.ID)
	leaseID := newLeaseID()
	if err := m.AcquireLease(adapter, leaseID, kind, title); err != nil {
		_ = os.RemoveAll(p.Dir)
		return job.Snapshot{}, err
	}
	j, err := m.jobs.StartE(context.Background(), kind, title, command, spec, func(jctx context.Context, j *job.Job) (map[string]any, error) {
		defer m.ReleaseLease(adapter, "")
		return run(jctx, j, p, plan)
	})
	if err != nil {
		m.ReleaseLease(adapter, leaseID)
		_ = os.RemoveAll(p.Dir)
		return job.Snapshot{}, err
	}
	m.UpdateLeaseJob(adapter, leaseID, j.ID())
	return j.Snapshot(), nil
}

func (m *Manager) actualStopFile(runID string) string {
	return filepath.Join(m.cfg.RunDir, runID+".stop")
}

// ---- BR/EDR workloads ---------------------------------------------------

func (m *Manager) validateBRAdapter(ctx context.Context, id string) (Adapter, error) {
	ad, err := m.validateAdapter(ctx, id)
	if err != nil {
		return Adapter{}, err
	}
	if !ad.SupportsBREDR {
		return Adapter{}, invalid("adapter", "adapter %s (%s) does not support BR/EDR; choose a dual-mode or BR/EDR adapter", ad.ID, ad.TransportMode)
	}
	if ad.Address == "" {
		return Adapter{}, invalid("adapter", "adapter %s has no local Bluetooth address", ad.ID)
	}
	return ad, nil
}

// StartBRSDP starts a bounded SDP ServiceSearch workload job.
func (m *Manager) StartBRSDP(ctx context.Context, req BrSDPRequest) (job.Snapshot, error) {
	if err := req.Normalize(m.DefaultAdapterFor(ctx, "bredr")); err != nil {
		return job.Snapshot{}, err
	}
	ad, err := m.validateBRAdapter(ctx, req.Adapter)
	if err != nil {
		return job.Snapshot{}, err
	}
	title := Cases["br-sdp"].TitleZH
	timeout := time.Duration(req.Duration*float64(time.Second)) + 45*time.Second
	extra := map[string]any{
		"adapter_address": ad.Address,
		"capture":         m.cfg.EnableCapture,
		"limits":          Cases["br-sdp"].Limits,
	}
	buildArgs := func(p *runPaths) []string {
		return []string{
			"br-sdp", "--adapter", req.Adapter, "--local", ad.Address, "--target", req.Target,
			"--rate", formatFloat(req.Rate), "--duration", formatFloat(req.Duration),
			"--max-ops", strconv.Itoa(req.MaxOps), "--uuid16", fmt.Sprintf("0x%04x", req.UUID16),
			"--stop-file", m.actualStopFile(p.ID), "--parent-pid", strconv.Itoa(os.Getpid()),
		}
	}
	display := sysop.FormatCommand(m.cfg.HelperPython, append([]string{"-u", m.cfg.HelperPath}, buildArgs(&runPaths{ID: "<run>"})...)...)
	display = strings.ReplaceAll(display, m.actualStopFile("<run>"), m.cfg.RunDir+"/<run>.stop")
	return m.beginJob(ctx, "br-sdp", title, req.Adapter, req, extra, job.Spec{Timeout: timeout}, display,
		func(jctx context.Context, j *job.Job, p *runPaths, plan map[string]any) (map[string]any, error) {
			return m.runStandardWorkload(jctx, j, p, "br-sdp", title, req.Target, req.Adapter, buildArgs(p), plan)
		})
}

// StartBRChannel starts a bounded L2CAP channel lifecycle job.
func (m *Manager) StartBRChannel(ctx context.Context, req BrChannelRequest) (job.Snapshot, error) {
	if err := req.Normalize(m.DefaultAdapterFor(ctx, "bredr")); err != nil {
		return job.Snapshot{}, err
	}
	ad, err := m.validateBRAdapter(ctx, req.Adapter)
	if err != nil {
		return job.Snapshot{}, err
	}
	title := Cases["br-channel"].TitleZH
	// Each cycle may need up to the helper's BR connect timeout (8s) before
	// holding and disconnecting the channel.
	timeout := time.Duration(float64(req.Cycles)*(8+req.Hold+req.Gap)+45) * time.Second
	extra := map[string]any{
		"adapter_address": ad.Address,
		"capture":         m.cfg.EnableCapture,
		"limits":          Cases["br-channel"].Limits,
	}
	buildArgs := func(p *runPaths) []string {
		return []string{
			"br-channel", "--adapter", req.Adapter, "--local", ad.Address, "--target", req.Target,
			"--cycles", strconv.Itoa(req.Cycles), "--hold", formatFloat(req.Hold), "--gap", formatFloat(req.Gap),
			"--stop-file", m.actualStopFile(p.ID), "--parent-pid", strconv.Itoa(os.Getpid()),
		}
	}
	display := sysop.FormatCommand(m.cfg.HelperPython, append([]string{"-u", m.cfg.HelperPath}, buildArgs(&runPaths{ID: "<run>"})...)...)
	return m.beginJob(ctx, "br-channel", title, req.Adapter, req, extra, job.Spec{Timeout: timeout}, display,
		func(jctx context.Context, j *job.Job, p *runPaths, plan map[string]any) (map[string]any, error) {
			return m.runStandardWorkload(jctx, j, p, "br-channel", title, req.Target, req.Adapter, buildArgs(p), plan)
		})
}

// StartL2Ping starts a bounded l2ping job.
func (m *Manager) StartL2Ping(ctx context.Context, req L2PingRequest) (job.Snapshot, error) {
	if err := req.Normalize(m.DefaultAdapterFor(ctx, "bredr")); err != nil {
		return job.Snapshot{}, err
	}
	if _, err := m.validateBRAdapter(ctx, req.Adapter); err != nil {
		return job.Snapshot{}, err
	}
	delaySec := 0
	if !req.Flood && req.DelayMs != nil && *req.DelayMs > 0 {
		delaySec = (*req.DelayMs + 999) / 1000
	}
	timeoutSec := (req.TimeoutMs + 999) / 1000
	if timeoutSec < 1 {
		timeoutSec = 1
	}
	args := []string{"-i", req.Adapter, "-s", strconv.Itoa(req.Size), "-c", strconv.Itoa(req.Count), "-t", strconv.Itoa(timeoutSec)}
	if req.Flood {
		args = append(args, "-f")
	} else {
		args = append(args, "-d", strconv.Itoa(delaySec))
	}
	if req.Verify {
		args = append(args, "-v")
	}
	args = append(args, req.Target)
	title := Cases["l2ping"].TitleZH
	wall := time.Duration(req.Count)*time.Duration(delaySec+timeoutSec)*time.Second + 30*time.Second
	if wall > 15*time.Minute {
		wall = 15 * time.Minute
	}
	extra := map[string]any{
		"capture":          m.cfg.EnableCapture,
		"limits":           Cases["l2ping"].Limits,
		"l2ping_delay_s":   delaySec,
		"l2ping_timeout_s": timeoutSec,
		"l2ping_args":      args,
	}
	display := sysop.FormatCommand("l2ping", args...)
	return m.beginJob(ctx, "l2ping", title, req.Adapter, req, extra, job.Spec{Timeout: wall}, display,
		func(jctx context.Context, j *job.Job, p *runPaths, plan map[string]any) (map[string]any, error) {
			return m.runL2Ping(jctx, j, p, req, args, title, plan)
		})
}

// ---- BLE workloads ------------------------------------------------------

func (m *Manager) validateBLEAdapter(ctx context.Context, adapter string) (Adapter, error) {
	ad, err := m.validateAdapter(ctx, adapter)
	if err != nil {
		return Adapter{}, err
	}
	if !ad.SupportsLE {
		return Adapter{}, invalid("adapter", "adapter %s (%s) does not support BLE; choose a dual-mode or BLE adapter", ad.ID, ad.TransportMode)
	}
	if !ad.Powered {
		return Adapter{}, invalid("adapter", "adapter %s is not powered; power it on before running BLE tests", adapter)
	}
	return ad, nil
}

// StartBLERead starts a bounded GATT characteristic read workload.
func (m *Manager) StartBLERead(ctx context.Context, req BLEReadRequest) (job.Snapshot, error) {
	if err := req.Normalize(m.DefaultAdapterFor(ctx, "le")); err != nil {
		return job.Snapshot{}, err
	}
	if _, err := m.validateBLEAdapter(ctx, req.Adapter); err != nil {
		return job.Snapshot{}, err
	}
	title := Cases["ble-read"].TitleZH
	wall := time.Duration(req.Duration*float64(time.Second)) + 70*time.Second
	extra := map[string]any{"capture": m.cfg.EnableCapture, "limits": Cases["ble-read"].Limits}
	buildArgs := func(p *runPaths) []string {
		return []string{
			"ble-read", "--adapter", req.Adapter, "--target", req.Target,
			"--characteristic", req.Characteristic,
			"--rate", formatFloat(req.Rate), "--duration", formatFloat(req.Duration),
			"--max-ops", strconv.Itoa(req.MaxOps), "--stop-file", m.actualStopFile(p.ID),
			"--parent-pid", strconv.Itoa(os.Getpid()),
		}
	}
	display := sysop.FormatCommand(m.cfg.HelperPython, append([]string{"-u", m.cfg.HelperPath}, buildArgs(&runPaths{ID: "<run>"})...)...)
	return m.beginJob(ctx, "ble-read", title, req.Adapter, req, extra, job.Spec{Timeout: wall}, display,
		func(jctx context.Context, j *job.Job, p *runPaths, plan map[string]any) (map[string]any, error) {
			return m.runStandardWorkload(jctx, j, p, "ble-read", title, req.Target, req.Adapter, buildArgs(p), plan)
		})
}

// StartBLECycle starts a bounded LE connect/hold/disconnect cycle job.
func (m *Manager) StartBLECycle(ctx context.Context, req BLECycleRequest) (job.Snapshot, error) {
	if err := req.Normalize(m.DefaultAdapterFor(ctx, "le")); err != nil {
		return job.Snapshot{}, err
	}
	if _, err := m.validateBLEAdapter(ctx, req.Adapter); err != nil {
		return job.Snapshot{}, err
	}
	title := Cases["ble-cycle"].TitleZH
	wall := time.Duration(float64(req.Cycles)*(10+10+req.Hold+5+req.Gap)+45) * time.Second
	extra := map[string]any{"capture": m.cfg.EnableCapture, "limits": Cases["ble-cycle"].Limits}
	buildArgs := func(p *runPaths) []string {
		return []string{
			"ble-cycle", "--adapter", req.Adapter, "--target", req.Target,
			"--cycles", strconv.Itoa(req.Cycles), "--hold", formatFloat(req.Hold), "--gap", formatFloat(req.Gap),
			"--stop-file", m.actualStopFile(p.ID), "--parent-pid", strconv.Itoa(os.Getpid()),
		}
	}
	display := sysop.FormatCommand(m.cfg.HelperPython, append([]string{"-u", m.cfg.HelperPath}, buildArgs(&runPaths{ID: "<run>"})...)...)
	return m.beginJob(ctx, "ble-cycle", title, req.Adapter, req, extra, job.Spec{Timeout: wall}, display,
		func(jctx context.Context, j *job.Job, p *runPaths, plan map[string]any) (map[string]any, error) {
			return m.runStandardWorkload(jctx, j, p, "ble-cycle", title, req.Target, req.Adapter, buildArgs(p), plan)
		})
}

// StartBLEWriteCommand starts the fixed-fixture write-command workload.
func (m *Manager) StartBLEWriteCommand(ctx context.Context, req BLEWriteCommandRequest) (job.Snapshot, error) {
	if err := req.Normalize(m.DefaultAdapterFor(ctx, "le")); err != nil {
		return job.Snapshot{}, err
	}
	if _, err := m.validateBLEAdapter(ctx, req.Adapter); err != nil {
		return job.Snapshot{}, err
	}
	title := Cases["ble-write-command"].TitleZH
	wall := time.Duration(req.Duration+*req.Baseline+*req.Recovery+75) * time.Second
	extra := map[string]any{
		"capture":                m.cfg.EnableCapture,
		"limits":                 Cases["ble-write-command"].Limits,
		"fixture_service":        "9fbb0001-6284-4e2e-9c8e-3b7a2d546f10",
		"fixture_characteristic": "9fbb0002-6284-4e2e-9c8e-3b7a2d546f10",
	}
	buildArgs := func(p *runPaths) []string {
		return []string{
			"ble-write-command", "--adapter", req.Adapter, "--target", req.Target,
			"--rate", formatFloat(req.Rate), "--duration", formatFloat(req.Duration),
			"--max-ops", strconv.Itoa(req.MaxOps), "--baseline", formatFloat(*req.Baseline),
			"--recovery", formatFloat(*req.Recovery), "--stop-file", m.actualStopFile(p.ID),
			"--parent-pid", strconv.Itoa(os.Getpid()),
		}
	}
	display := sysop.FormatCommand(m.cfg.HelperPython, append([]string{"-u", m.cfg.HelperPath}, buildArgs(&runPaths{ID: "<run>"})...)...)
	return m.beginJob(ctx, "ble-write-command", title, req.Adapter, req, extra, job.Spec{Timeout: wall}, display,
		func(jctx context.Context, j *job.Job, p *runPaths, plan map[string]any) (map[string]any, error) {
			return m.runStandardWorkload(jctx, j, p, "ble-write-command", title, req.Target, req.Adapter, buildArgs(p), plan)
		})
}

// StartBLEWrite starts a generic bounded GATT write job.
func (m *Manager) StartBLEWrite(ctx context.Context, req BLEWriteRequest) (job.Snapshot, error) {
	if err := req.Normalize(m.DefaultAdapterFor(ctx, "le")); err != nil {
		return job.Snapshot{}, err
	}
	if _, err := m.validateBLEAdapter(ctx, req.Adapter); err != nil {
		return job.Snapshot{}, err
	}
	title := Cases["ble-write"].TitleZH
	wall := time.Duration(req.Duration*float64(time.Second)) + 70*time.Second
	extra := map[string]any{
		"capture":       m.cfg.EnableCapture,
		"limits":        Cases["ble-write"].Limits,
		"payload_bytes": len(req.PayloadHex) / 2,
	}
	buildArgs := func(p *runPaths) []string {
		return []string{
			"ble-write", "--adapter", req.Adapter, "--target", req.Target,
			"--characteristic", req.Characteristic, "--payload-hex", req.PayloadHex,
			"--mode", req.Mode, "--rate", formatFloat(req.Rate), "--duration", formatFloat(req.Duration),
			"--max-ops", strconv.Itoa(req.MaxOps), "--confirm", "--stop-file", m.actualStopFile(p.ID),
			"--parent-pid", strconv.Itoa(os.Getpid()),
		}
	}
	display := sysop.FormatCommand(m.cfg.HelperPython, append([]string{"-u", m.cfg.HelperPath}, buildArgs(&runPaths{ID: "<run>"})...)...)
	return m.beginJob(ctx, "ble-write", title, req.Adapter, req, extra, job.Spec{Timeout: wall}, display,
		func(jctx context.Context, j *job.Job, p *runPaths, plan map[string]any) (map[string]any, error) {
			return m.runStandardWorkload(jctx, j, p, "ble-write", title, req.Target, req.Adapter, buildArgs(p), plan)
		})
}

// StartGATTAudit starts a read-only GATT enumeration/audit job.
func (m *Manager) StartGATTAudit(ctx context.Context, req GATTAuditRequest) (job.Snapshot, error) {
	if err := req.Normalize(m.DefaultAdapterFor(ctx, "le")); err != nil {
		return job.Snapshot{}, err
	}
	if _, err := m.validateBLEAdapter(ctx, req.Adapter); err != nil {
		return job.Snapshot{}, err
	}
	title := Cases["gatt-audit"].TitleZH
	wall := 75 * time.Second
	if need := time.Duration(35+req.MaxReads) * time.Second; need > wall {
		wall = need
	}
	extra := map[string]any{"capture": m.cfg.EnableCapture, "limits": Cases["gatt-audit"].Limits}
	display := sysop.FormatCommand(m.cfg.HelperPython, "-u", m.cfg.HelperPath, "gatt-inspect", "--adapter", req.Adapter,
		"--address", req.Target, "--audit", "--max-reads", strconv.Itoa(req.MaxReads))
	return m.beginJob(ctx, "gatt-audit", title, req.Adapter, req, extra, job.Spec{Timeout: wall}, display,
		func(jctx context.Context, j *job.Job, p *runPaths, plan map[string]any) (map[string]any, error) {
			return m.runGATTAudit(jctx, j, p, req, title, plan)
		})
}

// ---- Execution ----------------------------------------------------------

func (m *Manager) newResult(p *runPaths, caseID, title, target, adapter string) *TestResult {
	now := time.Now().UTC()
	return &TestResult{
		RunID: p.ID, Case: caseID, Kind: caseID, Title: title, Target: target, Adapter: adapter,
		StartedAt: now, FinishedAt: now, Metrics: map[string]any{}, Findings: []Finding{},
		Interpretation: []string{}, Version: m.version,
	}
}

func (m *Manager) jobResultMap(p *runPaths, res *TestResult, files []RunFile) map[string]any {
	out := map[string]any{
		"run_id": p.ID, "status": res.Status, "case": res.Case, "kind": res.Kind, "title": res.Title,
		"target": res.Target, "adapter": res.Adapter, "metrics": res.Metrics, "findings": res.Findings,
		"capture": res.Capture, "capture_summary": res.CaptureSummary,
		"report_url":   fmt.Sprintf("/api/v1/runs/%s/report", p.ID),
		"evidence_dir": p.ID,
	}
	if len(files) > 0 {
		out["files"] = files
	}
	if len(res.Plan) > 0 {
		out["plan"] = res.Plan
	}
	if len(res.Data) > 0 {
		for k, v := range res.Data {
			out[k] = v
		}
	}
	return out
}

func (m *Manager) failAndSeal(p *runPaths, res *TestResult, plan map[string]any, err error) (map[string]any, error) {
	res.Status = "failed"
	if res.Plan == nil {
		res.Plan = plan
	}
	if err != nil {
		res.Error = err.Error()
	}
	res.FinishedAt = time.Now().UTC()
	res.DurationMs = res.FinishedAt.Sub(res.StartedAt).Milliseconds()
	files, sealErr := m.sealRun(p, res, plan)
	if sealErr != nil {
		return nil, errors.Join(err, fmt.Errorf("seal evidence: %w", sealErr))
	}
	return m.jobResultMap(p, res, files), err
}

func (m *Manager) runStandardWorkload(ctx context.Context, j *job.Job, p *runPaths, caseID, title, target, adapter string, helperArgs []string, plan map[string]any) (map[string]any, error) {
	res := m.newResult(p, caseID, title, target, adapter)
	res.Plan = plan
	stopFile := m.actualStopFile(p.ID)
	_ = os.Remove(stopFile)
	defer os.Remove(stopFile)

	var capProc *hciCapture
	var capSkipNote string
	if m.cfg.EnableCapture {
		c, err := m.startHCICapture(adapter, p.Capture)
		if err != nil {
			capSkipNote = fmt.Sprintf("HCI 抓包未启用或不可用（%v），本次任务已降级为无抓包模式继续执行。", err)
			j.Logf("[capture] %s", capSkipNote)
		} else {
			capProc = c
		}
	}

	outcome, helperErr := m.runHelperWorkload(ctx, j, p, helperArgs, stopFile)
	j.Logf("workload finished: exit=%d status=%s", outcomeExit(outcome), outcomeStatus(outcome))
	if outcome != nil {
		j.SetExitCode(outcome.ExitCode)
	} else {
		j.SetExitCode(1)
	}

	var capErr error
	var capRes *HCIResult
	var capWarn string
	if capProc != nil {
		if err := capProc.stop(); err != nil {
			capErr = err
		} else {
			capRes, capWarn = analyzeCapture(p.Capture)
		}
	}

	res.FinishedAt = time.Now().UTC()
	res.DurationMs = res.FinishedAt.Sub(res.StartedAt).Milliseconds()
	if outcome == nil {
		res.Metrics = metricsForCase(caseID, nil, plan)
		res.Findings = findingsForCase(caseID, "failed", res.Metrics)
		res.Interpretation = interpretationsFor(caseID, "failed", plan)
		if helperErr == nil {
			helperErr = errors.New("workload produced no outcome")
		}
		return m.failAndSeal(p, res, plan, helperErr)
	}

	status := outcome.Status
	var runErr error
	switch {
	case ctx.Err() != nil:
		runErr = ctx.Err()
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			status = "timeout"
		} else {
			status = "interrupted"
		}
	case status == "needs_continuation" || outcome.ExitCode == 2:
		status = "needs_continuation"
		runErr = nil
	case outcome.ExitCode != 0 || status == "error_stop" || status == "failed" || status == "interrupted":
		status = "failed"
		msg := firstNonEmptyString(outcome.Error, fmt.Sprintf("helper exited with status %d", outcome.ExitCode))
		runErr = errors.New(msg)
	}
	if capErr != nil && runErr == nil {
		status = "failed"
		runErr = fmt.Errorf("HCI capture failed: %w", capErr)
	}
	if helperErr != nil && runErr == nil {
		status = "failed"
		runErr = helperErr
	}

	res.Status = status
	res.Metrics = metricsForCase(caseID, outcome.Events, plan)
	res.Findings = findingsForCase(caseID, status, res.Metrics)
	res.Interpretation = interpretationsFor(caseID, status, plan)
	if capRes != nil {
		res.Capture = runCaptureName
		res.CaptureSummary = capRes
	}
	if capSkipNote != "" {
		res.Interpretation = append(res.Interpretation, capSkipNote)
	}
	if capWarn != "" {
		res.Interpretation = append(res.Interpretation, "HCI 抓包分析未完成: "+capWarn)
	}
	if outcome.Error != "" && runErr != nil {
		res.Error = outcome.Error
	}
	if runErr != nil && res.Error == "" {
		res.Error = runErr.Error()
	}
	if capErr != nil && res.Error == "" {
		res.Error = capErr.Error()
	}
	if outcome.Error != "" && runErr == nil && status == "needs_continuation" {
		res.Interpretation = append(res.Interpretation, "worker_end: "+outcome.Error)
	}

	files, sealErr := m.sealRun(p, res, plan)
	if sealErr != nil {
		j.Logf("evidence sealing failed: %v", sealErr)
		if runErr == nil {
			runErr = sealErr
			res.Status = "failed"
			res.Error = sealErr.Error()
		}
	} else {
		j.Logf("[evidence] run_id=%s files=%d", p.ID, len(files))
	}
	if fm, ok := res.Metrics["elapsed_s"]; ok {
		j.Logf("[summary] status=%s elapsed_s=%v", res.Status, fm)
	} else {
		j.Logf("[summary] status=%s", res.Status)
	}
	return m.jobResultMap(p, res, files), runErr
}

func outcomeExit(o *workloadOutcome) int {
	if o == nil {
		return -1
	}
	return o.ExitCode
}

func outcomeStatus(o *workloadOutcome) string {
	if o == nil {
		return ""
	}
	return o.Status
}

// ---- l2ping -------------------------------------------------------------

var l2pingReplyRe = regexp.MustCompile(`(?i)bytes from\s+([0-9a-f:]+).*?\btime[= ]+([0-9.]+)\s*ms`)

func (m *Manager) runL2Ping(ctx context.Context, j *job.Job, p *runPaths, req L2PingRequest, args []string, title string, plan map[string]any) (map[string]any, error) {
	res := m.newResult(p, "l2ping", title, req.Target, req.Adapter)
	res.Plan = plan
	var capProc *hciCapture
	var capSkipNote string
	if m.cfg.EnableCapture {
		c, err := m.startHCICapture(req.Adapter, p.Capture)
		if err != nil {
			capSkipNote = fmt.Sprintf("HCI 抓包未启用或不可用（%v），本次任务已降级为无抓包模式继续执行。", err)
			j.Logf("[capture] %s", capSkipNote)
		} else {
			capProc = c
		}
	}
	if _, err := m.runner.LookPath("l2ping"); err != nil {
		if capProc != nil {
			_ = capProc.stop()
		}
		return m.failAndSeal(p, res, plan, &UnsupportedError{Message: "l2ping is not installed in this environment"})
	}

	workerFile, _ := os.OpenFile(p.WorkerLog, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if workerFile != nil {
		defer workerFile.Close()
	}
	eventsFile, _ := os.OpenFile(p.Events, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if eventsFile != nil {
		defer eventsFile.Close()
	}
	writeEvent := func(ev map[string]any) {
		if eventsFile == nil {
			return
		}
		ev["utc"] = time.Now().UTC().Format(time.RFC3339Nano)
		ev["monotonic_ns"] = time.Now().UnixNano()
		data, err := json.Marshal(ev)
		if err == nil {
			_, _ = eventsFile.Write(append(data, '\n'))
		}
	}
	writeEvent(map[string]any{"event": "l2ping_start", "adapter": req.Adapter, "target": req.Target, "count": req.Count, "size": req.Size})

	cmd := sysop.NewManagedCommand("l2ping", args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		if capProc != nil {
			_ = capProc.stop()
		}
		return m.failAndSeal(p, res, plan, err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		if capProc != nil {
			_ = capProc.stop()
		}
		return m.failAndSeal(p, res, plan, err)
	}
	j.Logf("$ %s", sysop.FormatCommand("l2ping", args...))
	if err := cmd.Start(); err != nil {
		if capProc != nil {
			_ = capProc.stop()
		}
		return m.failAndSeal(p, res, plan, err)
	}

	var rtts []float64
	var stdoutLines, stderrLines []string
	replyCh := make(chan struct {
		line string
		rtt  float64
		ok   bool
	}, 1024)
	scanDone := make(chan struct{}, 2)
	go func() {
		defer func() { scanDone <- struct{}{} }()
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			line := strings.TrimRight(sc.Text(), "\r")
			if line == "" {
				continue
			}
			stdoutLines = append(stdoutLines, line)
			if workerFile != nil {
				_, _ = workerFile.WriteString(line + "\n")
			}
			j.Logf("%s", line)
			m := l2pingReplyRe.FindStringSubmatch(line)
			if len(m) == 3 {
				rtt, perr := strconv.ParseFloat(m[2], 64)
				replyCh <- struct {
					line string
					rtt  float64
					ok   bool
				}{line, rtt, perr == nil}
			}
		}
	}()
	go func() {
		defer func() { scanDone <- struct{}{} }()
		sc := bufio.NewScanner(stderr)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			line := strings.TrimRight(sc.Text(), "\r")
			if line == "" {
				continue
			}
			stderrLines = append(stderrLines, line)
			if workerFile != nil {
				_, _ = workerFile.WriteString("[stderr] " + line + "\n")
			}
			j.Logf("[stderr] %s", line)
		}
	}()

	stopCancel := make(chan struct{})
	cancelDone := make(chan struct{})
	go func() {
		defer close(cancelDone)
		select {
		case <-ctx.Done():
			sysop.InterruptProcess(cmd)
			select {
			case <-stopCancel:
			case <-time.After(2 * time.Second):
				sysop.KillProcess(cmd)
			}
		case <-stopCancel:
		}
	}()
	// Drain stdout/stderr pipes BEFORE calling cmd.Wait().
	<-scanDone
	<-scanDone
	close(stopCancel)
	waitErr := cmd.Wait()
	<-cancelDone
	close(replyCh)
	for it := range replyCh {
		if it.ok {
			rtts = append(rtts, it.rtt)
			writeEvent(map[string]any{"event": "l2ping_reply", "time_ms": it.rtt})
		}
	}

	var capErr error
	var capRes *HCIResult
	var capWarn string
	if capProc != nil {
		if err := capProc.stop(); err != nil {
			capErr = err
		} else {
			capRes, capWarn = analyzeCapture(p.Capture)
		}
	}

	exitCode := 0
	if waitErr != nil {
		var ee *exec.ExitError
		if errors.As(waitErr, &ee) {
			exitCode = ee.ExitCode()
		} else {
			exitCode = -1
		}
	}
	j.SetExitCode(exitCode)
	received := len(rtts)
	loss := 0.0
	if req.Count > 0 {
		loss = round2(float64(req.Count-received) / float64(req.Count) * 100)
		if loss < 0 {
			loss = 0
		}
	}
	rttStats := map[string]any{"samples": received}
	if received > 0 {
		min, max, sum := rtts[0], rtts[0], 0.0
		for _, v := range rtts {
			if v < min {
				min = v
			}
			if v > max {
				max = v
			}
			sum += v
		}
		rttStats["min"] = round2(min)
		rttStats["avg"] = round2(sum / float64(received))
		rttStats["max"] = round2(max)
	}
	metrics := map[string]any{
		"count_requested":  req.Count,
		"replies_received": received,
		"loss_pct":         loss,
		"rtt_ms":           rttStats,
		"size_bytes":       req.Size,
		"exit_code":        exitCode,
	}
	res.Metrics = metrics

	status := "completed"
	var runErr error
	switch {
	case ctx.Err() != nil:
		runErr = ctx.Err()
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			status = "timeout"
		} else {
			status = "interrupted"
		}
	case exitCode != 0:
		status = "failed"
		msg := strings.TrimSpace(strings.Join(stderrLines, "; "))
		if msg == "" {
			msg = fmt.Sprintf("l2ping exited with status %d", exitCode)
		}
		runErr = errors.New(truncate(msg, 500))
	}
	if capErr != nil && runErr == nil {
		status = "failed"
		runErr = fmt.Errorf("HCI capture failed: %w", capErr)
	}
	res.Status = status
	res.Findings = l2pingFindings(received, loss, rttStats)
	res.Interpretation = interpretationsFor("l2ping", status, plan)
	if capRes != nil {
		res.Capture = runCaptureName
		res.CaptureSummary = capRes
	}
	if capSkipNote != "" {
		res.Interpretation = append(res.Interpretation, capSkipNote)
	}
	if capWarn != "" {
		res.Interpretation = append(res.Interpretation, "HCI 抓包分析未完成: "+capWarn)
	}
	if runErr != nil {
		res.Error = runErr.Error()
	}
	res.FinishedAt = time.Now().UTC()
	res.DurationMs = res.FinishedAt.Sub(res.StartedAt).Milliseconds()
	writeEvent(map[string]any{"event": "l2ping_summary", "received": received, "loss_pct": loss, "exit_code": exitCode})

	files, sealErr := m.sealRun(p, res, plan)
	if sealErr != nil && runErr == nil {
		runErr = sealErr
		res.Status = "failed"
		res.Error = sealErr.Error()
	}
	if sealErr == nil {
		j.Logf("[evidence] run_id=%s files=%d", p.ID, len(files))
	}
	j.Logf("[summary] status=%s received=%d/%d loss=%.2f%%", res.Status, received, req.Count, loss)
	return m.jobResultMap(p, res, files), runErr
}

func l2pingFindings(received int, loss float64, rttStats map[string]any) []Finding {
	if received > 0 && loss == 0 {
		return []Finding{{
			ID: "L2PING-OK", Severity: "pass",
			Title:       "L2CAP Echo 全部得到响应",
			Detail:      fmt.Sprintf("收到 %d 个回显响应，丢包率 0%%，平均 RTT %v ms。", received, rttStats["avg"]),
			Remediation: "L2CAP Echo 只反映链路回显能力；业务可用性仍需通过目标 Profile 验证。",
		}}
	}
	if received > 0 {
		return []Finding{{
			ID: "L2PING-PARTIAL", Severity: "warn",
			Title:       "L2CAP Echo 部分超时/丢失",
			Detail:      fmt.Sprintf("收到 %d 个响应，按请求数计算丢包率 %.2f%%；目标可能限速或忽略部分回显请求。", received, loss),
			Remediation: "降低发送频率/增大超时复测；结合 HCI 抓包确认请求是否发出及是否有回包。",
		}}
	}
	return []Finding{{
		ID: "L2PING-NO-REPLY", Severity: "warn",
		Title:       "L2CAP Echo 未收到响应",
		Detail:      "请求已发出但未观察到 L2CAP Echo 响应；目标可能离线、不可达、不支持回显或丢弃请求。",
		Remediation: "确认目标可连接且 BR/EDR 页面扫描可达；检查抓包中的请求/响应与错误码。",
	}}
}

// ---- GATT audit job -----------------------------------------------------

func (m *Manager) runGATTAudit(ctx context.Context, j *job.Job, p *runPaths, req GATTAuditRequest, title string, plan map[string]any) (map[string]any, error) {
	res := m.newResult(p, "gatt-audit", title, req.Target, req.Adapter)
	res.Plan = plan
	j.Logf("gatt-audit start: adapter=%s target=%s max_reads=%d", req.Adapter, req.Target, req.MaxReads)
	var capProc *hciCapture
	var capSkipNote string
	if m.cfg.EnableCapture {
		c, err := m.startHCICapture(req.Adapter, p.Capture)
		if err != nil {
			capSkipNote = fmt.Sprintf("HCI 抓包未启用或不可用（%v），本次任务已降级为无抓包模式继续执行。", err)
			j.Logf("[capture] %s", capSkipNote)
		} else {
			capProc = c
		}
	}
	g, name, err := m.inspectGATT(ctx, req.Adapter, req.Target, true, req.MaxReads)
	var capErr error
	var capRes *HCIResult
	var capWarn string
	if capProc != nil {
		if e := capProc.stop(); e != nil {
			capErr = e
		} else {
			capRes, capWarn = analyzeCapture(p.Capture)
		}
	}
	res.FinishedAt = time.Now().UTC()
	res.DurationMs = res.FinishedAt.Sub(res.StartedAt).Milliseconds()
	if capRes != nil {
		res.Capture = runCaptureName
		res.CaptureSummary = capRes
	}
	if capSkipNote != "" {
		res.Interpretation = append(res.Interpretation, capSkipNote)
	}
	if capWarn != "" {
		res.Interpretation = append(res.Interpretation, "HCI 抓包分析未完成: "+capWarn)
	}
	if err != nil {
		j.Logf("gatt-audit failed: %v", err)
		j.SetExitCode(1)
		res.Interpretation = append(interpretationsFor("gatt-audit", "failed", plan), res.Interpretation...)
		return m.failAndSeal(p, res, plan, err)
	}
	if capErr != nil {
		j.Logf("gatt-audit capture failed: %v", capErr)
		j.SetExitCode(1)
		return m.failAndSeal(p, res, plan, fmt.Errorf("HCI capture failed: %w", capErr))
	}
	_ = name
	chars := 0
	readOK := 0
	readErr := 0
	authFailures := 0
	for _, svc := range g.Services {
		chars += len(svc.Characteristics)
	}
	for _, ra := range g.ReadAudit {
		if ra.OK {
			readOK++
		} else {
			readErr++
			low := strings.ToLower(ra.Error)
			if strings.Contains(low, "auth") || strings.Contains(low, "encrypt") || strings.Contains(low, "insufficient") || strings.Contains(low, "not permitted") || strings.Contains(low, "not authorized") {
				authFailures++
			}
		}
	}
	metrics := map[string]any{
		"connected":              true,
		"services":               len(g.Services),
		"characteristics":        chars,
		"readable_checked":       len(g.ReadAudit),
		"readable_access_ok":     readOK,
		"read_errors":            readErr,
		"auth_required_failures": authFailures,
		"max_reads":              req.MaxReads,
	}
	res.Metrics = metrics
	res.Findings = gattFindings(g, true)
	res.Interpretation = append(interpretationsFor("gatt-audit", "completed", plan), res.Interpretation...)
	res.Data = map[string]any{"gatt": g}
	res.Status = "completed"
	files, sealErr := m.sealRun(p, res, plan)
	if sealErr != nil {
		j.Logf("evidence sealing failed: %v", sealErr)
		return m.failAndSeal(p, res, plan, sealErr)
	}
	j.Logf("[audit] services=%d characteristics=%d reads_ok=%d auth_failures=%d", len(g.Services), chars, readOK, authFailures)
	j.Logf("[evidence] run_id=%s files=%d", p.ID, len(files))
	return m.jobResultMap(p, res, files), nil
}
