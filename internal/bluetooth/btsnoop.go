package bluetooth

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"
)

// NameCount is a labelled counter used in HCI capture summaries.
type NameCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// HCICounts summarizes HCI packet classes.
type HCICounts struct {
	Commands int `json:"commands"`
	Events   int `json:"events"`
	ACL      int `json:"acl"`
	SCO      int `json:"sco"`
	ISO      int `json:"iso"`
	Other    int `json:"other"`
}

// HCIResult is the result of parsing a btsnoop capture.
type HCIResult struct {
	OK          bool        `json:"ok"`
	Format      string      `json:"format"`
	Version     uint32      `json:"version"`
	Datalink    uint32      `json:"datalink"`
	Packets     int         `json:"packets"`
	Bytes       int64       `json:"bytes"`
	HCI         HCICounts   `json:"hci"`
	TopCommands []NameCount `json:"top_commands"`
	TopEvents   []NameCount `json:"top_events"`
	LEMeta      []NameCount `json:"le_meta"`
	ATTOps      []NameCount `json:"att_ops"`
	SMPOps      []NameCount `json:"smp_ops"`
	FirstTS     string      `json:"first_ts"`
	LastTS      string      `json:"last_ts"`
	Warnings    []string    `json:"warnings"`
}

const btsnoopHeaderSize = 16

var hciCommandNames = map[uint16]string{
	0x0401: "Inquiry",
	0x0402: "Inquiry Cancel",
	0x0405: "Create Connection",
	0x0406: "Disconnect",
	0x0408: "Create Connection Cancel",
	0x0409: "Accept Connection Request",
	0x0419: "Remote Name Request",
	0x041F: "Read Remote Supported Features",
	0x0420: "Read Remote Extended Features",
	0x0423: "Read Remote Version Information",
	0x0428: "Setup Synchronous Connection",
	0x0429: "Accept Synchronous Connection",
	0x0C01: "Set Event Mask",
	0x0C03: "Reset",
	0x0C05: "Set Event Filter",
	0x0C13: "Write Local Name",
	0x0C14: "Read Local Name",
	0x0C16: "Read Connection Accept Timeout",
	0x0C1A: "Write Scan Enable",
	0x0C1C: "Write Page Timeout",
	0x0C24: "Write Class of Device",
	0x0C25: "Write Voice Setting",
	0x0C33: "Write Simple Pairing Mode",
	0x0C52: "Read Page Scan Activity",
	0x0C56: "Write Secure Connections Host Support",
	0x0C5A: "Read Local OOB Extended Data",
	0x0C5B: "Write Secure Connections Host Support",
	0x1001: "Read Local Version Information",
	0x1002: "Read Local Supported Commands",
	0x1003: "Read Local Supported Features",
	0x1004: "Read Local Extended Features",
	0x1005: "Read Buffer Size",
	0x1009: "Read BD_ADDR",
	0x1405: "Read RSSI",
	0x1406: "Read Link Quality",
	0x2002: "LE Read Buffer Size",
	0x2003: "LE Read Local Supported Features",
	0x2005: "LE Set Random Address",
	0x2006: "LE Set Advertising Parameters",
	0x2007: "LE Read Advertising Physical Channel TX Power",
	0x2008: "LE Set Advertising Data",
	0x2009: "LE Set Scan Response Data",
	0x200A: "LE Set Advertising Enable",
	0x200B: "LE Set Scan Parameters",
	0x200C: "LE Set Scan Enable",
	0x200D: "LE Create Connection",
	0x200E: "LE Create Connection Cancel",
	0x200F: "LE Read Filter Accept List Size",
	0x2010: "LE Clear Filter Accept List",
	0x2011: "LE Add Device To Filter Accept List",
	0x2012: "LE Remove Device From Filter Accept List",
	0x2013: "LE Connection Update",
	0x2015: "LE Set Host Channel Classification",
	0x2016: "LE Read Remote Features",
	0x201A: "LE Encrypt",
	0x201B: "LE Rand",
	0x201C: "LE Start Encryption",
	0x201D: "LE Long Term Key Request Reply",
	0x201E: "LE Long Term Key Request Negative Reply",
	0x2020: "LE Read Supported States",
	0x2021: "LE Test End",
	0x2022: "LE Set Data Length",
	0x2023: "LE Read Suggested Default Data Length",
	0x2024: "LE Write Suggested Default Data Length",
	0x2025: "LE Read Local P-256 Public Key",
	0x2026: "LE Generate DHKey",
	0x2027: "LE Read Maximum Data Length",
	0x2029: "LE Read PHY",
	0x2035: "LE Set Advertising Set Random Address",
	0x2036: "LE Set Extended Advertising Parameters",
	0x2037: "LE Set Extended Advertising Data",
	0x2038: "LE Set Extended Scan Response Data",
	0x2039: "LE Set Extended Advertising Enable",
	0x2041: "LE Set Extended Scan Parameters",
	0x2042: "LE Set Extended Scan Enable",
	0x2043: "LE Extended Create Connection",
}

var hciEventNames = map[uint8]string{
	0x01: "Inquiry Complete",
	0x02: "Inquiry Result",
	0x03: "Connection Complete",
	0x04: "Connection Request",
	0x05: "Disconnection Complete",
	0x06: "Authentication Complete",
	0x07: "Remote Name Request Complete",
	0x08: "Encryption Change",
	0x09: "Change Connection Link Key Complete",
	0x0A: "Master Link Key Complete",
	0x0B: "Read Remote Supported Features Complete",
	0x0C: "Read Remote Version Information Complete",
	0x0D: "QoS Setup Complete",
	0x0E: "Command Complete",
	0x0F: "Command Status",
	0x10: "Hardware Error",
	0x11: "Flush Occurred",
	0x12: "Role Change",
	0x13: "Number Of Completed Packets",
	0x14: "Mode Change",
	0x15: "Return Link Keys",
	0x16: "PIN Code Request",
	0x17: "Link Key Request",
	0x18: "Link Key Notification",
	0x19: "Loopback Command",
	0x1A: "Data Buffer Overflow",
	0x1B: "Max Slots Change",
	0x1C: "Read Clock Offset Complete",
	0x1D: "Connection Packet Type Changed",
	0x1E: "QoS Violation",
	0x20: "Page Scan Repetition Mode Change",
	0x21: "Flow Specification Complete",
	0x22: "Inquiry Result with RSSI",
	0x23: "Read Remote Extended Features Complete",
	0x2C: "Synchronous Connection Complete",
	0x2D: "Synchronous Connection Changed",
	0x2E: "Sniff Subrating",
	0x2F: "Extended Inquiry Result",
	0x30: "Encryption Key Refresh Complete",
	0x31: "IO Capability Request",
	0x32: "IO Capability Response",
	0x33: "User Confirmation Request",
	0x34: "User Passkey Request",
	0x35: "Remote OOB Data Request",
	0x36: "Simple Pairing Complete",
	0x38: "Link Supervision Timeout Changed",
	0x39: "Enhanced Flush Complete",
	0x3B: "User Passkey Notification",
	0x3C: "Keypress Notification",
	0x3D: "Remote Host Supported Features Notification",
	0x3E: "LE Meta Event",
}

var leMetaNames = map[uint8]string{
	0x01: "LE Connection Complete",
	0x02: "LE Advertising Report",
	0x03: "LE Connection Update Complete",
	0x04: "LE Read Remote Features Complete",
	0x05: "LE Long Term Key Request",
	0x06: "LE Remote Connection Parameter Request",
	0x07: "LE Data Length Change",
	0x08: "LE Read Local P-256 Public Key Complete",
	0x09: "LE Generate DHKey Complete",
	0x0A: "LE Enhanced Connection Complete",
	0x0B: "LE Directed Advertising Report",
	0x0C: "LE PHY Update Complete",
	0x0D: "LE Extended Advertising Report",
	0x0E: "LE Periodic Advertising Sync Established",
	0x0F: "LE Periodic Advertising Report",
	0x10: "LE Periodic Advertising Sync Lost",
	0x11: "LE Scan Timeout",
	0x12: "LE Advertising Set Terminated",
	0x13: "LE Scan Request Received",
	0x14: "LE Channel Selection Algorithm",
}

var attOpNames = map[uint8]string{
	0x01: "Error Response",
	0x02: "MTU Exchange Request",
	0x03: "MTU Exchange Response",
	0x04: "Find Information Request",
	0x05: "Find Information Response",
	0x06: "Find By Type Value Request",
	0x07: "Find By Type Value Response",
	0x08: "Read By Type Request",
	0x09: "Read By Type Response",
	0x0A: "Read Request",
	0x0B: "Read Response",
	0x0C: "Read Blob Request",
	0x0D: "Read Blob Response",
	0x0E: "Read Multiple Request",
	0x0F: "Read Multiple Response",
	0x10: "Read By Group Type Request",
	0x11: "Read By Group Type Response",
	0x12: "Write Request",
	0x13: "Write Response",
	0x16: "Prepare Write Request",
	0x17: "Prepare Write Response",
	0x18: "Execute Write Request",
	0x19: "Execute Write Response",
	0x1B: "Handle Value Notification",
	0x1D: "Handle Value Indication",
	0x1E: "Handle Value Confirmation",
	0x52: "Write Command",
	0xD2: "Signed Write Command",
}

var smpOpNames = map[uint8]string{
	0x01: "Pairing Request",
	0x02: "Pairing Response",
	0x03: "Pairing Confirm",
	0x04: "Pairing Random",
	0x05: "Pairing Failed",
	0x06: "Encryption Information",
	0x07: "Master Identification",
	0x08: "Identity Information",
	0x09: "Identity Address Information",
	0x0A: "Signing Information",
	0x0B: "Security Request",
	0x0C: "Pairing Public Key",
	0x0D: "Pairing DHKey Check",
	0x0E: "Pairing Keypress Notification",
}

type btsnoopAnalyzer struct {
	res      HCIResult
	commands map[string]int
	events   map[string]int
	leMeta   map[string]int
	attOps   map[string]int
	smpOps   map[string]int
	firstRaw uint64
	lastRaw  uint64
	haveTS   bool
	invalid  int
}

// AnalyzeBTSnoopFile parses a btsnoop file on disk.
func AnalyzeBTSnoopFile(path string) (*HCIResult, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return AnalyzeBTSnoop(f)
}

// AnalyzeBTSnoop parses a btsnoop stream and produces an HCI summary.
func AnalyzeBTSnoop(r io.Reader) (*HCIResult, error) {
	header := make([]byte, btsnoopHeaderSize)
	if _, err := io.ReadFull(r, header); err != nil {
		return nil, fmt.Errorf("btsnoop header: %w", err)
	}
	if string(header[:8]) != "btsnoop\x00" {
		return nil, errors.New("not a btsnoop capture (missing btsnoop magic)")
	}
	version := binary.BigEndian.Uint32(header[8:12])
	datalink := binary.BigEndian.Uint32(header[12:16])
	a := &btsnoopAnalyzer{
		res: HCIResult{
			Format: "btsnoop", Version: version, Datalink: datalink, OK: true,
		},
		commands: map[string]int{},
		events:   map[string]int{},
		leMeta:   map[string]int{},
		attOps:   map[string]int{},
		smpOps:   map[string]int{},
	}
	if version != 1 {
		a.res.Warnings = append(a.res.Warnings, fmt.Sprintf("unsupported btsnoop version %d; parsing best effort", version))
	}
	if datalink != 1001 && datalink != 1002 && datalink != 1003 && datalink != 1004 && datalink != 2001 {
		a.res.Warnings = append(a.res.Warnings, fmt.Sprintf("unusual btsnoop datalink %d; treating payload as HCI H4", datalink))
	}
	recordHeader := make([]byte, 24)
	for {
		if _, err := io.ReadFull(r, recordHeader); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			a.res.Warnings = append(a.res.Warnings, "capture truncated in record header")
			break
		}
		origLen := binary.BigEndian.Uint32(recordHeader[0:4])
		inclLen := binary.BigEndian.Uint32(recordHeader[4:8])
		flags := binary.BigEndian.Uint32(recordHeader[8:12])
		tsRaw := binary.BigEndian.Uint64(recordHeader[16:24])
		if inclLen > 1<<22 {
			a.res.Warnings = append(a.res.Warnings, fmt.Sprintf("invalid packet length %d; stopping", inclLen))
			break
		}
		data := make([]byte, inclLen)
		if _, err := io.ReadFull(r, data); err != nil {
			a.res.Warnings = append(a.res.Warnings, "capture truncated in packet payload")
			break
		}
		_ = origLen
		if datalink == 2001 {
			// BlueZ monitor format: flags = (index << 16) | opcode and the
			// payload is raw HCI data without the HCI packet-type byte.
			typeByte, isHCI := monitorOpcodeHCI(uint16(flags & 0xffff))
			if !isHCI {
				continue
			}
			data = append([]byte{typeByte}, data...)
		}
		a.res.Packets++
		a.res.Bytes += int64(len(data))
		if !a.haveTS {
			a.haveTS = true
			a.firstRaw = tsRaw
		}
		a.lastRaw = tsRaw
		a.consume(data)
	}
	if a.res.Packets == 0 {
		a.res.Warnings = append(a.res.Warnings, "capture contains no packets")
	}
	if a.invalid > 0 {
		a.res.Warnings = append(a.res.Warnings, fmt.Sprintf("%d packets had an unknown or truncated HCI type", a.invalid))
	}
	if a.haveTS {
		a.res.FirstTS = formatBTSnoopTS(a.firstRaw)
		a.res.LastTS = formatBTSnoopTS(a.lastRaw)
	}
	a.res.TopCommands = topNames(a.commands, 20)
	a.res.TopEvents = topNames(a.events, 20)
	a.res.LEMeta = topNames(a.leMeta, 20)
	a.res.ATTOps = topNames(a.attOps, 20)
	a.res.SMPOps = topNames(a.smpOps, 20)
	return &a.res, nil
}

// monitorOpcodeHCI maps a BlueZ monitor btsnoop opcode (flags low 16 bits)
// to the corresponding HCI packet type byte. Control/index/note records
// return false and are not HCI traffic.
func monitorOpcodeHCI(opcode uint16) (byte, bool) {
	switch opcode {
	case 2:
		return 0x01, true // HCI Command
	case 3:
		return 0x04, true // HCI Event
	case 4, 5:
		return 0x02, true // ACL TX/RX
	case 6, 7:
		return 0x03, true // SCO TX/RX
	case 18, 19:
		return 0x05, true // ISO TX/RX
	case 22, 23:
		return 0xFF, true // Vendor TX/RX
	default:
		return 0, false
	}
}

func (a *btsnoopAnalyzer) consume(data []byte) {
	if len(data) < 1 {
		a.invalid++
		return
	}
	switch data[0] {
	case 0x01: // HCI Command
		a.res.HCI.Commands++
		if len(data) >= 4 {
			opcode := binary.LittleEndian.Uint16(data[1:3])
			a.commands[commandName(opcode)]++
		}
	case 0x04: // HCI Event
		a.res.HCI.Events++
		if len(data) >= 3 {
			code := data[1]
			a.events[eventName(code)]++
			if code == 0x3E && len(data) >= 4 {
				a.leMeta[leMetaName(data[3])]++
			}
		}
	case 0x02: // HCI ACL
		a.res.HCI.ACL++
		// ACL payload: handle+flags(2) dlen(2) then L2CAP length(2) CID(2) PDU.
		if len(data) >= 10 {
			cid := binary.LittleEndian.Uint16(data[7:9])
			op := data[9]
			switch cid {
			case 0x0004:
				a.attOps[attName(op)]++
			case 0x0006:
				a.smpOps[smpName(op)]++
			}
		}
	case 0x03:
		a.res.HCI.SCO++
	case 0x05:
		a.res.HCI.ISO++
	default:
		a.res.HCI.Other++
		a.invalid++
	}
}

func topNames(m map[string]int, limit int) []NameCount {
	out := make([]NameCount, 0, len(m))
	for name, count := range m {
		out = append(out, NameCount{Name: name, Count: count})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func commandName(opcode uint16) string {
	if name, ok := hciCommandNames[opcode]; ok {
		return name
	}
	return fmt.Sprintf("Opcode 0x%04X", opcode)
}

func eventName(code uint8) string {
	if name, ok := hciEventNames[code]; ok {
		return name
	}
	return fmt.Sprintf("Event 0x%02X", code)
}

func leMetaName(sub uint8) string {
	if name, ok := leMetaNames[sub]; ok {
		return name
	}
	return fmt.Sprintf("LE Meta 0x%02X", sub)
}

func attName(op uint8) string {
	if name, ok := attOpNames[op]; ok {
		return name
	}
	return fmt.Sprintf("ATT 0x%02X", op)
}

func smpName(op uint8) string {
	if name, ok := smpOpNames[op]; ok {
		return name
	}
	return fmt.Sprintf("SMP 0x%02X", op)
}

// formatBTSnoopTS converts a 64-bit btsnoop timestamp to RFC3339. BlueZ
// btmon writes microseconds with a fixed year-0 epoch offset
// (0x00E03AB44A676000 minus the 2000-01-01 Unix offset); some writers use
// Unix microseconds or (seconds << 32 | microseconds). Detect the common
// encodings.
func formatBTSnoopTS(raw uint64) string {
	// BlueZ src/shared/btsnoop.c: ts + 0x00E03AB44A676000 where ts is
	// relative to 946684800 (2000-01-01), i.e. an offset of 62,168,256,000 s.
	const year0UnixSeconds = 62168256000
	var t time.Time
	switch {
	case raw >= 60_000_000_000_000_000 && raw < 80_000_000_000_000_000:
		// microseconds since year 0 AD.
		unixMicro := int64(raw) - year0UnixSeconds*1_000_000
		t = time.UnixMicro(unixMicro).UTC()
	case raw >= 1_000_000_000_000_000 && raw < 10_000_000_000_000_000:
		// Unix epoch microseconds (2026 is ~1.79e15).
		t = time.UnixMicro(int64(raw)).UTC()
	case raw >= 1<<62:
		// (seconds << 32) | microseconds.
		sec := int64(raw >> 32)
		usec := int64(raw & 0xffffffff)
		t = time.Unix(sec, usec*1000).UTC()
	default:
		t = time.UnixMicro(int64(raw)).UTC()
	}
	return t.Format(time.RFC3339Nano)
}

// DurationSeconds returns the capture span if timestamps are present.
func (r *HCIResult) DurationSeconds() float64 {
	if r == nil || r.FirstTS == "" || r.LastTS == "" {
		return 0
	}
	a, err1 := time.Parse(time.RFC3339Nano, r.FirstTS)
	b, err2 := time.Parse(time.RFC3339Nano, r.LastTS)
	if err1 != nil || err2 != nil {
		return 0
	}
	return b.Sub(a).Seconds()
}

// SummaryString renders a compact human readable HCI summary line.
func (r *HCIResult) SummaryString() string {
	if r == nil {
		return ""
	}
	parts := []string{
		fmt.Sprintf("packets=%d", r.Packets),
		fmt.Sprintf("cmd=%d", r.HCI.Commands),
		fmt.Sprintf("evt=%d", r.HCI.Events),
		fmt.Sprintf("acl=%d", r.HCI.ACL),
	}
	if len(r.LEMeta) > 0 {
		le := make([]string, 0, 3)
		for i, item := range r.LEMeta {
			if i >= 3 {
				break
			}
			le = append(le, fmt.Sprintf("%s=%d", item.Name, item.Count))
		}
		parts = append(parts, "le_meta["+strings.Join(le, ", ")+"]")
	}
	if len(r.SMPOps) > 0 {
		parts = append(parts, fmt.Sprintf("smp_pdus=%d", sumCounts(r.SMPOps)))
	}
	if len(r.ATTOps) > 0 {
		parts = append(parts, fmt.Sprintf("att_pdus=%d", sumCounts(r.ATTOps)))
	}
	return strings.Join(parts, " ")
}

func sumCounts(list []NameCount) int {
	n := 0
	for _, item := range list {
		n += item.Count
	}
	return n
}
