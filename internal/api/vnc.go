package api

import (
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/coder/websocket"

	"github.com/stewieko-lgtm/netlab/internal/lab"
	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

// vncReadLimit VNC WS'sinde tek mesaj sınırıdır (4 MiB).
const vncReadLimit = 4 << 20

const noVNCMsg = "bu cihazın grafik konsolu yok"

// handleWSVNC WebSocket ikili mesajlarını düğümün VNC (RFB) akışına köprüler.
func (s *Server) handleWSVNC(w http.ResponseWriter, r *http.Request) {
	labID, nodeID := r.PathValue("lab"), r.PathValue("node")
	if !model.ValidID(labID) || !model.ValidID(nodeID) {
		writeError(w, http.StatusBadRequest, "Geçersiz lab ya da düğüm kimliği.")
		return
	}
	if !wsPrecheck(w, r) {
		return
	}
	st, ok := s.o.Manager.State(labID)
	ns, nok := st.Nodes[nodeID]
	if !ok || !nok {
		writeError(w, http.StatusNotFound, "Lab çalışmıyor ya da düğüm bulunamadı.")
		return
	}
	if ns.Kind != model.KindVM || ns.Handle.ID == "" ||
		(ns.Status != lab.StatusRunning && ns.Status != lab.StatusBooting && ns.Status != lab.StatusQueued) {
		writeError(w, http.StatusConflict, "Bu düğümün grafik konsolu şu anda açılamaz (çalışan bir vm olmalı).")
		return
	}
	d, ok := s.o.Runtime.(rt.VNCDialer)
	if !ok {
		writeError(w, http.StatusConflict, noVNCMsg)
		return
	}

	ctx, done := s.wsContext(r)
	defer done()

	nc, err := d.DialVNC(ctx, ns.Handle)
	if err != nil {
		if errors.Is(err, rt.ErrUnsupported) {
			writeError(w, http.StatusConflict, noVNCMsg)
			return
		}
		s.log.Error("vnc açılamadı", "lab", labID, "node", nodeID, "err", err)
		writeError(w, http.StatusInternalServerError, "Grafik konsol açılamadı; ayrıntı sunucu günlüğündedir.")
		return
	}
	defer nc.Close()
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"binary"}})
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(vncReadLimit)

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	errc := make(chan error, 2)
	go func() { // WS -> VNC
		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				errc <- err
				return
			}
			if _, err := nc.Write(data); err != nil {
				errc <- err
				return
			}
		}
	}()
	go func() { // VNC -> WS
		buf := make([]byte, 32<<10)
		for {
			n, err := nc.Read(buf)
			if n > 0 {
				if werr := conn.Write(ctx, websocket.MessageBinary, buf[:n]); werr != nil {
					errc <- werr
					return
				}
			}
			if err != nil {
				errc <- err
				return
			}
		}
	}()
	err = <-errc // bir taraf bitti: diğerini de kapat
	cancel()
	_ = nc.Close()
	if err == nil || errors.Is(err, io.EOF) {
		_ = conn.Close(websocket.StatusNormalClosure, "")
	} else {
		_ = conn.Close(websocket.StatusGoingAway, "")
	}
	<-errc
}
