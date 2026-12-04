package api

import (
	"net/http"

	"github.com/stewieko-lgtm/netlab/internal/day0"
)

// registerDay0Routes day-0 iskelet uçlarını kaydeder.
func (s *Server) registerDay0Routes(mux *http.ServeMux, a func(http.HandlerFunc) http.Handler) {
	mux.Handle("GET /api/day0/skeleton", a(s.handleDay0Skeleton))
}

// handleDay0Skeleton GET /api/day0/skeleton?kind=&template= -> {"method","text"}.
func (s *Server) handleDay0Skeleton(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	method, text, ok := day0.Skeleton(q.Get("kind"), q.Get("template"))
	if !ok {
		writeError(w, http.StatusNotFound, "bu tür/şablon için day0 iskeleti yok")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"method": method, "text": text})
}
