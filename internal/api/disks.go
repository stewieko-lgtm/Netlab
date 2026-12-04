package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

// registerDiskRoutes kalıcı disk uçlarını kaydeder.
func (s *Server) registerDiskRoutes(mux *http.ServeMux, a func(http.HandlerFunc) http.Handler) {
	mux.Handle("GET /api/labs/{id}/disks", a(s.handleListDisks))
	mux.Handle("POST /api/labs/{id}/nodes/{node}/reset", a(s.handleResetNode))
	mux.Handle("POST /api/labs/{id}/reset", a(s.handleResetLab))
}

type diskDTO struct {
	NodeID    string    `json:"nodeId"`
	Runtime   string    `json:"runtime"`
	SizeBytes int64     `json:"sizeBytes"`
	Snapshots int       `json:"snapshots"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (s *Server) handleListDisks(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validLabID(w, id) {
		return
	}
	if _, err := s.o.Store.Load(id); err != nil {
		s.storeErr(w, "load", id, err)
		return
	}
	infos, err := s.o.Manager.Disks(r.Context(), id)
	if err != nil {
		s.log.Error("kalıcı diskler okunamadı", "lab", id, "err", err)
		writeError(w, http.StatusInternalServerError, "Kalıcı diskler okunamadı; ayrıntı sunucu günlüğündedir.")
		return
	}
	nodes := make([]diskDTO, 0, len(infos))
	for _, i := range infos {
		nodes = append(nodes, diskDTO{i.NodeID, i.Runtime, i.SizeBytes, i.Snapshots, i.UpdatedAt})
	}
	writeJSON(w, http.StatusOK, map[string]any{"nodes": nodes})
}

func (s *Server) handleResetNode(w http.ResponseWriter, r *http.Request) {
	id, node := r.PathValue("id"), r.PathValue("node")
	if !validLabID(w, id) {
		return
	}
	if !model.ValidID(node) {
		writeError(w, http.StatusBadRequest, "Geçersiz düğüm kimliği.")
		return
	}
	defer s.locks.lock(id)()
	if _, err := s.o.Store.Load(id); err != nil {
		s.storeErr(w, "load", id, err)
		return
	}
	s.finishReset(w, id, s.o.Manager.ResetNode(r.Context(), id, node))
}

func (s *Server) handleResetLab(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validLabID(w, id) {
		return
	}
	defer s.locks.lock(id)()
	if _, err := s.o.Store.Load(id); err != nil {
		s.storeErr(w, "load", id, err)
		return
	}
	s.finishReset(w, id, s.o.Manager.ResetLab(r.Context(), id))
}

func (s *Server) finishReset(w http.ResponseWriter, id string, err error) {
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	case errors.Is(err, rt.ErrBusy):
		writeError(w, http.StatusConflict, "Lab çalışırken disk sıfırlanamaz; önce durdurun.")
	default:
		s.log.Error("disk sıfırlanamadı", "lab", id, "err", err)
		writeError(w, http.StatusInternalServerError, "Disk sıfırlanamadı; ayrıntı sunucu günlüğündedir.")
	}
}

// purgeLabData silinen lab'ın kalıcı verisini temizler (hata yalnızca günlüğe yazılır).
func (s *Server) purgeLabData(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := s.o.Manager.PurgeLab(ctx, id); err != nil {
		s.log.Warn("lab kalıcı verisi silinemedi", "lab", id, "err", err)
	}
}
