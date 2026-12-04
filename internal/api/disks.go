package api

import "net/http"

// registerDiskRoutes kalıcı disk uçlarını kaydeder.
// TODO(S1): gerçekleştirim.
func (s *Server) registerDiskRoutes(mux *http.ServeMux, a func(http.HandlerFunc) http.Handler) {
	mux.Handle("GET /api/labs/{id}/disks", a(s.handleListDisks))
	mux.Handle("POST /api/labs/{id}/nodes/{node}/reset", a(s.handleResetNode))
	mux.Handle("POST /api/labs/{id}/reset", a(s.handleResetLab))
}

func (s *Server) handleListDisks(w http.ResponseWriter, r *http.Request) { notImplemented(w) }
func (s *Server) handleResetNode(w http.ResponseWriter, r *http.Request) { notImplemented(w) }
func (s *Server) handleResetLab(w http.ResponseWriter, r *http.Request)  { notImplemented(w) }
