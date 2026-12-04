package api

import "net/http"

// registerDay0Routes day-0 iskelet uçlarını kaydeder.
// TODO(S6): gerçekleştirim.
func (s *Server) registerDay0Routes(mux *http.ServeMux, a func(http.HandlerFunc) http.Handler) {
	mux.Handle("GET /api/day0/skeleton", a(s.handleDay0Skeleton))
}

func (s *Server) handleDay0Skeleton(w http.ResponseWriter, r *http.Request) { notImplemented(w) }
