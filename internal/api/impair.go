package api

import "net/http"

// registerImpairRoutes link bozulması (impair) uçlarını kaydeder.
// TODO(S2): gerçekleştirim.
func (s *Server) registerImpairRoutes(mux *http.ServeMux, a func(http.HandlerFunc) http.Handler) {
	mux.Handle("PUT /api/labs/{id}/links/{link}/impair", a(s.handlePutImpair))
}

func (s *Server) handlePutImpair(w http.ResponseWriter, r *http.Request) { notImplemented(w) }
