package api

import (
	"io"
	"mime"
	"net/http"
	"os"
	"strings"

	"github.com/addxemmm/bluetooth-test-tool/internal/bluetooth"
)

func (s *Server) handleRuns(w http.ResponseWriter, r *http.Request) {
	runs, err := s.bt.ListRuns()
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

func (s *Server) handleRunGet(w http.ResponseWriter, r *http.Request) {
	detail, err := s.bt.GetRun(r.PathValue("id"))
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleRunReport(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	path, err := s.bt.RunFilePath(id, "report.md")
	if err != nil {
		handleError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", `inline; filename="report.md"`)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, path)
}

func (s *Server) handleRunFile(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	name := r.PathValue("name")
	path, err := s.bt.RunFilePath(id, name)
	if err != nil {
		handleError(w, err)
		return
	}
	contentType := "application/octet-stream"
	switch {
	case strings.HasSuffix(name, ".json"):
		contentType = "application/json; charset=utf-8"
	case strings.HasSuffix(name, ".md"):
		contentType = "text/markdown; charset=utf-8"
	case strings.HasSuffix(name, ".jsonl"), strings.HasSuffix(name, ".log"):
		contentType = "text/plain; charset=utf-8"
	}
	w.Header().Set("Content-Type", contentType)
	disposition := "attachment"
	if r.URL.Query().Get("inline") == "1" {
		disposition = "inline"
	}
	w.Header().Set("Content-Disposition", disposition+`; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, path)
}

func (s *Server) handleRunVerify(w http.ResponseWriter, r *http.Request) {
	res, err := s.bt.VerifyRun(r.PathValue("id"))
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleRunDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.bt.DeleteRun(r.PathValue("id")); err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

type btsnoopRequest struct {
	RunID string `json:"run_id"`
}

func (s *Server) handleBTSnoopUpload(w http.ResponseWriter, r *http.Request) {
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if strings.HasPrefix(mediaType, "multipart/") {
		s.handleBTSnoopMultipart(w, r)
		return
	}
	var req btsnoopRequest
	if err := decodeJSON(w, r, &req); err != nil {
		handleError(w, err)
		return
	}
	if strings.TrimSpace(req.RunID) == "" {
		writeError(w, http.StatusBadRequest, "provide a multipart file upload or {\"run_id\": \"...\"}")
		return
	}
	path, err := s.bt.RunFilePath(req.RunID, "capture.btsnoop")
	if err != nil {
		handleError(w, err)
		return
	}
	res, err := bluetooth.AnalyzeBTSnoopFile(path)
	if err != nil {
		writeError(w, http.StatusBadRequest, "capture analysis failed: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleBTSnoopMultipart(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, s.cfg.MaxUpload+8<<20)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart upload: "+err.Error())
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "file field is required")
		return
	}
	defer file.Close()
	if header.Size > s.cfg.MaxUpload {
		writeError(w, http.StatusRequestEntityTooLarge, "capture exceeds upload size limit")
		return
	}
	if err := os.MkdirAll(s.cfg.RunDir, 0o755); err != nil {
		handleError(w, err)
		return
	}
	tmp, err := os.CreateTemp(s.cfg.RunDir, "upload-*.btsnoop")
	if err != nil {
		handleError(w, err)
		return
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	written, copyErr := io.Copy(tmp, io.LimitReader(file, s.cfg.MaxUpload+1))
	closeErr := tmp.Close()
	if copyErr != nil {
		writeError(w, http.StatusBadRequest, "failed to read upload: "+copyErr.Error())
		return
	}
	if closeErr != nil {
		handleError(w, closeErr)
		return
	}
	if written > s.cfg.MaxUpload {
		writeError(w, http.StatusRequestEntityTooLarge, "capture exceeds upload size limit")
		return
	}
	res, err := bluetooth.AnalyzeBTSnoopFile(tmpPath)
	if err != nil {
		writeError(w, http.StatusBadRequest, "capture analysis failed: "+strings.TrimPrefix(err.Error(), "btsnoop: "))
		return
	}
	writeJSON(w, http.StatusOK, res)
}
