package api

import "net/http"

// registerLabZipRoutes lab dışa/içe aktarma (zip) uçlarını kaydeder.
// İçe aktarma gövdesi için limitBody istisnası server.go'dadır.
// TODO(S9): gerçekleştirim.
func (s *Server) registerLabZipRoutes(mux *http.ServeMux, a func(http.HandlerFunc) http.Handler) {
	mux.Handle("GET /api/labs/{id}/export", a(s.handleExportLab))
	mux.Handle("POST /api/labs/import", a(s.handleImportLab))
}

func (s *Server) handleExportLab(w http.ResponseWriter, r *http.Request) { notImplemented(w) }
func (s *Server) handleImportLab(w http.ResponseWriter, r *http.Request) { notImplemented(w) }
