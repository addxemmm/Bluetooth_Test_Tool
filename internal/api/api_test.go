package api

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/addxemmm/bluetooth-test-tool/internal/bluetooth"
	"github.com/addxemmm/bluetooth-test-tool/internal/config"
	"github.com/addxemmm/bluetooth-test-tool/internal/job"
	"github.com/addxemmm/bluetooth-test-tool/internal/sysop"
	"github.com/addxemmm/bluetooth-test-tool/internal/system"
	"github.com/addxemmm/bluetooth-test-tool/internal/testutil"
)

const fakeAdaptersJSON = `{"ok":true,"adapters":[{"id":"hci0","path":"/org/bluez/hci0","address":"AA:BB:CC:DD:EE:00","name":"test-host","alias":"test-host","class":"0x006c0104","powered":true,"discoverable":false,"pairable":false,"discovering":false,"discoverable_timeout":180,"pairable_timeout":0,"modalias":"usb:v1D6Bp0246d0548","version":12,"manufacturer":93,"uuids":[],"roles":["central","peripheral"]}]}`

const fakeScanJSON = `{"ok":true,"adapter":"hci0","transport":"le","duration_ms":3001,"powered_on":false,"devices":[{"address":"AA:BB:CC:DD:EE:01","name":"Sensor","alias":"Sensor","display_name":"Sensor","address_type":"public","transport":"le","rssi":-55,"has_rssi":true,"tx_power":null,"class":"","icon":"","paired":false,"bonded":false,"trusted":false,"blocked":false,"connected":false,"legacy_pairing":false,"services_resolved":false,"uuids":[],"manufacturer_data":{"0x004c":"0215"},"service_data":{},"advertising_flags":"","appearance":null}]}`

const fakeGATTJSON = `{"ok":true,"address":"AA:BB:CC:DD:EE:01","adapter":"hci0","name":"Sensor","services":[{"uuid":"0000180f-0000-1000-8000-00805f9b34fb","description":"Battery Service","handle":1,"characteristics":[{"uuid":"00002a19-0000-1000-8000-00805f9b34fb","description":"Battery Level","handle":3,"properties":["read","notify"],"max_write_without_response_size":0,"descriptors":[]}]}],"read_audit":[],"audit":false}`

const fakeSDPXML = `<?xml version="1.0" encoding="UTF-8"?>
<records><record>
<attribute id="0x0000"><uint32 value="0x10005"/></attribute>
<attribute id="0x0001"><sequence><uuid value="0x1101"/></sequence></attribute>
<attribute id="0x0004"><sequence><sequence><uuid value="0x0100"/><uint32 value="0x0001"/></sequence><sequence><uuid value="0x0003"/><uint32 value="0x0003"/></sequence></sequence></attribute>
<attribute id="0x0100"><text value="Serial Port"/></attribute>
</record></records>`

func newTestServer(t *testing.T, token string) (*Server, *testutil.FakeRunner) {
	t.Helper()
	tmp := t.TempDir()
	cfg := config.Config{
		ListenAddr: "127.0.0.1:0", APIToken: token,
		DataDir: tmp, EvidenceDir: filepath.Join(tmp, "evidence"),
		CapturesDir: filepath.Join(tmp, "captures"), RunDir: filepath.Join(tmp, "run"),
		MaxUpload: 1 << 20, EnableCapture: true,
		HelperTimeout: 5 * time.Second, CaptureStartGrace: 50 * time.Millisecond,
	}
	helperPath := filepath.Join(tmp, "bt_helper.py")
	pythonPath := filepath.Join(tmp, "python")
	for _, p := range []string{helperPath, pythonPath} {
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cfg.HelperPath = helperPath
	cfg.HelperPython = pythonPath
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	paths := map[string]string{}
	for _, name := range []string{"bluetoothctl", "btmgmt", "btmon", "sdptool", "l2ping", "python3", "hciconfig", "lsusb", "tcpdump", "tshark", "ip"} {
		paths[name] = "/usr/bin/" + name
	}
	fake := &testutil.FakeRunner{Paths: paths}
	fake.Handler = func(name string, args []string) (sysop.Result, error) {
		if name == pythonPath {
			if len(args) > 0 && args[0] == "-c" {
				return sysop.Result{Stdout: "3.0.2\n"}, nil
			}
			sub := ""
			for _, a := range args {
				switch a {
				case "adapters", "scan", "gatt-inspect":
					sub = a
				}
			}
			switch sub {
			case "adapters":
				return sysop.Result{Stdout: fakeAdaptersJSON}, nil
			case "scan":
				return sysop.Result{Stdout: fakeScanJSON}, nil
			case "gatt-inspect":
				return sysop.Result{Stdout: fakeGATTJSON}, nil
			}
			return sysop.Result{ExitCode: 1, Stderr: "unexpected helper invocation"}, nil
		}
		if name == "sdptool" {
			return sysop.Result{Stdout: fakeSDPXML}, nil
		}
		switch name {
		case "bluetoothctl":
			return sysop.Result{Stdout: "bluetoothctl ver 5.72\n"}, nil
		default:
			return sysop.Result{Stdout: name + " version 1.0\n"}, nil
		}
	}
	jobs := job.NewManager(20)
	bt := bluetooth.NewManager(cfg, fake, jobs, "0.1.0-test")
	sys := system.New(cfg, fake, "0.1.0-test", bt)
	srv := New(cfg, "0.1.0-test", jobs, bt, sys, fake)
	return srv, fake
}

func doJSON(t *testing.T, h http.Handler, method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(data)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodeBody(t *testing.T, rec *httptest.ResponseRecorder, dst any) {
	t.Helper()
	if err := json.Unmarshal(rec.Body.Bytes(), dst); err != nil {
		t.Fatalf("decode response %q: %v", rec.Body.String(), err)
	}
}

func TestHealthAndTokenAuth(t *testing.T) {
	srv, _ := newTestServer(t, "secret")
	h := srv.Handler()

	rec := doJSON(t, h, "GET", "/api/v1/health", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("health status %d: %s", rec.Code, rec.Body.String())
	}
	var health map[string]any
	decodeBody(t, rec, &health)
	if health["status"] != "ok" || health["version"] != "0.1.0-test" {
		t.Fatalf("unexpected health: %+v", health)
	}

	rec = doJSON(t, h, "GET", "/api/v1/adapters", nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", rec.Code)
	}
	rec = doJSON(t, h, "GET", "/api/v1/adapters", nil, map[string]string{"Authorization": "Bearer secret"})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with bearer token, got %d: %s", rec.Code, rec.Body.String())
	}
	var list bluetooth.AdapterList
	decodeBody(t, rec, &list)
	if len(list.Adapters) != 1 || list.Adapters[0].ID != "hci0" || list.Adapters[0].VersionName != "5.3" {
		t.Fatalf("unexpected adapters: %+v", list)
	}
	if list.Sniffers == nil {
		t.Fatalf("expected sniffers to marshal as [] rather than null: %s", rec.Body.String())
	}
	if !list.Adapters[0].Recommended || list.Recommended != "hci0" || list.Default != "hci0" {
		t.Fatalf("unexpected recommended/default: %+v", list)
	}
	if list.Adapters[0].TransportMode != "dual" || list.Capabilities.Topology != "single-dual" {
		t.Fatalf("expected dual adapter and single-dual topology, got mode=%q topology=%q", list.Adapters[0].TransportMode, list.Capabilities.Topology)
	}
	if len(list.Capabilities.Features) == 0 || !list.Capabilities.Features["br-sdp"].IsDoS || list.Capabilities.Features["gatt-audit"].IsDoS {
		t.Fatalf("unexpected capability features: %+v", list.Capabilities.Features)
	}
}

func TestScanInspectAndLatest(t *testing.T) {
	srv, _ := newTestServer(t, "")
	h := srv.Handler()

	rec := doJSON(t, h, "POST", "/api/v1/scan", map[string]any{"adapter": "hci0", "transport": "le", "duration": 3}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("scan status %d: %s", rec.Code, rec.Body.String())
	}
	var scan bluetooth.ScanResult
	decodeBody(t, rec, &scan)
	if len(scan.Devices) != 1 || scan.Devices[0].Address != "AA:BB:CC:DD:EE:01" || scan.Devices[0].Vendor != "Apple" {
		t.Fatalf("unexpected scan devices: %+v", scan.Devices)
	}
	if scan.Summary.LE != 1 || scan.Summary.Total != 1 || len(scan.Findings) == 0 {
		t.Fatalf("unexpected scan summary/findings: %+v %+v", scan.Summary, scan.Findings)
	}

	rec = doJSON(t, h, "GET", "/api/v1/scan/latest", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("latest status %d", rec.Code)
	}
	var latest bluetooth.ScanResult
	decodeBody(t, rec, &latest)
	if latest.Adapter != "hci0" || len(latest.Devices) != 1 {
		t.Fatalf("unexpected latest scan: %+v", latest)
	}
	if _, err := os.Stat(filepath.Join(srv.cfg.DataDir, "scans", "latest.json")); err != nil {
		t.Fatalf("latest scan was not persisted: %v", err)
	}

	// Cross-origin mutation is blocked before reaching handlers.
	rec = doJSON(t, h, "POST", "/api/v1/scan", map[string]any{"adapter": "hci0", "transport": "le", "duration": 3}, map[string]string{"Origin": "http://evil.example"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected cross-origin 403, got %d", rec.Code)
	}

	// BLE inspect via helper.
	rec = doJSON(t, h, "POST", "/api/v1/inspect", map[string]any{"adapter": "hci0", "address": "AA:BB:CC:DD:EE:01", "transport": "le"}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("inspect LE status %d: %s", rec.Code, rec.Body.String())
	}
	var ins bluetooth.InspectResult
	decodeBody(t, rec, &ins)
	if ins.Transport != "le" || ins.GATT == nil || len(ins.GATT.Services) != 1 || ins.Security != "pass" {
		t.Fatalf("unexpected LE inspect: %+v", ins)
	}
	if len(ins.Findings) == 0 || ins.Findings[len(ins.Findings)-1].ID != "GATT-NOTIFY-CHARACTERISTICS" {
		t.Fatalf("expected GATT notify characteristic finding: %+v", ins.Findings)
	}

	// BR/EDR inspect via sdptool XML.
	rec = doJSON(t, h, "POST", "/api/v1/inspect", map[string]any{"adapter": "hci0", "address": "AA:BB:CC:DD:EE:01", "transport": "bredr"}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("inspect BR status %d: %s", rec.Code, rec.Body.String())
	}
	var br bluetooth.InspectResult
	decodeBody(t, rec, &br)
	if br.Transport != "bredr" || br.SDP == nil || len(br.SDP.Services) != 1 || br.SDP.Services[0].Name != "Serial Port" {
		t.Fatalf("unexpected BR inspect: %+v", br)
	}
	if br.Security != "warn" {
		t.Fatalf("expected warn for SPP exposure, got %s", br.Security)
	}
	foundSPP := false
	for _, f := range br.Findings {
		if f.ID == "SDP-PROFILE-0x1101" {
			foundSPP = true
		}
	}
	if !foundSPP {
		t.Fatalf("expected SPP finding, got %+v", br.Findings)
	}

	// Invalid address must be rejected before any helper call.
	rec = doJSON(t, h, "POST", "/api/v1/inspect", map[string]any{"adapter": "hci0", "address": "nope", "transport": "le"}, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid address, got %d", rec.Code)
	}
}

func TestTestValidationAndLeaseConflict(t *testing.T) {
	srv, _ := newTestServer(t, "")
	h := srv.Handler()

	// Missing confirmation for fixture write.
	rec := doJSON(t, h, "POST", "/api/v1/tests/ble-write-command", map[string]any{"target": "AA:BB:CC:DD:EE:01"}, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 without fixture confirmation, got %d: %s", rec.Code, rec.Body.String())
	}
	// Missing generic write confirmation.
	rec = doJSON(t, h, "POST", "/api/v1/tests/ble-write", map[string]any{
		"target": "AA:BB:CC:DD:EE:01", "characteristic": "0x2a00", "payload_hex": "01", "mode": "without",
	}, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 without generic write confirmation, got %d", rec.Code)
	}
	// Invalid BLE read characteristic.
	rec = doJSON(t, h, "POST", "/api/v1/tests/ble-read", map[string]any{"target": "AA:BB:CC:DD:EE:01", "characteristic": "bad"}, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad characteristic, got %d", rec.Code)
	}
	// Lease conflict returns 409 and no job is created.
	if err := srv.bt.AcquireLease("hci0", "holder-job", "br-sdp", "busy test"); err != nil {
		t.Fatal(err)
	}
	rec = doJSON(t, h, "POST", "/api/v1/tests/br-sdp", map[string]any{"target": "AA:BB:CC:DD:EE:01"}, nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 while adapter leased, got %d: %s", rec.Code, rec.Body.String())
	}
	srv.bt.ReleaseLease("hci0", "holder-job")
	if list := srv.jobs.List(""); len(list) != 0 {
		t.Fatalf("rejected requests must not start jobs: %+v", list)
	}
}

func TestJobsAPI(t *testing.T) {
	srv, _ := newTestServer(t, "")
	h := srv.Handler()
	j := srv.jobs.Start(context.Background(), "br-sdp", "SDP test", "echo test", job.Spec{}, func(ctx context.Context, j *job.Job) (map[string]any, error) {
		j.Logf("hello from job")
		<-ctx.Done()
		return map[string]any{"partial": true}, ctx.Err()
	})
	if j == nil {
		t.Fatal("failed to start job")
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		rec := doJSON(t, h, "GET", "/api/v1/jobs/"+j.ID()+"/log?offset=0", nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("job log status %d", rec.Code)
		}
		var body struct {
			Chunk string `json:"chunk"`
		}
		decodeBody(t, rec, &body)
		if strings.Contains(body.Chunk, "hello from job") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("job log never contained expected line")
		}
		time.Sleep(20 * time.Millisecond)
	}
	rec := doJSON(t, h, "GET", "/api/v1/jobs", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("jobs list status %d", rec.Code)
	}
	rec = doJSON(t, h, "DELETE", "/api/v1/jobs/"+j.ID(), nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("stop status %d: %s", rec.Code, rec.Body.String())
	}
	deadline = time.Now().Add(2 * time.Second)
	for {
		snap := j.Snapshot()
		if snap.Status != job.StatusRunning {
			if snap.Status != job.StatusCanceled {
				t.Fatalf("expected canceled, got %s", snap.Status)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("job did not stop")
		}
		time.Sleep(20 * time.Millisecond)
	}
	rec = doJSON(t, h, "GET", "/api/v1/jobs/does-not-exist", nil, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown job, got %d", rec.Code)
	}
}

func buildTestBTSnoop() []byte {
	var out []byte
	hdr := make([]byte, 16)
	copy(hdr, []byte("btsnoop\x00"))
	binary.BigEndian.PutUint32(hdr[8:12], 1)
	binary.BigEndian.PutUint32(hdr[12:16], 1001)
	out = append(out, hdr...)
	pkt := []byte{0x01, 0x03, 0x0C, 0x00}
	rec := make([]byte, 24)
	binary.BigEndian.PutUint32(rec[0:4], uint32(len(pkt)))
	binary.BigEndian.PutUint32(rec[4:8], uint32(len(pkt)))
	binary.BigEndian.PutUint64(rec[16:24], uint64(1767225600)*1_000_000)
	out = append(out, rec...)
	out = append(out, pkt...)
	return out
}

func TestBTSnoopUploadAndRunsEmpty(t *testing.T) {
	srv, _ := newTestServer(t, "")
	h := srv.Handler()

	rec := doJSON(t, h, "GET", "/api/v1/runs", nil, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"runs":[]`) {
		t.Fatalf("unexpected runs response: %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, "GET", "/api/v1/runs/not-a-run", nil, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid run id, got %d", rec.Code)
	}

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", "test.btsnoop")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(buildTestBTSnoop()); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/api/v1/analysis/btsnoop", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("upload status %d: %s", rec.Code, rec.Body.String())
	}
	var res bluetooth.HCIResult
	decodeBody(t, rec, &res)
	if !res.OK || res.Packets != 1 || res.HCI.Commands != 1 || res.TopCommands[0].Name != "Reset" {
		t.Fatalf("unexpected btsnoop analysis: %+v", res)
	}

	// Garbage upload is rejected with a 400.
	buf.Reset()
	mw = multipart.NewWriter(&buf)
	fw, _ = mw.CreateFormFile("file", "bad.btsnoop")
	_, _ = fw.Write([]byte("garbage"))
	_ = mw.Close()
	req = httptest.NewRequest("POST", "/api/v1/analysis/btsnoop", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad capture, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestFixtureStatusAndValidation(t *testing.T) {
	srv, _ := newTestServer(t, "")
	h := srv.Handler()

	rec := doJSON(t, h, "GET", "/api/v1/fixture", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("fixture status %d: %s", rec.Code, rec.Body.String())
	}
	var st bluetooth.FixtureStatus
	decodeBody(t, rec, &st)
	if st.Running || st.ServiceUUID != bluetooth.FixtureServiceUUID || st.CharacteristicUUID != bluetooth.FixtureCharacteristicUUID {
		t.Fatalf("unexpected default fixture status: %+v", st)
	}

	rec = doJSON(t, h, "POST", "/api/v1/fixture/start", map[string]any{"adapter": "bad", "name": "BTFixture"}, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid adapter, got %d: %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, "POST", "/api/v1/fixture/start", map[string]any{"adapter": "hci0", "name": strings.Repeat("x", 21)}, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for long fixture name, got %d: %s", rec.Code, rec.Body.String())
	}

	if err := srv.bt.AcquireLease("hci0", "other-job", "scan", "扫描"); err != nil {
		t.Fatal(err)
	}
	rec = doJSON(t, h, "POST", "/api/v1/fixture/start", map[string]any{"adapter": "hci0", "name": "BTFixture"}, nil)
	srv.bt.ReleaseLease("hci0", "other-job")
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 while adapter leased, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = doJSON(t, h, "GET", "/api/v1/fixture/log", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("fixture log status %d: %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, "POST", "/api/v1/fixture/stop", map[string]any{}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("fixture stop status %d: %s", rec.Code, rec.Body.String())
	}
}

func TestSystemEndpoint(t *testing.T) {
	srv, _ := newTestServer(t, "")
	h := srv.Handler()
	rec := doJSON(t, h, "GET", "/api/v1/system", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("system status %d: %s", rec.Code, rec.Body.String())
	}
	var snap system.Snapshot
	decodeBody(t, rec, &snap)
	if snap.Version != "0.1.0-test" || len(snap.Tools) == 0 || len(snap.Adapters) != 1 {
		t.Fatalf("unexpected system snapshot: %+v", snap)
	}
	if !snap.Helper.Available || !strings.Contains(snap.Helper.Version, "bleak") {
		t.Fatalf("expected helper available, got %+v", snap.Helper)
	}
}

func TestAdapterPolicyAPI(t *testing.T) {
	srv, _ := newTestServer(t, "")
	h := srv.Handler()

	// Invalid preferred_adapter rejected with 400.
	rec := doJSON(t, h, "POST", "/api/v1/adapters/policy", map[string]any{"preferred_adapter": "bad"}, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid preferred_adapter, got %d: %s", rec.Code, rec.Body.String())
	}

	// Valid policy update returns updated AdapterList with external_only reflected.
	rec = doJSON(t, h, "POST", "/api/v1/adapters/policy", map[string]any{"external_only": false}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for adapter policy update, got %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		ExternalOnly bool `json:"external_only"`
		Capabilities struct {
			Recommendations []bluetooth.RecommendedTest `json:"recommendations"`
		} `json:"capabilities"`
	}
	decodeBody(t, rec, &body)
	if body.ExternalOnly {
		t.Fatalf("expected external_only=false in response, got true")
	}
	if len(body.Capabilities.Recommendations) == 0 {
		t.Fatalf("expected smart recommendations in policy response")
	}
}

func TestSnifferAPIEndpoints(t *testing.T) {
	srv, _ := newTestServer(t, "")
	h := srv.Handler()

	rec := doJSON(t, h, "GET", "/api/v1/sniffer", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /sniffer status %d: %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, "GET", "/api/v1/sniffer/captures", nil, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"captures":[]`) {
		t.Fatalf("GET /sniffer/captures unexpected: %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, "GET", "/api/v1/sniffer/feed?after=0&hide_crc_err=1&min_rssi=-75&category=key", nil, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"frames":[]`) || !strings.Contains(rec.Body.String(), `"devices":[]`) {
		t.Fatalf("GET /sniffer/feed unexpected: %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, "POST", "/api/v1/sniffer/start", map[string]any{"port": "/dev/bad", "duration": 10}, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid sniffer port, got %d: %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, "POST", "/api/v1/sniffer/stop", map[string]any{}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /sniffer/stop status %d: %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, "POST", "/api/v1/analysis/ota", map[string]any{"capture_id": "../bad"}, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid capture_id, got %d: %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, "GET", "/api/v1/sniffer/captures/bad-id/packets", nil, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid packets capture id, got %d: %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, "GET", "/api/v1/sniffer/captures/ota-20261230-000000-abcd/packets", nil, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing capture packets, got %d: %s", rec.Code, rec.Body.String())
	}
}
