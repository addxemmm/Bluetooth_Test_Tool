package api

import (
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/addxemmm/bluetooth-test-tool/internal/bluetooth"
)

func (s *Server) handleSnifferFeed(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	flt := bluetooth.SnifferFeedFilter{
		HideCRCErr: true,
		Category:   q.Get("category"),
		Query:      q.Get("q"),
	}
	if v := strings.TrimSpace(q.Get("after")); v != "" {
		if n, err := strconv.ParseUint(v, 10, 64); err == nil {
			flt.After = n
		}
	}
	if v := strings.ToLower(strings.TrimSpace(q.Get("hide_crc_err"))); v == "0" || v == "false" {
		flt.HideCRCErr = false
	}
	if v := strings.ToLower(strings.TrimSpace(q.Get("hide_unnamed"))); v == "1" || v == "true" {
		flt.HideUnnamed = true
	}
	if v := strings.TrimSpace(q.Get("min_rssi")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n < 0 {
			flt.MinRSSI = n
		}
	}
	if v := strings.TrimSpace(q.Get("limit")); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			flt.Limit = n
		}
	}
	writeJSON(w, http.StatusOK, s.bt.SnifferFeed(flt))
}

func (s *Server) handleSnifferStatus(w http.ResponseWriter, r *http.Request) {
	_, err := s.runner.LookPath("tshark")
	writeJSON(w, http.StatusOK, map[string]any{
		"status":           s.bt.SnifferStatus(),
		"sniffers":         bluetooth.DiscoverSniffers(),
		"tshark_available": err == nil,
	})
}

func (s *Server) handleSnifferStart(w http.ResponseWriter, r *http.Request) {
	var req bluetooth.SnifferStartRequest
	if err := decodeJSON(w, r, &req); err != nil {
		handleError(w, err)
		return
	}
	st, err := s.bt.StartSniffer(r.Context(), req)
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleSnifferStop(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.bt.StopSniffer())
}

func (s *Server) handleSnifferLog(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status": s.bt.SnifferStatus(),
		"chunk":  s.bt.SnifferLog(),
	})
}

func (s *Server) handleOTACaptures(w http.ResponseWriter, r *http.Request) {
	list, err := s.bt.ListOTACaptures()
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"captures": list})
}

func (s *Server) handleOTACaptureDownload(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	path, err := s.bt.OTACaptureFilePath(id)
	if err != nil {
		handleError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.tcpdump.pcap")
	w.Header().Set("Content-Disposition", `attachment; filename="`+id+`.pcap"`)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, path)
}

func (s *Server) handleOTACapturePackets(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	path, err := s.bt.OTACaptureFilePath(id)
	if err != nil {
		handleError(w, err)
		return
	}
	q := r.URL.Query()
	flt := bluetooth.OTAPacketFilter{
		HideCRCErr: true,
		Dedup:      true,
		Category:   q.Get("category"),
		Query:      q.Get("q"),
		Limit:      100,
	}
	if v := strings.ToLower(strings.TrimSpace(q.Get("hide_crc_err"))); v == "0" || v == "false" {
		flt.HideCRCErr = false
	}
	if v := strings.ToLower(strings.TrimSpace(q.Get("dedup"))); v == "0" || v == "false" {
		flt.Dedup = false
	}
	if v := strings.ToLower(strings.TrimSpace(q.Get("hide_unnamed"))); v == "1" || v == "true" {
		flt.HideUnnamed = true
	}
	if v := strings.TrimSpace(q.Get("min_rssi")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n < 0 {
			flt.MinRSSI = n
		}
	}
	if v := strings.TrimSpace(q.Get("offset")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			flt.Offset = n
		}
	}
	if v := strings.TrimSpace(q.Get("limit")); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			flt.Limit = n
		}
	}
	res, err := bluetooth.ReadOTACapturePackets(path, id, flt)
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleOTACaptureDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.bt.DeleteOTACapture(r.PathValue("id")); err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

type otaAnalyzeRequest struct {
	CaptureID string `json:"capture_id"`
}

func (s *Server) handleOTAAnalyze(w http.ResponseWriter, r *http.Request) {
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if strings.HasPrefix(mediaType, "multipart/") {
		s.handleOTAAnalyzeMultipart(w, r)
		return
	}
	var req otaAnalyzeRequest
	if err := decodeJSON(w, r, &req); err != nil {
		handleError(w, err)
		return
	}
	if strings.TrimSpace(req.CaptureID) == "" {
		writeError(w, http.StatusBadRequest, `provide a multipart file upload or {"capture_id": "..."}`)
		return
	}
	path, err := s.bt.OTACaptureFilePath(req.CaptureID)
	if err != nil {
		handleError(w, err)
		return
	}
	res, err := bluetooth.AnalyzeOTACaptureFile(r.Context(), s.runner, path)
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleOTAAnalyzeMultipart(w http.ResponseWriter, r *http.Request) {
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
	ext := ".pcap"
	if strings.HasSuffix(strings.ToLower(header.Filename), ".pcapng") {
		ext = ".pcapng"
	}
	tmp, err := os.CreateTemp(s.cfg.RunDir, "upload-*"+ext)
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
	res, err := bluetooth.AnalyzeOTACaptureFile(r.Context(), s.runner, tmpPath)
	if err != nil {
		handleError(w, err)
		return
	}
	res.File = filepath.Base(header.Filename)
	writeJSON(w, http.StatusOK, res)
}
