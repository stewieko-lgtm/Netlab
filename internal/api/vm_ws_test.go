package api

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/crypto/bcrypt"

	"github.com/stewieko-lgtm/netlab/internal/lab"
	"github.com/stewieko-lgtm/netlab/internal/lab/fakeplumb"
	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
	"github.com/stewieko-lgtm/netlab/internal/runtime/fake"
	"github.com/stewieko-lgtm/netlab/internal/store"
	"github.com/stewieko-lgtm/netlab/internal/templates"
	"github.com/stewieko-lgtm/netlab/internal/webproxy"
)

// noVNCRT VNCDialer'ı gizleyen runtime'dır (arayüz gömme yalnızca rt.Runtime'ı açar).
type noVNCRT struct{ rt.Runtime }

// newVMEnv vm destekli fake runtime ile env kurar. base verilirse runtime onu sarar.
func newVMEnv(t *testing.T, wrap func(*ptyRT) rt.Runtime, pool *webproxy.Pool) *env {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(testPassword), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t}
	e.now.t = time.Now()
	e.rt = &ptyRT{Runtime: fake.New(fake.WithKinds(model.KindPC, model.KindRouter, model.KindVM))}
	var runtime rt.Runtime = e.rt
	if wrap != nil {
		runtime = wrap(e.rt)
	}
	e.mgr = lab.New(runtime, fakeplumb.New(), "eth0")
	e.mgr.VM = &lab.VMSupport{Resolve: func(_ string, n model.Node) (rt.VMSpec, error) {
		var names []string
		for _, i := range n.Interfaces {
			names = append(names, i.Name)
		}
		return rt.VMSpec{Template: n.Template, ImagePath: "/x.qcow2", ImageFormat: "qcow2", CPUs: 1, RAMMB: 256,
			IfNames: names, MgmtNIC: true}, nil
	}}
	e.tr = newFakeTrace()
	e.srv = New(Options{
		Store: &store.Store{Dir: t.TempDir()}, Manager: e.mgr, Tracer: e.tr, Runtime: runtime,
		PasswordHash: string(hash), SessionSecret: []byte("test-secret"),
		Templates: templates.Catalog(), WebProxy: pool, Now: e.clock,
	})
	e.ts = httptest.NewServer(e.srv.Handler())
	jar, _ := cookiejar.New(nil)
	e.cl = &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	t.Cleanup(func() {
		e.ts.Close()
		e.srv.Close()
	})
	e.login()
	return e
}

func vmTopo(id, tmpl string) *model.Topology {
	return &model.Topology{ID: id, Name: "vm",
		Nodes: []model.Node{
			{ID: "vm1", Name: "vm1", Kind: model.KindVM, Template: tmpl, Interfaces: []model.Interface{{Name: "eth0"}}},
			{ID: "pc1", Name: "pc1", Kind: model.KindPC, Interfaces: []model.Interface{{Name: "eth0", IPv4: "10.0.1.10/24"}}},
		},
		Links: []model.Link{{ID: "l1", A: model.Endpoint{NodeID: "vm1", Interface: "eth0"}, B: model.Endpoint{NodeID: "pc1", Interface: "eth0"}}},
	}
}

func (e *env) deployVM(id, tmpl string) {
	e.t.Helper()
	e.expect("POST", "/api/labs", vmTopo(id, tmpl), 201)
	e.expect("POST", "/api/labs/"+id+"/deploy", nil, 202)
	e.waitStatus(id, lab.StatusRunning)
}

func TestWSConsoleVM(t *testing.T) {
	e := newVMEnv(t, nil, nil)
	e.deployVM("lab-vm", "vsrx")
	c, err := e.dial("/ws/console/lab-vm/vm1")
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Write(ctx, websocket.MessageBinary, []byte("login:")); err != nil {
		t.Fatal(err)
	}
	typ, data, err := c.Read(ctx)
	if err != nil || typ != websocket.MessageBinary || string(data) != "login:" {
		t.Fatalf("yankı: %v %q %v", typ, data, err)
	}
	calls := e.rt.CallsTo("AttachPTY")
	if len(calls) != 1 || len(calls[0].Cmd) != 0 {
		t.Errorf("vm için komut boş olmalı: %+v", calls)
	}
}

func TestWSVNC(t *testing.T) {
	e := newVMEnv(t, nil, nil)
	e.deployVM("lab-vnc", "cisco-ise")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(e.ts.URL, "http")+"/ws/vnc/lab-vnc/vm1",
		&websocket.DialOptions{HTTPClient: e.cl, Subprotocols: []string{"binary"}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	if resp.Header.Get("Sec-WebSocket-Protocol") != "binary" {
		t.Errorf("alt protokol: %q", resp.Header.Get("Sec-WebSocket-Protocol"))
	}
	var peer net.Conn
	for end := time.Now().Add(3 * time.Second); peer == nil && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		peer = e.rt.VNCPeer()
	}
	if peer == nil {
		t.Fatal("VNC peer yok")
	}
	_ = peer.SetDeadline(time.Now().Add(5 * time.Second))
	// WS -> soket
	if err := c.Write(ctx, websocket.MessageBinary, []byte("RFB 003.008\n")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 12)
	if _, err := io.ReadFull(peer, buf); err != nil || string(buf) != "RFB 003.008\n" {
		t.Fatalf("soket tarafı: %q %v", buf, err)
	}
	// soket -> WS
	go peer.Write([]byte("sunucu"))
	typ, data, err := c.Read(ctx)
	if err != nil || typ != websocket.MessageBinary || string(data) != "sunucu" {
		t.Fatalf("WS tarafı: %v %q %v", typ, data, err)
	}
	// soket kapanınca WS kapanır
	peer.Close()
	if _, _, err := c.Read(ctx); err == nil {
		t.Error("soket kapanınca WS kapanmalıydı")
	}
}

func TestWSVNCNoSubprotocol(t *testing.T) {
	e := newVMEnv(t, nil, nil)
	e.deployVM("lab-vnc", "cisco-ise")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(e.ts.URL, "http")+"/ws/vnc/lab-vnc/vm1",
		&websocket.DialOptions{HTTPClient: e.cl})
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	if p := resp.Header.Get("Sec-WebSocket-Protocol"); p != "" {
		t.Errorf("alt protokol beklenmiyordu: %q", p)
	}
}

func TestWSVNCUnsupported(t *testing.T) {
	e := newVMEnv(t, func(p *ptyRT) rt.Runtime { return noVNCRT{p} }, nil)
	e.deployVM("lab-vnc", "cisco-ise")
	req, _ := http.NewRequest("GET", e.ts.URL+"/ws/vnc/lab-vnc/vm1", nil)
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Sec-WebSocket-Version", "13")
	req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	resp, err := e.cl.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 409 || strings.TrimSpace(string(body)) != `{"error":"bu cihazın grafik konsolu yok"}` {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
}

func TestWebTargetAddr(t *testing.T) {
	if g := webTargetAddr("10.250.3.10", 443); g != "10.250.3.10:443" {
		t.Error(g)
	}
	if g := webTargetAddr("fd00::1", 80); g != "[fd00::1]:80" {
		t.Error(g)
	}
	for p, want := range map[int]string{443: "https", 8443: "https", 80: "http", 8080: "http"} {
		if webScheme(p) != want {
			t.Errorf("%d", p)
		}
	}
}

func newPool(t *testing.T) *webproxy.Pool {
	t.Helper()
	for lo := 43000; lo < 60000; lo += 20 {
		ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(lo))
		if err != nil {
			continue
		}
		ln.Close()
		p := &webproxy.Pool{Lo: lo, Hi: lo + 4, BindAddr: "127.0.0.1"}
		t.Cleanup(p.CloseAll)
		return p
	}
	t.Fatal("port yok")
	return nil
}

func TestNodeWeb(t *testing.T) {
	// hedef: gerçek yerel TCP sunucusu
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); c.Write([]byte("merhaba-web")) }()
		}
	}()

	pool := newPool(t)
	e := newVMEnv(t, nil, pool)
	e.srv.webTarget = func(ip string, port int) string {
		if ip == "" || port != 443 {
			t.Errorf("hedef girdileri: %q %d", ip, port)
		}
		return ln.Addr().String()
	}
	const url = "/api/labs/lab-web/nodes/vm1/web"

	e.expect("POST", "/api/labs", vmTopo("lab-web", "vsrx"), 201)
	e.expect("POST", url, nil, 409) // lab çalışmıyor
	e.expect("POST", "/api/labs/lab-web/deploy", nil, 202)
	e.waitStatus("lab-web", lab.StatusRunning)
	e.expect("POST", "/api/labs/lab-web/nodes/pc1/web", nil, 409) // vm değil

	var wr webResponse
	if err := json.Unmarshal(e.expect("POST", url, nil, 200), &wr); err != nil {
		t.Fatal(err)
	}
	if wr.Port < pool.Lo || wr.Port > pool.Hi || wr.Scheme != "https" {
		t.Fatalf("yanıt: %+v", wr)
	}
	var wr2 webResponse
	json.Unmarshal(e.expect("POST", url, nil, 200), &wr2)
	if wr2 != wr {
		t.Errorf("aynı düğüm aynı portu almalı: %+v %+v", wr, wr2)
	}
	addr := "127.0.0.1:" + strconv.Itoa(wr.Port)
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	got, _ := io.ReadAll(c)
	c.Close()
	if string(got) != "merhaba-web" {
		t.Fatalf("proxy verisi: %q", got)
	}

	e.expect("POST", "/api/labs/lab-web/destroy", nil, 200)
	closed := false
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		c, err := net.DialTimeout("tcp", addr, time.Second)
		if err != nil {
			closed = true
			break
		}
		c.Close()
	}
	if !closed {
		t.Error("destroy sonrası proxy portu kapanmadı")
	}
}

func TestNodeWebErrors(t *testing.T) {
	// proxy yok => 503
	e := newVMEnv(t, nil, nil)
	e.deployVM("lab-w1", "vsrx")
	e.expect("POST", "/api/labs/lab-w1/nodes/vm1/web", nil, 503)

	// çalışıyor ama yönetim ağı/IP'si yok => 409 "yönetim IP'si yok"
	e2 := newVMEnv(t, nil, newPool(t))
	e2.mgr.VM.Resolve = func(_ string, n model.Node) (rt.VMSpec, error) {
		return rt.VMSpec{Template: n.Template, ImagePath: "/x.qcow2", ImageFormat: "qcow2", CPUs: 1, RAMMB: 256,
			IfNames: []string{"eth0"}}, nil // MgmtNIC yok
	}
	e2.deployVM("lab-w2", "vsrx")
	if body := e2.expect("POST", "/api/labs/lab-w2/nodes/vm1/web", nil, 409); !strings.Contains(string(body), "yönetim IP'si yok") {
		t.Errorf("gövde: %s", body)
	}
	e2.expect("POST", "/api/labs/lab-w2/nodes/yok/web", nil, 404)
}
