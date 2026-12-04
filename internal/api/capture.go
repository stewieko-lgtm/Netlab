package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/coder/websocket"

	"github.com/stewieko-lgtm/netlab/internal/lab"
	"github.com/stewieko-lgtm/netlab/internal/model"
	"github.com/stewieko-lgtm/netlab/internal/trace"
)

// CaptureService paket yakalama katmanının API'nin kullandığı yüzüdür
// (*trace.CaptureManager uygular).
type CaptureService interface {
	Start(labID, linkID, end string, maxBytes int64, maxSeconds int) (trace.Capture, error)
	List(labID string) []trace.Capture
	Get(labID, id string) (trace.Capture, bool)
	Stop(labID, id string) (trace.Capture, error)
	Delete(labID, id string) error
	// DeleteLab lab'ın tüm yakalamalarını durdurup dosyalarıyla siler (lab silinince çağrılmalı).
	DeleteLab(labID string)
	OpenPcap(labID, id string) (io.ReadCloser, int64, error)
	Subscribe(labID, id string) (<-chan trace.Summary, func(), error)
	Stream(ctx context.Context, labID, linkID, end string, maxSeconds int, w io.Writer, onStart func()) error
}

const pcapContentType = "application/vnd.tcpdump.pcap"

// registerCaptureRoutes paket yakalama (pcap) uçlarını kaydeder.
func (s *Server) registerCaptureRoutes(mux *http.ServeMux, a func(http.HandlerFunc) http.Handler) {
	mux.Handle("POST /api/labs/{id}/links/{link}/captures", a(s.handleStartCapture))
	mux.Handle("GET /api/labs/{id}/captures", a(s.handleListCaptures))
	mux.Handle("POST /api/labs/{id}/captures/{c}/stop", a(s.handleStopCapture))
	mux.Handle("GET /api/labs/{id}/captures/{c}/pcap", a(s.handleCapturePcap))
	mux.Handle("DELETE /api/labs/{id}/captures/{c}", a(s.handleDeleteCapture))
	mux.Handle("GET /api/labs/{id}/links/{link}/pcap-stream", a(s.handlePcapStream))
	mux.Handle("GET /ws/capture/{lab}/{c}", a(s.handleWSCapture))
}

// captures yakalama servisini döner; yapılandırılmamışsa 501 yazar.
func (s *Server) captures(w http.ResponseWriter) (CaptureService, bool) {
	if s.o.Captures == nil {
		notImplemented(w)
		return nil, false
	}
	return s.o.Captures, true
}

// captureErr yakalama hatasını HTTP yanıtına çevirir.
func (s *Server) captureErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, trace.ErrCaptureNotFound):
		writeError(w, http.StatusNotFound, "Yakalama bulunamadı.")
	case errors.Is(err, lab.ErrCaptureLinkNotFound):
		writeError(w, http.StatusNotFound, "Link bulunamadı.")
	case errors.Is(err, lab.ErrCaptureLabNotRunning):
		writeError(w, http.StatusConflict, "Lab çalışmıyor; yakalama için önce dağıtın.")
	case errors.Is(err, trace.ErrTooManySessions):
		writeError(w, http.StatusConflict, "Eşzamanlı yakalama sınırına (8) ulaşıldı; birini durdurun.")
	case errors.Is(err, trace.ErrQuotaExceeded):
		writeError(w, http.StatusInsufficientStorage, "Yakalama disk kotası (2 GiB) doldu; eski yakalamaları silin.")
	case errors.Is(err, trace.ErrCaptureClosed):
		writeError(w, http.StatusServiceUnavailable, "Sunucu kapanıyor.")
	default:
		s.log.Error("yakalama hatası", "err", err)
		writeError(w, http.StatusInternalServerError, "Yakalama başarısız; ayrıntı sunucu günlüğündedir.")
	}
}

func validEnd(end string) bool { return end == "" || end == "a" || end == "b" }

func (s *Server) handleStartCapture(w http.ResponseWriter, r *http.Request) {
	cs, ok := s.captures(w)
	if !ok {
		return
	}
	id, link := r.PathValue("id"), r.PathValue("link")
	if !validLabID(w, id) {
		return
	}
	if !model.ValidID(link) {
		writeError(w, http.StatusBadRequest, "Geçersiz link kimliği.")
		return
	}
	var req struct {
		MaxBytes   int64  `json:"maxBytes"`
		MaxSeconds int    `json:"maxSeconds"`
		End        string `json:"end"`
	}
	if r.ContentLength != 0 && !decodeJSON(w, r, &req) {
		return
	}
	if !validEnd(req.End) {
		writeError(w, http.StatusBadRequest, `"end" alanı "a" ya da "b" olmalı.`)
		return
	}
	if req.MaxBytes < 0 || req.MaxSeconds < 0 {
		writeError(w, http.StatusBadRequest, "maxBytes ve maxSeconds negatif olamaz.")
		return
	}
	c, err := cs.Start(id, link, req.End, req.MaxBytes, req.MaxSeconds)
	if err != nil {
		s.captureErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

func (s *Server) handleListCaptures(w http.ResponseWriter, r *http.Request) {
	cs, ok := s.captures(w)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if !validLabID(w, id) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"captures": cs.List(id)})
}

// captureIDs yol parametrelerini doğrular.
func captureIDs(w http.ResponseWriter, lab, c string) bool {
	if !validLabID(w, lab) {
		return false
	}
	if !model.ValidID(c) {
		writeError(w, http.StatusBadRequest, "Geçersiz yakalama kimliği.")
		return false
	}
	return true
}

func (s *Server) handleStopCapture(w http.ResponseWriter, r *http.Request) {
	cs, ok := s.captures(w)
	if !ok {
		return
	}
	id, c := r.PathValue("id"), r.PathValue("c")
	if !captureIDs(w, id, c) {
		return
	}
	got, err := cs.Stop(id, c)
	if err != nil {
		s.captureErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, got)
}

func (s *Server) handleCapturePcap(w http.ResponseWriter, r *http.Request) {
	cs, ok := s.captures(w)
	if !ok {
		return
	}
	id, c := r.PathValue("id"), r.PathValue("c")
	if !captureIDs(w, id, c) {
		return
	}
	rc, size, err := cs.OpenPcap(id, c)
	if err != nil {
		s.captureErr(w, err)
		return
	}
	defer rc.Close()
	h := w.Header()
	h.Set("Content-Type", pcapContentType)
	h.Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", id+"-"+c+".pcap"))
	h.Set("Content-Length", strconv.FormatInt(size, 10))
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, rc)
}

func (s *Server) handleDeleteCapture(w http.ResponseWriter, r *http.Request) {
	cs, ok := s.captures(w)
	if !ok {
		return
	}
	id, c := r.PathValue("id"), r.PathValue("c")
	if !captureIDs(w, id, c) {
		return
	}
	if err := cs.Delete(id, c); err != nil {
		s.captureErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// flushWriter her yazıdan sonra yanıtı istemciye iter (canlı akış).
type flushWriter struct {
	w io.Writer
	f http.Flusher
}

func (fw flushWriter) Write(p []byte) (int, error) {
	n, err := fw.w.Write(p)
	if err == nil && fw.f != nil {
		fw.f.Flush()
	}
	return n, err
}

// handlePcapStream pcap'i diske yazmadan chunked akıtır; istemci kopunca durur.
// Örn: curl -b çerez .../pcap-stream | wireshark -k -i -
func (s *Server) handlePcapStream(w http.ResponseWriter, r *http.Request) {
	cs, ok := s.captures(w)
	if !ok {
		return
	}
	id, link := r.PathValue("id"), r.PathValue("link")
	if !validLabID(w, id) {
		return
	}
	if !model.ValidID(link) {
		writeError(w, http.StatusBadRequest, "Geçersiz link kimliği.")
		return
	}
	q := r.URL.Query()
	end := q.Get("end")
	if !validEnd(end) {
		writeError(w, http.StatusBadRequest, `"end" parametresi "a" ya da "b" olmalı.`)
		return
	}
	maxSeconds := 0
	if v := q.Get("maxSeconds"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, "maxSeconds geçersiz.")
			return
		}
		maxSeconds = n
	}
	ctx, done := s.wsContext(r) // sunucu kapanışında akış da biter
	defer done()
	fl, _ := w.(http.Flusher)
	onStart := func() {
		h := w.Header()
		h.Set("Content-Type", pcapContentType)
		h.Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", id+"-"+link+".pcap"))
		h.Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
	}
	started := false
	err := cs.Stream(ctx, id, link, end, maxSeconds, flushWriter{w, fl}, func() { started = true; onStart() })
	if err != nil && !started {
		s.captureErr(w, err)
	}
}

func (s *Server) handleWSCapture(w http.ResponseWriter, r *http.Request) {
	cs, ok := s.captures(w)
	if !ok {
		return
	}
	labID, c := r.PathValue("lab"), r.PathValue("c")
	if !captureIDs(w, labID, c) {
		return
	}
	if !wsPrecheck(w, r) {
		return
	}
	ch, cancelSub, err := cs.Subscribe(labID, c)
	if err != nil {
		s.captureErr(w, err)
		return
	}
	defer cancelSub()
	ctx, done := s.wsContext(r)
	defer done()
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()
	ctx = conn.CloseRead(ctx)
	ping := time.NewTicker(wsPingEvery)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ping.C:
			pctx, pc := context.WithTimeout(ctx, wsPingTimeout)
			err := conn.Ping(pctx)
			pc()
			if err != nil {
				return
			}
		case sum, ok := <-ch:
			if !ok { // yakalama bitti
				_ = conn.Close(websocket.StatusNormalClosure, "yakalama bitti")
				return
			}
			b, _ := json.Marshal(sum)
			wctx, wc := context.WithTimeout(ctx, wsWriteTimeout)
			err := conn.Write(wctx, websocket.MessageText, b)
			wc()
			if err != nil {
				return
			}
		}
	}
}
