package api

import (
	"net/http"
	"time"

	"github.com/addxemmm/bluetooth-test-tool/internal/bluetooth"
)

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"version": s.version,
		"time":    time.Now().UTC(),
	})
}

func (s *Server) handleSystem(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.sys.Info(r.Context()))
}

func (s *Server) handleAdapters(w http.ResponseWriter, r *http.Request) {
	list, err := s.bt.Adapters(r.Context())
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleAdapterPolicy(w http.ResponseWriter, r *http.Request) {
	var req bluetooth.AdapterPolicyUpdate
	if err := decodeJSON(w, r, &req); err != nil {
		handleError(w, err)
		return
	}
	list, err := s.bt.SetAdapterPolicy(r.Context(), req)
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleScan(w http.ResponseWriter, r *http.Request) {
	var req bluetooth.ScanRequest
	if err := decodeJSON(w, r, &req); err != nil {
		handleError(w, err)
		return
	}
	res, err := s.bt.Scan(r.Context(), req)
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleScanLatest(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.bt.LastScan())
}

func (s *Server) handleInspect(w http.ResponseWriter, r *http.Request) {
	var req bluetooth.InspectRequest
	if err := decodeJSON(w, r, &req); err != nil {
		handleError(w, err)
		return
	}
	res, err := s.bt.Inspect(r.Context(), req)
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
