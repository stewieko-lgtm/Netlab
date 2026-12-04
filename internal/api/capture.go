package api

import "net/http"

// registerCaptureRoutes paket yakalama (pcap) uçlarını kaydeder.
// TODO(S3): gerçekleştirim.
func (s *Server) registerCaptureRoutes(mux *http.ServeMux, a func(http.HandlerFunc) http.Handler) {
	mux.Handle("POST /api/labs/{id}/links/{link}/captures", a(s.handleStartCapture))
	mux.Handle("GET /api/labs/{id}/captures", a(s.handleListCaptures))
	mux.Handle("POST /api/labs/{id}/captures/{c}/stop", a(s.handleStopCapture))
	mux.Handle("GET /api/labs/{id}/captures/{c}/pcap", a(s.handleCapturePcap))
	mux.Handle("DELETE /api/labs/{id}/captures/{c}", a(s.handleDeleteCapture))
	mux.Handle("GET /api/labs/{id}/links/{link}/pcap-stream", a(s.handlePcapStream))
	mux.Handle("GET /ws/capture/{lab}/{c}", a(s.handleWSCapture))
}

func (s *Server) handleStartCapture(w http.ResponseWriter, r *http.Request)  { notImplemented(w) }
func (s *Server) handleListCaptures(w http.ResponseWriter, r *http.Request)  { notImplemented(w) }
func (s *Server) handleStopCapture(w http.ResponseWriter, r *http.Request)   { notImplemented(w) }
func (s *Server) handleCapturePcap(w http.ResponseWriter, r *http.Request)   { notImplemented(w) }
func (s *Server) handleDeleteCapture(w http.ResponseWriter, r *http.Request) { notImplemented(w) }
func (s *Server) handlePcapStream(w http.ResponseWriter, r *http.Request)    { notImplemented(w) }
func (s *Server) handleWSCapture(w http.ResponseWriter, r *http.Request)     { notImplemented(w) }
