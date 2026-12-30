package api

import (
	"net/http"

	"github.com/addxemmm/bluetooth-test-tool/internal/bluetooth"
)

func (s *Server) handleFixtureStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.bt.FixtureStatus())
}

func (s *Server) handleFixtureStart(w http.ResponseWriter, r *http.Request) {
	var req bluetooth.FixtureRequest
	if err := decodeJSON(w, r, &req); err != nil {
		handleError(w, err)
		return
	}
	status, err := s.bt.StartFixture(r.Context(), req)
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleFixtureStop(w http.ResponseWriter, r *http.Request) {
	status := s.bt.StopFixture()
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleFixtureLog(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"chunk":  s.bt.FixtureLog(),
		"status": s.bt.FixtureStatus(),
	})
}
