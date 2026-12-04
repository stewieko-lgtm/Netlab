package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/lab"
	"github.com/stewieko-lgtm/netlab/internal/model"
	"github.com/stewieko-lgtm/netlab/internal/store"
)

const destroyTimeout = 2 * time.Minute

type labItem struct {
	store.Summary
	Status lab.Status `json:"status"`
}

// traceInfo izleme (trace) katmanının lab için durumudur.
type traceInfo struct {
	Running bool   `json:"running"`
	Error   string `json:"error,omitempty"`
}

// stateResponse LabState'i izleme durumuyla birlikte döner.
type stateResponse struct {
	lab.LabState
	Trace traceInfo `json:"trace"`
}

func (s *Server) labStatus(id string) lab.Status {
	if st, ok := s.o.Manager.State(id); ok {
		return st.Status
	}
	return lab.StatusStopped
}

func (s *Server) labState(id string) stateResponse {
	st, ok := s.o.Manager.State(id)
	if !ok {
		st = lab.LabState{ID: id, Status: lab.StatusStopped, Nodes: map[string]lab.NodeState{},
			Links: map[string]lab.LinkState{}, Warnings: []string{}}
	}
	ti := traceInfo{Running: s.o.Tracer.Running(id)}
	if err := s.o.Tracer.LastError(id); err != nil {
		ti.Error = err.Error()
	}
	return stateResponse{LabState: st, Trace: ti}
}

func busy(st lab.Status) bool { return st == lab.StatusDeploying || st == lab.StatusRunning }

// storeErr store hatasını HTTP yanıtına çevirir. Ayrıntı (dosya yolu içerebilir)
// yalnızca günlüğe yazılır; kullanıcıya genel bir Türkçe mesaj döner.
func (s *Server) storeErr(w http.ResponseWriter, op, id string, err error) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "Topoloji bulunamadı.")
		return
	}
	s.log.Error("topoloji deposu hatası", "op", op, "lab", id, "err", err)
	writeError(w, http.StatusInternalServerError, "Topoloji depolanırken bir hata oluştu; ayrıntı sunucu günlüğündedir.")
}

// validateTopology kaydetmeden önce topolojiyi doğrular; geçersizse 400 yazar.
func validateTopology(w http.ResponseWriter, t *model.Topology) bool {
	t.Normalize()
	if err := t.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, "Topoloji geçersiz: "+err.Error())
		return false
	}
	return true
}

// validLabID kimlik geçersizse 400 yazar.
func validLabID(w http.ResponseWriter, id string) bool {
	if !model.ValidID(id) {
		writeError(w, http.StatusBadRequest, "Geçersiz lab kimliği.")
		return false
	}
	return true
}

func (s *Server) handleListLabs(w http.ResponseWriter, r *http.Request) {
	sums, err := s.o.Store.List()
	if err != nil {
		s.log.Error("topolojiler listelenemedi", "err", err)
		writeError(w, http.StatusInternalServerError, "Topolojiler listelenemedi; ayrıntı sunucu günlüğündedir.")
		return
	}
	out := make([]labItem, 0, len(sums))
	for _, sm := range sums {
		out = append(out, labItem{Summary: sm, Status: s.labStatus(sm.ID)})
	}
	writeJSON(w, http.StatusOK, out)
}

func newLabID() (string, error) {
	b := make([]byte, 3)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "lab-" + hex.EncodeToString(b), nil
}

func (s *Server) handleCreateLab(w http.ResponseWriter, r *http.Request) {
	var t model.Topology
	if !decodeJSON(w, r, &t) {
		return
	}
	t.Version, t.CreatedAt, t.UpdatedAt = 0, time.Time{}, time.Time{}
	if t.ID == "" {
		for i := 0; ; i++ {
			id, err := newLabID()
			if err != nil || i > 20 {
				writeError(w, http.StatusInternalServerError, "Kimlik üretilemedi.")
				return
			}
			if _, err := s.o.Store.Load(id); errors.Is(err, store.ErrNotFound) {
				t.ID = id
				break
			}
		}
	}
	if !model.ValidID(t.ID) {
		writeError(w, http.StatusBadRequest, "Topoloji kimliği geçersiz: küçük harf, rakam ve '-' içeren 1-15 karakter olmalı.")
		return
	}
	defer s.locks.lock(t.ID)()
	if _, err := s.o.Store.Load(t.ID); err == nil {
		writeError(w, http.StatusConflict, "Bu kimlikle bir topoloji zaten var.")
		return
	} else if !errors.Is(err, store.ErrNotFound) {
		s.storeErr(w, "load", t.ID, err)
		return
	}
	if !validateTopology(w, &t) {
		return
	}
	if err := s.o.Store.Save(&t); err != nil {
		s.storeErr(w, "save", t.ID, err)
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

func (s *Server) handleGetLab(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validLabID(w, id) {
		return
	}
	defer s.locks.lock(id)()
	t, err := s.o.Store.Load(id)
	if err != nil {
		s.storeErr(w, "load", id, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) handleUpdateLab(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validLabID(w, id) {
		return
	}
	var t model.Topology
	if !decodeJSON(w, r, &t) {
		return
	}
	if t.ID == "" {
		t.ID = id
	}
	if t.ID != id {
		writeError(w, http.StatusBadRequest, "Gövdedeki kimlik adresteki kimlikle uyuşmuyor.")
		return
	}
	defer s.locks.lock(id)()
	cur, err := s.o.Store.Load(id)
	if err != nil {
		s.storeErr(w, "load", id, err)
		return
	}
	if t.Version != cur.Version {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":          "Topoloji başka bir yerde değiştirilmiş; sayfayı yenileyip tekrar deneyin.",
			"currentVersion": cur.Version,
		})
		return
	}
	t.CreatedAt = cur.CreatedAt
	if !validateTopology(w, &t) {
		return
	}
	if err := s.o.Store.Save(&t); err != nil {
		s.storeErr(w, "save", id, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) handleDeleteLab(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validLabID(w, id) {
		return
	}
	defer s.locks.lock(id)()
	if _, err := s.o.Store.Load(id); err != nil {
		s.storeErr(w, "load", id, err)
		return
	}
	if busy(s.labStatus(id)) {
		writeError(w, http.StatusConflict, "Çalışan bir lab silinemez; önce durdurun.")
		return
	}
	if err := s.o.Store.Delete(id); err != nil {
		s.storeErr(w, "delete", id, err)
		return
	}
	s.purgeLabData(id)
	if s.o.Captures != nil {
		s.o.Captures.DeleteLab(id)
	}
	if s.o.WebProxy != nil {
		s.o.WebProxy.CloseLab(id)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleDeploy lab'ı arka planda kurar (202); ilerleme /ws/events ve /state ile izlenir.
func (s *Server) handleDeploy(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validLabID(w, id) {
		return
	}
	unlock := s.locks.lock(id)
	t, err := s.o.Store.Load(id)
	unlock()
	if err != nil {
		s.storeErr(w, "load", id, err)
		return
	}
	if err := t.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, "Topoloji geçersiz: "+err.Error())
		return
	}
	if busy(s.labStatus(id)) {
		writeError(w, http.StatusConflict, "Lab zaten çalışıyor ya da kuruluyor.")
		return
	}
	if s.baseCtx.Err() != nil {
		writeError(w, http.StatusServiceUnavailable, "Sunucu kapanıyor.")
		return
	}
	s.bg.Add(1)
	go func() {
		defer s.bg.Done()
		if err := s.o.Manager.Deploy(s.baseCtx, t); err != nil {
			s.log.Warn("deploy başarısız", "lab", id, "err", err)
		}
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"id": id, "status": lab.StatusDeploying})
}

// handleDestroy lab'ı eşzamanlı yıkar; istemci kopsa da iş yarım kalmaz.
func (s *Server) handleDestroy(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !model.ValidID(id) {
		writeError(w, http.StatusBadRequest, "Geçersiz lab kimliği.")
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), destroyTimeout)
	defer cancel()
	if err := s.o.Manager.Destroy(ctx, id); err != nil {
		s.log.Error("lab yıkılamadı", "lab", id, "err", err)
		writeError(w, http.StatusInternalServerError, "Lab tamamen yıkılamadı; ayrıntı sunucu günlüğündedir.")
		return
	}
	if s.o.WebProxy != nil {
		s.o.WebProxy.CloseLab(id)
	}
	writeJSON(w, http.StatusOK, s.labState(id))
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validLabID(w, id) {
		return
	}
	defer s.locks.lock(id)()
	if _, err := s.o.Store.Load(id); err != nil {
		s.storeErr(w, "load", id, err)
		return
	}
	writeJSON(w, http.StatusOK, s.labState(id))
}
