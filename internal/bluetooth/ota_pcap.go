package bluetooth

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	pcapLinkTypeNordicBLE = 272
	bleAdvAccessAddress   = uint32(0x8E89BED6)
)

// OTAPacketFilter controls cleaning, filtering and pagination when browsing a
// persisted DLT 272 (.pcap) capture file.
type OTAPacketFilter struct {
	HideCRCErr  bool
	Dedup       bool
	MinRSSI     int // 0 = disabled; negative values (e.g. -75) require RSSI >= MinRSSI
	Category    string
	HideUnnamed bool
	Query       string
	Offset      int
	Limit       int
}

// OTAPacketsResponse is returned by GET /api/v1/sniffer/captures/{id}/packets.
type OTAPacketsResponse struct {
	CaptureID       string              `json:"capture_id"`
	Filename        string              `json:"filename"`
	Bytes           int64               `json:"bytes"`
	TotalRawPackets int                 `json:"total_raw_packets"`
	CRCOK           int                 `json:"crc_ok"`
	CRCErr          int                 `json:"crc_err"`
	CollapsedDups   int                 `json:"collapsed_dups"`
	MatchedPackets  int                 `json:"matched_packets"`
	Offset          int                 `json:"offset"`
	Limit           int                 `json:"limit"`
	HasMore         bool                `json:"has_more"`
	Frames          []SnifferLiveFrame  `json:"frames"`
	Devices         []SnifferLiveDevice `json:"devices"`
}

var bleCompanyIDs = map[uint16]string{
	0x0002: "Intel",
	0x0006: "Microsoft",
	0x000A: "CSR/Qualcomm",
	0x000D: "TI",
	0x000F: "Broadcom",
	0x001D: "Qualcomm",
	0x004C: "Apple",
	0x0059: "Nordic",
	0x005D: "Realtek",
	0x0075: "Samsung",
	0x00D2: "Dialog",
	0x00E0: "Google",
	0x0157: "Huami/Amazfit",
	0x027D: "Huawei",
	0x0310: "OPPO/OnePlus",
	0x038F: "Xiaomi",
	0x0822: "Goodix",
}

var blePDUNamesByType = map[byte]string{
	0: "ADV_IND",
	1: "ADV_DIRECT_IND",
	2: "ADV_NONCONN_IND",
	3: "SCAN_REQ",
	4: "SCAN_RSP",
	5: "CONNECT_IND",
	6: "ADV_SCAN_IND",
	7: "ADV_EXT_IND",
}

var bleLLCtrlNames = map[byte]string{
	0x00: "LL_CONNECTION_UPDATE_IND",
	0x01: "LL_CHANNEL_MAP_IND",
	0x02: "LL_TERMINATE_IND",
	0x03: "LL_ENC_REQ",
	0x04: "LL_ENC_RSP",
	0x05: "LL_START_ENC_REQ",
	0x06: "LL_START_ENC_RSP",
	0x07: "LL_UNKNOWN_RSP",
	0x08: "LL_FEATURE_REQ",
	0x09: "LL_FEATURE_RSP",
	0x0C: "LL_VERSION_IND",
	0x0D: "LL_REJECT_IND",
	0x0E: "LL_SLAVE_FEATURE_REQ",
	0x0F: "LL_CONNECTION_PARAM_REQ",
	0x10: "LL_CONNECTION_PARAM_RSP",
	0x14: "LL_LENGTH_REQ",
	0x15: "LL_LENGTH_RSP",
}

var blePHYNames = map[byte]string{
	0: "1M",
	1: "2M",
	2: "Coded",
}

func formatReversedMAC(b []byte) string {
	return fmt.Sprintf("%02X:%02X:%02X:%02X:%02X:%02X", b[5], b[4], b[3], b[2], b[1], b[0])
}

func asciiPreview(data []byte, limit int) string {
	if len(data) == 0 {
		return ""
	}
	if len(data) > limit {
		data = data[:limit]
	}
	out := make([]byte, len(data))
	for i, c := range data {
		if c >= 32 && c < 127 {
			out[i] = c
		} else {
			out[i] = '.'
		}
	}
	return string(out)
}

func parseADStructures(ad []byte) (name, vendor string, uuids []string) {
	idx := 0
	for idx < len(ad) {
		length := int(ad[idx])
		if length == 0 {
			break
		}
		end := idx + 1 + length
		if end > len(ad) {
			break
		}
		adType := ad[idx+1]
		val := ad[idx+2 : end]
		switch adType {
		case 0x08, 0x09:
			if name == "" && len(val) > 0 {
				s := strings.TrimSpace(strings.Trim(string(val), "\x00 "))
				if s != "" {
					runes := []rune(s)
					if len(runes) > 40 {
						s = string(runes[:40])
					}
					name = s
				}
			}
		case 0xFF:
			if vendor == "" && len(val) >= 2 {
				cid := binary.LittleEndian.Uint16(val[0:2])
				if known, ok := bleCompanyIDs[cid]; ok {
					vendor = known
				} else {
					vendor = fmt.Sprintf("0x%04X", cid)
				}
			}
		case 0x02, 0x03:
			for j := 0; j+1 < len(val) && len(uuids) < 4; j += 2 {
				u16 := binary.LittleEndian.Uint16(val[j : j+2])
				uuids = append(uuids, fmt.Sprintf("0x%04X", u16))
			}
		}
		idx = end
	}
	return name, vendor, uuids
}

func stripNordicS1(frame []byte) []byte {
	if len(frame) >= 23 && frame[2] == 3 && (frame[5] == 0x02 || frame[5] == 0x06) {
		headerLen := int(frame[6])
		pduHdrEnd := 6 + headerLen + 6
		if headerLen == 10 && pduHdrEnd < len(frame) {
			pLen := int(frame[6+headerLen+5])
			if frame[pduHdrEnd] == 0x00 && (len(frame) == pduHdrEnd+1+pLen || len(frame) == pduHdrEnd+1+pLen+3) {
				plen := binary.LittleEndian.Uint16(frame[0:2])
				if plen > 0 {
					out := make([]byte, len(frame)-1)
					binary.LittleEndian.PutUint16(out[0:2], plen-1)
					copy(out[2:pduHdrEnd], frame[2:pduHdrEnd])
					copy(out[pduHdrEnd:], frame[pduHdrEnd+1:])
					return out
				}
			}
		}
	}
	return frame
}

func decodeNordicBLEFrame(frame []byte, ts string) (SnifferLiveFrame, bool, bool) {
	// Returns (decodedFrame, connectable, skipListing)
	frame = stripNordicS1(frame)
	if len(frame) < 16 {
		return SnifferLiveFrame{}, false, true
	}
	pktID := frame[5]
	if pktID != 0x02 && pktID != 0x06 {
		return SnifferLiveFrame{}, false, true
	}
	headerLen := int(frame[6])
	if headerLen < 10 || 6+headerLen > len(frame) {
		return SnifferLiveFrame{}, false, true
	}

	flags := frame[7]
	crcOK := (flags & 0x01) != 0
	encrypted := (flags & 0x04) != 0
	phy := blePHYNames[(flags>>4)&0x07]
	if phy == "" {
		phy = "1M"
	}
	channel := int(frame[8])
	rssi := -int(frame[9])
	isData := pktID == 0x06
	pdu := frame[6+headerLen:]

	out := SnifferLiveFrame{
		TS:       ts,
		Channel:  channel,
		RSSI:     rssi,
		CRCOK:    crcOK,
		PHY:      phy,
		Protocol: "LE LL",
		Category: "adv",
		Repeat:   1,
	}
	if isData {
		out.Category = "data"
	}

	if len(pdu) < 6 {
		return out, false, true
	}
	accessAddr := binary.LittleEndian.Uint32(pdu[0:4])
	pHdr0 := pdu[4]
	pLen := int(pdu[5])
	body := pdu[6:]
	if len(body) > pLen {
		body = body[:pLen]
	}

	if !isData && accessAddr == bleAdvAccessAddress {
		pduType := pHdr0 & 0x0F
		pduName := blePDUNamesByType[pduType]
		if pduName == "" {
			pduName = fmt.Sprintf("ADV_%d", pduType)
		}
		out.PDU = pduName
		pay := body
		if len(pay) > 48 {
			pay = pay[:48]
		}
		out.PayloadHex = hex.EncodeToString(pay)
		out.PayloadASCII = asciiPreview(body, 40)

		if pduType == 5 && len(body) >= 12 {
			initA := formatReversedMAC(body[0:6])
			advA := formatReversedMAC(body[6:12])
			out.Address = advA
			out.PeerAddress = initA
			out.Category = "conn"
			out.Highlight = true
			connAA := ""
			if len(body) >= 16 {
				connAA = fmt.Sprintf(" (AA 0x%08X)", binary.LittleEndian.Uint32(body[12:16]))
			}
			out.Summary = fmt.Sprintf("CONNECT_IND %s -> %s%s", initA, advA, connAA)
			return out, false, false
		}
		if pduType == 3 && len(body) >= 12 {
			scanA := formatReversedMAC(body[0:6])
			advA := formatReversedMAC(body[6:12])
			out.Address = advA
			out.PeerAddress = scanA
			out.Summary = fmt.Sprintf("SCAN_REQ %s -> %s", scanA, advA)
			return out, false, false
		}
		if (pduType == 0 || pduType == 1 || pduType == 2 || pduType == 4 || pduType == 6) && len(body) >= 6 {
			advA := formatReversedMAC(body[0:6])
			out.Address = advA
			connectable := pduType == 0 || pduType == 1
			var adData []byte
			if pduType != 1 {
				adData = body[6:]
			}
			name, vendor, uuids := parseADStructures(adData)
			out.Name = name
			out.Vendor = vendor
			parts := []string{pduName}
			if name != "" {
				parts = append(parts, fmt.Sprintf("%q", name))
			}
			if vendor != "" {
				parts = append(parts, "["+vendor+"]")
			}
			if len(uuids) > 0 {
				limit := len(uuids)
				if limit > 3 {
					limit = 3
				}
				parts = append(parts, "UUID "+strings.Join(uuids[:limit], ","))
			}
			if len(parts) == 1 {
				parts = append(parts, fmt.Sprintf("%dB", len(adData)))
			}
			out.Summary = strings.Join(parts, " ")
			return out, connectable, false
		}
		out.Summary = fmt.Sprintf("%s (%dB)", pduName, len(body))
		return out, false, false
	}

	// Data-channel PDU
	out.Category = "data"
	if pLen == 0 {
		return out, false, true
	}
	pay := body
	if len(pay) > 48 {
		pay = pay[:48]
	}
	out.PayloadHex = hex.EncodeToString(pay)
	out.PayloadASCII = asciiPreview(body, 40)

	if encrypted {
		out.Protocol = "LE-ENC"
		out.PDU = "ENC_DATA"
		out.Summary = fmt.Sprintf("Encrypted data (%dB) AA=0x%08X", len(body), accessAddr)
		return out, false, false
	}

	llid := pHdr0 & 0x03
	if llid == 3 && len(body) >= 1 {
		op := body[0]
		opName := bleLLCtrlNames[op]
		if opName == "" {
			opName = fmt.Sprintf("LL_CTRL_0x%02X", op)
		}
		out.Protocol = "LL-CTRL"
		out.Category = "ctrl"
		out.PDU = opName
		out.Highlight = true
		out.Summary = fmt.Sprintf("%s (%dB)", opName, len(body))
		return out, false, false
	}

	if llid == 2 && len(body) >= 4 {
		cid := binary.LittleEndian.Uint16(body[2:4])
		l2p := body[4:]
		if cid == 0x0004 && len(l2p) >= 1 {
			op := l2p[0]
			opName := attName(op)
			handleStr := ""
			var val []byte
			if len(l2p) >= 3 && (op == 0x0A || op == 0x0C || op == 0x12 || op == 0x1B || op == 0x1D || op == 0x52 || op == 0xD2) {
				h := binary.LittleEndian.Uint16(l2p[1:3])
				handleStr = fmt.Sprintf(" h=0x%04X", h)
				val = l2p[3:]
			} else {
				val = l2p[1:]
			}
			valTxt := ""
			if len(val) > 0 {
				v := val
				if len(v) > 12 {
					v = v[:12]
				}
				valTxt = " val=" + hex.EncodeToString(v)
			}
			lp := l2p
			if len(lp) > 48 {
				lp = lp[:48]
			}
			out.Protocol = "ATT"
			out.Category = "att"
			out.PDU = opName
			out.Highlight = true
			out.PayloadHex = hex.EncodeToString(lp)
			out.PayloadASCII = asciiPreview(l2p, 40)
			out.Summary = opName + handleStr + valTxt
			return out, false, false
		}
		if cid == 0x0006 && len(l2p) >= 1 {
			op := l2p[0]
			opName := smpName(op)
			lp := l2p
			if len(lp) > 48 {
				lp = lp[:48]
			}
			out.Protocol = "SMP"
			out.Category = "smp"
			out.PDU = opName
			out.Highlight = true
			out.PayloadHex = hex.EncodeToString(lp)
			out.PayloadASCII = asciiPreview(l2p, 40)
			out.Summary = fmt.Sprintf("SMP %s (%dB)", opName, len(l2p))
			return out, false, false
		}
		out.Protocol = "L2CAP"
		out.PDU = fmt.Sprintf("CID_0x%04X", cid)
		out.Summary = fmt.Sprintf("L2CAP CID=0x%04X (%dB)", cid, len(l2p))
		return out, false, false
	}

	out.Protocol = "LE-DATA"
	out.PDU = fmt.Sprintf("LLID_%d", llid)
	out.Summary = fmt.Sprintf("Data PDU LLID=%d (%dB)", llid, len(body))
	return out, false, false
}

type otaDevAgg struct {
	dev      SnifferLiveDevice
	channels map[int]bool
}

type dedupBucketKey struct {
	sec      uint32
	protocol string
	pdu      string
	address  string
	channel  int
	crcOK    bool
	summary  string
}

// ReadOTACapturePackets streams a persisted DLT 272 (.pcap) capture in pure Go,
// applying optional cleaning, deduplication, search filtering and pagination.
func ReadOTACapturePackets(path, captureID string, flt OTAPacketFilter) (OTAPacketsResponse, error) {
	if flt.Limit <= 0 {
		flt.Limit = 100
	}
	if flt.Limit > 500 {
		flt.Limit = 500
	}
	if flt.Offset < 0 {
		flt.Offset = 0
	}

	fi, err := os.Stat(path)
	if err != nil {
		return OTAPacketsResponse{}, err
	}
	f, err := os.Open(path)
	if err != nil {
		return OTAPacketsResponse{}, err
	}
	defer f.Close()

	resp := OTAPacketsResponse{
		CaptureID: captureID,
		Filename:  filepath.Base(path),
		Bytes:     fi.Size(),
		Offset:    flt.Offset,
		Limit:     flt.Limit,
		Frames:    []SnifferLiveFrame{},
		Devices:   []SnifferLiveDevice{},
	}

	br := bufio.NewReaderSize(f, 64*1024)
	var ghdr [24]byte
	if _, err := io.ReadFull(br, ghdr[:]); err != nil {
		return resp, invalid("file", "capture file is too short to be a valid .pcap")
	}

	magicLE := binary.LittleEndian.Uint32(ghdr[0:4])
	var order binary.ByteOrder
	var nanoTS bool
	switch magicLE {
	case 0xA1B2C3D4:
		order = binary.LittleEndian
	case 0xD4C3B2A1:
		order = binary.BigEndian
	case 0xA1B23C4D:
		order = binary.LittleEndian
		nanoTS = true
	case 0x4D3CB2A1:
		order = binary.BigEndian
		nanoTS = true
	default:
		return resp, invalid("file", "unsupported capture format (only standard .pcap LINKTYPE_NORDIC_BLE=272 is supported for direct browsing)")
	}
	linkType := order.Uint32(ghdr[20:24])
	if linkType != pcapLinkTypeNordicBLE {
		return resp, invalid("file", "unsupported pcap linktype %d (expected %d / LINKTYPE_NORDIC_BLE)", linkType, pcapLinkTypeNordicBLE)
	}

	q := strings.ToLower(strings.TrimSpace(flt.Query))
	liveFlt := SnifferFeedFilter{
		HideCRCErr:  flt.HideCRCErr,
		MinRSSI:     flt.MinRSSI,
		Category:    flt.Category,
		HideUnnamed: flt.HideUnnamed,
		Query:       flt.Query,
	}

	devMap := map[string]*otaDevAgg{}
	dedupIdx := map[dedupBucketKey]int{}
	matched := make([]SnifferLiveFrame, 0, 256)
	var recHdr [16]byte
	var buf []byte
	var nextSeq uint64

	for {
		if _, err := io.ReadFull(br, recHdr[:]); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				break
			}
			return resp, err
		}
		tsSec := order.Uint32(recHdr[0:4])
		tsSub := order.Uint32(recHdr[4:8])
		inclLen := int(order.Uint32(recHdr[8:12]))
		if inclLen <= 0 || inclLen > 65535 {
			break
		}
		if cap(buf) < inclLen {
			buf = make([]byte, inclLen)
		}
		rec := buf[:inclLen]
		if _, err := io.ReadFull(br, rec); err != nil {
			break
		}
		if len(rec) < 17 {
			continue
		}
		// Skip leading 1-byte board_id emitted by LINKTYPE_NORDIC_BLE.
		rawFrame := rec[1:]
		var tsNsec int64
		if nanoTS {
			tsNsec = int64(tsSub)
		} else {
			tsNsec = int64(tsSub) * 1000
		}
		tsISO := time.Unix(int64(tsSec), tsNsec).UTC().Format(time.RFC3339Nano)

		decoded, connectable, skip := decodeNordicBLEFrame(rawFrame, tsISO)
		if decoded.Channel == 0 && decoded.RSSI == 0 && decoded.Protocol == "" {
			continue
		}
		resp.TotalRawPackets++
		if decoded.CRCOK {
			resp.CRCOK++
		} else {
			resp.CRCErr++
		}

		// Aggregate device summary from CRC-valid frames.
		if decoded.Address != "" && decoded.CRCOK {
			agg, ok := devMap[decoded.Address]
			if !ok {
				agg = &otaDevAgg{
					dev: SnifferLiveDevice{
						Address:     decoded.Address,
						Name:        decoded.Name,
						Vendor:      decoded.Vendor,
						LastRSSI:    decoded.RSSI,
						MinRSSI:     decoded.RSSI,
						MaxRSSI:     decoded.RSSI,
						Packets:     1,
						Connectable: connectable,
						LastPDU:     decoded.PDU,
						LastSeen:    tsISO,
					},
					channels: map[int]bool{decoded.Channel: true},
				}
				devMap[decoded.Address] = agg
			} else {
				agg.dev.Packets++
				agg.dev.LastRSSI = decoded.RSSI
				if decoded.RSSI < agg.dev.MinRSSI {
					agg.dev.MinRSSI = decoded.RSSI
				}
				if decoded.RSSI > agg.dev.MaxRSSI {
					agg.dev.MaxRSSI = decoded.RSSI
				}
				if decoded.Name != "" && agg.dev.Name == "" {
					agg.dev.Name = decoded.Name
				}
				if decoded.Vendor != "" && agg.dev.Vendor == "" {
					agg.dev.Vendor = decoded.Vendor
				}
				if connectable {
					agg.dev.Connectable = true
				}
				if decoded.PDU != "" {
					agg.dev.LastPDU = decoded.PDU
				}
				agg.dev.LastSeen = tsISO
				agg.channels[decoded.Channel] = true
			}
		}

		if skip {
			continue
		}
		nextSeq++
		decoded.Seq = nextSeq
		if !matchesLiveFrameFilter(decoded, liveFlt, q) {
			continue
		}

		if flt.Dedup && !decoded.Highlight {
			k := dedupBucketKey{
				sec:      tsSec,
				protocol: decoded.Protocol,
				pdu:      decoded.PDU,
				address:  decoded.Address,
				channel:  decoded.Channel,
				crcOK:    decoded.CRCOK,
				summary:  decoded.Summary,
			}
			if idx, exists := dedupIdx[k]; exists {
				matched[idx].Repeat++
				matched[idx].RSSI = decoded.RSSI
				matched[idx].TS = decoded.TS
				resp.CollapsedDups++
				continue
			}
			dedupIdx[k] = len(matched)
		}
		matched = append(matched, decoded)
	}

	resp.MatchedPackets = len(matched)
	if flt.Offset < len(matched) {
		end := flt.Offset + flt.Limit
		if end > len(matched) {
			end = len(matched)
		}
		resp.Frames = matched[flt.Offset:end]
		resp.HasMore = end < len(matched)
	}

	devs := make([]SnifferLiveDevice, 0, len(devMap))
	for _, agg := range devMap {
		d := agg.dev
		if flt.MinRSSI < 0 && d.LastRSSI < flt.MinRSSI {
			continue
		}
		if flt.HideUnnamed && d.Name == "" && d.Vendor == "" {
			continue
		}
		if q != "" {
			hay := strings.ToLower(d.Address + " " + d.Name + " " + d.Vendor + " " + d.LastPDU)
			if !strings.Contains(hay, q) {
				continue
			}
		}
		chs := make([]int, 0, len(agg.channels))
		for c := range agg.channels {
			chs = append(chs, c)
		}
		sort.Ints(chs)
		d.Channels = chs
		devs = append(devs, d)
	}
	sort.Slice(devs, func(i, j int) bool {
		hi := devs[i].Name != ""
		hj := devs[j].Name != ""
		if hi != hj {
			return hi
		}
		if devs[i].Connectable != devs[j].Connectable {
			return devs[i].Connectable
		}
		if devs[i].Packets != devs[j].Packets {
			return devs[i].Packets > devs[j].Packets
		}
		return devs[i].LastRSSI > devs[j].LastRSSI
	})
	if len(devs) > 50 {
		devs = devs[:50]
	}
	resp.Devices = devs
	return resp, nil
}
