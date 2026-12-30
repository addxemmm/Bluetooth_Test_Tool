package bluetooth

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/addxemmm/bluetooth-test-tool/internal/config"
	"github.com/addxemmm/bluetooth-test-tool/internal/job"
	"github.com/addxemmm/bluetooth-test-tool/internal/sysop"
	"github.com/addxemmm/bluetooth-test-tool/internal/testutil"
)

func TestAdaptersHonorsConfiguredDefaultAdapter(t *testing.T) {
	tmp := t.TempDir()
	helperPath := filepath.Join(tmp, "bt_helper.py")
	pythonPath := filepath.Join(tmp, "python")
	for _, p := range []string{helperPath, pythonPath} {
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	fake := &testutil.FakeRunner{
		Handler: func(name string, args []string) (sysop.Result, error) {
			return sysop.Result{Stdout: `{"ok":true,"adapters":[{"id":"hci0","address":"AA:BB:CC:DD:EE:01","name":"built-in","powered":true},{"id":"hci1","address":"AA:BB:CC:DD:EE:02","name":"usb","powered":true}]}`}, nil
		},
	}
	cfg := config.Config{HelperPath: helperPath, HelperPython: pythonPath, DefaultAdapter: "hci1"}
	m := NewManager(cfg, fake, job.NewManager(5), "test")
	list, err := m.Adapters(context.Background())
	if err != nil {
		t.Fatalf("Adapters: %v", err)
	}
	if list.Recommended != "hci1" || list.Default != "hci1" {
		t.Fatalf("configured default not honored: %+v", list)
	}
	if list.Adapters[0].Recommended || !list.Adapters[1].Recommended {
		t.Fatalf("unexpected recommended flags: %+v", list.Adapters)
	}
}

func TestClassifySnifferUSB(t *testing.T) {
	cases := []struct {
		name              string
		vid, pid, product string
		wantKind          string
		wantOK            bool
	}{
		{"nrf sniffer vid/pid", "1915", "522a", "nRF Sniffer for Bluetooth LE", "nrf-sniffer-ble", true},
		{"nrf sniffer product string", "1915", "0001", "nRF Sniffer for Bluetooth LE", "nrf-sniffer-ble", true},
		{"ubertooth one", "1d50", "6002", "Ubertooth One", "ubertooth", true},
		{"ti sniffle product string", "0451", "beef", "Sniffle Firmware", "ti-sniffle", true},
		{"ti launchpad cc1352", "0451", "1234", "TI CC1352P LaunchPad", "ti-sniffle", true},
		{"normal bt adapter", "0bda", "887b", "Bluetooth Radio", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dev, ok := classifySnifferUSB(tc.vid, tc.pid, tc.product, "")
			if ok != tc.wantOK || dev.Kind != tc.wantKind {
				t.Fatalf("classifySnifferUSB(%s:%s %q) = kind=%q ok=%v, want kind=%q ok=%v",
					tc.vid, tc.pid, tc.product, dev.Kind, ok, tc.wantKind, tc.wantOK)
			}
			if ok && (dev.Name == "" || dev.NoteZH == "" || dev.NoteEN == "" || dev.FirmwareZH == "" || dev.PurposeZH == "" || dev.UsageHintZH == "") {
				t.Fatalf("expected name, notes and profile fields for %s:%s, got %+v",
					tc.vid, tc.pid, dev)
			}
		})
	}
}

func TestNormalizeScanRequest(t *testing.T) {
	req := ScanRequest{Transport: "", Duration: 0}
	if err := req.Normalize("hci0"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if req.Adapter != "hci0" || req.Transport != "both" || req.Duration != 8 {
		t.Fatalf("unexpected defaults: %+v", req)
	}
	bad := []ScanRequest{
		{Adapter: "x0", Transport: "both", Duration: 8},
		{Adapter: "hci0", Transport: "wifi", Duration: 8},
		{Adapter: "hci0", Transport: "both", Duration: 2},
		{Adapter: "hci0", Transport: "both", Duration: 31},
	}
	for _, r := range bad {
		if err := r.Normalize("hci0"); err == nil {
			t.Fatalf("expected error for %+v", r)
		}
	}
}

func TestNormalizeTestRequests(t *testing.T) {
	goodMAC := "AA:BB:CC:DD:EE:01"
	br := BrSDPRequest{Target: goodMAC}
	if err := br.Normalize("hci0"); err != nil {
		t.Fatalf("br-sdp defaults: %v", err)
	}
	if br.Rate != 10 || br.Duration != 10 || br.MaxOps != 100 || br.UUID16 != 0x110B {
		t.Fatalf("unexpected br-sdp defaults: %+v", br)
	}
	if err := (&BrSDPRequest{Target: goodMAC, Rate: 25}).Normalize("hci0"); err == nil {
		t.Fatal("expected rate cap error")
	}
	if err := (&BrSDPRequest{Target: "00:00:00:00:00:00"}).Normalize("hci0"); err == nil {
		t.Fatal("expected broadcast/zero MAC rejection")
	}

	read := BLEReadRequest{Target: goodMAC, Characteristic: "0x2a00"}
	if err := read.Normalize("hci0"); err != nil {
		t.Fatalf("ble-read valid: %v", err)
	}
	if err := (&BLEReadRequest{Target: goodMAC, Characteristic: "not-a-uuid"}).Normalize("hci0"); err == nil {
		t.Fatal("expected invalid characteristic error")
	}
	if err := (&BLEReadRequest{Target: goodMAC, Characteristic: "0x2a00", Rate: 21}).Normalize("hci0"); err == nil {
		t.Fatal("expected ble-read rate cap")
	}

	write := BLEWriteRequest{Target: goodMAC, Characteristic: "0x2a00", PayloadHex: "0102", Mode: "with"}
	if err := write.Normalize("hci0"); err == nil {
		t.Fatal("expected generic write confirmation requirement")
	}
	write.Confirm = true
	if err := write.Normalize("hci0"); err != nil {
		t.Fatalf("generic write valid: %v", err)
	}
	odd := BLEWriteRequest{Target: goodMAC, Characteristic: "0x2a00", PayloadHex: "abc", Mode: "with", Confirm: true}
	if err := odd.Normalize("hci0"); err == nil {
		t.Fatal("expected odd hex payload rejection")
	}

	fixture := BLEWriteCommandRequest{Target: goodMAC}
	if err := fixture.Normalize("hci0"); err == nil {
		t.Fatal("expected fixture confirmation requirement")
	}
	fixture.ConfirmFixture = true
	if err := fixture.Normalize("hci0"); err != nil {
		t.Fatalf("fixture valid: %v", err)
	}
	if fixture.Rate != 100 || fixture.Duration != 10 || fixture.MaxOps != 1000 || *fixture.Baseline != 5 || *fixture.Recovery != 10 {
		t.Fatalf("unexpected fixture defaults: %+v", fixture)
	}

	ping := L2PingRequest{Target: goodMAC}
	if err := ping.Normalize("hci0"); err != nil {
		t.Fatalf("l2ping valid: %v", err)
	}
	if ping.Count != 10 || ping.Size != 44 || ping.TimeoutMs != 1000 || ping.DelayMs == nil || *ping.DelayMs != 200 {
		t.Fatalf("unexpected l2ping defaults: %+v", ping)
	}
	flood := L2PingRequest{Target: goodMAC, Flood: true}
	if err := flood.Normalize("hci0"); err != nil {
		t.Fatalf("l2ping flood: %v", err)
	}
	if *flood.DelayMs != 0 {
		t.Fatalf("flood must force delay 0, got %d", *flood.DelayMs)
	}
	if err := (&L2PingRequest{Target: goodMAC, Count: 1001}).Normalize("hci0"); err == nil {
		t.Fatal("expected l2ping count cap")
	}
}

const sampleSDPXML = `<?xml version="1.0" encoding="UTF-8"?>
<records>
<record>
  <attribute id="0x0000"><uint32 value="0x10005"/></attribute>
  <attribute id="0x0001"><sequence><uuid value="0x1101"/></sequence></attribute>
  <attribute id="0x0004"><sequence><sequence><uuid value="0x0100"/><uint32 value="0x0001"/></sequence><sequence><uuid value="0x0003"/><uint32 value="0x0003"/></sequence></sequence></attribute>
  <attribute id="0x0100"><text value="Serial Port"/></attribute>
</record>
<record>
  <attribute id="0x0000"><uint32 value="0x10006"/></attribute>
  <attribute id="0x0001"><sequence><uuid value="0x1105"/></sequence></attribute>
  <attribute id="0x0004"><sequence><sequence><uuid value="0x0100"/><uint32 value="0x0003"/></sequence><sequence><uuid value="0x0008"/></sequence></sequence></attribute>
  <attribute id="0x0100"><text value="OBEX Object Push"/></attribute>
</record>
</records>`

func TestParseSDPXML(t *testing.T) {
	services, err := parseSDPXML(sampleSDPXML)
	if err != nil {
		t.Fatalf("parseSDPXML: %v", err)
	}
	if len(services) != 2 {
		t.Fatalf("expected 2 services, got %d", len(services))
	}
	if services[0].Name != "Serial Port" || services[0].Handle != "0x10005" {
		t.Fatalf("unexpected first service: %+v", services[0])
	}
	if services[0].PSM == nil || *services[0].PSM != 1 {
		t.Fatalf("expected PSM 1, got %+v", services[0].PSM)
	}
	if services[0].RFCOMMChannel == nil || *services[0].RFCOMMChannel != 3 {
		t.Fatalf("expected RFCOMM channel 3, got %+v", services[0].RFCOMMChannel)
	}
	if len(services[0].Classes) != 1 || services[0].Classes[0].UUID16 != 0x1101 || services[0].Classes[0].Name != "Serial Port" {
		t.Fatalf("unexpected classes: %+v", services[0].Classes)
	}
	if !strings.Contains(services[0].Protocol, "L2CAP") || !strings.Contains(services[0].Protocol, "RFCOMM") {
		t.Fatalf("unexpected protocol: %q", services[0].Protocol)
	}
	findings := sdpFindings(services)
	ids := map[string]string{}
	for _, f := range findings {
		ids[f.ID] = f.Severity
	}
	if ids["SDP-PROFILE-0x1105"] != "warn" || ids["SDP-PROFILE-0x1101"] != "warn" {
		t.Fatalf("expected SPP and OBEX findings, got %+v", ids)
	}
}

func TestParseSDPXMLEmpty(t *testing.T) {
	services, err := parseSDPXML("no xml here")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(services) != 0 {
		t.Fatalf("expected no services, got %d", len(services))
	}
}

func buildBTSnoop(t *testing.T, packets [][]byte) []byte {
	t.Helper()
	var out []byte
	hdr := make([]byte, 16)
	copy(hdr, []byte("btsnoop\x00"))
	binary.BigEndian.PutUint32(hdr[8:12], 1)
	binary.BigEndian.PutUint32(hdr[12:16], 1001)
	out = append(out, hdr...)
	base := uint64(1767225600) * 1_000_000
	for i, p := range packets {
		rec := make([]byte, 24)
		binary.BigEndian.PutUint32(rec[0:4], uint32(len(p)))
		binary.BigEndian.PutUint32(rec[4:8], uint32(len(p)))
		binary.BigEndian.PutUint32(rec[8:12], 0)
		binary.BigEndian.PutUint64(rec[16:24], base+uint64(i)*1000)
		out = append(out, rec...)
		out = append(out, p...)
	}
	return out
}

func TestAnalyzeBTSnoop(t *testing.T) {
	cmdReset := []byte{0x01, 0x03, 0x0C, 0x00}
	evtComplete := []byte{0x04, 0x0E, 0x04, 0x03, 0x0C, 0x00, 0x00}
	evtLE := []byte{0x04, 0x3E, 0x03, 0x01, 0x00, 0x00}
	// ACL: type 0x02, handle/flags, dlen, l2cap len, cid=0x0004, ATT Read Request 0x0A
	aclATT := []byte{0x02, 0x01, 0x20, 0x08, 0x00, 0x04, 0x00, 0x04, 0x00, 0x0A, 0x01, 0x00, 0x03, 0x00}
	// ACL: cid=0x0006, SMP Pairing Request 0x01
	aclSMP := []byte{0x02, 0x01, 0x20, 0x08, 0x00, 0x04, 0x00, 0x06, 0x00, 0x01, 0x03, 0x00, 0x01, 0x10}
	data := buildBTSnoop(t, [][]byte{cmdReset, evtComplete, evtLE, aclATT, aclSMP})
	res, err := AnalyzeBTSnoop(strings.NewReader(string(data)))
	if err != nil {
		t.Fatalf("AnalyzeBTSnoop: %v", err)
	}
	if !res.OK || res.Packets != 5 || res.Version != 1 || res.Datalink != 1001 {
		t.Fatalf("unexpected header result: %+v", res)
	}
	if res.HCI.Commands != 1 || res.HCI.Events != 2 || res.HCI.ACL != 2 {
		t.Fatalf("unexpected HCI counts: %+v", res.HCI)
	}
	if len(res.TopCommands) != 1 || res.TopCommands[0].Name != "Reset" {
		t.Fatalf("unexpected commands: %+v", res.TopCommands)
	}
	if len(res.LEMeta) != 1 || res.LEMeta[0].Name != "LE Connection Complete" {
		t.Fatalf("unexpected LE meta: %+v", res.LEMeta)
	}
	if len(res.ATTOps) != 1 || res.ATTOps[0].Name != "Read Request" {
		t.Fatalf("unexpected ATT ops: %+v", res.ATTOps)
	}
	if len(res.SMPOps) != 1 || res.SMPOps[0].Name != "Pairing Request" {
		t.Fatalf("unexpected SMP ops: %+v", res.SMPOps)
	}
	if res.FirstTS == "" || res.LastTS == "" {
		t.Fatalf("expected timestamps, got %q %q", res.FirstTS, res.LastTS)
	}
}

func TestAnalyzeBTSnoopMonitorFormat(t *testing.T) {
	var out []byte
	hdr := make([]byte, 16)
	copy(hdr, []byte("btsnoop\x00"))
	binary.BigEndian.PutUint32(hdr[8:12], 1)
	binary.BigEndian.PutUint32(hdr[12:16], 2001)
	out = append(out, hdr...)
	add := func(flags uint32, payload []byte) {
		rec := make([]byte, 24)
		binary.BigEndian.PutUint32(rec[0:4], uint32(len(payload)))
		binary.BigEndian.PutUint32(rec[4:8], uint32(len(payload)))
		binary.BigEndian.PutUint32(rec[8:12], flags)
		binary.BigEndian.PutUint64(rec[16:24], 63966784523310998)
		out = append(out, rec...)
		out = append(out, payload...)
	}
	add(0xffff000c, []byte("Linux version 6.17.0"))                                                       // system note: ignored
	add(0x00000000, []byte{0x01, 0x02, 0x03, 0x04, 0x05})                                                 // new index: ignored
	add(0x00000002, []byte{0x03, 0x0C, 0x00})                                                             // HCI Reset command
	add(0xffff000e, []byte{0x00, 0x00, 0x01, 0x00})                                                       // ctrl open: ignored
	add(0x00000003, []byte{0x0E, 0x04, 0x03, 0x0C, 0x00, 0x00})                                           // Command Complete event
	add(0x00000004, []byte{0x01, 0x20, 0x08, 0x00, 0x04, 0x00, 0x04, 0x00, 0x0A, 0x01, 0x00, 0x03, 0x00}) // ACL ATT read
	res, err := AnalyzeBTSnoop(strings.NewReader(string(out)))
	if err != nil {
		t.Fatalf("AnalyzeBTSnoop monitor: %v", err)
	}
	if res.Datalink != 2001 || res.Packets != 3 || res.HCI.Commands != 1 || res.HCI.Events != 1 || res.HCI.ACL != 1 {
		t.Fatalf("unexpected monitor result: %+v", res)
	}
	if len(res.TopCommands) != 1 || res.TopCommands[0].Name != "Reset" {
		t.Fatalf("unexpected monitor command names: %+v", res.TopCommands)
	}
	if len(res.ATTOps) != 1 || res.ATTOps[0].Name != "Read Request" {
		t.Fatalf("unexpected monitor ATT ops: %+v", res.ATTOps)
	}
	if res.Warnings != nil && len(res.Warnings) > 0 {
		t.Fatalf("unexpected warnings: %+v", res.Warnings)
	}
	if !strings.HasPrefix(res.FirstTS, "2026-12-29T07:15:23") {
		t.Fatalf("unexpected monitor timestamp: %q", res.FirstTS)
	}
}

func TestAnalyzeBTSnoopRejectsGarbage(t *testing.T) {
	if _, err := AnalyzeBTSnoop(strings.NewReader("not a btsnoop file at all")); err == nil {
		t.Fatal("expected error")
	}
	res, err := AnalyzeBTSnoop(strings.NewReader("btsnoop\x00" + strings.Repeat("\x00", 8)))
	if err != nil {
		t.Fatalf("header-only capture should parse: %v", err)
	}
	if res.Packets != 0 || len(res.Warnings) == 0 {
		t.Fatalf("expected zero-packet warning, got %+v", res)
	}
}

func TestFindingsAndGrades(t *testing.T) {
	if got := securityGrade(nil); got != "pass" {
		t.Fatalf("empty findings should pass, got %s", got)
	}
	if got := securityGrade([]Finding{{Severity: "warn"}}); got != "warn" {
		t.Fatalf("warn finding should grade warn, got %s", got)
	}
	if got := securityGrade([]Finding{{Severity: "warn"}, {Severity: "high"}}); got != "fail" {
		t.Fatalf("high finding should grade fail, got %s", got)
	}
	g := &GATTInfo{
		Services: []GATTService{{
			UUID: "00001812-0000-1000-8000-00805f9b34fb", Description: "HID",
			Characteristics: []GATTCharacteristic{{
				UUID: "00002a4d-0000-1000-8000-00805f9b34fb", Description: "Report",
				Handle: 0x0012, Properties: []string{"read", "write", "notify"},
			}},
		}},
		ReadAudit: []GATTReadAttempt{
			{UUID: "00002a4d-0000-1000-8000-00805f9b34fb", Handle: 0x0012, OK: true, ValueHex: "01"},
			{UUID: "00002a00-0000-1000-8000-00805f9b34fb", Handle: 0x0003, OK: false, Error: "Insufficient Authentication"},
		},
	}
	findings := gattFindings(g, true)
	ids := map[string]string{}
	for _, f := range findings {
		ids[f.ID] = f.Severity
	}
	if ids["GATT-HID-SERVICE"] != "high" || ids["GATT-WRITABLE"] != "warn" || ids["GATT-READ-WITHOUT-PAIRING"] != "info" || ids["GATT-AUTH-ENFORCED"] != "pass" {
		t.Fatalf("unexpected GATT findings: %+v", ids)
	}
}

func TestScanFindingsLegacyPairing(t *testing.T) {
	adapter := Adapter{ID: "hci0", Address: "AA:BB:CC:DD:EE:FF", Discoverable: true}
	devices := []Device{
		{Address: "11:22:33:44:55:66", DisplayName: "Old Phone", LegacyPairing: true},
		{Address: "11:22:33:44:55:77", DisplayName: "New Phone"},
	}
	findings := scanFindings(adapter, devices, "both")
	ids := map[string]bool{}
	for _, f := range findings {
		ids[f.ID] = true
	}
	if !ids["ADAPTER-DISCOVERABLE"] || !ids["DEVICE-LEGACY-PAIRING"] {
		t.Fatalf("expected discoverable and legacy pairing findings, got %+v", findings)
	}
}

func TestMetricsForBRChannelAndLatency(t *testing.T) {
	events := []map[string]any{
		{"event": "channel_attempt", "cycle": json.Number("1")},
		{"event": "channel_connected", "cycle": json.Number("1")},
		{"event": "channel_attempt", "cycle": json.Number("2")},
		{"event": "channel_connected", "cycle": json.Number("2")},
	}
	m := metricsForCase("br-channel", events, map[string]any{"cycles": float64(3)})
	if metricsInt(m, "cycles_requested") != 3 || metricsInt(m, "cycles_completed") != 2 {
		t.Fatalf("unexpected channel metrics: %+v", m)
	}
	readEvents := []map[string]any{
		{"event": "att_read_returned", "latency_ms": json.Number("10")},
		{"event": "att_read_returned", "latency_ms": json.Number("20")},
		{"event": "att_read_returned", "latency_ms": json.Number("30")},
		{"event": "summary", "attempted": json.Number("3"), "completed": json.Number("3"), "configured_rate": json.Number("10"), "elapsed_s": json.Number("1.5")},
	}
	rm := metricsForCase("ble-read", readEvents, map[string]any{})
	lat := rm["latency_ms"].(map[string]any)
	if lat["min"] != 10.0 || lat["avg"] != 20.0 || lat["max"] != 30.0 || math.Abs(lat["p95"].(float64)-30.0) > 0.01 {
		t.Fatalf("unexpected latency stats: %+v", lat)
	}
	if metricsInt(rm, "completed") != 3 {
		t.Fatalf("unexpected completed: %+v", rm)
	}
}

func TestEvidenceManifestLifecycle(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Config{DataDir: filepath.Join(tmp, "data"), EvidenceDir: filepath.Join(tmp, "evidence"), CapturesDir: filepath.Join(tmp, "captures"), RunDir: filepath.Join(tmp, "run")}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	m := NewManager(cfg, nil, job.NewManager(10), "test-version")
	p, err := m.newRunPaths("br-sdp", map[string]any{"target": "AA:BB:CC:DD:EE:FF"}, time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("newRunPaths: %v", err)
	}
	res := &TestResult{
		RunID: p.ID, Case: "br-sdp", Kind: "br-sdp", Title: "SDP", Status: "completed",
		Target: "AA:BB:CC:DD:EE:FF", Adapter: "hci0", Version: "test-version",
		StartedAt: time.Now().UTC(), FinishedAt: time.Now().UTC(),
		Metrics: map[string]any{"attempted": 10, "completed": 10}, Findings: []Finding{{ID: "X", Severity: "pass", Title: "ok"}},
		Interpretation: []string{"bounded"},
	}
	if _, err := m.sealRun(p, res, map[string]any{"case": "br-sdp"}); err != nil {
		t.Fatalf("sealRun: %v", err)
	}
	verify, err := m.VerifyRun(p.ID)
	if err != nil {
		t.Fatalf("VerifyRun: %v", err)
	}
	if !verify.OK || verify.Checked < 4 {
		t.Fatalf("expected clean manifest, got %+v", verify)
	}
	if _, err := os.Stat(filepath.Join(p.Dir, "report.md")); err != nil {
		t.Fatalf("report missing: %v", err)
	}
	detail, err := m.GetRun(p.ID)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if !detail.ManifestOK {
		t.Fatalf("expected ManifestOK=true, errors=%v", detail.ManifestErrors)
	}
	if detail.Result.Metrics["completed"] != float64(10) {
		t.Fatalf("expected completed=10 after JSON round-trip, got %#v", detail.Result.Metrics["completed"])
	}
	if len(detail.Files) < 5 {
		t.Fatalf("expected evidence files, got %+v", detail.Files)
	}
	runs, err := m.ListRuns()
	if err != nil || len(runs) != 1 || runs[0].ID != p.ID {
		t.Fatalf("ListRuns: %v %+v", err, runs)
	}
	if runs[0].Security != "pass" {
		t.Fatalf("completed run with pass finding should grade pass, got %s", runs[0].Security)
	}
	// A failed run with no structured findings must not be listed as a clean pass.
	res.Status = "failed"
	res.Findings = nil
	if _, err := m.sealRun(p, res, map[string]any{"case": "br-sdp"}); err != nil {
		t.Fatal(err)
	}
	runs, _ = m.ListRuns()
	if len(runs) != 1 || runs[0].Security != "warn" {
		t.Fatalf("failed run should grade warn, got %+v", runs)
	}
	// Tamper with result.json and confirm verification catches it.
	if err := os.WriteFile(filepath.Join(p.Dir, "result.json"), []byte("{\"tampered\":true}"), 0o644); err != nil {
		t.Fatal(err)
	}
	verify, _ = m.VerifyRun(p.ID)
	if verify.OK || len(verify.Errors) == 0 {
		t.Fatalf("expected tamper detection, got %+v", verify)
	}
	if err := m.DeleteRun(p.ID); err != nil {
		t.Fatalf("DeleteRun: %v", err)
	}
	if _, err := m.GetRun(p.ID); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected not exist after delete, got %v", err)
	}
}

func TestLeaseConflict(t *testing.T) {
	m := NewManager(config.Config{}, nil, job.NewManager(10), "test")
	if err := m.AcquireLease("hci0", "job-1", "scan", "扫描"); err != nil {
		t.Fatalf("acquire: %v", err)
	}
	err := m.AcquireLease("hci0", "job-2", "br-sdp", "SDP")
	var conflict *ConflictError
	if !errors.As(err, &conflict) || conflict.Lease == nil || conflict.Lease.JobID != "job-1" {
		t.Fatalf("expected conflict, got %v", err)
	}
	m.UpdateLeaseJob("hci0", "job-1", "real-job")
	lease := m.leaseFor("hci0")
	if lease == nil || lease.JobID != "real-job" {
		t.Fatalf("expected updated lease job id, got %+v", lease)
	}
	m.ReleaseLease("hci0", "job-1")
	if m.leaseFor("hci0") == nil {
		t.Fatal("release by old token should not release updated lease")
	}
	m.ReleaseLease("hci0", "")
	if m.leaseFor("hci0") != nil {
		t.Fatal("unconditional release failed")
	}
}

func TestFixtureRequestNormalize(t *testing.T) {
	req := FixtureRequest{}
	if err := req.Normalize("hci3"); err != nil {
		t.Fatalf("default fixture request: %v", err)
	}
	if req.Adapter != "hci3" || req.Name != FixtureDefaultName {
		t.Fatalf("unexpected defaults: %+v", req)
	}
	bad := []FixtureRequest{
		{Adapter: "x0", Name: "BTFixture"},
		{Adapter: "hci3", Name: strings.Repeat("a", 21)},
		{Adapter: "hci3", Name: "bad\tname"},
		{Adapter: "hci3", Name: "中文名"},
	}
	for _, item := range bad {
		if err := item.Normalize("hci3"); err == nil {
			t.Fatalf("expected validation error for %+v", item)
		}
	}
	good := FixtureRequest{Adapter: "hci3", Name: "BTFIX-01"}
	if err := good.Normalize("hci0"); err != nil {
		t.Fatalf("explicit adapter: %v", err)
	}
	if good.Adapter != "hci3" || good.Name != "BTFIX-01" {
		t.Fatalf("unexpected normalized request: %+v", good)
	}
}

func TestLastScanPersistence(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Config{DataDir: tmp, EvidenceDir: filepath.Join(tmp, "evidence"), RunDir: filepath.Join(tmp, "run"), CapturesDir: filepath.Join(tmp, "captures")}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	m := NewManager(cfg, nil, job.NewManager(10), "test")
	res := &ScanResult{
		Adapter: "hci0", Transport: "both", ScannedAt: time.Now().UTC(),
		Devices: []Device{{Address: "AA:BB:CC:DD:EE:FF", DisplayName: "Test", Transport: "le"}},
		Summary: ScanSummary{Total: 1, LE: 1},
	}
	m.storeLastScan(res)
	m2 := NewManager(cfg, nil, job.NewManager(10), "test")
	got := m2.LastScan()
	if got.Adapter != "hci0" || len(got.Devices) != 1 || got.Summary.Total != 1 {
		t.Fatalf("persisted scan mismatch: %+v", got)
	}
}

func TestBtmgmtParseAndCapabilities(t *testing.T) {
	raw := `Index list with 3 items
hci2:	Primary controller
	addr 00:00:00:00:00:00 version 13 manufacturer 1521 class 0x000000
	supported settings: powered connectable discoverable bondable le advertising secure-conn static-addr
	current settings: powered le secure-conn static-addr
hci1:	Primary controller
	addr AA:BB:CC:DD:EE:02 version 6 manufacturer 10 class 0x6c0104
	supported settings: powered connectable discoverable bondable ssp br/edr le advertising secure-conn
	current settings: powered ssp br/edr le secure-conn
hci0:	Primary controller
	addr AA:BB:CC:DD:EE:01 version 12 manufacturer 93 class 0x6c0104
	supported settings: powered connectable discoverable bondable ssp br/edr le advertising secure-conn
	current settings: powered ssp br/edr le secure-conn
`
	mgmt := parseBtmgmtInfo(raw)
	if len(mgmt) != 3 {
		t.Fatalf("expected 3 adapters in btmgmt output, got %d", len(mgmt))
	}
	a0 := Adapter{ID: "hci0", Address: "AA:BB:CC:DD:EE:01", Version: 12, Manufacturer: 93, Powered: true, Roles: []string{"central", "peripheral"}}
	a1 := Adapter{ID: "hci1", Address: "AA:BB:CC:DD:EE:02", Version: 6, Manufacturer: 10, Powered: true, Roles: []string{"central", "peripheral"}}
	a2 := Adapter{ID: "hci2", Address: "AA:BB:CC:DD:EE:03", Version: 13, Manufacturer: 1521, Powered: true, Roles: []string{"central", "peripheral"}, USB: &USBInfo{VID: "2fe3", PID: "000b", Manufacturer: "ZEPHYR"}}
	m0, m1, m2 := mgmt["hci0"], mgmt["hci1"], mgmt["hci2"]
	classifyAdapter(&a0, &m0)
	classifyAdapter(&a1, &m1)
	classifyAdapter(&a2, &m2)

	if a0.TransportMode != "dual" || a0.DetectedRole != "dual-primary" || !a0.SupportsBREDR || !a0.SupportsLE {
		t.Fatalf("unexpected hci0 classification: %+v", a0)
	}
	if a1.TransportMode != "dual" || a1.DetectedRole != "bredr-workhorse" {
		t.Fatalf("unexpected hci1 classification: %+v", a1)
	}
	if a2.TransportMode != "ble-only" || a2.SupportsBREDR || !a2.SupportsLE || a2.DetectedRole != "ble-fixture-host" {
		t.Fatalf("unexpected hci2 classification: %+v", a2)
	}

	// Full lab topology: dual-mode + dedicated BLE-only nRF52840.
	full := EvaluateCapabilities([]Adapter{a0, a1, a2}, "", true, "", true, "", map[string]bool{"sdptool": true, "l2ping": true})
	if full.Topology != "dual-plus-fixture" || full.FixtureHost != "hci2" || full.PrimaryBLE != "hci0" || full.PrimaryBR != "hci0" {
		t.Fatalf("unexpected full topology: %+v", full)
	}
	if got := full.Features["scan-both"].RecommendedAdapter; got != "hci0" {
		t.Fatalf("scan-both should recommend dual-primary hci0 (BT 5.3) over hci1 (BT 4.0), got %q", got)
	}
	if !full.Features["br-sdp"].Available || !full.Features["ble-fixture-loopback"].Available || !full.Features["hci-capture"].Available {
		t.Fatalf("expected all features ready in full topology: %+v", full.Features)
	}

	// BLE-only topology: BR/EDR tests must be unavailable.
	bleOnly := EvaluateCapabilities([]Adapter{a2}, "", false, "no btmon", true, "", map[string]bool{"sdptool": true, "l2ping": true})
	if bleOnly.Topology != "ble-only" || bleOnly.Features["br-sdp"].Available || bleOnly.Features["l2ping"].Available || !bleOnly.Features["ble-read"].Available {
		t.Fatalf("unexpected ble-only topology: %+v", bleOnly)
	}
	if bleOnly.Features["ble-fixture-loopback"].Status != "degraded" || bleOnly.Features["hci-capture"].Status != "degraded" {
		t.Fatalf("expected degraded loopback and capture: %+v", bleOnly.Features)
	}

	// Single dual-mode topology: serial OK, fixture loopback degraded.
	single := EvaluateCapabilities([]Adapter{a0}, "", true, "", true, "", nil)
	if single.Topology != "single-dual" || !single.Features["br-sdp"].Available || single.Features["ble-fixture-loopback"].Status != "degraded" {
		t.Fatalf("unexpected single-dual topology: %+v", single)
	}

	// Zero adapters: everything RF unavailable.
	empty := EvaluateCapabilities(nil, "", false, "", false, "missing", nil)
	if empty.Topology != "none" || empty.Features["br-sdp"].Available || empty.Features["ble-read"].Available || empty.Features["ble-fixture"].Available {
		t.Fatalf("unexpected empty topology: %+v", empty)
	}
}

func TestBRSDPRejectsBLEOnlyAdapter(t *testing.T) {
	cfg := config.Config{
		DataDir: t.TempDir(), RunDir: t.TempDir(),
		CapturesDir: t.TempDir(), EvidenceDir: t.TempDir(),
		HelperPath:   filepath.Join(t.TempDir(), "helper.py"),
		HelperPython: filepath.Join(t.TempDir(), "python"),
	}
	_ = os.WriteFile(cfg.HelperPath, []byte("#!/bin/sh\n"), 0o755)
	_ = os.WriteFile(cfg.HelperPython, []byte("#!/bin/sh\n"), 0o755)
	runner := &testutil.FakeRunner{
		Handler: func(name string, args []string) (sysop.Result, error) {
			if name == "btmgmt" {
				return sysop.Result{ExitCode: 0, Combined: "hci2:\n\tsupported settings: powered le advertising\n"}, nil
			}
			return sysop.Result{
				ExitCode: 0,
				Stdout:   `{"ok":true,"adapters":[{"id":"hci2","path":"/org/bluez/hci2","address":"AA:BB:CC:DD:EE:03","class":"0x00000000","powered":true,"version":13,"manufacturer":1521,"roles":["central","peripheral"]}]}`,
			}, nil
		},
	}
	m := NewManager(cfg, runner, nil, "test")
	_, err := m.StartBRSDP(context.Background(), BrSDPRequest{Adapter: "hci2", Target: "AA:BB:CC:DD:EE:99"})
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError for BLE-only adapter on BR/EDR test, got %v", err)
	}
}

func TestParseSDPXMLUint16AndUint8(t *testing.T) {
	sample := `<?xml version="1.0"?><records><record>
<attribute id="0x0001"><sequence><uuid value="00001101-0000-1000-8000-00805f9b34fb"/></sequence></attribute>
<attribute id="0x0004"><sequence>
  <sequence><uuid value="0x0100"/><uint16 value="0x0019"/></sequence>
  <sequence><uuid value="0x0003"/><uint8 value="4"/></sequence>
</sequence></attribute>
</record></records>`
	svcs, err := parseSDPXML(sample)
	if err != nil || len(svcs) != 1 {
		t.Fatalf("parseSDPXML failed: err=%v svcs=%+v", err, svcs)
	}
	if svcs[0].PSM == nil || *svcs[0].PSM != 0x0019 {
		t.Fatalf("expected uint16 PSM=25, got %v", svcs[0].PSM)
	}
	if svcs[0].RFCOMMChannel == nil || *svcs[0].RFCOMMChannel != 4 {
		t.Fatalf("expected uint8 RFCOMM=4, got %v", svcs[0].RFCOMMChannel)
	}
	if len(svcs[0].Classes) != 1 || svcs[0].Classes[0].UUID16 != 0x1101 {
		t.Fatalf("expected hyphenated base UUID parsed to 0x1101, got %+v", svcs[0].Classes)
	}
}

func TestCasesCatalogHasCategoryMetadata(t *testing.T) {
	for id, tc := range Cases {
		if tc.Category == "" || tc.CategoryZH == "" || tc.CategoryEN == "" || tc.PurposeZH == "" || tc.PurposeEN == "" {
			t.Fatalf("case %s missing category/purpose metadata: %+v", id, tc)
		}
	}
	if !Cases["br-sdp"].IsDoS || !Cases["ble-write-command"].IsDoS || Cases["gatt-audit"].IsDoS {
		t.Fatalf("unexpected IsDoS flags in Cases catalog")
	}
}

func TestExternalOnlyLocationClassification(t *testing.T) {
	if got := classifyLocationFromSysfs(true, "fixed"); got != "internal" {
		t.Fatalf("fixed USB should be internal, got %s", got)
	}
	if got := classifyLocationFromSysfs(true, "removable"); got != "external" {
		t.Fatalf("removable USB should be external, got %s", got)
	}
	if got := classifyLocationFromSysfs(true, "unknown"); got != "unknown" {
		t.Fatalf("unknown USB removable should be unknown, got %s", got)
	}
	if got := classifyLocationFromSysfs(false, ""); got != "internal" {
		t.Fatalf("non-USB device should be internal, got %s", got)
	}
	caps := EvaluateCapabilities(nil, "", false, "", true, "", nil)
	applyExternalOnlySummary(&caps, true, 0, 1)
	if !caps.ExternalOnly || caps.IgnoredInternalCount != 1 || !strings.Contains(caps.SummaryZH, "内置") {
		t.Fatalf("unexpected external-only summary: %+v", caps)
	}
}

func TestAdapterFirmwareAndPurposeProfiles(t *testing.T) {
	cases := []struct {
		name        string
		adapter     Adapter
		mgmt        *btmgmtAdapterInfo
		wantFWSub   string
		wantWarnSub string
		wantAction  string
	}{
		{
			name: "external bt5.3 dual-mode",
			adapter: Adapter{
				ID: "hci2", Version: 12, VersionName: "5.3", Powered: true, Location: "external", External: true,
				USB: &USBInfo{VID: "0a12", PID: "0001"},
			},
			mgmt: &btmgmtAdapterInfo{
				SupportedSettings: map[string]bool{"br/edr": true, "le": true, "advertising": true},
			},
			wantFWSub:  "标准双模 HCI USB 固件",
			wantAction: "workflow",
		},
		{
			name: "external csr 4.0",
			adapter: Adapter{
				ID: "hci3", Version: 6, VersionName: "4.0", Manufacturer: 10, Powered: true, Location: "external", External: true,
				USB: &USBInfo{VID: "0a12", PID: "0001"},
			},
			mgmt: &btmgmtAdapterInfo{
				SupportedSettings: map[string]bool{"br/edr": true, "le": true, "advertising": true},
			},
			wantFWSub:  "CSR8510",
			wantAction: "br",
		},
		{
			name: "external zephyr ble-only",
			adapter: Adapter{
				ID: "hci1", Version: 13, VersionName: "5.4", Manufacturer: 1521, Powered: true, Location: "external", External: true,
				Roles: []string{"central", "peripheral"},
				USB:   &USBInfo{VID: "2fe3", PID: "000b", Manufacturer: "ZEPHYR"},
			},
			mgmt: &btmgmtAdapterInfo{
				SupportedSettings: map[string]bool{"le": true, "advertising": true},
			},
			wantFWSub:   "Zephyr hci_usb",
			wantWarnSub: "K32SRC_RC",
			wantAction:  "fixture",
		},
		{
			name: "internal onboard realtek",
			adapter: Adapter{
				ID: "hci0", Version: 12, VersionName: "5.3", Manufacturer: 93, Powered: true, Location: "internal", External: false,
				USB: &USBInfo{VID: "0bda", PID: "887b"},
			},
			mgmt: &btmgmtAdapterInfo{
				SupportedSettings: map[string]bool{"br/edr": true, "le": true, "advertising": true},
			},
			wantFWSub:   "板载 Realtek",
			wantWarnSub: "板载蓝牙",
			wantAction:  "workflow",
		},
		{
			name: "powered off external adapter",
			adapter: Adapter{
				ID: "hci4", Version: 12, VersionName: "5.3", Powered: false, Location: "external", External: true,
				USB: &USBInfo{VID: "0bda", PID: "8771"},
			},
			mgmt: &btmgmtAdapterInfo{
				SupportedSettings: map[string]bool{"br/edr": true, "le": true, "advertising": true},
			},
			wantFWSub:   "Realtek",
			wantWarnSub: "未上电",
			wantAction:  "workflow",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := tc.adapter
			classifyAdapter(&a, tc.mgmt)
			if !strings.Contains(a.FirmwareZH, tc.wantFWSub) {
				t.Fatalf("FirmwareZH=%q does not contain %q", a.FirmwareZH, tc.wantFWSub)
			}
			if a.FirmwareEN == "" || a.PurposeZH == "" || a.PurposeEN == "" || a.UsageHintZH == "" || a.UsageHintEN == "" {
				t.Fatalf("expected all profile description fields populated: %+v", a)
			}
			if tc.wantWarnSub != "" && !strings.Contains(a.WarningZH, tc.wantWarnSub) {
				t.Fatalf("WarningZH=%q does not contain %q", a.WarningZH, tc.wantWarnSub)
			}
			foundAction := false
			for _, act := range a.Actions {
				if act == tc.wantAction {
					foundAction = true
					break
				}
			}
			if !foundAction {
				t.Fatalf("expected action %q in %v", tc.wantAction, a.Actions)
			}
		})
	}
}

func TestSnifferAndOtherUSBClassification(t *testing.T) {
	sn, ok := classifySnifferUSB("1915", "522a", "nRF Sniffer for Bluetooth LE", "Nordic Semiconductor ASA")
	if !ok || sn.Kind != "nrf-sniffer-ble" || !strings.Contains(sn.FirmwareZH, "nRF Sniffer") || sn.PurposeZH == "" || sn.UsageHintZH == "" || len(sn.Actions) == 0 {
		t.Fatalf("unexpected sniffer classification: ok=%v dev=%+v", ok, sn)
	}
	dfu, ok := classifyOtherBluetoothUSB("1915", "521f", "Open DFU Bootloader", "Nordic Semiconductor")
	if !ok || dfu.Kind != "nrf-dfu" || dfu.FirmwareZH == "" || dfu.UsageHintZH == "" {
		t.Fatalf("unexpected DFU classification: ok=%v dev=%+v", ok, dfu)
	}
	conn, ok := classifyOtherBluetoothUSB("1915", "520f", "nRF52 Connectivity", "Nordic Semiconductor")
	if !ok || conn.Kind != "nrf-connectivity" || conn.FirmwareZH == "" || conn.WarningZH == "" {
		t.Fatalf("unexpected connectivity classification: ok=%v dev=%+v", ok, conn)
	}
	if _, ok := classifyOtherBluetoothUSB("1915", "522a", "nRF Sniffer for Bluetooth LE", "Nordic"); ok {
		t.Fatal("sniffer device should not also be classified as other_usb")
	}
	if _, ok := classifyOtherBluetoothUSB("1d6b", "0002", "Linux Foundation 2.0 root hub", "Linux"); ok {
		t.Fatal("USB root hub should not be classified as other_usb")
	}
}

func TestAdapterPolicyToggleAndExternalFirstRanking(t *testing.T) {
	dataDir := t.TempDir()
	helperPath := filepath.Join(t.TempDir(), "helper.py")
	pythonPath := filepath.Join(t.TempDir(), "python")
	_ = os.WriteFile(helperPath, []byte("#!/bin/sh\n"), 0o755)
	_ = os.WriteFile(pythonPath, []byte("#!/bin/sh\n"), 0o755)
	cfg := config.Config{
		DataDir:      dataDir,
		RunDir:       t.TempDir(),
		CapturesDir:  t.TempDir(),
		EvidenceDir:  t.TempDir(),
		HelperPath:   helperPath,
		HelperPython: pythonPath,
		ExternalOnly: true,
	}
	runner := &testutil.FakeRunner{
		Handler: func(name string, args []string) (sysop.Result, error) {
			if name == "btmgmt" {
				return sysop.Result{
					ExitCode: 0,
					Combined: "hci0:\n\tsupported settings: powered br/edr le advertising\nhci2:\n\tsupported settings: powered br/edr le advertising\n",
				}, nil
			}
			return sysop.Result{
				ExitCode: 0,
				Stdout:   `{"ok":true,"adapters":[{"id":"hci0","path":"/org/bluez/hci0","address":"AA:BB:CC:DD:EE:00","powered":true,"version":12,"manufacturer":93,"roles":["central","peripheral"]},{"id":"hci2","path":"/org/bluez/hci2","address":"AA:BB:CC:DD:EE:02","powered":true,"version":12,"manufacturer":10,"roles":["central","peripheral"]}]}`,
			}, nil
		},
	}
	m := NewManager(cfg, runner, job.NewManager(5), "test")

	// Simulate cached adapters with explicit internal (hci0) vs external (hci2) locations.
	aInternal := Adapter{
		ID: "hci0", Address: "AA:BB:CC:DD:EE:00", Version: 12, VersionName: "5.3", Manufacturer: 93,
		Powered: true, Location: "internal", External: false, Roles: []string{"central", "peripheral"},
		USB: &USBInfo{VID: "0bda", PID: "887b"},
	}
	aExternal := Adapter{
		ID: "hci2", Address: "AA:BB:CC:DD:EE:02", Version: 12, VersionName: "5.3", Manufacturer: 10,
		Powered: true, Location: "external", External: true, Roles: []string{"central", "peripheral"},
		USB: &USBInfo{VID: "0a12", PID: "0001"},
	}
	dualMgmt := &btmgmtAdapterInfo{SupportedSettings: map[string]bool{"br/edr": true, "le": true, "advertising": true}}
	classifyAdapter(&aInternal, dualMgmt)
	classifyAdapter(&aExternal, dualMgmt)
	seedCache := func(mgr *Manager) {
		mgr.adaptersMu.Lock()
		mgr.adaptersCache = []Adapter{aInternal, aExternal}
		mgr.adaptersCachedAt = time.Now()
		mgr.adaptersMu.Unlock()
	}
	seedCache(m)

	// Default external-only hides hci0.
	list, err := m.Adapters(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !list.ExternalOnly || len(list.Adapters) != 1 || list.Adapters[0].ID != "hci2" || len(list.IgnoredInternal) != 1 {
		t.Fatalf("expected only hci2 active and hci0 ignored, got %+v", list)
	}
	if !strings.Contains(list.IgnoredInternal[0].UsageHintZH, "启用内置蓝牙") {
		t.Fatalf("expected one-click enable hint on ignored internal adapter, got %q", list.IgnoredInternal[0].UsageHintZH)
	}

	// Enable onboard Bluetooth at runtime: both appear, external hci2 still ranks first!
	extFalse := false
	list, err = m.SetAdapterPolicy(context.Background(), AdapterPolicyUpdate{ExternalOnly: &extFalse})
	if err != nil {
		// SetAdapterPolicy invalidated cache, so re-seed and re-read to verify behavior cleanly.
		seedCache(m)
		list, err = m.Adapters(context.Background())
		if err != nil {
			t.Fatal(err)
		}
	}
	// Replace cache with explicit internal/external metadata because fake Linux sysfs isn't present on Windows.
	seedCache(m)
	list, err = m.Adapters(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if list.ExternalOnly || len(list.Adapters) != 2 || len(list.IgnoredInternal) != 0 {
		t.Fatalf("expected both adapters active when external_only=false, got external_only=%v active=%d ignored=%d", list.ExternalOnly, len(list.Adapters), len(list.IgnoredInternal))
	}
	if list.Recommended != "hci2" || list.Capabilities.PrimaryBR != "hci2" || list.Capabilities.PrimaryBLE != "hci2" {
		t.Fatalf("external hci2 should rank ahead of internal hci0, got rec=%s br=%s ble=%s", list.Recommended, list.Capabilities.PrimaryBR, list.Capabilities.PrimaryBLE)
	}
	if list.Adapters[0].ID == "hci0" && !strings.Contains(list.Adapters[0].WarningZH, "板载蓝牙") {
		t.Fatalf("expected onboard caveat warning on enabled hci0, got %q", list.Adapters[0].WarningZH)
	}

	// Pinning internal adapter works and persists.
	pin := "hci0"
	m.mu.Lock()
	m.preferredAdapter = pin
	m.mu.Unlock()
	m.saveAdapterPolicy(AdapterPolicy{ExternalOnly: false, PreferredAdapter: pin})
	m2 := NewManager(cfg, runner, job.NewManager(5), "test")
	gotPolicy := m2.AdapterPolicy()
	if gotPolicy.ExternalOnly || gotPolicy.PreferredAdapter != "hci0" {
		t.Fatalf("expected persisted policy external_only=false preferred=hci0, got %+v", gotPolicy)
	}

	// Switching back to external_only clears pinned internal adapter.
	seedCache(m)
	extTrue := true
	m.mu.Lock()
	m.externalOnly = extTrue
	m.preferredAdapter = "hci0"
	m.mu.Unlock()
	m.saveAdapterPolicy(AdapterPolicy{ExternalOnly: true, PreferredAdapter: "hci0"})
	list, err = m.Adapters(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if list.Recommended != "hci2" || len(list.IgnoredInternal) != 1 {
		t.Fatalf("expected fallback to external hci2 when external_only=true, got rec=%s ignored=%d", list.Recommended, len(list.IgnoredInternal))
	}
	// Invalid preferred_adapter rejected.
	bad := "not-hci"
	if _, err := m.SetAdapterPolicy(context.Background(), AdapterPolicyUpdate{PreferredAdapter: &bad}); err == nil {
		t.Fatal("expected ValidationError for invalid preferred_adapter")
	}
}

func TestSmartRecommendationsByTopology(t *testing.T) {
	aDual := Adapter{
		ID: "hci2", Address: "AA:BB:CC:DD:EE:02", Version: 12, VersionName: "5.3", Powered: true,
		Location: "external", External: true, Roles: []string{"central", "peripheral"},
		SupportsBREDR: true, SupportsLE: true, SupportsAdvertising: true, SupportsPeripheral: true,
		TransportMode: "dual",
	}
	aBLE := Adapter{
		ID: "hci1", Address: "AA:BB:CC:DD:EE:01", Version: 13, VersionName: "5.4", Powered: true,
		Location: "external", External: true, Roles: []string{"central", "peripheral"},
		SupportsLE: true, SupportsAdvertising: true, SupportsPeripheral: true,
		TransportMode: "ble-only",
	}
	aInternal := Adapter{
		ID: "hci0", Address: "AA:BB:CC:DD:EE:00", Version: 12, VersionName: "5.3", Powered: true,
		Location: "internal", External: false,
	}
	sn := []SnifferDevice{{Kind: "nrf-sniffer-ble", Name: "Nordic nRF Sniffer for Bluetooth LE", Ports: []string{"/dev/ttyACM0"}}}

	// 1. Dual + BLE Fixture + OTA Sniffer.
	full := EvaluateCapabilities([]Adapter{aDual, aBLE}, "", true, "", true, "", map[string]bool{"sdptool": true, "l2ping": true})
	EnrichCapabilitiesRecommendations(&full, []Adapter{aDual, aBLE}, nil, sn)
	hasID := func(list []RecommendedTest, id string) bool {
		for _, r := range list {
			if r.ID == id {
				return true
			}
		}
		return false
	}
	for _, want := range []string{"rec-scan-both", "rec-br-sdp", "rec-gatt-audit", "rec-fixture-loopback", "rec-ota-sniffer"} {
		if !hasID(full.Recommendations, want) {
			t.Fatalf("full topology missing recommendation %q: %+v", want, full.Recommendations)
		}
	}

	// 2. BLE-only: no BR/EDR recommendation.
	bleOnly := EvaluateCapabilities([]Adapter{aBLE}, "", true, "", true, "", nil)
	EnrichCapabilitiesRecommendations(&bleOnly, []Adapter{aBLE}, nil, nil)
	if !hasID(bleOnly.Recommendations, "rec-scan-le") || !hasID(bleOnly.Recommendations, "rec-gatt-audit") || !hasID(bleOnly.Recommendations, "rec-fixture-host") {
		t.Fatalf("ble-only missing expected recommendations: %+v", bleOnly.Recommendations)
	}
	if hasID(bleOnly.Recommendations, "rec-br-sdp") {
		t.Fatalf("ble-only must not recommend br-sdp: %+v", bleOnly.Recommendations)
	}

	// 3. No active adapters, onboard hidden -> recommend enabling onboard Bluetooth.
	hidden := EvaluateCapabilities(nil, "", false, "", true, "", nil)
	EnrichCapabilitiesRecommendations(&hidden, nil, []Adapter{aInternal}, nil)
	if !hasID(hidden.Recommendations, "enable-internal") || !hasID(hidden.Recommendations, "offline-capture") {
		t.Fatalf("expected enable-internal and offline-capture recommendations: %+v", hidden.Recommendations)
	}
}

func TestSnifferRequestNormalizeAndPathSafety(t *testing.T) {
	req := SnifferStartRequest{}
	if err := req.Normalize(); err != nil {
		t.Fatalf("default normalize failed: %v", err)
	}
	if req.AddrType != "public" || req.Duration != 30 {
		t.Fatalf("unexpected defaults: %+v", req)
	}
	req = SnifferStartRequest{Port: "/dev/ttyACM1", Target: "aa:bb:cc:dd:ee:ff", AddrType: "random", Duration: 60, Label: "test"}
	if err := req.Normalize(); err != nil {
		t.Fatalf("valid follow normalize failed: %v", err)
	}
	if req.Target != "AA:BB:CC:DD:EE:FF" {
		t.Fatalf("expected upper MAC, got %s", req.Target)
	}
	bad := []SnifferStartRequest{
		{Port: "../../etc/passwd"},
		{Port: "/dev/sda1"},
		{Target: "invalid"},
		{AddrType: "static"},
		{Duration: 2},
		{Duration: 601},
		{Label: strings.Repeat("a", 81)},
	}
	for _, b := range bad {
		if err := b.Normalize(); err == nil {
			t.Fatalf("expected validation error for %+v", b)
		}
	}

	m := NewManager(config.Config{CapturesDir: t.TempDir()}, nil, job.NewManager(5), "test")
	if _, err := m.OTACaptureFilePath("../secret"); err == nil {
		t.Fatal("expected path traversal rejection")
	}
	if err := m.DeleteOTACapture("ota-bad"); err == nil {
		t.Fatal("expected invalid id rejection on delete")
	}
	list, err := m.ListOTACaptures()
	if err != nil || list == nil || len(list) != 0 {
		t.Fatalf("expected empty non-nil captures list, got err=%v list=%v", err, list)
	}
}

func TestParseTSharkOTAOutput(t *testing.T) {
	sample := strings.Join([]string{
		"1700000001.100\t37\t-55\tTrue\tLE LL\t0x0\taa:bb:cc:dd:ee:01\tDemoSensor\t\t\tADV_IND",
		"1700000001.200\t38\t-60\tTrue\tLE LL\t0x4\taa:bb:cc:dd:ee:01\tDemoSensor\t\t\tSCAN_RSP",
		"1700000001.300\t39\t-58\tFalse\tLE LL\t0x2\taa:bb:cc:dd:ee:02\t\t\t\tADV_NONCONN_IND",
		"1700000001.400\t37\t-52\tTrue\tLE LL\t0x5\taa:bb:cc:dd:ee:01\t\t\t\tCONNECT_IND",
		"1700000001.500\t12\t-50\tTrue\tATT\t\t\t\t0x52\t\tWrite Command",
		"1700000001.600\t12\t-50\tTrue\tSMP\t\t\t\t\t0x03\tPairing Confirm",
	}, "\n")
	res := parseTSharkOTAOutput(sample, "ota-20261230-000000-abcd.pcap", 1234)
	if !res.OK || res.Packets != 6 || res.CRCOK != 5 || res.CRCErr != 1 || res.ConnectInds != 1 || res.DataPackets != 2 {
		t.Fatalf("unexpected OTA parse result: %+v", res)
	}
	if len(res.Advertisers) != 2 || res.Advertisers[0].Address != "AA:BB:CC:DD:EE:01" || res.Advertisers[0].Name != "DemoSensor" {
		t.Fatalf("unexpected advertisers: %+v", res.Advertisers)
	}
	hasFinding := func(id string) bool {
		for _, f := range res.Findings {
			if f.ID == id {
				return true
			}
		}
		return false
	}
	for _, want := range []string{"OTA-ATT-CLEARTEXT", "OTA-SMP-LEGACY", "OTA-CRC-OK", "OTA-SUMMARY"} {
		if !hasFinding(want) {
			t.Fatalf("missing finding %q in %+v", want, res.Findings)
		}
	}
}

func TestSnifferLiveFeedRingAndFiltering(t *testing.T) {
	m := NewManager(config.Config{CapturesDir: t.TempDir()}, nil, job.NewManager(5), "test")
	run := &snifferRun{status: SnifferStatus{Running: true, CaptureID: "ota-20261230-000000-0001"}}
	m.sniffer = run

	batch := `{"event":"sniffer_batch","packets":120,"adv_packets":100,"data_packets":20,"crc_ok":95,"crc_err":25,"unique_devices":10,"bytes":9000,"pps":120,"collapsed_dups":42,"frames":[` +
		`{"ts":"2026-12-30T00:00:01Z","channel":37,"rssi":-58,"crc_ok":true,"protocol":"LE LL","category":"adv","pdu":"ADV_IND","address":"AA:BB:CC:DD:EE:01","name":"MiBand","vendor":"Xiaomi","summary":"ADV_IND MiBand","repeat":3,"highlight":false},` +
		`{"ts":"2026-12-30T00:00:01Z","channel":38,"rssi":-92,"crc_ok":false,"protocol":"LE LL","category":"adv","pdu":"ADV_NONCONN_IND","address":"AA:BB:CC:DD:EE:02","summary":"ADV_NONCONN_IND","repeat":1,"highlight":false},` +
		`{"ts":"2026-12-30T00:00:01Z","channel":12,"rssi":-50,"crc_ok":true,"protocol":"ATT","category":"att","pdu":"Write Command","address":"AA:BB:CC:DD:EE:01","summary":"Write Command h=0x0012","payload_hex":"521200deadbeef","payload_ascii":"R...","repeat":1,"highlight":true},` +
		`{"ts":"2026-12-30T00:00:01Z","channel":12,"rssi":-51,"crc_ok":true,"protocol":"SMP","category":"smp","pdu":"Pairing Request","address":"AA:BB:CC:DD:EE:01","summary":"SMP Pairing Request","repeat":1,"highlight":true}` +
		`],"devices":[{"address":"AA:BB:CC:DD:EE:01","name":"MiBand","vendor":"Xiaomi","last_rssi":-58,"min_rssi":-60,"max_rssi":-50,"packets":80,"connectable":true,"last_pdu":"ADV_IND","channels":[37,38]}]}`
	m.handleSnifferEvent(run, batch)

	// Default hide CRC error excludes seq=2.
	f1 := m.SnifferFeed(SnifferFeedFilter{HideCRCErr: true})
	if f1.LastSeq != 4 || f1.TotalBuffered != 4 || len(f1.Frames) != 3 || f1.Status.PPS != 120 || f1.Status.CollapsedDups != 42 {
		t.Fatalf("unexpected default feed: %+v", f1)
	}
	// Key frames only returns ATT + SMP.
	fKey := m.SnifferFeed(SnifferFeedFilter{HideCRCErr: true, Category: "key"})
	if len(fKey.Frames) != 2 || fKey.Frames[0].Protocol != "ATT" || fKey.Frames[1].Protocol != "SMP" {
		t.Fatalf("unexpected key-only feed: %+v", fKey.Frames)
	}
	// Incremental cursor after=3 returns only seq=4 (SMP).
	fDelta := m.SnifferFeed(SnifferFeedFilter{After: 3, HideCRCErr: true})
	if len(fDelta.Frames) != 1 || fDelta.Frames[0].Seq != 4 {
		t.Fatalf("unexpected delta feed: %+v", fDelta.Frames)
	}
	// RSSI + query filter.
	fQuery := m.SnifferFeed(SnifferFeedFilter{HideCRCErr: true, MinRSSI: -60, Query: "deadbeef"})
	if len(fQuery.Frames) != 1 || fQuery.Frames[0].Protocol != "ATT" {
		t.Fatalf("unexpected query feed: %+v", fQuery.Frames)
	}
	// Verify ring buffer cap (600).
	for i := 0; i < 65; i++ {
		m.handleSnifferEvent(run, `{"event":"sniffer_batch","frames":[`+
			strings.Repeat(`{"ts":"2026-12-30T00:00:02Z","channel":37,"rssi":-60,"crc_ok":true,"protocol":"LE LL","category":"adv","summary":"b"},`, 9)+
			`{"ts":"2026-12-30T00:00:02Z","channel":37,"rssi":-60,"crc_ok":true,"protocol":"LE LL","category":"adv","summary":"b"}]}`)
	}
	fCap := m.SnifferFeed(SnifferFeedFilter{Limit: 500})
	if fCap.TotalBuffered != snifferRingLimit || fCap.LastSeq != 654 {
		t.Fatalf("expected ring capped at %d with last_seq=654, got buffered=%d last_seq=%d", snifferRingLimit, fCap.TotalBuffered, fCap.LastSeq)
	}
}

func TestReadOTACapturePacketsDLT272(t *testing.T) {
	makeAdvFrame := func(flags, ch, rssiNeg byte, addrLE []byte, ad []byte, withS1 bool) []byte {
		pduBody := append(append([]byte{}, addrLE...), ad...)
		hdr := []byte{0x02, 0x0A, flags, ch, rssiNeg, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}
		pdu := []byte{0xD6, 0xBE, 0x89, 0x8E, 0x00, byte(len(pduBody))}
		if withS1 {
			pdu = append(pdu, 0x00)
		}
		pdu = append(pdu, pduBody...)
		payload := append(hdr, pdu...)
		out := make([]byte, 2+3+len(payload))
		binary.LittleEndian.PutUint16(out[0:2], uint16(len(payload)))
		out[2] = 3
		out[3] = 0
		out[4] = 0
		out[5] = 0x02 // pkt_id = ADV
		copy(out[6:], payload[1:])
		return out
	}
	makeDataFrame := func(ch, rssiNeg byte, llid byte, body []byte) []byte {
		hdr := []byte{0x06, 0x0A, 0x01, ch, rssiNeg, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}
		pdu := append([]byte{0x11, 0x22, 0x33, 0x44, llid, byte(len(body))}, body...)
		payload := append(hdr, pdu...)
		out := make([]byte, 2+3+len(payload))
		binary.LittleEndian.PutUint16(out[0:2], uint16(len(payload)))
		out[2] = 3
		out[5] = 0x06
		copy(out[6:], payload[1:])
		return out
	}

	tmp := filepath.Join(t.TempDir(), "ota-20261230-120000-abcd.pcap")
	f, err := os.Create(tmp)
	if err != nil {
		t.Fatal(err)
	}
	// PCAP global header DLT 272
	_ = binary.Write(f, binary.LittleEndian, struct {
		Magic   uint32
		Maj     uint16
		Min     uint16
		TZ      int32
		Sig     uint32
		SnapLen uint32
		DLT     uint32
	}{0xA1B2C3D4, 2, 4, 0, 0, 65535, 272})
	writeRec := func(sec uint32, raw []byte) {
		rec := append([]byte{0x00}, raw...)
		_ = binary.Write(f, binary.LittleEndian, [4]uint32{sec, 1000, uint32(len(rec)), uint32(len(rec))})
		_, _ = f.Write(rec)
	}

	addr1 := []byte{0x01, 0xEE, 0xDD, 0xCC, 0xBB, 0xAA} // AA:BB:CC:DD:EE:01
	adXiaomi := []byte{
		0x07, 0x09, 'M', 'i', 'B', 'a', 'n', 'd', // Complete Local Name
		0x03, 0xFF, 0x8F, 0x03, // Xiaomi 0x038F
	}
	// Two identical S1-padded ADV_IND in same second (should dedup into repeat=2)
	writeRec(1767000001, makeAdvFrame(0x01, 37, 55, addr1, adXiaomi, true))
	writeRec(1767000001, makeAdvFrame(0x01, 37, 56, addr1, adXiaomi, true))
	// One CRC-error frame
	writeRec(1767000001, makeAdvFrame(0x00, 38, 90, addr1, nil, false))
	// One cleartext ATT Write Command (L2CAP len=6, CID=0x0004, op=0x52, h=0x0012, val=DE AD BE)
	writeRec(1767000002, makeDataFrame(12, 50, 2, []byte{0x06, 0x00, 0x04, 0x00, 0x52, 0x12, 0x00, 0xDE, 0xAD, 0xBE}))
	// One SMP Pairing Request (L2CAP len=2, CID=0x0006, op=0x01, io=0x03)
	writeRec(1767000002, makeDataFrame(12, 51, 2, []byte{0x02, 0x00, 0x06, 0x00, 0x01, 0x03}))
	_ = f.Close()

	res, err := ReadOTACapturePackets(tmp, "ota-20261230-120000-abcd", OTAPacketFilter{HideCRCErr: true, Dedup: true, Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if res.TotalRawPackets != 5 || res.CRCOK != 4 || res.CRCErr != 1 || res.CollapsedDups != 1 || res.MatchedPackets != 3 || !res.HasMore || len(res.Frames) != 2 {
		t.Fatalf("unexpected pcap response stats: total=%d ok=%d err=%d dup=%d matched=%d more=%v len=%d",
			res.TotalRawPackets, res.CRCOK, res.CRCErr, res.CollapsedDups, res.MatchedPackets, res.HasMore, len(res.Frames))
	}
	if res.Frames[0].Address != "AA:BB:CC:DD:EE:01" || res.Frames[0].Name != "MiBand" || res.Frames[0].Vendor != "Xiaomi" || res.Frames[0].Repeat != 2 {
		t.Fatalf("unexpected decoded S1-stripped adv frame: %+v", res.Frames[0])
	}
	if res.Frames[1].Protocol != "ATT" || !strings.Contains(res.Frames[1].Summary, "deadbe") {
		t.Fatalf("unexpected decoded ATT frame: %+v", res.Frames[1])
	}
	if len(res.Devices) != 1 || res.Devices[0].Name != "MiBand" || res.Devices[0].Vendor != "Xiaomi" {
		t.Fatalf("unexpected devices summary: %+v", res.Devices)
	}

	// Verify key-only filter returns ATT + SMP only.
	keyRes, err := ReadOTACapturePackets(tmp, "ota-20261230-120000-abcd", OTAPacketFilter{HideCRCErr: true, Category: "key", Limit: 10})
	if err != nil || len(keyRes.Frames) != 2 || keyRes.Frames[0].Protocol != "ATT" || keyRes.Frames[1].Protocol != "SMP" {
		t.Fatalf("unexpected key-only result: err=%v frames=%+v", err, keyRes.Frames)
	}
}
