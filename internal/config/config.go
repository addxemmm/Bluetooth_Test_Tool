// Package config loads runtime configuration from environment variables.
// Bluetooth Test Tool is stateless: all durable state lives under /data and
// live jobs live only in memory.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Config is the complete runtime configuration.
type Config struct {
	ListenAddr        string
	APIToken          string
	DataDir           string
	RunDir            string
	CapturesDir       string
	EvidenceDir       string
	HelperPath        string
	HelperPython      string
	DefaultAdapter    string
	ExternalOnly      bool
	EnableCapture     bool
	MaxUpload         int64
	ShutdownGrace     time.Duration
	HelperTimeout     time.Duration
	CaptureStartGrace time.Duration
}

// Load builds a Config from the process environment with safe defaults.
func Load() Config {
	dataDir := env("BT_DATA_DIR", "/data")
	enableCapture := true
	if v := strings.TrimSpace(os.Getenv("BT_ENABLE_CAPTURE")); v != "" {
		switch strings.ToLower(v) {
		case "0", "false", "no", "off":
			enableCapture = false
		}
	}
	externalOnly := true
	if v := strings.TrimSpace(os.Getenv("BT_EXTERNAL_ONLY")); v != "" {
		switch strings.ToLower(v) {
		case "0", "false", "no", "off":
			externalOnly = false
		}
	}
	return Config{
		ListenAddr:        env("BT_LISTEN", "0.0.0.0:18081"),
		APIToken:          env("BT_API_TOKEN", ""),
		DataDir:           dataDir,
		RunDir:            env("BT_RUN_DIR", "/run/bluetooth-test-tool"),
		CapturesDir:       env("BT_CAPTURES_DIR", filepath.Join(dataDir, "captures")),
		EvidenceDir:       env("BT_EVIDENCE_DIR", filepath.Join(dataDir, "evidence")),
		HelperPath:        env("BT_HELPER", "/opt/bt-helper/bt_helper.py"),
		HelperPython:      env("BT_HELPER_PYTHON", "/opt/bt-helper/venv/bin/python"),
		DefaultAdapter:    env("BT_DEFAULT_ADAPTER", ""),
		ExternalOnly:      externalOnly,
		EnableCapture:     enableCapture,
		MaxUpload:         64 << 20,
		ShutdownGrace:     15 * time.Second,
		HelperTimeout:     30 * time.Second,
		CaptureStartGrace: 250 * time.Millisecond,
	}
}

// EnsureDirs creates runtime and data directories.
func (c Config) EnsureDirs() error {
	dirs := []string{
		c.DataDir, c.RunDir, c.CapturesDir, c.EvidenceDir,
		filepath.Join(c.DataDir, "scans"),
	}
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create %s: %w", dir, err)
		}
	}
	return nil
}

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

// EnvPort extracts a TCP port from a listen address for health checks/tests.
func EnvPort(listen string) int {
	for i := len(listen) - 1; i >= 0; i-- {
		if listen[i] == ':' {
			if n, err := strconv.Atoi(listen[i+1:]); err == nil && n >= 1 && n <= 65535 {
				return n
			}
			break
		}
	}
	return 18081
}
