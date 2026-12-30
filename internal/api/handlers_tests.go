package api

import (
	"net/http"
	"strconv"

	"github.com/addxemmm/bluetooth-test-tool/internal/bluetooth"
	"github.com/addxemmm/bluetooth-test-tool/internal/job"
)

func (s *Server) startJobResponse(w http.ResponseWriter, snap job.Snapshot, err error) {
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job": snap})
}

func (s *Server) handleBRSDP(w http.ResponseWriter, r *http.Request) {
	var req bluetooth.BrSDPRequest
	if err := decodeJSON(w, r, &req); err != nil {
		handleError(w, err)
		return
	}
	snap, err := s.bt.StartBRSDP(r.Context(), req)
	s.startJobResponse(w, snap, err)
}

func (s *Server) handleBRChannel(w http.ResponseWriter, r *http.Request) {
	var req bluetooth.BrChannelRequest
	if err := decodeJSON(w, r, &req); err != nil {
		handleError(w, err)
		return
	}
	snap, err := s.bt.StartBRChannel(r.Context(), req)
	s.startJobResponse(w, snap, err)
}

func (s *Server) handleL2Ping(w http.ResponseWriter, r *http.Request) {
	var req bluetooth.L2PingRequest
	if err := decodeJSON(w, r, &req); err != nil {
		handleError(w, err)
		return
	}
	snap, err := s.bt.StartL2Ping(r.Context(), req)
	s.startJobResponse(w, snap, err)
}

func (s *Server) handleBLERead(w http.ResponseWriter, r *http.Request) {
	var req bluetooth.BLEReadRequest
	if err := decodeJSON(w, r, &req); err != nil {
		handleError(w, err)
		return
	}
	snap, err := s.bt.StartBLERead(r.Context(), req)
	s.startJobResponse(w, snap, err)
}

func (s *Server) handleBLECycle(w http.ResponseWriter, r *http.Request) {
	var req bluetooth.BLECycleRequest
	if err := decodeJSON(w, r, &req); err != nil {
		handleError(w, err)
		return
	}
	snap, err := s.bt.StartBLECycle(r.Context(), req)
	s.startJobResponse(w, snap, err)
}

func (s *Server) handleBLEWriteCommand(w http.ResponseWriter, r *http.Request) {
	var req bluetooth.BLEWriteCommandRequest
	if err := decodeJSON(w, r, &req); err != nil {
		handleError(w, err)
		return
	}
	snap, err := s.bt.StartBLEWriteCommand(r.Context(), req)
	s.startJobResponse(w, snap, err)
}

func (s *Server) handleBLEWrite(w http.ResponseWriter, r *http.Request) {
	var req bluetooth.BLEWriteRequest
	if err := decodeJSON(w, r, &req); err != nil {
		handleError(w, err)
		return
	}
	snap, err := s.bt.StartBLEWrite(r.Context(), req)
	s.startJobResponse(w, snap, err)
}

func (s *Server) handleGATTAudit(w http.ResponseWriter, r *http.Request) {
	var req bluetooth.GATTAuditRequest
	if err := decodeJSON(w, r, &req); err != nil {
		handleError(w, err)
		return
	}
	snap, err := s.bt.StartGATTAudit(r.Context(), req)
	s.startJobResponse(w, snap, err)
}

func (s *Server) handleJobs(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("kind")
	writeJSON(w, http.StatusOK, map[string]any{"jobs": s.jobs.List(kind)})
}

func (s *Server) handleJobGet(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := requireID(id, "job id"); err != nil {
		handleError(w, err)
		return
	}
	j, ok := s.jobs.Get(id)
	if !ok {
		writeError(w, http.StatusNotFound, "job not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"job": j.Snapshot()})
}

func (s *Server) handleJobLog(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := requireID(id, "job id"); err != nil {
		handleError(w, err)
		return
	}
	j, ok := s.jobs.Get(id)
	if !ok {
		writeError(w, http.StatusNotFound, "job not found")
		return
	}
	offset := 0
	if raw := r.URL.Query().Get("offset"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			offset = n
		}
	}
	chunk, next := j.LogFrom(offset)
	snap := j.Snapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"chunk": chunk, "next_offset": next, "status": snap.Status, "job": snap,
	})
}

func (s *Server) handleJobStop(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := requireID(id, "job id"); err != nil {
		handleError(w, err)
		return
	}
	j, ok := s.jobs.Get(id)
	if !ok {
		writeError(w, http.StatusNotFound, "job not found")
		return
	}
	stopped := s.jobs.Stop(id)
	writeJSON(w, http.StatusOK, map[string]any{"ok": stopped, "job": j.Snapshot()})
}
