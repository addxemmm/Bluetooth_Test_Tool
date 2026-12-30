// Package api exposes the versioned JSON API of Bluetooth Test Tool.
package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"runtime/debug"
	"strings"
	"time"

	"github.com/addxemmm/bluetooth-test-tool/internal/bluetooth"
	"github.com/addxemmm/bluetooth-test-tool/internal/config"
	"github.com/addxemmm/bluetooth-test-tool/internal/job"
	"github.com/addxemmm/bluetooth-test-tool/internal/sysop"
	"github.com/addxemmm/bluetooth-test-tool/internal/system"
)

const apiPrefix = "/api/v1"

// Server aggregates all subsystems behind one HTTP handler.
type Server struct {
	cfg     config.Config
	version string
	jobs    *job.Manager
	bt      *bluetooth.Manager
	sys     *system.Service
	runner  sysop.Runner
}

// New constructs the API server.
func New(cfg config.Config, version string, jobs *job.Manager, bt *bluetooth.Manager, sys *system.Service, runner sysop.Runner) *Server {
	if runner == nil {
		runner = sysop.ExecRunner{}
	}
	return &Server{cfg: cfg, version: version, jobs: jobs, bt: bt, sys: sys, runner: runner}
}

// Handler returns the fully wired API handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	s.routes(mux)
	return s.middleware(mux)
}

func (s *Server) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+apiPrefix+"/health", s.handleHealth)
	mux.HandleFunc("GET "+apiPrefix+"/system", s.handleSystem)
	mux.HandleFunc("GET "+apiPrefix+"/adapters", s.handleAdapters)
	mux.HandleFunc("POST "+apiPrefix+"/adapters/policy", s.handleAdapterPolicy)
	mux.HandleFunc("POST "+apiPrefix+"/scan", s.handleScan)
	mux.HandleFunc("GET "+apiPrefix+"/scan/latest", s.handleScanLatest)
	mux.HandleFunc("POST "+apiPrefix+"/inspect", s.handleInspect)

	mux.HandleFunc("POST "+apiPrefix+"/tests/br-sdp", s.handleBRSDP)
	mux.HandleFunc("POST "+apiPrefix+"/tests/br-channel", s.handleBRChannel)
	mux.HandleFunc("POST "+apiPrefix+"/tests/l2ping", s.handleL2Ping)
	mux.HandleFunc("POST "+apiPrefix+"/tests/ble-read", s.handleBLERead)
	mux.HandleFunc("POST "+apiPrefix+"/tests/ble-cycle", s.handleBLECycle)
	mux.HandleFunc("POST "+apiPrefix+"/tests/ble-write-command", s.handleBLEWriteCommand)
	mux.HandleFunc("POST "+apiPrefix+"/tests/ble-write", s.handleBLEWrite)
	mux.HandleFunc("POST "+apiPrefix+"/tests/gatt-audit", s.handleGATTAudit)

	mux.HandleFunc("GET "+apiPrefix+"/fixture", s.handleFixtureStatus)
	mux.HandleFunc("POST "+apiPrefix+"/fixture/start", s.handleFixtureStart)
	mux.HandleFunc("POST "+apiPrefix+"/fixture/stop", s.handleFixtureStop)
	mux.HandleFunc("GET "+apiPrefix+"/fixture/log", s.handleFixtureLog)

	mux.HandleFunc("GET "+apiPrefix+"/sniffer", s.handleSnifferStatus)
	mux.HandleFunc("POST "+apiPrefix+"/sniffer/start", s.handleSnifferStart)
	mux.HandleFunc("POST "+apiPrefix+"/sniffer/stop", s.handleSnifferStop)
	mux.HandleFunc("GET "+apiPrefix+"/sniffer/log", s.handleSnifferLog)
	mux.HandleFunc("GET "+apiPrefix+"/sniffer/feed", s.handleSnifferFeed)
	mux.HandleFunc("GET "+apiPrefix+"/sniffer/captures", s.handleOTACaptures)
	mux.HandleFunc("GET "+apiPrefix+"/sniffer/captures/{id}/packets", s.handleOTACapturePackets)
	mux.HandleFunc("GET "+apiPrefix+"/sniffer/captures/{id}/download", s.handleOTACaptureDownload)
	mux.HandleFunc("DELETE "+apiPrefix+"/sniffer/captures/{id}", s.handleOTACaptureDelete)
	mux.HandleFunc("POST "+apiPrefix+"/analysis/ota", s.handleOTAAnalyze)

	mux.HandleFunc("GET "+apiPrefix+"/jobs", s.handleJobs)
	mux.HandleFunc("GET "+apiPrefix+"/jobs/{id}", s.handleJobGet)
	mux.HandleFunc("GET "+apiPrefix+"/jobs/{id}/log", s.handleJobLog)
	mux.HandleFunc("DELETE "+apiPrefix+"/jobs/{id}", s.handleJobStop)

	mux.HandleFunc("GET "+apiPrefix+"/runs", s.handleRuns)
	mux.HandleFunc("GET "+apiPrefix+"/runs/{id}", s.handleRunGet)
	mux.HandleFunc("GET "+apiPrefix+"/runs/{id}/report", s.handleRunReport)
	mux.HandleFunc("GET "+apiPrefix+"/runs/{id}/files/{name}", s.handleRunFile)
	mux.HandleFunc("POST "+apiPrefix+"/runs/{id}/verify", s.handleRunVerify)
	mux.HandleFunc("DELETE "+apiPrefix+"/runs/{id}", s.handleRunDelete)

	mux.HandleFunc("POST "+apiPrefix+"/analysis/btsnoop", s.handleBTSnoopUpload)

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "API endpoint not found")
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (r *statusRecorder) WriteHeader(code int) {
	if !r.wrote {
		r.status = code
		r.wrote = true
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(p []byte) (int, error) {
	r.wrote = true
	return r.ResponseWriter.Write(p)
}

func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		defer func() {
			if rv := recover(); rv != nil {
				log.Printf("panic serving %s %s: %v\n%s", r.Method, r.URL.Path, rv, debug.Stack())
				if !rec.wrote {
					writeError(rec, http.StatusInternalServerError, "internal server error")
				}
			}
			log.Printf("%s %s -> %d (%s)", r.Method, r.URL.Path, rec.status, time.Since(start).Round(time.Millisecond))
		}()
		if r.URL.Path != "/" && r.URL.Path != "" {
			cleaned := r.URL.Path
			for strings.Contains(cleaned, "//") {
				cleaned = strings.ReplaceAll(cleaned, "//", "/")
			}
			r.URL.Path = cleaned
		}
		rec.Header().Set("X-Content-Type-Options", "nosniff")
		rec.Header().Set("Referrer-Policy", "no-referrer")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			rec.Header().Set("Cache-Control", "no-store")
			if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions && !sameOrigin(r) {
				writeError(rec, http.StatusForbidden, "cross-origin request blocked")
				return
			}
			if s.cfg.APIToken != "" && strings.HasPrefix(r.URL.Path, apiPrefix+"/") &&
				r.URL.Path != apiPrefix+"/health" && !s.authorized(r) {
				writeError(rec, http.StatusUnauthorized, "unauthorized: missing or invalid API token")
				return
			}
		}
		next.ServeHTTP(rec, r)
	})
}

func (s *Server) authorized(r *http.Request) bool {
	if s.cfg.APIToken == "" {
		return true
	}
	token := ""
	if auth := strings.TrimSpace(r.Header.Get("Authorization")); len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
		token = strings.TrimSpace(auth[7:])
	}
	if token == "" {
		token = strings.TrimSpace(r.Header.Get("X-API-Key"))
	}
	if token == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(token), []byte(s.cfg.APIToken)) == 1
}

func sameOrigin(r *http.Request) bool {
	if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "null" {
		return false
	}
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	if !strings.EqualFold(u.Host, r.Host) {
		return false
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if xf := r.Header.Get("X-Forwarded-Proto"); xf != "" {
		if i := strings.Index(xf, ","); i >= 0 {
			xf = xf[:i]
		}
		if xf = strings.ToLower(strings.TrimSpace(xf)); xf == "http" || xf == "https" {
			scheme = xf
		}
	}
	return strings.EqualFold(u.Scheme, scheme)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v == nil {
		return
	}
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("write json response: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]any{
		"code":    status*100 + 1,
		"message": message,
	})
}

func handleError(w http.ResponseWriter, err error) {
	if err == nil {
		return
	}
	status := http.StatusInternalServerError
	var v *bluetooth.ValidationError
	var c *bluetooth.ConflictError
	var u *bluetooth.UnsupportedError
	var upstream *bluetooth.UpstreamError
	switch {
	case errors.As(err, &v):
		status = http.StatusBadRequest
	case errors.As(err, &c):
		status = http.StatusConflict
	case errors.As(err, &u):
		status = http.StatusNotImplemented
	case errors.As(err, &upstream):
		status = http.StatusBadGateway
	case errors.Is(err, context.Canceled):
		status = http.StatusRequestTimeout
	case errors.Is(err, context.DeadlineExceeded):
		status = http.StatusGatewayTimeout
	case errors.Is(err, os.ErrNotExist):
		status = http.StatusNotFound
	}
	if status == http.StatusInternalServerError {
		log.Printf("api internal error: %v", err)
	}
	if v != nil && v.Field != "" {
		writeJSON(w, status, map[string]any{
			"code":    status*100 + 1,
			"message": err.Error(),
			"field":   v.Field,
		})
		return
	}
	writeError(w, status, err.Error())
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	if r.Body == nil {
		return &bluetooth.ValidationError{Message: "request body is required"}
	}
	body := http.MaxBytesReader(w, r.Body, 4<<20)
	defer body.Close()
	dec := json.NewDecoder(body)
	if err := dec.Decode(dst); err != nil {
		return &bluetooth.ValidationError{Message: "invalid JSON body: " + err.Error()}
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return &bluetooth.ValidationError{Message: "unexpected trailing JSON data"}
	}
	return nil
}

func requireID(id, what string) error {
	if strings.TrimSpace(id) == "" {
		return &bluetooth.ValidationError{Message: fmt.Sprintf("%s is required", what)}
	}
	return nil
}
