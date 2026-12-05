package api

import (
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

// Anlık görüntü uçları. Hata eşlemesi:
//   - geçersiz lab/düğüm/snapshot adı → 400
//   - lab/düğüm/snapshot/disk yok → 404 (liste hariç: diski henüz olmayan düğümde boş liste)
//   - meşgul (aynı düğümde işlem sürüyor), kural ihlali (ad var, disk-only snapshot'a
//     çalışan VM'de dönüş, UEFI canlı snapshot) ya da düğüm VM değil (rt.ErrUnsupported) → 409
//
// savevm/loadvm uzun sürebilir; istek eşzamanlı beklenir ve yanıt süresi
// ResponseController ile uzatılır (sunucuda WriteTimeout yoktur, yine de güvence).

var snapNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,31}$`)

const snapRequestTimeout = 11 * time.Minute

// registerSnapshotRoutes VM snapshot uçlarını kaydeder.
func (s *Server) registerSnapshotRoutes(mux *http.ServeMux, a func(http.HandlerFunc) http.Handler) {
	mux.Handle("GET /api/labs/{id}/nodes/{node}/snapshots", a(s.handleListSnapshots))
	mux.Handle("POST /api/labs/{id}/nodes/{node}/snapshots", a(s.handleTakeSnapshot))
	mux.Handle("POST /api/labs/{id}/nodes/{node}/snapshots/{snap}/revert", a(s.handleRevertSnapshot))
	mux.Handle("DELETE /api/labs/{id}/nodes/{node}/snapshots/{snap}", a(s.handleDeleteSnapshot))
}

type snapshotDTO struct {
	Name         string    `json:"name"`
	Created      time.Time `json:"created"`
	VMState      bool      `json:"vmState"`
	VMStateBytes int64     `json:"vmStateBytes"`
}

func toSnapshotDTO(x rt.Snapshot) snapshotDTO {
	return snapshotDTO{x.Name, x.Created, x.VMState, x.VMStateBytes}
}

// snapPrelude lab/düğüm kimliklerini doğrular ve lab'ın var olduğunu denetler.
func (s *Server) snapPrelude(w http.ResponseWriter, r *http.Request, longOp bool) (id, node string, ok bool) {
	id, node = r.PathValue("id"), r.PathValue("node")
	if !validLabID(w, id) {
		return "", "", false
	}
	if !model.ValidID(node) {
		writeError(w, http.StatusBadRequest, "Geçersiz düğüm kimliği.")
		return "", "", false
	}
	if _, err := s.o.Store.Load(id); err != nil {
		s.storeErr(w, "load", id, err)
		return "", "", false
	}
	if longOp {
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(snapRequestTimeout))
	}
	return id, node, true
}

func (s *Server) snapErr(w http.ResponseWriter, op, id, node string, err error) {
	switch {
	case errors.Is(err, rt.ErrInvalidSnapshotName):
		writeError(w, http.StatusBadRequest, "Geçersiz snapshot adı: harf/rakamla başlamalı; harf, rakam, '.', '_', '-'; en çok 32 karakter.")
	case errors.Is(err, rt.ErrNotFound):
		writeError(w, http.StatusNotFound, "Düğüm diski ya da snapshot bulunamadı.")
	case errors.Is(err, rt.ErrBusy):
		writeError(w, http.StatusConflict, "Bu düğümde başka bir snapshot işlemi sürüyor ya da disk kullanımda.")
	case errors.Is(err, rt.ErrSnapshotRule):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, rt.ErrUnsupported):
		writeError(w, http.StatusConflict, "Snapshot yalnızca VM düğümlerinde desteklenir.")
	default:
		s.log.Error("snapshot işlemi başarısız", "op", op, "lab", id, "node", node, "err", err)
		writeError(w, http.StatusInternalServerError, "Snapshot işlemi başarısız; ayrıntı sunucu günlüğündedir.")
	}
}

func (s *Server) handleListSnapshots(w http.ResponseWriter, r *http.Request) {
	id, node, ok := s.snapPrelude(w, r, false)
	if !ok {
		return
	}
	// Yalnızca listeleme: topolojide olan ama kalıcı diski henüz olmayan (hiç
	// başlatılmamış) düğüm 404 değil boş liste döner; diğer işlemler 404 kalır.
	t, err := s.o.Store.Load(id)
	if err != nil {
		s.storeErr(w, "load", id, err)
		return
	}
	known := false
	for _, n := range t.Nodes {
		known = known || n.ID == node
	}
	if !known {
		writeError(w, http.StatusNotFound, "Düğüm bulunamadı.")
		return
	}
	list, err := s.o.Manager.Snapshots(r.Context(), id, node)
	if errors.Is(err, rt.ErrNotFound) {
		list, err = nil, nil
	}
	if err != nil {
		s.snapErr(w, "list", id, node, err)
		return
	}
	out := make([]snapshotDTO, 0, len(list))
	for _, x := range list {
		out = append(out, toSnapshotDTO(x))
	}
	writeJSON(w, http.StatusOK, map[string]any{"snapshots": out})
}

func (s *Server) handleTakeSnapshot(w http.ResponseWriter, r *http.Request) {
	id, node, ok := s.snapPrelude(w, r, true)
	if !ok {
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if !snapNameRe.MatchString(req.Name) {
		s.snapErr(w, "take", id, node, rt.ErrInvalidSnapshotName)
		return
	}
	if err := s.o.Manager.TakeSnapshot(r.Context(), id, node, req.Name); err != nil {
		s.snapErr(w, "take", id, node, err)
		return
	}
	list, err := s.o.Manager.Snapshots(r.Context(), id, node)
	if err != nil {
		s.snapErr(w, "take", id, node, err)
		return
	}
	for _, x := range list {
		if x.Name == req.Name {
			writeJSON(w, http.StatusCreated, toSnapshotDTO(x))
			return
		}
	}
	writeJSON(w, http.StatusCreated, snapshotDTO{Name: req.Name, Created: time.Now().UTC()})
}

func (s *Server) handleRevertSnapshot(w http.ResponseWriter, r *http.Request) {
	id, node, ok := s.snapPrelude(w, r, true)
	if !ok {
		return
	}
	snap := r.PathValue("snap")
	if !snapNameRe.MatchString(snap) {
		s.snapErr(w, "revert", id, node, rt.ErrInvalidSnapshotName)
		return
	}
	if err := s.o.Manager.RevertSnapshot(r.Context(), id, node, snap); err != nil {
		s.snapErr(w, "revert", id, node, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDeleteSnapshot(w http.ResponseWriter, r *http.Request) {
	id, node, ok := s.snapPrelude(w, r, true)
	if !ok {
		return
	}
	snap := r.PathValue("snap")
	if !snapNameRe.MatchString(snap) {
		s.snapErr(w, "delete", id, node, rt.ErrInvalidSnapshotName)
		return
	}
	if err := s.o.Manager.DeleteSnapshot(r.Context(), id, node, snap); err != nil {
		s.snapErr(w, "delete", id, node, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
