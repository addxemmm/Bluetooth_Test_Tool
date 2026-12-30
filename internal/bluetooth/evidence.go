package bluetooth

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var runIDRe = regexp.MustCompile(`^[0-9]{8}-[0-9]{6}-[0-9a-f]{4}$`)

type runPaths struct {
	ID        string
	Dir       string
	Plan      string
	Events    string
	Result    string
	Report    string
	Manifest  string
	WorkerLog string
	Capture   string
}

const (
	runPlanName     = "plan.json"
	runEventsName   = "events.jsonl"
	runResultName   = "result.json"
	runReportName   = "report.md"
	runManifestName = "manifest.json"
	runWorkerName   = "worker.log"
	runCaptureName  = "capture.btsnoop"
)

func (m *Manager) newRunPaths(caseID string, plan map[string]any, now time.Time) (*runPaths, error) {
	id := newRunID(now)
	dir := filepath.Join(m.cfg.EvidenceDir, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create evidence directory: %w", err)
	}
	p := &runPaths{
		ID: id, Dir: dir,
		Plan:      filepath.Join(dir, runPlanName),
		Events:    filepath.Join(dir, runEventsName),
		Result:    filepath.Join(dir, runResultName),
		Report:    filepath.Join(dir, runReportName),
		Manifest:  filepath.Join(dir, runManifestName),
		WorkerLog: filepath.Join(dir, runWorkerName),
		Capture:   filepath.Join(dir, runCaptureName),
	}
	if plan == nil {
		plan = map[string]any{}
	}
	plan["run_id"] = id
	plan["case"] = caseID
	plan["schema_version"] = 1
	plan["created_at"] = now.UTC().Format(time.RFC3339Nano)
	plan["tool_version"] = m.version
	if err := writeJSONFile(p.Plan, plan); err != nil {
		return nil, err
	}
	if err := os.WriteFile(p.Events, nil, 0o644); err != nil {
		return nil, err
	}
	return p, nil
}

func writeJSONFile(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func sha256File(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

type manifestFile struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type manifestDoc struct {
	RunID     string         `json:"run_id"`
	Algorithm string         `json:"algorithm"`
	CreatedAt time.Time      `json:"created_at"`
	Files     []manifestFile `json:"files"`
}

// sealRun writes the report and SHA-256 manifest for a run. It returns the
// manifest file list so callers can include it in the response.
func (m *Manager) sealRun(p *runPaths, result *TestResult, plan map[string]any) ([]RunFile, error) {
	report := buildReport(result, plan)
	if err := os.WriteFile(p.Report, []byte(report), 0o644); err != nil {
		return nil, err
	}
	if err := writeJSONFile(p.Result, result); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(p.Dir)
	if err != nil {
		return nil, err
	}
	files := make([]RunFile, 0, len(entries))
	for _, ent := range entries {
		if ent.IsDir() || ent.Name() == runManifestName || strings.HasSuffix(ent.Name(), ".tmp") {
			continue
		}
		full := filepath.Join(p.Dir, ent.Name())
		sum, size, err := sha256File(full)
		if err != nil {
			return nil, err
		}
		files = append(files, RunFile{Name: ent.Name(), Size: size, SHA256: sum})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	doc := manifestDoc{
		RunID: p.ID, Algorithm: "sha256", CreatedAt: time.Now().UTC(),
		Files: make([]manifestFile, 0, len(files)),
	}
	for _, f := range files {
		doc.Files = append(doc.Files, manifestFile{Name: f.Name, Size: f.Size, SHA256: f.SHA256})
	}
	if err := writeJSONFile(p.Manifest, doc); err != nil {
		return nil, err
	}
	// Include manifest.json in the API file list (it has no self-hash).
	if mf, size, err := sha256File(p.Manifest); err == nil {
		files = append(files, RunFile{Name: runManifestName, Size: size, SHA256: mf})
	}
	return files, nil
}

// RunVerifyResult is returned by POST /runs/{id}/verify.
type RunVerifyResult struct {
	OK      bool     `json:"ok"`
	Checked int      `json:"checked"`
	Errors  []string `json:"errors"`
}

func verifyManifest(dir, runID string) (RunVerifyResult, error) {
	raw, err := os.ReadFile(filepath.Join(dir, runManifestName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return RunVerifyResult{OK: false, Errors: []string{"manifest.json is missing"}}, nil
		}
		return RunVerifyResult{}, err
	}
	var doc manifestDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return RunVerifyResult{OK: false, Errors: []string{"manifest.json is not valid JSON: " + err.Error()}}, nil
	}
	res := RunVerifyResult{OK: true, Errors: []string{}}
	if runID != "" && doc.RunID != runID {
		res.OK = false
		res.Errors = append(res.Errors, fmt.Sprintf("manifest run_id %q does not match %q", doc.RunID, runID))
	}
	listed := map[string]bool{}
	for _, f := range doc.Files {
		listed[f.Name] = true
		res.Checked++
		if filepath.Base(f.Name) != f.Name || strings.Contains(f.Name, "..") {
			res.OK = false
			res.Errors = append(res.Errors, fmt.Sprintf("unsafe manifest entry %q", f.Name))
			continue
		}
		full := filepath.Join(dir, f.Name)
		st, err := os.Stat(full)
		if err != nil {
			res.OK = false
			res.Errors = append(res.Errors, fmt.Sprintf("%s: missing", f.Name))
			continue
		}
		if st.Size() != f.Size {
			res.OK = false
			res.Errors = append(res.Errors, fmt.Sprintf("%s: size mismatch (manifest %d, actual %d)", f.Name, f.Size, st.Size()))
			continue
		}
		sum, _, err := sha256File(full)
		if err != nil {
			res.OK = false
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", f.Name, err))
			continue
		}
		if !strings.EqualFold(sum, f.SHA256) {
			res.OK = false
			res.Errors = append(res.Errors, fmt.Sprintf("%s: sha256 mismatch", f.Name))
		}
	}
	entries, err := os.ReadDir(dir)
	if err == nil {
		for _, ent := range entries {
			name := ent.Name()
			if ent.IsDir() || name == runManifestName || strings.HasSuffix(name, ".tmp") {
				continue
			}
			if !listed[name] {
				res.OK = false
				res.Errors = append(res.Errors, fmt.Sprintf("%s: file is not listed in manifest", name))
			}
		}
	}
	return res, nil
}

func validRunID(id string) bool { return runIDRe.MatchString(id) }

func (m *Manager) runDir(id string) (string, error) {
	if !validRunID(id) {
		return "", errors.New("invalid run id")
	}
	return filepath.Join(m.cfg.EvidenceDir, id), nil
}

// ListRuns returns summaries of persisted evidence runs, newest first.
func (m *Manager) ListRuns() ([]RunSummary, error) {
	entries, err := os.ReadDir(m.cfg.EvidenceDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []RunSummary{}, nil
		}
		return nil, err
	}
	runs := make([]RunSummary, 0, len(entries))
	for _, ent := range entries {
		if !ent.IsDir() || !validRunID(ent.Name()) {
			continue
		}
		dir := filepath.Join(m.cfg.EvidenceDir, ent.Name())
		raw, err := os.ReadFile(filepath.Join(dir, runResultName))
		if err != nil {
			continue
		}
		var res TestResult
		if err := json.Unmarshal(raw, &res); err != nil {
			continue
		}
		if res.RunID == "" {
			res.RunID = ent.Name()
		}
		grade := securityGrade(res.Findings)
		if grade == "pass" && (res.Status == "failed" || res.Status == "timeout" || res.Status == "interrupted") {
			// A run that did not complete must not look like a clean pass in
			// the run list even when it produced no structured findings.
			grade = "warn"
		}
		runs = append(runs, RunSummary{
			ID: res.RunID, Case: res.Case, Kind: res.Kind, Title: res.Title, Status: res.Status,
			Target: res.Target, Adapter: res.Adapter, CreatedAt: res.StartedAt,
			DurationMs: res.DurationMs, Capture: res.Capture, FindingsCount: len(res.Findings),
			Security:  grade,
			ReportURL: fmt.Sprintf("/api/v1/runs/%s/report", res.RunID),
		})
	}
	sort.SliceStable(runs, func(i, j int) bool {
		if runs[i].CreatedAt.Equal(runs[j].CreatedAt) {
			return runs[i].ID > runs[j].ID
		}
		return runs[i].CreatedAt.After(runs[j].CreatedAt)
	})
	return runs, nil
}

// GetRun loads one evidence run with files and manifest status.
func (m *Manager) GetRun(id string) (RunDetail, error) {
	dir, err := m.runDir(id)
	if err != nil {
		return RunDetail{}, invalid("id", "%v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, runResultName))
	if err != nil {
		return RunDetail{}, err
	}
	var res TestResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return RunDetail{}, fmt.Errorf("read result.json: %w", err)
	}
	plan := map[string]any{}
	if data, err := os.ReadFile(filepath.Join(dir, runPlanName)); err == nil {
		_ = json.Unmarshal(data, &plan)
	}
	files := []RunFile{}
	if entries, err := os.ReadDir(dir); err == nil {
		for _, ent := range entries {
			if ent.IsDir() {
				continue
			}
			sum, size, err := sha256File(filepath.Join(dir, ent.Name()))
			if err != nil {
				continue
			}
			files = append(files, RunFile{Name: ent.Name(), Size: size, SHA256: sum})
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	verify, _ := verifyManifest(dir, id)
	return RunDetail{
		ID: id, Result: res, Plan: plan, Files: files,
		ManifestOK: verify.OK, ManifestErrors: verify.Errors,
	}, nil
}

// VerifyRun re-hashes all files listed in the manifest.
func (m *Manager) VerifyRun(id string) (RunVerifyResult, error) {
	dir, err := m.runDir(id)
	if err != nil {
		return RunVerifyResult{}, invalid("id", "%v", err)
	}
	return verifyManifest(dir, id)
}

// DeleteRun removes an evidence run directory.
func (m *Manager) DeleteRun(id string) error {
	dir, err := m.runDir(id)
	if err != nil {
		return invalid("id", "%v", err)
	}
	if _, err := os.Stat(dir); err != nil {
		return err
	}
	return os.RemoveAll(dir)
}

// RunFilePath resolves a whitelisted evidence file for download.
func (m *Manager) RunFilePath(id, name string) (string, error) {
	dir, err := m.runDir(id)
	if err != nil {
		return "", invalid("id", "%v", err)
	}
	switch name {
	case runPlanName, runEventsName, runResultName, runReportName, runManifestName, runWorkerName, runCaptureName:
	default:
		return "", invalid("name", "unknown evidence file")
	}
	full := filepath.Join(dir, name)
	if _, err := os.Stat(full); err != nil {
		return "", err
	}
	return full, nil
}

// buildReport renders a Markdown evidence report from structured results.
func buildReport(res *TestResult, plan map[string]any) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# 蓝牙安全测试报告 — %s\n\n", res.Title)
	fmt.Fprintf(&b, "- **Run ID**: `%s`\n", res.RunID)
	fmt.Fprintf(&b, "- **用例**: `%s` (%s)\n", res.Case, res.Kind)
	fmt.Fprintf(&b, "- **状态**: `%s`\n", res.Status)
	fmt.Fprintf(&b, "- **目标**: `%s`\n", res.Target)
	fmt.Fprintf(&b, "- **适配器**: `%s`\n", res.Adapter)
	fmt.Fprintf(&b, "- **开始时间 (UTC)**: %s\n", res.StartedAt.Format(time.RFC3339))
	fmt.Fprintf(&b, "- **耗时**: %d ms\n", res.DurationMs)
	fmt.Fprintf(&b, "- **工具版本**: %s\n", res.Version)
	if res.Error != "" {
		fmt.Fprintf(&b, "- **错误**: %s\n", res.Error)
	}
	b.WriteString("\n## 1. 测试计划与参数\n\n")
	keys := make([]string, 0, len(plan))
	for k := range plan {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(&b, "- `%s`: %s\n", k, markdownValue(plan[k]))
	}
	b.WriteString("\n## 2. 执行摘要\n\n")
	writeMetricsMarkdown(&b, res.Metrics)

	b.WriteString("\n## 3. 安全发现\n\n")
	if len(res.Findings) == 0 {
		b.WriteString("本次执行未产生结构化发现。\n")
	}
	for _, f := range res.Findings {
		fmt.Fprintf(&b, "### [%s] %s\n\n", strings.ToUpper(f.Severity), f.Title)
		if f.Detail != "" {
			fmt.Fprintf(&b, "- 说明: %s\n", f.Detail)
		}
		if f.Evidence != "" {
			fmt.Fprintf(&b, "- 证据: %s\n", f.Evidence)
		}
		if f.Remediation != "" {
			fmt.Fprintf(&b, "- 建议: %s\n", f.Remediation)
		}
		fmt.Fprintln(&b)
	}

	if res.CaptureSummary != nil {
		b.WriteString("## 4. HCI 抓包摘要\n\n")
		cs := res.CaptureSummary
		fmt.Fprintf(&b, "- 文件: `%s`\n", res.Capture)
		fmt.Fprintf(&b, "- 数据包: %d（%d bytes），格式: %s v%d，datalink %d\n", cs.Packets, cs.Bytes, cs.Format, cs.Version, cs.Datalink)
		fmt.Fprintf(&b, "- 分类: commands=%d, events=%d, acl=%d, sco=%d, iso=%d, other=%d\n", cs.HCI.Commands, cs.HCI.Events, cs.HCI.ACL, cs.HCI.SCO, cs.HCI.ISO, cs.HCI.Other)
		fmt.Fprintf(&b, "- 时间范围 (UTC): %s → %s\n", cs.FirstTS, cs.LastTS)
		writeTopTable(&b, "Top HCI Commands", cs.TopCommands)
		writeTopTable(&b, "Top HCI Events", cs.TopEvents)
		writeTopTable(&b, "LE Meta Events", cs.LEMeta)
		writeTopTable(&b, "ATT 操作", cs.ATTOps)
		writeTopTable(&b, "SMP 操作", cs.SMPOps)
		for _, w := range cs.Warnings {
			fmt.Fprintf(&b, "- 警告: %s\n", w)
		}
		b.WriteString("\n")
	}

	b.WriteString("## 5. 判读边界\n\n")
	for _, note := range res.Interpretation {
		fmt.Fprintf(&b, "- %s\n", note)
	}
	b.WriteString("- 证据包只证明本工具记录的文件内容与 manifest 一致，不证明空口到达、目标内部状态或业务无故障。\n")
	b.WriteString("\n## 6. 证据文件\n\n")
	b.WriteString("文件列表与 SHA-256 见同目录 `manifest.json`；可使用 `POST /api/v1/runs/<id>/verify` 或界面“校验证据”复核。\n")
	return b.String()
}

func writeMetricsMarkdown(b *strings.Builder, metrics map[string]any) {
	if len(metrics) == 0 {
		b.WriteString("无指标数据。\n")
		return
	}
	keys := make([]string, 0, len(metrics))
	for k := range metrics {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(b, "- `%s`: %s\n", k, markdownValue(metrics[k]))
	}
}

func markdownValue(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		if t == float64(int64(t)) {
			return fmt.Sprintf("%d", int64(t))
		}
		return fmt.Sprintf("%.4f", t)
	case json.Number:
		return t.String()
	default:
		data, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprint(v)
		}
		return "`" + string(data) + "`"
	}
}

func writeTopTable(b *strings.Builder, title string, items []NameCount) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintf(b, "\n### %s\n\n| 名称 | 次数 |\n| --- | ---: |\n", title)
	limit := items
	if len(limit) > 10 {
		limit = limit[:10]
	}
	for _, it := range limit {
		fmt.Fprintf(b, "| %s | %d |\n", strings.ReplaceAll(it.Name, "|", "\\|"), it.Count)
	}
}
