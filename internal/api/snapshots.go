package api

import "net/http"

// registerSnapshotRoutes VM snapshot uçlarını kaydeder.
// TODO(S8): gerçekleştirim.
func (s *Server) registerSnapshotRoutes(mux *http.ServeMux, a func(http.HandlerFunc) http.Handler) {
	mux.Handle("GET /api/labs/{id}/nodes/{node}/snapshots", a(s.handleListSnapshots))
	mux.Handle("POST /api/labs/{id}/nodes/{node}/snapshots", a(s.handleTakeSnapshot))
	mux.Handle("POST /api/labs/{id}/nodes/{node}/snapshots/{snap}/revert", a(s.handleRevertSnapshot))
	mux.Handle("DELETE /api/labs/{id}/nodes/{node}/snapshots/{snap}", a(s.handleDeleteSnapshot))
}

func (s *Server) handleListSnapshots(w http.ResponseWriter, r *http.Request)  { notImplemented(w) }
func (s *Server) handleTakeSnapshot(w http.ResponseWriter, r *http.Request)   { notImplemented(w) }
func (s *Server) handleRevertSnapshot(w http.ResponseWriter, r *http.Request) { notImplemented(w) }
func (s *Server) handleDeleteSnapshot(w http.ResponseWriter, r *http.Request) { notImplemented(w) }
