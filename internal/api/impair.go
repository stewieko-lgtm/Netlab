package api

import (
	"net/http"

	"github.com/stewieko-lgtm/netlab/internal/model"
)

// registerImpairRoutes link bozulması (impair) uçlarını kaydeder.
func (s *Server) registerImpairRoutes(mux *http.ServeMux, a func(http.HandlerFunc) http.Handler) {
	mux.Handle("PUT /api/labs/{id}/links/{link}/impair", a(s.handlePutImpair))
}

type impairResponse struct {
	Version  int      `json:"version"`
	Applied  bool     `json:"applied"`
	Warnings []string `json:"warnings"`
}

// handlePutImpair linkin bozulmasını kaydeder (hepsi 0 ise kaldırır); lab
// çalışıyorsa canlı uygular. Lab çalışırken de düzenlenebilir (topoloji sürümü artar).
func (s *Server) handlePutImpair(w http.ResponseWriter, r *http.Request) {
	id, linkID := r.PathValue("id"), r.PathValue("link")
	if !validLabID(w, id) {
		return
	}
	var imp model.Impairment
	if !decodeJSON(w, r, &imp) {
		return
	}
	if err := imp.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, "Geçersiz bozulma değerleri: "+err.Error())
		return
	}
	defer s.locks.lock(id)()
	t, err := s.o.Store.Load(id)
	if err != nil {
		s.storeErr(w, "load", id, err)
		return
	}
	idx := -1
	for i := range t.Links {
		if t.Links[i].ID == linkID {
			idx = i
		}
	}
	if idx < 0 {
		writeError(w, http.StatusNotFound, "Link bulunamadı.")
		return
	}
	var eff *model.Impairment
	if imp != (model.Impairment{}) {
		eff = &imp
	}
	t.Links[idx].Impair = eff
	if err := s.o.Store.Save(t); err != nil {
		s.storeErr(w, "save", id, err)
		return
	}
	resp := impairResponse{Version: t.Version, Warnings: []string{}}
	applied, warns, err := s.o.Manager.SetLinkImpairLive(r.Context(), id, linkID, eff)
	if err != nil {
		resp.Warnings = append(resp.Warnings, err.Error())
	} else {
		resp.Applied = applied
		resp.Warnings = append(resp.Warnings, warns...)
	}
	writeJSON(w, http.StatusOK, resp)
}
