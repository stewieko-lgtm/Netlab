package api

import "net/http"

// registerNodeOpsRoutes toplu düğüm işlemi (start/stop/restart) uçlarını kaydeder.
// TODO(S4): gerçekleştirim.
func (s *Server) registerNodeOpsRoutes(mux *http.ServeMux, a func(http.HandlerFunc) http.Handler) {
	mux.Handle("POST /api/labs/{id}/nodes/actions", a(s.handleNodeActions))
}

func (s *Server) handleNodeActions(w http.ResponseWriter, r *http.Request) { notImplemented(w) }
