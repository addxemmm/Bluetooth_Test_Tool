package bluetooth

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/addxemmm/bluetooth-test-tool/internal/sysop"
)

// OTAAdvertiser summarizes one BLE advertising device observed over the air.
type OTAAdvertiser struct {
	Address  string   `json:"address"`
	Name     string   `json:"name,omitempty"`
	Packets  int      `json:"packets"`
	MinRSSI  int      `json:"min_rssi,omitempty"`
	MaxRSSI  int      `json:"max_rssi,omitempty"`
	HasRSSI  bool     `json:"has_rssi"`
	Channels []int    `json:"channels,omitempty"`
	PDUTypes []string `json:"pdu_types,omitempty"`
}

// OTAResult is the structured summary of a tshark-analyzed OTA BLE capture.
type OTAResult struct {
	OK          bool            `json:"ok"`
	File        string          `json:"file"`
	Bytes       int64           `json:"bytes"`
	Packets     int             `json:"packets"`
	CRCOK       int             `json:"crc_ok"`
	CRCErr      int             `json:"crc_err"`
	AdvPackets  int             `json:"adv_packets"`
	DataPackets int             `json:"data_packets"`
	ConnectInds int             `json:"connect_inds"`
	StartTime   string          `json:"start_time,omitempty"`
	EndTime     string          `json:"end_time,omitempty"`
	DurationSec float64         `json:"duration_sec"`
	Channels    []NameCount     `json:"channels"`
	PDUTypes    []NameCount     `json:"pdu_types"`
	Protocols   []NameCount     `json:"protocols"`
	ATTOps      []NameCount     `json:"att_ops"`
	SMPOps      []NameCount     `json:"smp_ops"`
	Advertisers []OTAAdvertiser `json:"advertisers"`
	Findings    []Finding       `json:"findings"`
	Warnings    []string        `json:"warnings"`
}

var bleAdvPDUNames = map[string]string{
	"0x0":  "ADV_IND",
	"0x00": "ADV_IND",
	"0":    "ADV_IND",
	"0x1":  "ADV_DIRECT_IND",
	"0x01": "ADV_DIRECT_IND",
	"1":    "ADV_DIRECT_IND",
	"0x2":  "ADV_NONCONN_IND",
	"0x02": "ADV_NONCONN_IND",
	"2":    "ADV_NONCONN_IND",
	"0x3":  "SCAN_REQ",
	"0x03": "SCAN_REQ",
	"3":    "SCAN_REQ",
	"0x4":  "SCAN_RSP",
	"0x04": "SCAN_RSP",
	"4":    "SCAN_RSP",
	"0x5":  "CONNECT_IND",
	"0x05": "CONNECT_IND",
	"5":    "CONNECT_IND",
	"0x6":  "ADV_SCAN_IND",
	"0x06": "ADV_SCAN_IND",
	"6":    "ADV_SCAN_IND",
	"0x7":  "ADV_EXT_IND",
	"0x07": "ADV_EXT_IND",
	"7":    "ADV_EXT_IND",
}

func parseHexByte(raw string) (uint8, bool) {
	s := strings.TrimSpace(strings.TrimPrefix(strings.ToLower(raw), "0x"))
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseUint(s, 16, 8)
	if err != nil {
		return 0, false
	}
	return uint8(v), true
}

// AnalyzeOTACaptureFile dissects an OTA BLE .pcap/.pcapng file using tshark.
func AnalyzeOTACaptureFile(ctx context.Context, runner sysop.Runner, path string) (OTAResult, error) {
	if runner == nil {
		runner = sysop.ExecRunner{}
	}
	if _, err := runner.LookPath("tshark"); err != nil {
		return OTAResult{}, &UnsupportedError{Message: "tshark is not installed; install tshark to analyze OTA BLE captures"}
	}
	fi, err := os.Stat(path)
	if err != nil {
		return OTAResult{}, err
	}
	if fi.Size() == 0 {
		return OTAResult{}, invalid("file", "capture file is empty")
	}

	args := []string{
		"-r", path,
		"-T", "fields",
		"-E", "separator=\t",
		"-E", "occurrence=f",
		"-e", "frame.time_epoch",
		"-e", "nordic_ble.channel",
		"-e", "nordic_ble.rssi",
		"-e", "nordic_ble.crcok",
		"-e", "_ws.col.Protocol",
		"-e", "btle.advertising_header.pdu_type",
		"-e", "btle.advertising_address",
		"-e", "btcommon.eir_ad.entry.device_name",
		"-e", "btatt.opcode",
		"-e", "btsmp.opcode",
		"-e", "_ws.col.Info",
	}
	res, err := runner.Run(ctx, 60*time.Second, nil, "tshark", args...)
	if err != nil {
		return OTAResult{}, &UpstreamError{Message: "failed to run tshark", Err: err}
	}
	if res.ExitCode != 0 && strings.TrimSpace(res.Stdout) == "" {
		msg := strings.TrimSpace(res.Stderr)
		if msg == "" {
			msg = fmt.Sprintf("tshark exited with status %d", res.ExitCode)
		}
		return OTAResult{}, invalid("file", "tshark could not parse capture: %s", truncate(msg, 400))
	}
	return parseTSharkOTAOutput(res.Stdout, filepath.Base(path), fi.Size()), nil
}

type advAgg struct {
	addr     string
	name     string
	packets  int
	minRSSI  int
	maxRSSI  int
	hasRSSI  bool
	channels map[int]bool
	pdus     map[string]bool
}

func parseTSharkOTAOutput(stdout, filename string, size int64) OTAResult {
	out := OTAResult{
		OK:          true,
		File:        filename,
		Bytes:       size,
		Channels:    []NameCount{},
		PDUTypes:    []NameCount{},
		Protocols:   []NameCount{},
		ATTOps:      []NameCount{},
		SMPOps:      []NameCount{},
		Advertisers: []OTAAdvertiser{},
		Findings:    []Finding{},
		Warnings:    []string{},
	}

	chanMap := map[string]int{}
	pduMap := map[string]int{}
	protoMap := map[string]int{}
	attMap := map[string]int{}
	smpMap := map[string]int{}
	advMap := map[string]*advAgg{}

	var minEpoch, maxEpoch float64
	hasEpoch := false
	cleartextATT := false
	legacySMP := false
	scSMP := false

	for _, rawLine := range strings.Split(strings.ReplaceAll(stdout, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(rawLine) == "" {
			continue
		}
		cols := strings.Split(rawLine, "\t")
		col := func(idx int) string {
			if idx < len(cols) {
				return strings.TrimSpace(cols[idx])
			}
			return ""
		}

		out.Packets++

		if tsRaw := col(0); tsRaw != "" {
			if ep, err := strconv.ParseFloat(tsRaw, 64); err == nil {
				if !hasEpoch || ep < minEpoch {
					minEpoch = ep
				}
				if !hasEpoch || ep > maxEpoch {
					maxEpoch = ep
				}
				hasEpoch = true
			}
		}

		chRaw := col(1)
		chNum := -1
		if chRaw != "" {
			if n, err := strconv.Atoi(chRaw); err == nil {
				chNum = n
				chanMap[fmt.Sprintf("Ch %d", n)]++
			}
		}

		rssiRaw := col(2)
		rssiVal := 0
		hasRSSI := false
		if rssiRaw != "" {
			if n, err := strconv.Atoi(rssiRaw); err == nil {
				rssiVal = n
				hasRSSI = true
			}
		}

		crcRaw := strings.ToLower(col(3))
		switch crcRaw {
		case "true", "1":
			out.CRCOK++
		case "false", "0":
			out.CRCErr++
		}

		proto := col(4)
		if proto != "" {
			protoMap[proto]++
		}

		pduRaw := strings.ToLower(col(5))
		pduLabel := ""
		if pduRaw != "" {
			if mapped, ok := bleAdvPDUNames[pduRaw]; ok {
				pduLabel = mapped
			} else {
				pduLabel = pduRaw
			}
			pduMap[pduLabel]++
			out.AdvPackets++
			if pduLabel == "CONNECT_IND" {
				out.ConnectInds++
			}
		} else if chNum >= 0 && chNum < 37 {
			out.DataPackets++
		}

		addr := strings.ToUpper(col(6))
		name := col(7)
		if addr != "" {
			agg, ok := advMap[addr]
			if !ok {
				agg = &advAgg{
					addr:     addr,
					channels: map[int]bool{},
					pdus:     map[string]bool{},
				}
				advMap[addr] = agg
			}
			agg.packets++
			if name != "" && agg.name == "" {
				agg.name = name
			}
			if hasRSSI {
				if !agg.hasRSSI || rssiVal < agg.minRSSI {
					agg.minRSSI = rssiVal
				}
				if !agg.hasRSSI || rssiVal > agg.maxRSSI {
					agg.maxRSSI = rssiVal
				}
				agg.hasRSSI = true
			}
			if chNum >= 0 {
				agg.channels[chNum] = true
			}
			if pduLabel != "" {
				agg.pdus[pduLabel] = true
			}
		}

		if attRaw := col(8); attRaw != "" {
			if op, ok := parseHexByte(attRaw); ok {
				opName := attName(op)
				attMap[opName]++
				switch op {
				case 0x0B, 0x12, 0x1B, 0x1D, 0x52: // Read Resp, Write Req, Handle Value Notif/Ind, Write Cmd
					cleartextATT = true
				}
			} else {
				attMap[attRaw]++
			}
		}

		if smpRaw := col(9); smpRaw != "" {
			if op, ok := parseHexByte(smpRaw); ok {
				opName := smpName(op)
				smpMap[opName]++
				switch op {
				case 0x03, 0x04, 0x06: // Confirm, Random, Encryption Info (Legacy/Common)
					legacySMP = true
				case 0x0C, 0x0D: // Public Key, DHKey Check (LE Secure Connections)
					scSMP = true
				}
			} else {
				smpMap[smpRaw]++
			}
		}
	}

	if hasEpoch {
		out.StartTime = time.Unix(0, int64(minEpoch*1e9)).UTC().Format(time.RFC3339)
		out.EndTime = time.Unix(0, int64(maxEpoch*1e9)).UTC().Format(time.RFC3339)
		if maxEpoch >= minEpoch {
			out.DurationSec = maxEpoch - minEpoch
		}
	}

	out.Channels = topNames(chanMap, 40)
	out.PDUTypes = topNames(pduMap, 16)
	out.Protocols = topNames(protoMap, 16)
	out.ATTOps = topNames(attMap, 16)
	out.SMPOps = topNames(smpMap, 16)

	advList := make([]OTAAdvertiser, 0, len(advMap))
	for _, agg := range advMap {
		chs := make([]int, 0, len(agg.channels))
		for c := range agg.channels {
			chs = append(chs, c)
		}
		sort.Ints(chs)
		pdus := make([]string, 0, len(agg.pdus))
		for p := range agg.pdus {
			pdus = append(pdus, p)
		}
		sort.Strings(pdus)
		advList = append(advList, OTAAdvertiser{
			Address:  agg.addr,
			Name:     agg.name,
			Packets:  agg.packets,
			MinRSSI:  agg.minRSSI,
			MaxRSSI:  agg.maxRSSI,
			HasRSSI:  agg.hasRSSI,
			Channels: chs,
			PDUTypes: pdus,
		})
	}
	sort.Slice(advList, func(i, j int) bool {
		if advList[i].Packets != advList[j].Packets {
			return advList[i].Packets > advList[j].Packets
		}
		return advList[i].Address < advList[j].Address
	})
	if len(advList) > 30 {
		advList = advList[:30]
	}
	out.Advertisers = advList

	// Generate automated OTA security findings.
	if out.Packets == 0 {
		out.Findings = append(out.Findings, Finding{
			ID:       "OTA-EMPTY",
			Severity: "info",
			Title:    "抓包中未解析到 BLE 空口报文",
			Detail:   "文件内无有效的 Nordic BLE / BTLE 空口帧，请确认目标设备在抓包期间处于广播或连接状态。",
		})
		return out
	}

	if len(out.SMPOps) > 0 {
		if legacySMP && !scSMP {
			out.Findings = append(out.Findings, Finding{
				ID:          "OTA-SMP-LEGACY",
				Severity:    "warn",
				Title:       "检测到 BLE 配对报文（未观察到 LE Secure Connections 公钥交换）",
				Detail:      "空口捕获到 SMP 配对流程且未见 Public Key / DHKey Check，可能使用抗窃听能力较弱的 LE Legacy Pairing。",
				Remediation: "建议设备启用 LE Secure Connections (LESC) 并避免 Just Works 配对用于敏感控制。",
			})
		} else {
			out.Findings = append(out.Findings, Finding{
				ID:       "OTA-SMP-PAIRING",
				Severity: "info",
				Title:    "检测到 BLE SMP 配对握手报文",
				Detail:   "空口捕获到 SMP 配对/密钥协商过程，可下载 .pcap 至 Wireshark 进一步核查配对方式与 AuthReq 标志。",
			})
		}
	}

	if cleartextATT {
		out.Findings = append(out.Findings, Finding{
			ID:          "OTA-ATT-CLEARTEXT",
			Severity:    "warn",
			Title:       "空口检测到明文 GATT / ATT 数据交互",
			Detail:      "Sniffer 在未经解密的情况下直接解析出 ATT 读写/通知操作，说明相关业务数据在未加密链路上明文传输。",
			Remediation: "对敏感特征值启用 LE Encryption 与认证要求（Encrypt/MITM），或在应用层加密载荷。",
		})
	}

	crcTotal := out.CRCOK + out.CRCErr
	if crcTotal > 0 {
		errRate := float64(out.CRCErr) * 100.0 / float64(crcTotal)
		if errRate > 20.0 {
			out.Findings = append(out.Findings, Finding{
				ID:          "OTA-CRC-HIGH",
				Severity:    "warn",
				Title:       fmt.Sprintf("空口 CRC 错包率较高（%.1f%%）", errRate),
				Detail:      fmt.Sprintf("CRC 正常 %d / 错误 %d，可能存在 2.4 GHz 近场干扰、距离过远或目标射频异常。", out.CRCOK, out.CRCErr),
				Remediation: "使用 20–50 cm USB 延长线将 Sniffer 与其它无线网卡分开摆放，或靠近目标设备重新抓取。",
			})
		} else {
			out.Findings = append(out.Findings, Finding{
				ID:       "OTA-CRC-OK",
				Severity: "pass",
				Title:    fmt.Sprintf("空口射频质量良好（CRC 错包率 %.1f%%）", errRate),
				Detail:   fmt.Sprintf("CRC 正常 %d / 错误 %d。", out.CRCOK, out.CRCErr),
			})
		}
	}

	out.Findings = append(out.Findings, Finding{
		ID:       "OTA-SUMMARY",
		Severity: "info",
		Title:    "空口捕获统计摘要",
		Detail:   fmt.Sprintf("共解析 %d 帧，识别 %d 个广播设备，覆盖 %d 个信道，捕获 %d 次 CONNECT_IND 连接发起。", out.Packets, len(advMap), len(out.Channels), out.ConnectInds),
	})

	return out
}
