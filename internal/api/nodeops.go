package api

import (
	"errors"
	"net/http"

	"github.com/stewieko-lgtm/netlab/internal/lab"
)

// registerNodeOpsRoutes toplu düğüm işlemi (start/stop/restart) uçlarını kaydeder.
func (s *Server) registerNodeOpsRoutes(mux *http.ServeMux, a func(http.HandlerFunc) http.Handler) {
	mux.Handle("POST /api/labs/{id}/nodes/actions", a(s.handleNodeActions))
}

type nodeActionRequest struct {
	Action string   `json:"action"`
	Nodes  []string `json:"nodes"`
}

// handleNodeActions seçili düğümlere start/stop/restart uygular. İş arka planda
// sürer (202); ilerleme /ws/events ve /state ile izlenir.
func (s *Server) handleNodeActions(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validLabID(w, id) {
		return
	}
	var req nodeActionRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	switch req.Action {
	case lab.ActionStart, lab.ActionStop, lab.ActionRestart:
	default:
		writeError(w, http.StatusBadRequest, "Geçersiz eylem: start, stop veya restart olmalı.")
		return
	}
	if len(req.Nodes) == 0 {
		writeError(w, http.StatusBadRequest, "En az bir düğüm seçilmeli.")
		return
	}
	accepted, rejected, err := s.o.Manager.NodeAction(r.Context(), id, req.Action, req.Nodes)
	if err != nil {
		if errors.Is(err, lab.ErrNotRunning) {
			writeError(w, http.StatusConflict, "Lab çalışmıyor; düğüm işlemi yapılamaz.")
			return
		}
		s.log.Error("düğüm işlemi başarısız", "lab", id, "err", err)
		writeError(w, http.StatusInternalServerError, "Düğüm işlemi başlatılamadı; ayrıntı sunucu günlüğündedir.")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"accepted": accepted, "rejected": rejected})
}
