package bluetooth

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var sdpRecordRe = regexp.MustCompile(`(?s)<record\b[^>]*>.*?</record\s*>`)

type sdpValueXML struct {
	Value string `xml:"value,attr"`
}

type sdpSequenceXML struct {
	UUIDs     []sdpValueXML    `xml:"uuid"`
	Sequences []sdpSequenceXML `xml:"sequence"`
	Uint8     *sdpValueXML     `xml:"uint8"`
	Uint16    *sdpValueXML     `xml:"uint16"`
	Uint32    *sdpValueXML     `xml:"uint32"`
}

type sdpAttributeXML struct {
	ID       string          `xml:"id,attr"`
	Uint8    *sdpValueXML    `xml:"uint8"`
	Uint16   *sdpValueXML    `xml:"uint16"`
	Uint32   *sdpValueXML    `xml:"uint32"`
	Text     *sdpValueXML    `xml:"text"`
	Sequence *sdpSequenceXML `xml:"sequence"`
}

func (s *sdpSequenceXML) firstUint() *sdpValueXML {
	if s.Uint32 != nil {
		return s.Uint32
	}
	if s.Uint16 != nil {
		return s.Uint16
	}
	if s.Uint8 != nil {
		return s.Uint8
	}
	return nil
}

type sdpRecordXML struct {
	Attributes []sdpAttributeXML `xml:"attribute"`
}

// serviceClassNames maps common Bluetooth Service Class IDs (SDP) and GATT
// service UUIDs to human-readable labels.
var serviceClassNames = map[int]string{
	0x1000: "Service Discovery Server",
	0x1001: "Browse Group Descriptor",
	0x1101: "Serial Port",
	0x1102: "LAN Access Using PPP",
	0x1103: "Dial-up Networking",
	0x1104: "IrMC Sync",
	0x1105: "OBEX Object Push",
	0x1106: "OBEX File Transfer",
	0x1107: "IrMC Sync Command",
	0x1108: "Headset",
	0x1109: "Cordless Telephony",
	0x110A: "Audio Source",
	0x110B: "Audio Sink",
	0x110C: "A/V Remote Control Target",
	0x110D: "Advanced Audio Distribution",
	0x110E: "A/V Remote Control",
	0x110F: "Video Conferencing",
	0x1110: "Intercom",
	0x1111: "Fax",
	0x1112: "Headset Audio Gateway",
	0x1113: "WAP",
	0x1114: "WAP Client",
	0x1115: "PAN User",
	0x1116: "Network Access Point",
	0x1117: "Group ad-hoc Network",
	0x1118: "Direct Printing",
	0x1119: "Reference Printing",
	0x111A: "Imaging",
	0x111B: "Imaging Responder",
	0x111C: "Imaging Automatic Archive",
	0x111D: "Imaging Referenced Objects",
	0x111E: "Handsfree",
	0x111F: "Handsfree Audio Gateway",
	0x1120: "Direct Printing Reference Objects",
	0x1121: "Reflected UI",
	0x1122: "Basic Printing",
	0x1123: "Printing Status",
	0x1124: "Human Interface Device",
	0x1125: "Hardcopy Cable Replacement",
	0x1126: "HCR Print",
	0x1127: "HCR Scan",
	0x1128: "Common ISDN Access",
	0x112D: "SIM Access",
	0x112E: "Phonebook Access PCE",
	0x112F: "Phonebook Access PSE",
	0x1130: "Phonebook Access",
	0x1131: "Headset Audio Gateway",
	0x1132: "Message Access Server",
	0x1133: "Message Notification Server",
	0x1134: "Message Access Profile",
	0x1135: "GNSS",
	0x1136: "GNSS Server",
	0x1200: "PnP Information",
	0x1201: "Generic Networking",
	0x1202: "Generic File Transfer",
	0x1203: "Generic Audio",
	0x1204: "Generic Telephony",
	0x1800: "Generic Access",
	0x1801: "Generic Attribute",
	0x1804: "Transmit Power",
	0x1805: "Current Time",
	0x180A: "Device Information",
	0x180D: "Heart Rate",
	0x180F: "Battery Service",
	0x1812: "Human Interface Device",
	0x181A: "Environmental Sensing",
	0x181C: "User Data",
	0x1826: "Fitness Machine",
}

type riskyProfile struct {
	Severity string
	Title    string
	Detail   string
}

var riskySDPClasses = map[int]riskyProfile{
	0x1105: {"warn", "OBEX Object Push 服务暴露", "OBEX 对象推送可接收文件；若未要求认证/加密，可能被用于未授权文件投放或存储 exhaustion。"},
	0x1106: {"warn", "OBEX File Transfer 服务暴露", "OBEX 文件传输通常提供目录浏览/文件读写能力，需确认配对与加密要求。"},
	0x1101: {"warn", "Serial Port Profile (SPP) 暴露", "SPP 提供通用串口通道，上层业务协议可能缺少独立认证。"},
	0x1103: {"warn", "Dial-up Networking 暴露", "DUN 提供拨号/网络共享能力，应确认是否仍为业务所需。"},
	0x1115: {"warn", "PAN 用户角色暴露", "PAN 可将设备接入共享网络，需确认网络隔离与认证。"},
	0x1116: {"high", "PAN 网络接入点 (NAP) 暴露", "NAP 可充当网桥，可能把测试主机或车载网络暴露给未授权客户端。"},
	0x1117: {"warn", "PAN 组网 (GN) 暴露", "PAN GN 允许加入 ad-hoc 网络，需确认网络隔离。"},
	0x1124: {"high", "HID 服务暴露", "Bluetooth HID 输入设备通道可能承载按键注入/输入捕获，应确认配对模式与加密。"},
	0x112D: {"high", "SIM Access Profile (SAP) 暴露", "SAP 可访问 SIM 卡接口，属于高敏感服务；应禁用或强制强认证。"},
	0x112E: {"warn", "Phonebook Access (PCE) 暴露", "PBAP 可访问联系人数据，需确认访问控制与配对授权。"},
	0x112F: {"warn", "Phonebook Access (PSE) 暴露", "PBAP 服务端暴露联系人记录，需确认是否必需。"},
	0x1130: {"warn", "Phonebook Access 暴露", "PBAP 暴露联系人数据，需确认访问控制与配对授权。"},
	0x1132: {"warn", "Message Access Server 暴露", "MAP 可访问消息记录，需确认认证与加密。"},
	0x1133: {"warn", "Message Notification Server 暴露", "MAP 通知服务暴露消息事件，需确认访问控制。"},
	0x1134: {"warn", "Message Access Profile 暴露", "MAP 可访问短消息/邮件等，需确认最小化暴露。"},
	0x1118: {"warn", "Direct Printing 暴露", "打印相关服务通常无需长期暴露在可发现状态。"},
	0x1122: {"warn", "Basic Printing 暴露", "打印相关服务通常无需长期暴露在可发现状态。"},
}

func normalizeUUID16(value string) (int, bool) {
	v := strings.TrimSpace(strings.ToLower(value))
	v = strings.TrimPrefix(v, "0x")
	if len(v) == 4 {
		if n, err := strconv.ParseInt(v, 16, 32); err == nil {
			return int(n), true
		}
	}
	if len(v) == 8 {
		if strings.HasPrefix(v, "0000") {
			if n, err := strconv.ParseInt(v[4:8], 16, 32); err == nil {
				return int(n), true
			}
		}
	}
	// Strip hyphens so both 32-char contiguous and 36-char hyphenated Base UUIDs match.
	compact := strings.ReplaceAll(v, "-", "")
	if len(compact) == 32 && strings.HasPrefix(compact, "0000") && strings.HasSuffix(compact, "00001000800000805f9b34fb") {
		if n, err := strconv.ParseInt(compact[4:8], 16, 32); err == nil {
			return int(n), true
		}
	}
	return 0, false
}

func protocolName(uuid16 int) string {
	switch uuid16 {
	case 0x0100:
		return "L2CAP"
	case 0x0001:
		return "SDP"
	case 0x0003:
		return "RFCOMM"
	case 0x0008:
		return "OBEX"
	case 0x000F:
		return "BNEP"
	case 0x0011:
		return "HIDP"
	case 0x0017:
		return "AVDTP"
	case 0x001B:
		return "AVCTP"
	default:
		return fmt.Sprintf("0x%04x", uuid16)
	}
}

func parseSDPXML(raw string) ([]SDPService, error) {
	matches := sdpRecordRe.FindAllString(raw, 256)
	if len(matches) == 0 {
		return []SDPService{}, nil
	}
	services := make([]SDPService, 0, len(matches))
	for _, block := range matches {
		var rec sdpRecordXML
		if err := xml.Unmarshal([]byte(block), &rec); err != nil {
			return nil, fmt.Errorf("parse SDP XML record: %w", err)
		}
		attrs := map[int]*sdpAttributeXML{}
		for i := range rec.Attributes {
			a := &rec.Attributes[i]
			idStr := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(a.ID)), "0x")
			id, err := strconv.ParseInt(idStr, 16, 32)
			if err != nil {
				continue
			}
			attrs[int(id)] = a
		}
		var svc SDPService
		if nameAttr := attrs[0x0100]; nameAttr != nil && nameAttr.Text != nil {
			svc.Name = strings.TrimSpace(nameAttr.Text.Value)
		}
		if handleAttr := attrs[0x0000]; handleAttr != nil && handleAttr.Uint32 != nil {
			svc.Handle = strings.TrimSpace(handleAttr.Uint32.Value)
		}
		if classAttr := attrs[0x0001]; classAttr != nil && classAttr.Sequence != nil {
			for _, u := range classAttr.Sequence.UUIDs {
				u16, small := normalizeUUID16(u.Value)
				canonical := strings.TrimSpace(u.Value)
				name := ""
				if small {
					canonical = fmt.Sprintf("0x%04x", u16)
					if class, ok := serviceClassNames[u16]; ok {
						name = class
					}
				}
				svc.Classes = append(svc.Classes, SDPServiceClass{UUID: canonical, Name: name, UUID16: uuid16OrZero(small, u16)})
			}
		}
		if protoAttr := attrs[0x0004]; protoAttr != nil && protoAttr.Sequence != nil {
			names := []string{}
			for _, seq := range protoAttr.Sequence.Sequences {
				if len(seq.UUIDs) == 0 {
					continue
				}
				u16, small := normalizeUUID16(seq.UUIDs[0].Value)
				if !small {
					continue
				}
				if pname := protocolName(u16); pname != "" {
					names = append(names, pname)
				}
				if u := seq.firstUint(); u != nil {
					num, err := parseNumber(u.Value)
					if err == nil {
						n := int(num)
						switch u16 {
						case 0x0100:
							svc.PSM = &n
						case 0x0003:
							svc.RFCOMMChannel = &n
						}
					}
				}
			}
			svc.Protocol = strings.Join(names, ", ")
		}
		if svc.Name == "" {
			for _, c := range svc.Classes {
				if c.Name != "" {
					svc.Name = c.Name
					break
				}
			}
		}
		if svc.Name == "" {
			svc.Name = "Service " + svc.Handle
		}
		if svc.Classes == nil {
			svc.Classes = []SDPServiceClass{}
		}
		services = append(services, svc)
	}
	return services, nil
}

func uuid16OrZero(small bool, v int) int {
	if small {
		return v
	}
	return 0
}

func parseNumber(value string) (int64, error) {
	value = strings.TrimSpace(strings.ToLower(value))
	if strings.HasPrefix(value, "0x") {
		return strconv.ParseInt(value[2:], 16, 32)
	}
	return strconv.ParseInt(value, 10, 32)
}

// Inspect enumerates SDP (BR/EDR) or GATT (BLE) metadata for one device.
func (m *Manager) Inspect(ctx context.Context, req InspectRequest) (InspectResult, error) {
	if err := req.Normalize(m.DefaultAdapter()); err != nil {
		return InspectResult{}, err
	}
	adapters, err := m.Adapters(ctx)
	if err != nil {
		return InspectResult{}, err
	}
	var selected *Adapter
	for i := range adapters.Adapters {
		if adapters.Adapters[i].ID == req.Adapter {
			selected = &adapters.Adapters[i]
			break
		}
	}
	if selected == nil {
		return InspectResult{}, invalid("adapter", "adapter %s was not found (available: %s)", req.Adapter, adapterIDs(adapters.Adapters))
	}
	cached := m.findCachedDevice(req.Address)
	transport := req.Transport
	if transport == "auto" {
		transport = "le"
		if cached != nil {
			switch cached.Transport {
			case "bredr", "dual":
				transport = "bredr"
			case "le":
				transport = "le"
			}
		}
	}
	leaseID := newLeaseID()
	if err := m.AcquireLease(req.Adapter, leaseID, "inspect", "设备探测"); err != nil {
		return InspectResult{}, err
	}
	defer m.ReleaseLease(req.Adapter, leaseID)

	started := time.Now()
	res := InspectResult{
		Address: req.Address, Adapter: req.Adapter, Transport: transport,
		InspectedAt: started.UTC(),
	}
	if cached != nil {
		res.Name = cached.DisplayName
	}
	findings := adapterFindings(*selected)

	switch transport {
	case "bredr":
		if !selected.SupportsBREDR {
			return InspectResult{}, invalid("adapter", "adapter %s (%s) does not support BR/EDR SDP inspect; choose a dual-mode or BR/EDR adapter", selected.ID, selected.TransportMode)
		}
		raw, err := m.browseSDP(ctx, req.Adapter, req.Address)
		if err != nil {
			return InspectResult{}, err
		}
		services, err := parseSDPXML(raw)
		if err != nil {
			return InspectResult{}, &UpstreamError{Message: "failed to parse sdptool XML output", Err: err}
		}
		res.SDP = &SDPInfo{Services: services}
		findings = append(findings, sdpFindings(services)...)
		if res.Name == "" {
			// Best-effort remote name lookup; hcitool is optional and must never
			// fail the inspection (missing binary, timeout or unconnectable target).
			if nameRes, nameErr := m.runner.Run(ctx, 3*time.Second, nil, "hcitool", "-i", req.Adapter, "name", req.Address); nameErr == nil && nameRes.ExitCode == 0 {
				name := strings.TrimSpace(nameRes.Stdout)
				lower := strings.ToLower(name)
				if name != "" && !strings.Contains(lower, "failed") && !strings.Contains(lower, "error") {
					res.Name = name
				}
			}
		}
	case "le":
		if !selected.SupportsLE {
			return InspectResult{}, invalid("adapter", "adapter %s (%s) does not support BLE GATT inspect; choose a dual-mode or BLE adapter", selected.ID, selected.TransportMode)
		}
		gatt, name, err := m.inspectGATT(ctx, req.Adapter, req.Address, req.Audit, 64)
		if err != nil {
			return InspectResult{}, err
		}
		if name != "" {
			res.Name = name
		}
		res.GATT = gatt
		findings = append(findings, gattFindings(gatt, req.Audit)...)
	default:
		return InspectResult{}, invalid("transport", "must be one of auto, bredr, le")
	}
	res.Findings = findings
	res.Security = securityGrade(findings)
	return res, nil
}

func (m *Manager) browseSDP(ctx context.Context, adapter, target string) (string, error) {
	res, err := m.runner.Run(ctx, 20*time.Second, nil, "sdptool", "-i", adapter, "browse", "--xml", target)
	if err != nil {
		return "", &UpstreamError{Message: "sdptool failed to run", Err: err}
	}
	combined := res.Stdout + "\n" + res.Stderr
	lower := strings.ToLower(combined)
	if strings.Contains(lower, "failed to connect") || strings.Contains(lower, "host is down") || strings.Contains(lower, "connection refused") {
		return "", &UpstreamError{Message: "SDP browse failed: target did not answer (device off, out of range, or SDP unreachable)"}
	}
	if strings.TrimSpace(res.Stdout) == "" {
		msg := strings.TrimSpace(res.Stderr)
		if msg == "" {
			msg = fmt.Sprintf("sdptool exited with status %d", res.ExitCode)
		}
		return "", &UpstreamError{Message: "SDP browse failed", Err: fmt.Errorf("%s", truncate(msg, 500))}
	}
	return res.Stdout, nil
}

func (m *Manager) inspectGATT(ctx context.Context, adapter, address string, audit bool, maxReads int) (*GATTInfo, string, error) {
	args := []string{"gatt-inspect", "--adapter", adapter, "--address", address, "--timeout", "8"}
	timeout := 30 * time.Second
	if audit {
		args = append(args, "--audit", "--max-reads", strconv.Itoa(maxReads))
		if need := time.Duration(25+maxReads) * time.Second; need > timeout {
			timeout = need
		}
	}
	out, err := m.runHelperSync(ctx, timeout, args...)
	if err != nil {
		return nil, "", err
	}
	var resp HelperGATTResult
	if err := json.Unmarshal(out, &resp); err != nil {
		return nil, "", &UpstreamError{Message: "invalid gatt-inspect output from helper", Err: err}
	}
	g := &GATTInfo{Connected: true, Services: resp.Services, ReadAudit: resp.ReadAudit}
	if g.Services == nil {
		g.Services = []GATTService{}
	}
	if g.ReadAudit == nil {
		g.ReadAudit = []GATTReadAttempt{}
	}
	return g, resp.Name, nil
}

func sdpFindings(services []SDPService) []Finding {
	if len(services) == 0 {
		return []Finding{{
			ID: "SDP-NO-SERVICES", Severity: "info",
			Title:       "未发现 SDP 服务记录",
			Detail:      "SDP 查询成功但未返回服务记录；目标可能仅提供 BLE 或隐藏了服务。",
			Remediation: "确认目标 BR/EDR 是否处于可连接状态，或改用 BLE GATT 探测。",
		}}
	}
	byClass := map[int][]string{}
	for _, svc := range services {
		for _, c := range svc.Classes {
			if c.UUID16 != 0 {
				byClass[c.UUID16] = append(byClass[c.UUID16], svc.Name)
			}
		}
	}
	ids := make([]int, 0, len(byClass))
	for id := range byClass {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	var out []Finding
	for _, id := range ids {
		risk, ok := riskySDPClasses[id]
		if !ok {
			continue
		}
		names := uniqueStrings(byClass[id])
		out = append(out, Finding{
			ID:          fmt.Sprintf("SDP-PROFILE-0x%04X", id),
			Severity:    risk.Severity,
			Title:       risk.Title,
			Detail:      fmt.Sprintf("%s（Service Class 0x%04x）出现在 %d 条 SDP 记录中。%s", serviceClassNames[id], id, len(names), risk.Detail),
			Remediation: "确认该 Profile 是否为业务必需；如非必需应关闭对应服务，必须保留时启用认证/加密并要求配对。",
			Evidence:    strings.Join(names, ", "),
		})
	}
	var infoProfiles []string
	for _, svc := range services {
		for _, c := range svc.Classes {
			if c.UUID16 == 0 {
				continue
			}
			if _, risky := riskySDPClasses[c.UUID16]; risky {
				continue
			}
			if name, ok := serviceClassNames[c.UUID16]; ok {
				infoProfiles = append(infoProfiles, name)
			}
		}
	}
	if len(out) == 0 {
		out = append(out, Finding{
			ID: "SDP-BASELINE", Severity: "pass",
			Title:       "SDP 服务枚举完成，未命中高风险 Profile",
			Detail:      fmt.Sprintf("共枚举 %d 条服务记录；未发现预设高风险 Profile（HID、OBEX、PAN、SAP、MAP 等）。", len(services)),
			Remediation: "结合业务需求核对服务最小化；继续验证配对与链路加密。",
			Evidence:    summarizeProfileEvidence(infoProfiles),
		})
	}
	return out
}

func gattFindings(g *GATTInfo, audit bool) []Finding {
	if g == nil || len(g.Services) == 0 {
		return []Finding{{
			ID: "GATT-NO-SERVICES", Severity: "info",
			Title:       "未枚举到 GATT 服务",
			Detail:      "BLE 连接建立后未返回任何 GATT 服务；目标可能在连接后立即断开或拒绝服务发现。",
			Remediation: "确认目标处于可连接广播状态并重新探测。",
		}}
	}
	var out []Finding
	writable := []string{}
	notify := []string{}
	hids := []string{}
	totalChars := 0
	for _, svc := range g.Services {
		u16, small := normalizeUUIDFull(svc.UUID)
		if small && u16 == 0x1812 {
			hids = append(hids, svc.Description+" ("+svc.UUID+")")
		}
		for _, ch := range svc.Characteristics {
			totalChars++
			label := ch.Description
			if label == "" {
				label = ch.UUID
			}
			props := strings.Join(ch.Properties, ",")
			if strings.Contains(props, "write") {
				writable = append(writable, fmt.Sprintf("%s [%s] 0x%04x", label, ch.UUID, ch.Handle))
			}
			if strings.Contains(props, "notify") || strings.Contains(props, "indicate") {
				notify = append(notify, fmt.Sprintf("%s [%s]", label, ch.UUID))
			}
		}
	}
	if len(hids) > 0 {
		out = append(out, Finding{
			ID: "GATT-HID-SERVICE", Severity: "high",
			Title:       "HID over GATT 服务暴露",
			Detail:      "目标暴露 HID GATT 服务；HID 输入/输出通道可能被用于输入注入或敏感数据观察。",
			Remediation: "确认 HID 服务是否需要；确保强制 LE Secure Connections 配对与绑定，拒绝未认证访问。",
			Evidence:    strings.Join(hids, ", "),
		})
	}
	if len(writable) > 0 {
		limit := writable
		if len(limit) > 10 {
			limit = limit[:10]
		}
		out = append(out, Finding{
			ID: "GATT-WRITABLE", Severity: "warn",
			Title:       fmt.Sprintf("%d 个 GATT 特征支持写入", len(writable)),
			Detail:      "可写特征（write / write-without-response）提供业务或配置修改面；属性本身不代表当前未认证可写，需要结合配对探测验证访问控制。",
			Remediation: "核对每个可写特征的认证/加密要求；禁用调试/配置写特征，或要求配对后访问。",
			Evidence:    strings.Join(limit, "; "),
		})
	}
	if len(notify) > 0 {
		limit := notify
		if len(limit) > 10 {
			limit = limit[:10]
		}
		out = append(out, Finding{
			ID: "GATT-NOTIFY-CHARACTERISTICS", Severity: "info",
			Title:       fmt.Sprintf("%d 个 GATT 特征支持通知/指示", len(notify)),
			Detail:      "notify / indicate 特征可在订阅后主动推送数据；需确认未配对设备是否能订阅并接收敏感状态。",
			Remediation: "核对 CCCD 订阅权限与敏感字段是否要求加密/配对。",
			Evidence:    strings.Join(limit, "; "),
		})
	}
	if audit {
		okCount := 0
		authFailures := 0
		var okList, failList []string
		for _, r := range g.ReadAudit {
			label := fmt.Sprintf("0x%04x [%s]", r.Handle, r.UUID)
			if r.OK {
				okCount++
				if len(okList) < 10 {
					okList = append(okList, label+"="+truncate(r.ValueHex, 32))
				}
			} else {
				failList = append(failList, label+": "+truncate(r.Error, 80))
				low := strings.ToLower(r.Error)
				if strings.Contains(low, "auth") || strings.Contains(low, "encrypt") || strings.Contains(low, "insufficient") || strings.Contains(low, "not permitted") || strings.Contains(low, "not authorized") {
					authFailures++
				}
			}
		}
		if okCount > 0 {
			out = append(out, Finding{
				ID: "GATT-READ-WITHOUT-PAIRING", Severity: "info",
				Title:       fmt.Sprintf("未发起配对即可读取 %d 个 GATT 特征", okCount),
				Detail:      "本次审计连接未调用配对流程，成功读取上述特征。读取成功只证明当前连接可读，不等同于写入或业务控制可未认证访问。",
				Remediation: "确认这些特征是否允许无需认证读取；对敏感数据要求 LE Secure Connections 认证。",
				Evidence:    strings.Join(okList, "; "),
			})
		}
		if authFailures > 0 {
			out = append(out, Finding{
				ID: "GATT-AUTH-ENFORCED", Severity: "pass",
				Title:       fmt.Sprintf("检测到 %d 个特征要求认证/加密", authFailures),
				Detail:      "未配对连接读取这些特征失败，错误信息包含认证/加密/权限要求，说明访问控制生效。",
				Remediation: "保持访问控制要求，并结合配对模式核查是否使用 LE Secure Connections。",
				Evidence:    strings.Join(limitStrings(failList, 10), "; "),
			})
		}
		if len(g.ReadAudit) == 0 {
			out = append(out, Finding{
				ID: "GATT-AUDIT-NO-READ", Severity: "info",
				Title:       "未执行特征读取审计",
				Detail:      "服务中没有声明可读的特征，或审计未运行。",
				Remediation: "如需评估读取访问控制，选择含可读特征的目标重试。",
			})
		}
	}
	if len(out) == 0 {
		out = append(out, Finding{
			ID: "GATT-BASELINE", Severity: "pass",
			Title:       "GATT 服务枚举完成，未发现写入面或敏感服务",
			Detail:      fmt.Sprintf("共 %d 个服务、%d 个特征；未发现可写特征或 HID 服务。", len(g.Services), totalChars),
			Remediation: "继续验证配对模式与链路加密；必要时启用审计读取。",
		})
	}
	return out
}

func normalizeUUIDFull(value string) (int, bool) {
	v := strings.ToLower(strings.TrimSpace(value))
	v = strings.TrimPrefix(v, "0x")
	if len(v) == 4 {
		n, err := strconv.ParseInt(v, 16, 32)
		return int(n), err == nil
	}
	if len(v) == 36 && strings.HasSuffix(v, "-0000-1000-8000-00805f9b34fb") {
		if !strings.HasPrefix(v, "0000") {
			return 0, false
		}
		n, err := strconv.ParseInt(v[4:8], 16, 32)
		return int(n), err == nil
	}
	return 0, false
}

func securityGrade(findings []Finding) string {
	grade := "pass"
	for _, f := range findings {
		switch f.Severity {
		case "high":
			return "fail"
		case "warn":
			grade = "warn"
		}
	}
	return grade
}

func uniqueStrings(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func limitStrings(in []string, n int) []string {
	if len(in) <= n {
		return in
	}
	return in[:n]
}

func summarizeProfileEvidence(profiles []string) string {
	profiles = uniqueStrings(profiles)
	if len(profiles) == 0 {
		return ""
	}
	if len(profiles) > 10 {
		profiles = append(profiles[:10], fmt.Sprintf("等 %d 项", len(profiles)))
	}
	return strings.Join(profiles, ", ")
}
