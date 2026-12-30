package bluetooth

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/addxemmm/bluetooth-test-tool/internal/job"
	"github.com/addxemmm/bluetooth-test-tool/internal/sysop"
)

type workloadOutcome struct {
	Status   string
	ExitCode int
	Events   []map[string]any
	Error    string
	Stderr   string
}

// runHelperWorkload executes the Python helper as a streaming workload and
// tees human-readable lines to the job log, raw events to events.jsonl and
// combined stdout/stderr to worker.log.
func (m *Manager) runHelperWorkload(ctx context.Context, j *job.Job, p *runPaths, helperArgs []string, stopFile string) (*workloadOutcome, error) {
	if err := m.helperAvailable(); err != nil {
		return nil, &UpstreamError{Message: "Bluetooth helper is not installed", Err: err}
	}
	if stopFile != "" {
		_ = os.Remove(stopFile)
		defer os.Remove(stopFile)
	}
	workerFile, err := os.OpenFile(p.WorkerLog, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	defer workerFile.Close()
	eventsFile, err := os.OpenFile(p.Events, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	defer eventsFile.Close()

	args := append([]string{"-u", m.cfg.HelperPath}, helperArgs...)
	cmd := sysop.NewManagedCommand(m.cfg.HelperPython, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, &UpstreamError{Message: "failed to start Bluetooth helper", Err: err}
	}

	outcome := &workloadOutcome{}
	var mu sync.Mutex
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
			_, _ = workerFile.WriteString(raw + "\n")
			dec := json.NewDecoder(strings.NewReader(raw))
			dec.UseNumber()
			var ev map[string]any
			if err := dec.Decode(&ev); err == nil && ev != nil && ev["event"] != nil {
				_, _ = eventsFile.WriteString(raw + "\n")
				mu.Lock()
				outcome.Events = append(outcome.Events, ev)
				mu.Unlock()
				j.Logf("%s %s", time.Now().Format("15:04:05.000"), formatHelperEvent(ev))
			} else {
				j.Logf("%s", raw)
			}
		}
		if err := sc.Err(); err != nil {
			j.Logf("[helper stdout error] %v", err)
		}
	}()

	go func() {
		defer wg.Done()
		sc := bufio.NewScanner(stderr)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		var buf strings.Builder
		for sc.Scan() {
			line := strings.TrimRight(sc.Text(), "\r")
			if line == "" {
				continue
			}
			_, _ = workerFile.WriteString("[stderr] " + line + "\n")
			if buf.Len() < 64*1024 {
				buf.WriteString(line)
				buf.WriteByte('\n')
			}
			j.Logf("[stderr] %s", line)
		}
		mu.Lock()
		outcome.Stderr = buf.String()
		mu.Unlock()
	}()

	stopCancel := make(chan struct{})
	cancelDone := make(chan struct{})
	go func() {
		defer close(cancelDone)
		select {
		case <-ctx.Done():
			if stopFile != "" {
				_ = os.WriteFile(stopFile, []byte("stop\n"), 0o600)
			}
			select {
			case <-stopCancel:
			case <-time.After(3 * time.Second):
				sysop.KillProcess(cmd)
			}
		case <-stopCancel:
		}
	}()

	// Wait for stdout/stderr pipes to drain BEFORE cmd.Wait() per os/exec contract.
	wg.Wait()
	close(stopCancel)
	waitErr := cmd.Wait()
	<-cancelDone

	outcome.ExitCode = 0
	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			outcome.ExitCode = exitErr.ExitCode()
		} else {
			outcome.ExitCode = -1
			if outcome.Error == "" {
				outcome.Error = waitErr.Error()
			}
		}
	}
	if end := lastEvent(outcome.Events, "worker_end"); end != nil {
		outcome.Status = eventString(end, "status")
		if msg := firstNonEmptyString(eventString(end, "error"), eventString(end, "detail")); msg != "" && outcome.Error == "" {
			outcome.Error = msg
		}
	}
	if outcome.Status == "" {
		switch outcome.ExitCode {
		case 0:
			outcome.Status = "completed"
		case 2:
			outcome.Status = "needs_continuation"
		case 130:
			outcome.Status = "interrupted"
		default:
			outcome.Status = "error_stop"
		}
	}
	if outcome.Status == "error_stop" && outcome.Error == "" {
		if outcome.Stderr != "" {
			outcome.Error = truncate(strings.TrimSpace(outcome.Stderr), 600)
		} else {
			outcome.Error = fmt.Sprintf("helper exited with status %d", outcome.ExitCode)
		}
	}
	return outcome, nil
}

func formatHelperEvent(ev map[string]any) string {
	name := eventString(ev, "event")
	keys := make([]string, 0, len(ev))
	for k := range ev {
		if k == "event" || k == "utc" || k == "monotonic_ns" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+formatEventValue(ev[k]))
	}
	line := name
	if len(parts) > 0 {
		line += " " + strings.Join(parts, " ")
	}
	return truncate(line, 800)
}

func formatEventValue(v any) string {
	switch t := v.(type) {
	case nil:
		return "null"
	case string:
		if t == "" || strings.ContainsAny(t, " \t\n\r\"") {
			return strconv.Quote(truncate(t, 300))
		}
		return truncate(t, 300)
	case json.Number:
		return t.String()
	case bool:
		return strconv.FormatBool(t)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	default:
		data, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprint(v)
		}
		return truncate(string(data), 300)
	}
}

func firstNonEmptyString(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// ---- Event helpers ------------------------------------------------------

func eventString(ev map[string]any, key string) string {
	if ev == nil {
		return ""
	}
	switch v := ev[key].(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	case bool:
		return strconv.FormatBool(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case nil:
		return ""
	default:
		return fmt.Sprint(v)
	}
}

func eventFloat(ev map[string]any, key string) (float64, bool) {
	if ev == nil {
		return 0, false
	}
	switch v := ev[key].(type) {
	case float64:
		return v, true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(v, 64)
		return f, err == nil
	default:
		return 0, false
	}
}

func eventInt(ev map[string]any, key string) int {
	f, ok := eventFloat(ev, key)
	if !ok {
		return 0
	}
	return int(f)
}

func eventBool(ev map[string]any, key string) (bool, bool) {
	if ev == nil {
		return false, false
	}
	switch v := ev[key].(type) {
	case bool:
		return v, true
	default:
		return false, false
	}
}

func lastEvent(events []map[string]any, name string) map[string]any {
	for i := len(events) - 1; i >= 0; i-- {
		if eventString(events[i], "event") == name {
			return events[i]
		}
	}
	return nil
}

func countEvents(events []map[string]any, name string) int {
	n := 0
	for _, ev := range events {
		if eventString(ev, "event") == name {
			n++
		}
	}
	return n
}

func latencyStats(events []map[string]any, eventName, field string) map[string]any {
	vals := make([]float64, 0)
	for _, ev := range events {
		if eventString(ev, "event") != eventName {
			continue
		}
		if v, ok := eventFloat(ev, field); ok {
			vals = append(vals, v)
		}
	}
	out := map[string]any{"samples": len(vals)}
	if len(vals) == 0 {
		return out
	}
	sort.Float64s(vals)
	sum := 0.0
	for _, v := range vals {
		sum += v
	}
	idx := int(math.Ceil(0.95*float64(len(vals)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(vals) {
		idx = len(vals) - 1
	}
	out["min"] = round2(vals[0])
	out["avg"] = round2(sum / float64(len(vals)))
	out["max"] = round2(vals[len(vals)-1])
	out["p95"] = round2(vals[idx])
	return out
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func planInt(plan map[string]any, key string) int {
	v, ok := plan[key]
	if !ok {
		return 0
	}
	switch t := v.(type) {
	case float64:
		return int(t)
	case int:
		return t
	case json.Number:
		f, _ := t.Float64()
		return int(f)
	}
	return 0
}

// ---- Metrics reduction --------------------------------------------------

func metricsForCase(caseID string, events []map[string]any, plan map[string]any) map[string]any {
	switch caseID {
	case "br-sdp":
		sum := lastEvent(events, "summary")
		attempted := eventInt(sum, "attempted")
		completed := eventInt(sum, "completed")
		if sum == nil {
			attempted = countEvents(events, "sdp_attempt")
			completed = countEvents(events, "sdp_response")
		}
		errResp := 0
		for _, ev := range events {
			if eventString(ev, "event") == "sdp_response" && eventInt(ev, "pdu") == 1 {
				errResp++
			}
		}
		m := map[string]any{
			"attempted": attempted, "completed": completed,
			"error_responses": errResp,
			"latency_ms":      latencyStats(events, "sdp_response", "latency_ms"),
		}
		if sum != nil {
			m["configured_rate"] = numOr(sum["configured_rate"], plan["rate"])
			m["submission_window_s"] = numOr(sum["submission_window_s"], plan["duration"])
			m["elapsed_s"] = round2(mustFloat(sum["elapsed_s"]))
			m["completed_in_window"] = eventInt(sum, "completed_in_window")
		}
		return m
	case "br-channel":
		requested := planInt(plan, "cycles")
		completed := countEvents(events, "channel_connected")
		if requested == 0 {
			requested = countEvents(events, "channel_attempt")
		}
		return map[string]any{
			"cycles_requested": requested,
			"cycles_completed": completed,
			"attempts":         countEvents(events, "channel_attempt"),
		}
	case "ble-read":
		sum := lastEvent(events, "summary")
		attempted := eventInt(sum, "attempted")
		completed := eventInt(sum, "completed")
		if sum == nil {
			attempted = countEvents(events, "att_read_attempt")
			completed = countEvents(events, "att_read_returned")
		}
		m := map[string]any{
			"attempted": attempted, "completed": completed,
			"latency_ms": latencyStats(events, "att_read_returned", "latency_ms"),
		}
		if sum != nil {
			m["configured_rate"] = numOr(sum["configured_rate"], plan["rate"])
			m["elapsed_s"] = round2(mustFloat(sum["elapsed_s"]))
			m["completed_in_window"] = eventInt(sum, "completed_in_window")
		}
		return m
	case "ble-cycle":
		requested := planInt(plan, "cycles")
		completed := countEvents(events, "le_cycle_end")
		if requested == 0 {
			requested = countEvents(events, "le_cycle_start")
		}
		return map[string]any{
			"cycles_requested": requested,
			"cycles_completed": completed,
			"attempts":         countEvents(events, "le_cycle_start"),
		}
	case "ble-write-command":
		sum := lastEvent(events, "write_command_summary")
		probe := lastEvent(events, "communication_probe_summary")
		rb := lastEvent(events, "write_fixture_readback")
		attempted := eventInt(sum, "attempted")
		accepted := eventInt(sum, "api_accepted")
		if sum == nil {
			accepted = countEvents(events, "write_command_accepted")
			attempted = countEvents(events, "write_command_attempt")
		}
		m := map[string]any{
			"attempted":              attempted,
			"api_accepted":           accepted,
			"accepted_payload_bytes": eventInt(sum, "accepted_payload_bytes"),
			"target_received":        "not_verified",
			"target_processed":       "not_verified",
			"baseline_samples":       0,
			"load_slow":              0,
			"load_errors":            0,
			"recovery_samples":       0,
			"recovery_errors":        0,
		}
		if probe != nil {
			m["baseline_samples"] = eventInt(probe, "baseline_samples")
			m["load_slow"] = eventInt(probe, "load_slow")
			m["load_errors"] = eventInt(probe, "load_errors")
			m["recovery_samples"] = eventInt(probe, "recovery_samples")
			m["recovery_errors"] = eventInt(probe, "recovery_errors")
		}
		if rb != nil {
			if v, ok := eventBool(rb, "matches_last_payload"); ok {
				m["readback_match"] = v
			}
		}
		if sum != nil {
			m["configured_rate"] = numOr(sum["configured_rate"], plan["rate"])
			m["elapsed_s"] = round2(mustFloat(sum["elapsed_s"]))
			m["end_reason"] = eventString(sum, "end_reason")
		}
		return m
	case "ble-write":
		sum := lastEvent(events, "summary")
		if sum != nil {
			m := map[string]any{
				"attempted":           eventInt(sum, "attempted"),
				"completed":           eventInt(sum, "completed"),
				"bytes_sent":          eventInt(sum, "bytes_sent"),
				"errors":              eventInt(sum, "errors"),
				"mode":                eventString(sum, "mode"),
				"target_acknowledged": eventString(sum, "target_acknowledged"),
				"latency_ms":          latencyStats(events, "write_result", "latency_ms"),
			}
			return m
		}
		return map[string]any{
			"attempted":  countEvents(events, "write_attempt"),
			"completed":  countEvents(events, "write_result"),
			"latency_ms": latencyStats(events, "write_result", "latency_ms"),
		}
	default:
		return map[string]any{}
	}
}

func mustFloat(v any) float64 {
	switch t := v.(type) {
	case json.Number:
		f, _ := t.Float64()
		return f
	case float64:
		return t
	case int:
		return float64(t)
	case string:
		f, _ := strconv.ParseFloat(t, 64)
		return f
	}
	return 0
}

func numOr(v any, fallback any) any {
	switch t := v.(type) {
	case json.Number:
		if f, err := t.Float64(); err == nil {
			if f == math.Trunc(f) {
				return int64(f)
			}
			return f
		}
	case float64:
		if t == math.Trunc(t) {
			return int64(t)
		}
		return t
	case int:
		return int64(t)
	case nil:
		return fallback
	default:
		return v
	}
	return fallback
}

// ---- Findings & interpretation -----------------------------------------

func metricsInt(m map[string]any, key string) int {
	switch t := m[key].(type) {
	case int:
		return t
	case int64:
		return int(t)
	case float64:
		return int(t)
	}
	return 0
}

func metricsLatencyAvg(m map[string]any, key string) float64 {
	lat, ok := m[key].(map[string]any)
	if !ok {
		return 0
	}
	return mustFloat(lat["avg"])
}

func findingsForCase(caseID, status string, metrics map[string]any) []Finding {
	switch caseID {
	case "br-sdp":
		attempted := metricsInt(metrics, "attempted")
		completed := metricsInt(metrics, "completed")
		errResp := metricsInt(metrics, "error_responses")
		if status == "needs_continuation" {
			return []Finding{{
				ID: "BR-SDP-CONTINUATION", Severity: "info",
				Title:       "SDP 响应对当前解析实现返回 continuation",
				Detail:      fmt.Sprintf("已收到有效 SDP 响应（完成 %d 次）；当前实现只解析首段记录，遇到 continuation 即停止，这是工具实现边界而非目标故障。", completed),
				Remediation: "如需完整枚举目标 SDP 记录，请使用 sdptool/XML 浏览或扩展分页解析。",
			}}
		}
		if attempted > 0 && completed >= attempted && errResp == 0 {
			return []Finding{{
				ID: "BR-SDP-COMPLETED", Severity: "pass",
				Title:       "SDP ServiceSearch 在预算内完成",
				Detail:      fmt.Sprintf("计划 %d 次，完成 %d 次，平均往返 %.2f ms；未收到 SDP ErrorResponse。", attempted, completed, metricsLatencyAvg(metrics, "latency_ms")),
				Remediation: "如需评估可用性影响，请在授权窗口内配合独立业务探针与基线复测。",
				Evidence:    fmt.Sprintf("attempted=%d completed=%d", attempted, completed),
			}}
		}
		return []Finding{{
			ID: "BR-SDP-INCOMPLETE", Severity: "warn",
			Title:       "SDP 负载未完全完成",
			Detail:      fmt.Sprintf("计划/尝试 %d 次，完成 %d 次，SDP ErrorResponse %d 次；请结合日志定位超时或目标拒绝原因。", attempted, completed, errResp),
			Remediation: "确认目标在线、处于可连接状态；降低速率或缩短窗口后复测，并保留失败运行包。",
		}}
	case "br-channel":
		req := metricsInt(metrics, "cycles_requested")
		done := metricsInt(metrics, "cycles_completed")
		if req > 0 && done >= req {
			return []Finding{{
				ID: "BR-CHANNEL-COMPLETED", Severity: "pass",
				Title:       "L2CAP 信道生命周期循环完成",
				Detail:      fmt.Sprintf("完成 %d/%d 轮 SDP PSM 1 建链、保持与本地关闭。", done, req),
				Remediation: "如需观察资源回收，请增加独立业务/内存观测；本用例不直接证明目标内存已回收。",
			}}
		}
		return []Finding{{
			ID: "BR-CHANNEL-INCOMPLETE", Severity: "warn",
			Title:       "L2CAP 信道循环未全部完成",
			Detail:      fmt.Sprintf("完成 %d/%d 轮；可能目标拒绝连接、超时或任务被停止。", done, req),
			Remediation: "检查目标 SDP/PSM 1 可达性与日志，重新运行并保留失败证据。",
		}}
	case "ble-read":
		attempted := metricsInt(metrics, "attempted")
		completed := metricsInt(metrics, "completed")
		if completed > 0 && (attempted == 0 || completed >= attempted) {
			return []Finding{{
				ID: "BLE-READ-COMPLETED", Severity: "pass",
				Title:       "GATT 特征读取负载完成",
				Detail:      fmt.Sprintf("完成 %d 次读取（尝试 %d 次），平均 API 往返 %.2f ms。", completed, attempted, metricsLatencyAvg(metrics, "latency_ms")),
				Remediation: "读取可能产生目标侧副作用；如需可用性结论请结合独立业务探针。",
			}}
		}
		return []Finding{{
			ID: "BLE-READ-INCOMPLETE", Severity: "warn",
			Title:       "GATT 特征读取负载未完全完成",
			Detail:      fmt.Sprintf("尝试 %d 次，完成 %d 次；请检查目标连接、特征权限与日志。", attempted, completed),
			Remediation: "确认特征 UUID/句柄正确且支持 read 属性；重试并保留证据。",
		}}
	case "ble-cycle":
		req := metricsInt(metrics, "cycles_requested")
		done := metricsInt(metrics, "cycles_completed")
		if req > 0 && done >= req {
			return []Finding{{
				ID: "BLE-CYCLE-COMPLETED", Severity: "pass",
				Title:       "BLE 连接生命周期循环完成",
				Detail:      fmt.Sprintf("完成 %d/%d 轮 LE 连接、保持与主动断开。", done, req),
				Remediation: "该用例为串行生命周期观察，不等同于并发连接槽位耗尽。",
			}}
		}
		return []Finding{{
			ID: "BLE-CYCLE-INCOMPLETE", Severity: "warn",
			Title:       "BLE 连接生命周期循环未全部完成",
			Detail:      fmt.Sprintf("完成 %d/%d 轮；目标可能在断开后停止广播或拒绝重建连接。", done, req),
			Remediation: "确认目标在断开后仍可被发现/连接；保留失败运行包并缩短轮数复测。",
		}}
	case "ble-write-command":
		accepted := metricsInt(metrics, "api_accepted")
		loadErrors := metricsInt(metrics, "load_errors")
		loadSlow := metricsInt(metrics, "load_slow")
		if accepted > 0 && loadErrors == 0 && loadSlow == 0 {
			return []Finding{{
				ID: "BLE-WRITE-COMMAND-COMPLETED", Severity: "pass",
				Title:       "Fixture 无响应写已按预算提交",
				Detail:      fmt.Sprintf("API 接受 %d 条写入（每包 8 字节 BTDS+seq），同链路探针未观察到错误或慢样本。API 接受 != 目标逐条接收/处理。", accepted),
				Remediation: "使用 nRF52840 参考外设日志或独立空口抓包核对目标接收计数与末值回读。",
				Evidence:    fmt.Sprintf("api_accepted=%d load_errors=%d load_slow=%d", accepted, loadErrors, loadSlow),
			}}
		}
		return []Finding{{
			ID: "BLE-WRITE-COMMAND-WARN", Severity: "warn",
			Title:       "Fixture 无响应写未完整完成或探针出现异常",
			Detail:      fmt.Sprintf("API 接受 %d 条；同链路探针慢样本 %d、错误 %d。", accepted, loadSlow, loadErrors),
			Remediation: "检查目标是否为固定 fixture 外设、连接是否稳定，并结合抓包与目标日志定位。",
		}}
	case "ble-write":
		completed := metricsInt(metrics, "completed")
		errorsN := metricsInt(metrics, "errors")
		mode := fmt.Sprint(metrics["mode"])
		ack := fmt.Sprint(metrics["target_acknowledged"])
		if completed > 0 && errorsN == 0 {
			return []Finding{{
				ID: "BLE-WRITE-COMPLETED", Severity: "pass",
				Title:       "通用 GATT 有界写入完成",
				Detail:      fmt.Sprintf("完成 %d 次写入，模式 %s，目标确认语义：%s。", completed, mode, ack),
				Remediation: "确认写入载荷与特征符合授权测试范围；无响应写不证明目标业务处理成功。",
			}}
		}
		return []Finding{{
			ID: "BLE-WRITE-WARN", Severity: "warn",
			Title:       "通用 GATT 写入未完全完成",
			Detail:      fmt.Sprintf("完成 %d 次，错误 %d 次；请检查特征属性、权限与连接。", completed, errorsN),
			Remediation: "确认特征支持所选写入模式且载荷长度未超过协商 MTU；保留失败证据。",
		}}
	default:
		return []Finding{}
	}
}

func interpretationsFor(caseID, status string, plan map[string]any) []string {
	notes := []string{
		"本次为有界正常协议负载/探测，不包含畸形帧注入、任意链路层控制报文或射频干扰；completed 不代表目标 DoS 或业务不可用。",
		"速率是 API/提交调度预算，不是实测空口 PPS；实际完成数可能低于预算。",
		"若存在 capture.btsnoop，它是本机主机—控制器 HCI 视角，不是独立空口抓包；未安排独立业务探针时保留证据缺口。",
		"verify/证据清单只证明文件与 SHA-256 一致，不证明空口到达、目标内部状态或业务无故障。",
	}
	switch caseID {
	case "br-sdp":
		notes = append(notes, "SDP ServiceSearch 固定查询单个 UUID16，最多请求 16 条记录；遇到 continuation 以 needs_continuation 停止，不代表目标故障。")
		if status == "needs_continuation" {
			notes = append(notes, "当前运行因 SDP 响应的 continuation 结束；这是首段解析实现限制。")
		}
	case "br-channel":
		notes = append(notes, "br-channel 只循环 SDP PSM 1 的 L2CAP 信道建立/保持/关闭，不发送业务数据，也不强制 ACL 拆建。")
	case "l2ping":
		notes = append(notes, "l2ping 只验证目标对 L2CAP Echo 的响应，不能代表上层 Profile/业务可用性；部分设备会限速或忽略 Echo。")
	case "ble-read":
		notes = append(notes, "读取操作可能触发目标侧副作用；API 完成不等于 ATT 报文数（长值可能分片）。")
	case "ble-cycle":
		notes = append(notes, "连接循环为串行执行；不等同于并发连接槽位耗尽，也不保证每次 API 调用对应一次空口建链。")
	case "ble-write-command":
		notes = append(notes, "无响应写只保证 API 入队/接受；目标逐条接收与业务处理需由参考外设日志或独立空口抓包验证。末值回读不是累计计数。")
		notes = append(notes, "同链路探针共享连接与适配器，仅用于观察通信是否退化。")
	case "ble-write":
		notes = append(notes, "通用写入载荷由操作员指定并需显式确认；请确保特征属于授权范围。")
	case "gatt-audit":
		notes = append(notes, "GATT 审计只做一次未配对连接上的只读枚举与有限读取，不调用配对、不写入、不订阅；已有系统绑定可能影响结果。")
	}
	return notes
}
