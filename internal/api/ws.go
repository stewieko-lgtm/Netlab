package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"

	"github.com/stewieko-lgtm/netlab/internal/console"
	"github.com/stewieko-lgtm/netlab/internal/lab"
	"github.com/stewieko-lgtm/netlab/internal/model"
	"github.com/stewieko-lgtm/netlab/internal/store"
)

const (
	wsWriteTimeout = 10 * time.Second
	wsPingEvery    = 20 * time.Second
	wsPingTimeout  = 10 * time.Second
	// wsOutQueue istemci başına giden mesaj kuyruğudur; dolarsa istemci çok
	// yavaş sayılır ve bağlantı kapatılır.
	wsOutQueue = 512
	// consoleReadLimit konsol WS'sinde tek mesaj sınırıdır (yapıştırma için bol).
	consoleReadLimit = 256 << 10
)

// wsPrecheck Origin ve Upgrade başlığını doğrular; geçmezse yanıtı yazar.
func wsPrecheck(w http.ResponseWriter, r *http.Request) bool {
	if !originOK(r) {
		writeError(w, http.StatusForbidden, "WebSocket kaynağı (Origin) bu sunucuyla uyuşmuyor.")
		return false
	}
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		writeError(w, http.StatusBadRequest, "Bu uç yalnızca WebSocket bağlantısı kabul eder.")
		return false
	}
	return true
}

// wsContext istek bağlamını sunucu kapanışına bağlar ve işleyiciyi bg'ye kaydeder.
func (s *Server) wsContext(r *http.Request) (context.Context, context.CancelFunc) {
	s.bg.Add(1)
	ctx, cancel := context.WithCancel(r.Context())
	stop := context.AfterFunc(s.baseCtx, cancel)
	return ctx, func() {
		stop()
		cancel()
		s.bg.Done()
	}
}

// wsEndWait sunucu başlatan kapanışta istemcinin kapatmasının beklendiği süredir.
var wsEndWait = 2 * time.Second

// wsEndMsg sunucunun bağlantıyı kapatmadan önce gönderdiği son metin mesajıdır
// ({"event":"end","reason":"..."}). Paket özetlerinden ("t" alanı) ve /ws/events
// zarflarından ("kind" alanı) "event" alanıyla ayrılır; ön yüz yok saymalıdır.
type wsEndMsg struct {
	Event  string `json:"event"`
	Reason string `json:"reason,omitempty"`
}

// wsEnd sunucu başlatan kapanışı tek kapanış çerçevesiyle yürütür. coder/websocket
// alınan her kapanış çerçevesini yansıttığı için sunucu Close ile başlatırsa
// istemcinin yanıtı ikinci bir kapanış çerçevesi doğurur (Chrome: "Close received
// after close"). Bu yüzden önce son "end" mesajı gönderilir ve kapanışı istemcinin
// başlatması beklenir (kütüphane yanıtı bir kez yansıtır); gelmezse, eski
// istemciler için, Close ile kapatılır. rctx conn.CloseRead'in döndürdüğü bağlamdır.
// Eşzamanlı yazıcı çalışmıyor olmalıdır.
func wsEnd(conn *websocket.Conn, rctx context.Context, reason string) {
	if rctx.Err() != nil { // istemci gitti ya da sunucu kapanıyor
		_ = conn.CloseNow()
		return
	}
	b, _ := json.Marshal(wsEndMsg{Event: "end", Reason: reason})
	wctx, wc := context.WithTimeout(context.Background(), wsWriteTimeout)
	err := conn.Write(wctx, websocket.MessageText, b)
	wc()
	if err != nil {
		_ = conn.CloseNow()
		return
	}
	t := time.NewTimer(wsEndWait)
	defer t.Stop()
	select {
	case <-rctx.Done(): // istemci kapanışı başlattı; kütüphane yanıtladı
		_ = conn.CloseNow()
	case <-t.C:
		_ = conn.Close(websocket.StatusNormalClosure, reason)
	}
}

// eventMsg /ws/events üzerinden giden zarftır.
//
//	kind "state"       -> state (bağlanınca ilk mesaj)
//	kind "lab"|"node"  -> event (lab.Event)
//	kind "trace"       -> event (trace.Event)
//	kind "tracestatus" -> event (trace.LinkStatus: link dinleyicisi hatası)
type eventMsg struct {
	Kind  string `json:"kind"`
	State any    `json:"state,omitempty"`
	Event any    `json:"event,omitempty"`
}

func (s *Server) handleWSEvents(w http.ResponseWriter, r *http.Request) {
	labID := r.URL.Query().Get("lab")
	if !model.ValidID(labID) {
		writeError(w, http.StatusBadRequest, "lab parametresi eksik ya da geçersiz.")
		return
	}
	if !wsPrecheck(w, r) {
		return
	}
	ctx, done := s.wsContext(r)
	defer done()

	// Önce abone ol, sonra durumu gönder: araya giren olay kaçmaz.
	labCh, labCancel := s.o.Manager.Subscribe()
	defer labCancel()
	trCh, trCancel := s.o.Tracer.Subscribe()
	defer trCancel()
	stCh, stCancel := s.o.Tracer.SubscribeStatus()
	defer stCancel()

	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return // Accept yanıtı kendisi yazar
	}
	defer conn.CloseNow()
	crCtx := conn.CloseRead(ctx) // istemci mesajları yok sayılır; kontrol çerçeveleri (ping/close) işlenir
	ctx, cancel := context.WithCancel(crCtx)
	defer cancel()

	out := make(chan []byte, wsOutQueue)
	enqueue := func(m eventMsg) bool {
		b, err := json.Marshal(m)
		if err != nil {
			return true
		}
		select {
		case out <- b:
			return true
		default:
			s.log.Warn("WS istemcisi çok yavaş, bağlantı kapatılıyor", "lab", labID)
			_ = conn.Close(websocket.StatusPolicyViolation, "istemci çok yavaş")
			cancel()
			return false
		}
	}

	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		for {
			select {
			case b := <-out:
				wctx, wc := context.WithTimeout(ctx, wsWriteTimeout)
				err := conn.Write(wctx, websocket.MessageText, b)
				wc()
				if err != nil {
					cancel()
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() { // canlılık: ping/pong
		t := time.NewTicker(wsPingEvery)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				pctx, pc := context.WithTimeout(ctx, wsPingTimeout)
				err := conn.Ping(pctx)
				pc()
				if err != nil {
					_ = conn.Close(websocket.StatusGoingAway, "ping yanıtsız")
					cancel()
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()

	if !enqueue(eventMsg{Kind: "state", State: s.labState(labID)}) {
		<-writerDone
		return
	}
loop:
	for {
		select {
		case <-ctx.Done():
			break loop
		case ev, ok := <-labCh:
			if !ok {
				break loop
			}
			if ev.LabID != labID {
				continue
			}
			kind := "lab"
			if ev.Type == lab.EventNodeStatus {
				kind = "node"
			}
			if !enqueue(eventMsg{Kind: kind, Event: ev}) {
				break loop
			}
		case ev, ok := <-trCh:
			if !ok {
				break loop
			}
			if ev.LabID != labID {
				continue
			}
			if !enqueue(eventMsg{Kind: "trace", Event: ev}) {
				break loop
			}
		case ev, ok := <-stCh:
			if !ok {
				break loop
			}
			if ev.LabID != labID {
				continue
			}
			if !enqueue(eventMsg{Kind: "tracestatus", Event: ev}) {
				break loop
			}
		}
	}
	cancel()
	<-writerDone
	wsEnd(conn, crCtx, "")
}

// wsConn console.Conn'u coder/websocket üzerine kurar.
type wsConn struct{ c *websocket.Conn }

func (w wsConn) Read(ctx context.Context) (bool, []byte, error) {
	typ, data, err := w.c.Read(ctx)
	return typ == websocket.MessageBinary, data, err
}

func (w wsConn) WriteBinary(ctx context.Context, data []byte) error {
	ctx, cancel := context.WithTimeout(ctx, wsWriteTimeout)
	defer cancel()
	return w.c.Write(ctx, websocket.MessageBinary, data)
}

// shellCommand düğüm için konsol komutunu seçer: Config["shell"] varsa o;
// yoksa router için vtysh (imajda yoksa bash), diğerlerinde /bin/bash,
// o da yoksa /bin/sh.
func shellCommand(n *model.Node) []string {
	if n != nil {
		if f := strings.Fields(n.Config["shell"]); len(f) > 0 {
			return f
		}
		if n.Kind == model.KindRouter {
			return []string{"/bin/sh", "-c", "command -v vtysh >/dev/null 2>&1 && exec vtysh; " + bashOrSh}
		}
	}
	return []string{"/bin/sh", "-c", bashOrSh}
}

const bashOrSh = "[ -x /bin/bash ] && exec /bin/bash; exec /bin/sh"

func (s *Server) handleWSConsole(w http.ResponseWriter, r *http.Request) {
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
	isVM := ns.Kind == model.KindVM
	statusOK := ns.Status == lab.StatusRunning || (isVM && (ns.Status == lab.StatusBooting || ns.Status == lab.StatusQueued))
	if !statusOK || ns.Handle.ID == "" ||
		(ns.Kind != model.KindPC && ns.Kind != model.KindRouter && !isVM) {
		writeError(w, http.StatusConflict, "Bu düğümün konsolu şu anda açılamaz (çalışan bir pc/router/vm olmalı).")
		return
	}
	var node *model.Node
	if isVM {
		// vm: seri konsol runtime tarafından bağlanır; komut yok sayılır.
	} else if t, err := s.o.Store.Load(labID); err == nil {
		for i := range t.Nodes {
			if t.Nodes[i].ID == nodeID {
				node = &t.Nodes[i]
			}
		}
	} else if err != nil && !isNotFound(err) {
		s.log.Warn("konsol: topoloji okunamadı", "lab", labID, "err", err)
	}

	ctx, done := s.wsContext(r)
	defer done()

	var cmd []string
	if !isVM {
		cmd = shellCommand(node)
	}
	pty, err := s.o.Runtime.AttachPTY(ctx, ns.Handle, cmd)
	if err != nil {
		s.log.Error("konsol açılamadı", "lab", labID, "node", nodeID, "err", err)
		writeError(w, http.StatusInternalServerError, "Konsol açılamadı; ayrıntı sunucu günlüğündedir.")
		return
	}
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		_ = pty.Close()
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(consoleReadLimit)
	_ = console.Serve(ctx, wsConn{conn}, pty)
	_ = conn.Close(websocket.StatusNormalClosure, "")
}

func isNotFound(err error) bool { return errors.Is(err, store.ErrNotFound) }
