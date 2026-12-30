// Package bluetooth contains the Bluetooth adapter discovery, scanning,
// inspection, bounded test workloads and evidence helpers behind the API.
package bluetooth

import (
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Domain errors mapped to HTTP status codes by the API layer.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	if e.Field != "" {
		return e.Field + ": " + e.Message
	}
	return e.Message
}

func invalid(field, format string, args ...any) error {
	return &ValidationError{Field: field, Message: fmt.Sprintf(format, args...)}
}

// ConflictError reports an adapter lease conflict.
type ConflictError struct {
	Message string
	Lease   *LeaseInfo
}

func (e *ConflictError) Error() string { return e.Message }

// UnsupportedError reports a feature missing from the runtime environment.
type UnsupportedError struct{ Message string }

func (e *UnsupportedError) Error() string { return e.Message }

// UpstreamError reports a failure in a host tool, BlueZ or the helper.
type UpstreamError struct {
	Message string
	Err     error
}

func (e *UpstreamError) Error() string {
	if e.Err == nil {
		return e.Message
	}
	return e.Message + ": " + e.Err.Error()
}

func (e *UpstreamError) Unwrap() error { return e.Err }

var (
	macRe     = regexp.MustCompile(`^([0-9A-Fa-f]{2}:){5}[0-9A-Fa-f]{2}$`)
	adapterRe = regexp.MustCompile(`^hci[0-9]{1,3}$`)
)

// NormalizeMAC validates and upper-cases a Bluetooth device address.
func NormalizeMAC(value string) (string, error) {
	value = strings.TrimSpace(value)
	if !macRe.MatchString(value) {
		return "", errors.New("must be a Bluetooth MAC address (AA:BB:CC:DD:EE:FF)")
	}
	upper := strings.ToUpper(value)
	if upper == "00:00:00:00:00:00" || upper == "FF:FF:FF:FF:FF:FF" {
		return "", errors.New("must be a unicast device address")
	}
	return upper, nil
}

// NormalizeAdapter validates an hciN adapter identifier.
func NormalizeAdapter(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if !adapterRe.MatchString(value) {
		return "", errors.New("must look like hci0")
	}
	return value, nil
}

// LeaseInfo describes the current owner of an adapter.
type LeaseInfo struct {
	JobID string    `json:"job_id"`
	Kind  string    `json:"kind"`
	Title string    `json:"title"`
	Since time.Time `json:"since"`
}

// USBInfo carries USB device identification from sysfs.
type USBInfo struct {
	VID          string `json:"vid"`
	PID          string `json:"pid"`
	Product      string `json:"product"`
	Manufacturer string `json:"manufacturer"`
	Serial       string `json:"serial"`
	Removable    string `json:"removable,omitempty"`
}

// Adapter describes a host Bluetooth controller.
type Adapter struct {
	ID                  string     `json:"id"`
	Path                string     `json:"path,omitempty"`
	Address             string     `json:"address"`
	Name                string     `json:"name"`
	Alias               string     `json:"alias"`
	Class               string     `json:"class"`
	Powered             bool       `json:"powered"`
	Discoverable        bool       `json:"discoverable"`
	Pairable            bool       `json:"pairable"`
	Discovering         bool       `json:"discovering"`
	Version             int        `json:"version"`
	VersionName         string     `json:"version_name"`
	Manufacturer        int        `json:"manufacturer"`
	ManufacturerName    string     `json:"manufacturer_name"`
	UUIDs               []string   `json:"uuids"`
	Roles               []string   `json:"roles"`
	Modalias            string     `json:"modalias"`
	USB                 *USBInfo   `json:"usb"`
	Driver              string     `json:"driver"`
	Location            string     `json:"location"` // external | internal | unknown
	External            bool       `json:"external"`
	SupportsBREDR       bool       `json:"supports_bredr"`
	SupportsLE          bool       `json:"supports_le"`
	SupportsAdvertising bool       `json:"supports_advertising"`
	SupportsPeripheral  bool       `json:"supports_peripheral"`
	TransportMode       string     `json:"transport_mode"`
	DetectedRole        string     `json:"detected_role"`
	FirmwareZH          string     `json:"firmware_zh,omitempty"`
	FirmwareEN          string     `json:"firmware_en,omitempty"`
	PurposeZH           string     `json:"purpose_zh,omitempty"`
	PurposeEN           string     `json:"purpose_en,omitempty"`
	UsageHintZH         string     `json:"usage_hint_zh,omitempty"`
	UsageHintEN         string     `json:"usage_hint_en,omitempty"`
	WarningZH           string     `json:"warning_zh,omitempty"`
	WarningEN           string     `json:"warning_en,omitempty"`
	Actions             []string   `json:"actions,omitempty"`
	SupportedSettings   []string   `json:"supported_settings,omitempty"`
	CurrentSettings     []string   `json:"current_settings,omitempty"`
	BusyBy              *LeaseInfo `json:"busy_by"`
	Recommended         bool       `json:"recommended"`
}

// SnifferDevice describes an attached external over-the-air capture device
// (such as a Nordic nRF Sniffer for Bluetooth LE on /dev/ttyACM*).
type SnifferDevice struct {
	Kind         string   `json:"kind"` // nrf-sniffer-ble | ti-sniffle | ubertooth
	Name         string   `json:"name"`
	VID          string   `json:"vid"`
	PID          string   `json:"pid"`
	Product      string   `json:"product,omitempty"`
	Manufacturer string   `json:"manufacturer,omitempty"`
	Serial       string   `json:"serial,omitempty"`
	Ports        []string `json:"ports"`
	NoteZH       string   `json:"note_zh"`
	NoteEN       string   `json:"note_en"`
	FirmwareZH   string   `json:"firmware_zh,omitempty"`
	FirmwareEN   string   `json:"firmware_en,omitempty"`
	PurposeZH    string   `json:"purpose_zh,omitempty"`
	PurposeEN    string   `json:"purpose_en,omitempty"`
	UsageHintZH  string   `json:"usage_hint_zh,omitempty"`
	UsageHintEN  string   `json:"usage_hint_en,omitempty"`
	Actions      []string `json:"actions,omitempty"`
}

// OtherUSBDevice describes a non-HCI Bluetooth USB dongle (such as Nordic DFU
// bootloader or Connectivity serial firmware) that needs reflashing to appear
// as a BlueZ hciN adapter or OTA sniffer.
type OtherUSBDevice struct {
	Kind         string   `json:"kind"` // nrf-dfu | nrf-connectivity
	Name         string   `json:"name"`
	VID          string   `json:"vid"`
	PID          string   `json:"pid"`
	Product      string   `json:"product,omitempty"`
	Manufacturer string   `json:"manufacturer,omitempty"`
	Serial       string   `json:"serial,omitempty"`
	Ports        []string `json:"ports"`
	FirmwareZH   string   `json:"firmware_zh"`
	FirmwareEN   string   `json:"firmware_en"`
	PurposeZH    string   `json:"purpose_zh"`
	PurposeEN    string   `json:"purpose_en"`
	UsageHintZH  string   `json:"usage_hint_zh"`
	UsageHintEN  string   `json:"usage_hint_en"`
	WarningZH    string   `json:"warning_zh,omitempty"`
	WarningEN    string   `json:"warning_en,omitempty"`
}

// FeatureCapability describes whether one UI/API capability is usable with the
// currently attached adapters and installed host tools.
type FeatureCapability struct {
	ID                 string   `json:"id"`
	TitleZH            string   `json:"title_zh"`
	TitleEN            string   `json:"title_en"`
	Category           string   `json:"category"`
	CategoryZH         string   `json:"category_zh"`
	CategoryEN         string   `json:"category_en"`
	IsDoS              bool     `json:"is_dos"`
	Transport          string   `json:"transport"`
	Available          bool     `json:"available"`
	Status             string   `json:"status"` // ready | degraded | unavailable
	ReasonZH           string   `json:"reason_zh,omitempty"`
	ReasonEN           string   `json:"reason_en,omitempty"`
	EligibleAdapters   []string `json:"eligible_adapters"`
	RecommendedAdapter string   `json:"recommended_adapter,omitempty"`
}

// AdapterPolicy controls runtime adapter selection preferences.
type AdapterPolicy struct {
	ExternalOnly     bool   `json:"external_only"`
	PreferredAdapter string `json:"preferred_adapter,omitempty"`
}

// AdapterPolicyUpdate is the request body of POST /adapters/policy.
type AdapterPolicyUpdate struct {
	ExternalOnly     *bool   `json:"external_only,omitempty"`
	PreferredAdapter *string `json:"preferred_adapter,omitempty"`
}

// RecommendedTest is a hardware-aware recommended workflow/test entry.
type RecommendedTest struct {
	ID               string `json:"id"`
	Priority         int    `json:"priority"`
	TitleZH          string `json:"title_zh"`
	TitleEN          string `json:"title_en"`
	ReasonZH         string `json:"reason_zh"`
	ReasonEN         string `json:"reason_en"`
	Category         string `json:"category"`
	CategoryZH       string `json:"category_zh"`
	CategoryEN       string `json:"category_en"`
	IsDoS            bool   `json:"is_dos"`
	Route            string `json:"route"`
	Case             string `json:"case,omitempty"`
	Transport        string `json:"transport,omitempty"`
	Adapter          string `json:"adapter,omitempty"`
	SecondaryAdapter string `json:"secondary_adapter,omitempty"`
	SnifferPort      string `json:"sniffer_port,omitempty"`
	ActionLabelZH    string `json:"action_label_zh"`
	ActionLabelEN    string `json:"action_label_en"`
}

// CapabilitiesSummary aggregates detected hardware topology and per-feature
// availability for active UI gating and API discovery.
type CapabilitiesSummary struct {
	Topology             string                       `json:"topology"`
	SummaryZH            string                       `json:"summary_zh"`
	SummaryEN            string                       `json:"summary_en"`
	ExternalOnly         bool                         `json:"external_only"`
	IgnoredInternalCount int                          `json:"ignored_internal_count"`
	PrimaryBR            string                       `json:"primary_br,omitempty"`
	PrimaryBLE           string                       `json:"primary_ble,omitempty"`
	FixtureHost          string                       `json:"fixture_host,omitempty"`
	DualCount            int                          `json:"dual_count"`
	BREDRCount           int                          `json:"bredr_count"`
	LECount              int                          `json:"le_count"`
	BLEOnlyCount         int                          `json:"ble_only_count"`
	SnifferCount         int                          `json:"sniffer_count"`
	OtherUSBCount        int                          `json:"other_usb_count"`
	Features             map[string]FeatureCapability `json:"features"`
	Recommendations      []RecommendedTest            `json:"recommendations"`
}

// Device describes a discovered or known Bluetooth device.
type Device struct {
	Address          string            `json:"address"`
	Name             string            `json:"name"`
	Alias            string            `json:"alias"`
	DisplayName      string            `json:"display_name"`
	AddressType      string            `json:"address_type"`
	Transport        string            `json:"transport"`
	LEEvidence       bool              `json:"le_evidence"`
	BRedrEvidence    bool              `json:"bredr_evidence"`
	RSSI             *int              `json:"rssi"`
	HasRSSI          bool              `json:"has_rssi"`
	TxPower          *int              `json:"tx_power"`
	Class            string            `json:"class"`
	Icon             string            `json:"icon"`
	Paired           bool              `json:"paired"`
	Bonded           bool              `json:"bonded"`
	Trusted          bool              `json:"trusted"`
	Blocked          bool              `json:"blocked"`
	Connected        bool              `json:"connected"`
	LegacyPairing    bool              `json:"legacy_pairing"`
	ServicesResolved bool              `json:"services_resolved"`
	UUIDs            []string          `json:"uuids"`
	ManufacturerData map[string]string `json:"manufacturer_data"`
	ServiceData      map[string]string `json:"service_data"`
	AdvertisingFlags string            `json:"advertising_flags"`
	Appearance       *int              `json:"appearance"`
	Vendor           string            `json:"vendor"`
	CompanyIDs       []string          `json:"company_ids"`
	LastSeen         time.Time         `json:"last_seen"`
}

// Finding is a security observation suitable for UI and reports.
type Finding struct {
	ID          string `json:"id"`
	Severity    string `json:"severity"` // pass | info | warn | high
	Title       string `json:"title"`
	Detail      string `json:"detail"`
	Remediation string `json:"remediation"`
	Evidence    string `json:"evidence"`
}

// ScanRequest is the body of POST /scan.
type ScanRequest struct {
	Adapter   string `json:"adapter"`
	Transport string `json:"transport"`
	Duration  int    `json:"duration"`
}

// ScanSummary aggregates scan result counts.
type ScanSummary struct {
	Total   int `json:"total"`
	LE      int `json:"le"`
	BRedr   int `json:"bredr"`
	Dual    int `json:"dual"`
	Unknown int `json:"unknown"`
	Named   int `json:"named"`
	Paired  int `json:"paired"`
}

// ScanResult is returned by POST /scan and GET /scan/latest.
type ScanResult struct {
	Adapter    string      `json:"adapter"`
	Transport  string      `json:"transport"`
	DurationMs int64       `json:"duration_ms"`
	ScannedAt  time.Time   `json:"scanned_at"`
	Devices    []Device    `json:"devices"`
	Summary    ScanSummary `json:"summary"`
	Findings   []Finding   `json:"findings"`
}

// InspectRequest is the body of POST /inspect.
type InspectRequest struct {
	Adapter   string `json:"adapter"`
	Address   string `json:"address"`
	Transport string `json:"transport"`
	Audit     bool   `json:"audit"`
}

// SDPServiceClass is a service class UUID in an SDP record.
type SDPServiceClass struct {
	UUID   string `json:"uuid"`
	Name   string `json:"name"`
	UUID16 int    `json:"uuid16,omitempty"`
}

// SDPService is one parsed SDP service record.
type SDPService struct {
	Name          string            `json:"name"`
	Handle        string            `json:"handle"`
	Classes       []SDPServiceClass `json:"classes"`
	PSM           *int              `json:"psm"`
	RFCOMMChannel *int              `json:"rfcomm_channel"`
	Protocol      string            `json:"protocol"`
}

// SDPInfo is the BR/EDR inspection payload.
type SDPInfo struct {
	Services []SDPService `json:"services"`
	Raw      string       `json:"raw,omitempty"`
	Warning  string       `json:"warning,omitempty"`
}

// GATTDescriptor describes a GATT descriptor.
type GATTDescriptor struct {
	UUID        string `json:"uuid"`
	Handle      int    `json:"handle"`
	Description string `json:"description,omitempty"`
}

// GATTCharacteristic describes a GATT characteristic.
type GATTCharacteristic struct {
	UUID           string           `json:"uuid"`
	Description    string           `json:"description"`
	Handle         int              `json:"handle"`
	Properties     []string         `json:"properties"`
	MaxWriteNoResp int              `json:"max_write_without_response_size"`
	Descriptors    []GATTDescriptor `json:"descriptors"`
}

// GATTService describes a GATT service.
type GATTService struct {
	UUID            string               `json:"uuid"`
	Description     string               `json:"description"`
	Handle          int                  `json:"handle"`
	Characteristics []GATTCharacteristic `json:"characteristics"`
}

// GATTReadAttempt is one audit read result.
type GATTReadAttempt struct {
	UUID        string `json:"uuid"`
	Handle      int    `json:"handle"`
	ServiceUUID string `json:"service_uuid"`
	OK          bool   `json:"ok"`
	ValueHex    string `json:"value_hex"`
	Error       string `json:"error"`
}

// GATTInfo is the BLE inspection payload.
type GATTInfo struct {
	Connected bool              `json:"connected"`
	Services  []GATTService     `json:"services"`
	ReadAudit []GATTReadAttempt `json:"read_audit"`
}

// HelperGATTResult is the helper JSON wrapper for gatt-inspect.
type HelperGATTResult struct {
	OK        bool              `json:"ok"`
	Error     string            `json:"error"`
	Stage     string            `json:"stage"`
	Address   string            `json:"address"`
	Adapter   string            `json:"adapter"`
	Name      string            `json:"name"`
	Services  []GATTService     `json:"services"`
	ReadAudit []GATTReadAttempt `json:"read_audit"`
	Audit     bool              `json:"audit"`
}

// InspectResult is returned by POST /inspect.
type InspectResult struct {
	Address     string    `json:"address"`
	Adapter     string    `json:"adapter"`
	Transport   string    `json:"transport"`
	Name        string    `json:"name"`
	SDP         *SDPInfo  `json:"sdp"`
	GATT        *GATTInfo `json:"gatt"`
	Findings    []Finding `json:"findings"`
	Security    string    `json:"security"`
	InspectedAt time.Time `json:"inspected_at"`
}

// ---- Test requests ------------------------------------------------------

// BrSDPRequest configures POST /tests/br-sdp.
type BrSDPRequest struct {
	Adapter  string  `json:"adapter"`
	Target   string  `json:"target"`
	Rate     float64 `json:"rate"`
	Duration float64 `json:"duration"`
	MaxOps   int     `json:"max_ops"`
	UUID16   int     `json:"uuid16"`
}

// BrChannelRequest configures POST /tests/br-channel.
type BrChannelRequest struct {
	Adapter string  `json:"adapter"`
	Target  string  `json:"target"`
	Cycles  int     `json:"cycles"`
	Hold    float64 `json:"hold"`
	Gap     float64 `json:"gap"`
}

// L2PingRequest configures POST /tests/l2ping.
type L2PingRequest struct {
	Adapter   string `json:"adapter"`
	Target    string `json:"target"`
	Count     int    `json:"count"`
	Size      int    `json:"size"`
	DelayMs   *int   `json:"delay_ms"`
	TimeoutMs int    `json:"timeout_ms"`
	Flood     bool   `json:"flood"`
	Verify    bool   `json:"verify"`
}

// BLEReadRequest configures POST /tests/ble-read.
type BLEReadRequest struct {
	Adapter        string  `json:"adapter"`
	Target         string  `json:"target"`
	Characteristic string  `json:"characteristic"`
	Rate           float64 `json:"rate"`
	Duration       float64 `json:"duration"`
	MaxOps         int     `json:"max_ops"`
}

// BLECycleRequest configures POST /tests/ble-cycle.
type BLECycleRequest struct {
	Adapter string  `json:"adapter"`
	Target  string  `json:"target"`
	Cycles  int     `json:"cycles"`
	Hold    float64 `json:"hold"`
	Gap     float64 `json:"gap"`
}

// BLEWriteCommandRequest configures POST /tests/ble-write-command.
type BLEWriteCommandRequest struct {
	Adapter        string   `json:"adapter"`
	Target         string   `json:"target"`
	Rate           float64  `json:"rate"`
	Duration       float64  `json:"duration"`
	MaxOps         int      `json:"max_ops"`
	Baseline       *float64 `json:"baseline"`
	Recovery       *float64 `json:"recovery"`
	ConfirmFixture bool     `json:"confirm_fixture"`
}

// BLEWriteRequest configures POST /tests/ble-write.
type BLEWriteRequest struct {
	Adapter        string  `json:"adapter"`
	Target         string  `json:"target"`
	Characteristic string  `json:"characteristic"`
	PayloadHex     string  `json:"payload_hex"`
	Mode           string  `json:"mode"`
	Rate           float64 `json:"rate"`
	Duration       float64 `json:"duration"`
	MaxOps         int     `json:"max_ops"`
	Confirm        bool    `json:"confirm"`
}

// GATTAuditRequest configures POST /tests/gatt-audit.
type GATTAuditRequest struct {
	Adapter  string `json:"adapter"`
	Target   string `json:"target"`
	MaxReads int    `json:"max_reads"`
}

// ---- Normalization / validation ----------------------------------------

func (r *ScanRequest) Normalize(defaultAdapter string) error {
	adapter, err := NormalizeAdapter(firstNonEmpty(r.Adapter, defaultAdapter))
	if err != nil {
		return invalid("adapter", "%v", err)
	}
	r.Adapter = adapter
	r.Transport = strings.ToLower(strings.TrimSpace(r.Transport))
	if r.Transport == "" {
		r.Transport = "both"
	}
	switch r.Transport {
	case "both", "bredr", "le":
	default:
		return invalid("transport", "must be one of both, bredr, le")
	}
	if r.Duration == 0 {
		r.Duration = 8
	}
	if r.Duration < 3 || r.Duration > 30 {
		return invalid("duration", "must be between 3 and 30 seconds")
	}
	return nil
}

func (r *InspectRequest) Normalize(defaultAdapter string) error {
	adapter, err := NormalizeAdapter(firstNonEmpty(r.Adapter, defaultAdapter))
	if err != nil {
		return invalid("adapter", "%v", err)
	}
	r.Adapter = adapter
	addr, err := NormalizeMAC(r.Address)
	if err != nil {
		return invalid("address", "%v", err)
	}
	r.Address = addr
	r.Transport = strings.ToLower(strings.TrimSpace(r.Transport))
	if r.Transport == "" {
		r.Transport = "auto"
	}
	switch r.Transport {
	case "auto", "bredr", "le":
	default:
		return invalid("transport", "must be one of auto, bredr, le")
	}
	return nil
}

func normalizeTarget(adapter, target, defaultAdapter string) (string, string, error) {
	ad, err := NormalizeAdapter(firstNonEmpty(adapter, defaultAdapter))
	if err != nil {
		return "", "", invalid("adapter", "%v", err)
	}
	mac, err := NormalizeMAC(target)
	if err != nil {
		return "", "", invalid("target", "%v", err)
	}
	return ad, mac, nil
}

func normalizeRateDuration(fieldPrefix string, rate, duration *float64, maxOps *int, rateCap, durationCap float64, maxOpsCap int) error {
	if *rate == 0 {
		*rate = 10
	}
	if *duration == 0 {
		*duration = 10
	}
	if *maxOps == 0 {
		*maxOps = 100
	}
	if *rate < 0.1 || *rate > rateCap {
		return invalid(fieldPrefix+"rate", "must be between 0.1 and %.0f operations/s", rateCap)
	}
	if *duration < 1 || *duration > durationCap {
		return invalid(fieldPrefix+"duration", "must be between 1 and %.0f seconds", durationCap)
	}
	if *maxOps < 1 || *maxOps > maxOpsCap {
		return invalid(fieldPrefix+"max_ops", "must be between 1 and %d", maxOpsCap)
	}
	return nil
}

func normalizeCyclesGap(cycles *int, hold, gap *float64) error {
	if *cycles == 0 {
		*cycles = 5
	}
	if *hold == 0 {
		*hold = 2
	}
	if *gap == 0 {
		*gap = 3
	}
	if *cycles < 1 || *cycles > 10 {
		return invalid("cycles", "must be between 1 and 10")
	}
	if *hold < 1 || *hold > 5 {
		return invalid("hold", "must be between 1 and 5 seconds")
	}
	if *gap < 3 || *gap > 30 {
		return invalid("gap", "must be between 3 and 30 seconds")
	}
	return nil
}

var characteristicRe = regexp.MustCompile(`^(0x[0-9a-fA-F]{1,4}|[0-9a-fA-F]{4}|[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})$`)

// NormalizeCharacteristic validates a GATT characteristic selector.
func NormalizeCharacteristic(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", errors.New("characteristic is required (UUID or 0xHANDLE)")
	}
	if !characteristicRe.MatchString(value) {
		return "", errors.New("must be a 16/128-bit UUID or a 0xHANDLE")
	}
	return value, nil
}

func (r *BrSDPRequest) Normalize(defaultAdapter string) error {
	ad, mac, err := normalizeTarget(r.Adapter, r.Target, defaultAdapter)
	if err != nil {
		return err
	}
	r.Adapter, r.Target = ad, mac
	if r.UUID16 == 0 {
		r.UUID16 = 0x110B
	}
	if r.UUID16 < 0 || r.UUID16 > 0xFFFF {
		return invalid("uuid16", "must be between 0 and 65535")
	}
	return normalizeRateDuration("", &r.Rate, &r.Duration, &r.MaxOps, 20, 60, 400)
}

func (r *BrChannelRequest) Normalize(defaultAdapter string) error {
	ad, mac, err := normalizeTarget(r.Adapter, r.Target, defaultAdapter)
	if err != nil {
		return err
	}
	r.Adapter, r.Target = ad, mac
	return normalizeCyclesGap(&r.Cycles, &r.Hold, &r.Gap)
}

func (r *L2PingRequest) Normalize(defaultAdapter string) error {
	ad, mac, err := normalizeTarget(r.Adapter, r.Target, defaultAdapter)
	if err != nil {
		return err
	}
	r.Adapter, r.Target = ad, mac
	if r.Count == 0 {
		r.Count = 10
	}
	if r.Size == 0 {
		r.Size = 44
	}
	if r.TimeoutMs == 0 {
		r.TimeoutMs = 1000
	}
	if r.DelayMs == nil {
		d := 200
		r.DelayMs = &d
	}
	if r.Count < 1 || r.Count > 1000 {
		return invalid("count", "must be between 1 and 1000")
	}
	if r.Size < 44 || r.Size > 1024 {
		return invalid("size", "must be between 44 and 1024 bytes")
	}
	if *r.DelayMs < 0 || *r.DelayMs > 5000 {
		return invalid("delay_ms", "must be between 0 and 5000 ms")
	}
	if r.TimeoutMs < 100 || r.TimeoutMs > 10000 {
		return invalid("timeout_ms", "must be between 100 and 10000 ms")
	}
	if r.Flood {
		zero := 0
		r.DelayMs = &zero
	}
	return nil
}

func (r *BLEReadRequest) Normalize(defaultAdapter string) error {
	ad, mac, err := normalizeTarget(r.Adapter, r.Target, defaultAdapter)
	if err != nil {
		return err
	}
	r.Adapter, r.Target = ad, mac
	char, err := NormalizeCharacteristic(r.Characteristic)
	if err != nil {
		return invalid("characteristic", "%v", err)
	}
	r.Characteristic = char
	return normalizeRateDuration("", &r.Rate, &r.Duration, &r.MaxOps, 20, 60, 400)
}

func (r *BLECycleRequest) Normalize(defaultAdapter string) error {
	ad, mac, err := normalizeTarget(r.Adapter, r.Target, defaultAdapter)
	if err != nil {
		return err
	}
	r.Adapter, r.Target = ad, mac
	return normalizeCyclesGap(&r.Cycles, &r.Hold, &r.Gap)
}

func (r *BLEWriteCommandRequest) Normalize(defaultAdapter string) error {
	ad, mac, err := normalizeTarget(r.Adapter, r.Target, defaultAdapter)
	if err != nil {
		return err
	}
	r.Adapter, r.Target = ad, mac
	if !r.ConfirmFixture {
		return invalid("confirm_fixture", "explicit confirmation for the fixed write fixture is required")
	}
	if r.Rate == 0 {
		r.Rate = 100
	}
	if r.Duration == 0 {
		r.Duration = 10
	}
	if r.MaxOps == 0 {
		r.MaxOps = 1000
	}
	if r.Baseline == nil {
		v := 5.0
		r.Baseline = &v
	}
	if r.Recovery == nil {
		v := 10.0
		r.Recovery = &v
	}
	if r.Rate < 0.1 || r.Rate > 100 {
		return invalid("rate", "must be between 0.1 and 100 operations/s")
	}
	if r.Duration < 1 || r.Duration > 10 {
		return invalid("duration", "must be between 1 and 10 seconds")
	}
	if r.MaxOps < 1 || r.MaxOps > 1000 {
		return invalid("max_ops", "must be between 1 and 1000")
	}
	if *r.Baseline < 0 || *r.Baseline > 60 {
		return invalid("baseline", "must be between 0 and 60 seconds")
	}
	if *r.Recovery < 0 || *r.Recovery > 120 {
		return invalid("recovery", "must be between 0 and 120 seconds")
	}
	return nil
}

func (r *BLEWriteRequest) Normalize(defaultAdapter string) error {
	ad, mac, err := normalizeTarget(r.Adapter, r.Target, defaultAdapter)
	if err != nil {
		return err
	}
	r.Adapter, r.Target = ad, mac
	if !r.Confirm {
		return invalid("confirm", "explicit write confirmation is required")
	}
	char, err := NormalizeCharacteristic(r.Characteristic)
	if err != nil {
		return invalid("characteristic", "%v", err)
	}
	r.Characteristic = char
	payload, err := hex.DecodeString(strings.TrimSpace(r.PayloadHex))
	if err != nil || len(payload) == 0 {
		return invalid("payload_hex", "must be a non-empty even-length hex string")
	}
	if len(payload) > 512 {
		return invalid("payload_hex", "must be at most 512 bytes")
	}
	r.PayloadHex = strings.ToLower(strings.TrimSpace(r.PayloadHex))
	r.Mode = strings.ToLower(strings.TrimSpace(r.Mode))
	if r.Mode == "" {
		r.Mode = "without"
	}
	if r.Mode != "with" && r.Mode != "without" {
		return invalid("mode", "must be with or without (response)")
	}
	if r.Rate == 0 {
		r.Rate = 5
	}
	if r.Duration == 0 {
		r.Duration = 5
	}
	if r.MaxOps == 0 {
		r.MaxOps = 25
	}
	if r.Rate < 0.1 || r.Rate > 100 {
		return invalid("rate", "must be between 0.1 and 100 operations/s")
	}
	if r.Duration < 1 || r.Duration > 30 {
		return invalid("duration", "must be between 1 and 30 seconds")
	}
	if r.MaxOps < 1 || r.MaxOps > 1000 {
		return invalid("max_ops", "must be between 1 and 1000")
	}
	return nil
}

func (r *GATTAuditRequest) Normalize(defaultAdapter string) error {
	ad, mac, err := normalizeTarget(r.Adapter, r.Target, defaultAdapter)
	if err != nil {
		return err
	}
	r.Adapter, r.Target = ad, mac
	if r.MaxReads == 0 {
		r.MaxReads = 64
	}
	if r.MaxReads < 1 || r.MaxReads > 128 {
		return invalid("max_reads", "must be between 1 and 128")
	}
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// TestCase describes one built-in bounded test scenario and its security test category.
type TestCase struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	TitleZH     string `json:"title_zh"`
	TitleEN     string `json:"title_en"`
	Transport   string `json:"transport"`
	Category    string `json:"category"`
	CategoryZH  string `json:"category_zh"`
	CategoryEN  string `json:"category_en"`
	IsDoS       bool   `json:"is_dos"`
	Description string `json:"description"`
	PurposeZH   string `json:"purpose_zh"`
	PurposeEN   string `json:"purpose_en"`
	Limits      string `json:"limits"`
}

// Cases is the catalog of built-in bounded test scenarios.
var Cases = map[string]TestCase{
	"br-sdp": {
		ID: "br-sdp", Kind: "br-sdp",
		TitleZH: "BR/EDR · SDP 服务搜索负载", TitleEN: "BR/EDR · SDP Service Search Load",
		Transport: "BR/EDR", Category: "dos-load",
		CategoryZH: "有界 DoS / 协议负载压测", CategoryEN: "Bounded DoS / Protocol Load",
		IsDoS:       true,
		Description: "在 SDP PSM 1 上有界发送 ServiceSearch 请求并核对响应",
		PurposeZH:   "持续发送合法 SDP ServiceSearch 请求，观察目标 SDP 协议栈在高频查询下的时延退化、丢响应或断连行为。",
		PurposeEN:   "Continuously send bounded SDP ServiceSearch requests to measure SDP stack latency degradation, drops or disconnects.",
		Limits:      "rate 0.1-20/s, duration 1-60s, max_ops <= 400",
	},
	"br-channel": {
		ID: "br-channel", Kind: "br-channel",
		TitleZH: "BR/EDR · L2CAP 信道生命周期", TitleEN: "BR/EDR · L2CAP Channel Churn",
		Transport: "BR/EDR", Category: "lifecycle-stress",
		CategoryZH: "有界 DoS / 信道耗尽压测", CategoryEN: "Bounded DoS / Channel Churn",
		IsDoS:       true,
		Description: "重复建立、保持、关闭到 SDP PSM 1 的 L2CAP 信道",
		PurposeZH:   "反复打开/保持/关闭 L2CAP PSM 1 信道，验证目标连接槽位与资源回收是否泄漏、拒连或异常重启。",
		PurposeEN:   "Repeatedly open, hold and close L2CAP PSM 1 channels to check connection-slot reclamation and stability.",
		Limits:      "cycles 1-10, hold 1-5s, gap 3-30s",
	},
	"l2ping": {
		ID: "l2ping", Kind: "l2ping",
		TitleZH: "BR/EDR · L2CAP Ping 回显", TitleEN: "BR/EDR · L2CAP Ping Echo",
		Transport: "BR/EDR", Category: "connectivity",
		CategoryZH: "连通性 / 时延探测（可选 Flood 压测）", CategoryEN: "Connectivity / Latency (Optional Flood)",
		IsDoS:       false,
		Description: "限次 L2CAP Echo 请求，统计往返时延与丢包",
		PurposeZH:   "默认用于探测 BR/EDR 链路连通性、RTT 时延与丢包率；勾选 Flood (-f) 时可作为轻量 L2CAP 回显洪泛压测。",
		PurposeEN:   "Measures BR/EDR reachability, RTT latency and packet loss by default; enabling Flood (-f) performs bounded echo flood load.",
		Limits:      "count 1-1000, size 44-1024, timeout 100-10000ms",
	},
	"ble-read": {
		ID: "ble-read", Kind: "ble-read",
		TitleZH: "BLE · GATT 特征读取负载", TitleEN: "BLE · GATT Characteristic Read Load",
		Transport: "BLE", Category: "dos-load",
		CategoryZH: "有界 DoS / GATT 读取压测", CategoryEN: "Bounded DoS / GATT Read Load",
		IsDoS:       true,
		Description: "在已确认的 GATT 特征上有界重复读取",
		PurposeZH:   "按设定速率持续读取目标 GATT 特征，验证 BLE 协议栈与外设在高频读请求下的稳定性与响应时间。",
		PurposeEN:   "Repeatedly read a confirmed GATT characteristic at a bounded rate to observe BLE stack responsiveness and stability.",
		Limits:      "rate 0.1-20/s, duration 1-60s, max_ops <= 400",
	},
	"ble-cycle": {
		ID: "ble-cycle", Kind: "ble-cycle",
		TitleZH: "BLE · 连接生命周期", TitleEN: "BLE · Connection Churn",
		Transport: "BLE", Category: "lifecycle-stress",
		CategoryZH: "有界 DoS / 连接耗尽压测", CategoryEN: "Bounded DoS / Connection Churn",
		IsDoS:       true,
		Description: "顺序 LE 连接、保持与主动断开",
		PurposeZH:   "循环建立与断开 LE 连接，检测外设在频繁建断连后是否出现无法重新广播、连接槽位耗尽或卡死。",
		PurposeEN:   "Sequentially connect, hold and disconnect LE links to check re-advertising and connection-slot cleanup.",
		Limits:      "cycles 1-10, hold 1-5s, gap 3-30s",
	},
	"ble-write-command": {
		ID: "ble-write-command", Kind: "ble-write-command",
		TitleZH: "BLE · 专用 Fixture 无响应写入", TitleEN: "BLE · Fixture Write-Command Flood",
		Transport: "BLE", Category: "dos-load",
		CategoryZH: "有界 DoS / 无响应写洪泛压测", CategoryEN: "Bounded DoS / Write-Command Flood",
		IsDoS:       true,
		Description: "对固定测试外设连续发送 BTDS+序号 无响应写并做同链路探针",
		PurposeZH:   "面向固定测试 Fixture 高速发送无响应写命令（最高 100 cmd/s），并用同链路探针观察通信退化与恢复情况。",
		PurposeEN:   "Send high-rate BTDS+seq write-without-response commands (up to 100 cmd/s) to the fixed test fixture with same-link health probes.",
		Limits:      "rate <= 100/s, duration <= 10s, max_ops <= 1000",
	},
	"ble-write": {
		ID: "ble-write", Kind: "ble-write",
		TitleZH: "BLE · 通用 GATT 有界写入", TitleEN: "BLE · Generic Bounded GATT Write",
		Transport: "BLE", Category: "write-stress",
		CategoryZH: "有界写入压测 / 健壮性测试", CategoryEN: "Bounded Write Stress / Robustness",
		IsDoS:       true,
		Description: "向选定特征发送固定载荷的有响应/无响应写入",
		PurposeZH:   "向指定特征持续发送固定十六进制载荷（有响应/无响应），用于写通道抗压及外设状态健壮性测试。",
		PurposeEN:   "Repeatedly write a fixed hex payload (with or without response) to assess write-path stress and robustness.",
		Limits:      "rate <= 100/s, duration <= 30s, max_ops <= 1000",
	},
	"gatt-audit": {
		ID: "gatt-audit", Kind: "gatt-audit",
		TitleZH: "BLE · GATT 安全审计", TitleEN: "BLE · GATT Security Audit",
		Transport: "BLE", Category: "security-audit",
		CategoryZH: "只读安全审计（非 DoS）", CategoryEN: "Read-Only Security Audit (Non-DoS)",
		IsDoS:       false,
		Description: "不发起配对，枚举 GATT 服务并对可读特征做限次读取审计",
		PurposeZH:   "非压力测试：在未配对情况下枚举 GATT 服务并对可读特征限次读取，排查未授权敏感数据暴露与权限配置缺失。",
		PurposeEN:   "Non-DoS audit: enumerate GATT services without pairing and read readable characteristics to detect unauthorized data exposure.",
		Limits:      "max_reads <= 128",
	},
}

// TestResult is persisted to result.json and returned in job results.
type TestResult struct {
	RunID          string         `json:"run_id"`
	Case           string         `json:"case"`
	Kind           string         `json:"kind"`
	Status         string         `json:"status"`
	Title          string         `json:"title"`
	Target         string         `json:"target"`
	Adapter        string         `json:"adapter"`
	StartedAt      time.Time      `json:"started_at"`
	FinishedAt     time.Time      `json:"finished_at"`
	DurationMs     int64          `json:"duration_ms"`
	Metrics        map[string]any `json:"metrics"`
	Findings       []Finding      `json:"findings"`
	Plan           map[string]any `json:"plan,omitempty"`
	Capture        string         `json:"capture,omitempty"`
	CaptureSummary *HCIResult     `json:"capture_summary,omitempty"`
	Data           map[string]any `json:"data,omitempty"`
	Interpretation []string       `json:"interpretation"`
	Error          string         `json:"error,omitempty"`
	Version        string         `json:"version"`
}

// RunSummary is returned by GET /runs.
type RunSummary struct {
	ID            string    `json:"id"`
	Case          string    `json:"case"`
	Kind          string    `json:"kind"`
	Title         string    `json:"title"`
	Status        string    `json:"status"`
	Target        string    `json:"target"`
	Adapter       string    `json:"adapter"`
	CreatedAt     time.Time `json:"created_at"`
	DurationMs    int64     `json:"duration_ms"`
	Capture       string    `json:"capture"`
	FindingsCount int       `json:"findings_count"`
	Security      string    `json:"security"`
	ReportURL     string    `json:"report_url"`
}

// RunFile describes one file in an evidence run.
type RunFile struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// RunDetail is returned by GET /runs/{id}.
type RunDetail struct {
	ID             string         `json:"id"`
	Result         TestResult     `json:"result"`
	Plan           map[string]any `json:"plan"`
	Files          []RunFile      `json:"files"`
	ManifestOK     bool           `json:"manifest_ok"`
	ManifestErrors []string       `json:"manifest_errors,omitempty"`
}

// BTSnoop upload/summary response is HCIResult (see btsnoop.go).
