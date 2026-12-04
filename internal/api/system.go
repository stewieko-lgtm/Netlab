package api

import "net/http"

// registerSystemRoutes sistem kaynak göstergesi uçlarını kaydeder.
// TODO(S5): gerçekleştirim.
func (s *Server) registerSystemRoutes(mux *http.ServeMux, a func(http.HandlerFunc) http.Handler) {
	mux.Handle("GET /api/system", a(s.handleSystem))
}

func (s *Server) handleSystem(w http.ResponseWriter, r *http.Request) { notImplemented(w) }
