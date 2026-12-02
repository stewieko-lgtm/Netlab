package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/crypto/bcrypt"

	"github.com/stewieko-lgtm/netlab/internal/events"
	"github.com/stewieko-lgtm/netlab/internal/lab"
	"github.com/stewieko-lgtm/netlab/internal/lab/fakeplumb"
	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
	"github.com/stewieko-lgtm/netlab/internal/runtime/fake"
	"github.com/stewieko-lgtm/netlab/internal/store"
	"github.com/stewieko-lgtm/netlab/internal/trace"
)

const testPassword = "gizli-parola-1"

// fakeTrace TraceSource'un test gerçekleştirimidir; olayları elle yayınlarız.
type fakeTrace struct {
	hub    *events.Hub[trace.Event]
	status *events.Hub[trace.LinkStatus]
}

func newFakeTrace() *fakeTrace {
	return &fakeTrace{hub: events.NewHub[trace.Event](64), status: events.NewHub[trace.LinkStatus](8)}
}
func (f *fakeTrace) Subscribe() (<-chan trace.Event, func()) { return f.hub.Subscribe() }
func (f *fakeTrace) SubscribeStatus() (<-chan trace.LinkStatus, func()) {
	return f.status.Subscribe()
}
func (f *fakeTrace) Running(string) bool    { return false }
func (f *fakeTrace) LastError(string) error { return nil }

// ptyRT AttachPTY ile açılan PTY'leri kaydeden fake runtime'dır.
type ptyRT struct {
	*fake.Runtime
	mu   sync.Mutex
	ptys []*fake.PTY
}

func (p *ptyRT) AttachPTY(ctx context.Context, h rt.Handle, cmd []string) (rt.PTY, error) {
	pty, err := p.Runtime.AttachPTY(ctx, h, cmd)
	if err == nil {
		p.mu.Lock()
		p.ptys = append(p.ptys, pty.(*fake.PTY))
		p.mu.Unlock()
	}
	return pty, err
}

func (p *ptyRT) last() *fake.PTY {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.ptys) == 0 {
		return nil
	}
	return p.ptys[len(p.ptys)-1]
}

type env struct {
	t   *testing.T
	ts  *httptest.Server
	srv *Server
	rt  *ptyRT
	mgr *lab.Manager
	tr  *fakeTrace
	cl  *http.Client
	now struct {
		sync.Mutex
		t time.Time
	}
}

func (e *env) clock() time.Time {
	e.now.Lock()
	defer e.now.Unlock()
	return e.now.t
}

func (e *env) advance(d time.Duration) {
	e.now.Lock()
	e.now.t = e.now.t.Add(d)
	e.now.Unlock()
}

func newEnv(t *testing.T) *env {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(testPassword), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t}
	e.now.t = time.Now()
	e.rt = &ptyRT{Runtime: fake.New()}
	e.mgr = lab.New(e.rt, fakeplumb.New(), "eth0")
	e.tr = newFakeTrace()
	e.srv = New(Options{
		Store: &store.Store{Dir: t.TempDir()}, Manager: e.mgr, Tracer: e.tr, Runtime: e.rt,
		PasswordHash: string(hash), SessionSecret: []byte("test-secret"),
		DefaultImages: map[model.NodeKind]string{model.KindPC: "img-pc"},
		Now:           e.clock,
	})
	e.ts = httptest.NewServer(e.srv.Handler())
	jar, _ := cookiejar.New(nil)
	e.cl = &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	t.Cleanup(func() {
		e.ts.Close()
		e.srv.Close()
	})
	return e
}

func (e *env) do(method, path string, body any, hdr ...string) (*http.Response, []byte) {
	e.t.Helper()
	var rd io.Reader
	switch b := body.(type) {
	case nil:
	case []byte:
		rd = bytes.NewReader(b)
	default:
		j, _ := json.Marshal(b)
		rd = bytes.NewReader(j)
	}
	req, err := http.NewRequest(method, e.ts.URL+path, rd)
	if err != nil {
		e.t.Fatal(err)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	resp, err := e.cl.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp, data
}

func (e *env) login() {
	e.t.Helper()
	resp, body := e.do("POST", "/api/login", map[string]string{"password": testPassword})
	if resp.StatusCode != 200 {
		e.t.Fatalf("login: %d %s", resp.StatusCode, body)
	}
}

func (e *env) expect(method, path string, body any, want int) []byte {
	e.t.Helper()
	resp, data := e.do(method, path, body)
	if resp.StatusCode != want {
		e.t.Fatalf("%s %s: %d (beklenen %d): %s", method, path, resp.StatusCode, want, data)
	}
	return data
}

func pcRouterPC(id string) *model.Topology {
	ifc := func(n, ip string) model.Interface { return model.Interface{Name: n, IPv4: ip} }
	node := func(id string, k model.NodeKind, ifs ...model.Interface) model.Node {
		return model.Node{ID: id, Name: id, Kind: k, Interfaces: ifs}
	}
	lnk := func(id, a, ai, b, bi string) model.Link {
		return model.Link{ID: id, A: model.Endpoint{NodeID: a, Interface: ai}, B: model.Endpoint{NodeID: b, Interface: bi}}
	}
	return &model.Topology{ID: id, Name: "deneme",
		Nodes: []model.Node{
			node("pc1", model.KindPC, ifc("eth0", "10.0.1.10/24")),
			node("r1", model.KindRouter, ifc("eth0", "10.0.1.1/24"), ifc("eth1", "10.0.2.1/24")),
			node("pc2", model.KindPC, ifc("eth0", "10.0.2.10/24")),
		},
		Links: []model.Link{lnk("l1", "pc1", "eth0", "r1", "eth0"), lnk("l2", "r1", "eth1", "pc2", "eth0")},
	}
}

func (e *env) waitStatus(id string, want lab.Status) stateResponse {
	e.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var st stateResponse
		if err := json.Unmarshal(e.expect("GET", "/api/labs/"+id+"/state", nil, 200), &st); err != nil {
			e.t.Fatal(err)
		}
		if st.Status == want {
			return st
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("lab %s durumu %q, beklenen %q", id, st.Status, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestAuthFlow(t *testing.T) {
	e := newEnv(t)
	for _, p := range []string{"/api/labs", "/api/me", "/api/devicetypes", "/api/labs/x/state"} {
		if resp, body := e.do("GET", p, nil); resp.StatusCode != 401 || !strings.Contains(string(body), `"error"`) {
			t.Errorf("%s: %d %s", p, resp.StatusCode, body)
		}
	}
	if resp, _ := e.do("GET", "/ws/events?lab=x", nil); resp.StatusCode != 401 {
		t.Errorf("ws izinsiz: %d", resp.StatusCode)
	}
	if resp, body := e.do("POST", "/api/login", map[string]string{"password": "yanlis"}); resp.StatusCode != 401 {
		t.Errorf("yanlış parola: %d %s", resp.StatusCode, body)
	}
	resp, _ := e.do("POST", "/api/login", map[string]string{"password": testPassword})
	if resp.StatusCode != 200 {
		t.Fatalf("login: %d", resp.StatusCode)
	}
	var c *http.Cookie
	for _, ck := range resp.Cookies() {
		if ck.Name == cookieName {
			c = ck
		}
	}
	if c == nil || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.MaxAge != 7*24*3600 || c.Path != "/" {
		t.Fatalf("çerez: %+v", c)
	}
	e.expect("GET", "/api/me", nil, 200)

	// kurcalanmış ve süresi dolmuş çerezler
	for name, val := range map[string]string{
		"kurcalı": c.Value + "0",
		"imzasız": strings.SplitN(c.Value, ".", 2)[0],
		"çöp":     "abc",
	} {
		req, _ := http.NewRequest("GET", e.ts.URL+"/api/me", nil)
		req.AddCookie(&http.Cookie{Name: cookieName, Value: val})
		r2, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		r2.Body.Close()
		if r2.StatusCode != 401 {
			t.Errorf("%s çerez kabul edildi: %d", name, r2.StatusCode)
		}
	}
	e.advance(7*24*time.Hour + time.Minute)
	e.expect("GET", "/api/me", nil, 401)
	e.advance(-7*24*time.Hour - time.Minute)
	e.expect("GET", "/api/me", nil, 200)

	e.expect("POST", "/api/logout", nil, 200)
	e.expect("GET", "/api/me", nil, 401)
}

func TestLoginRateLimit(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 10; i++ {
		e.expect("POST", "/api/login", map[string]string{"password": "yanlis"}, 401)
	}
	resp, _ := e.do("POST", "/api/login", map[string]string{"password": testPassword})
	if resp.StatusCode != 429 || resp.Header.Get("Retry-After") == "" {
		t.Fatalf("hız sınırı: %d", resp.StatusCode)
	}
	e.advance(61 * time.Second)
	e.login()
}

func TestLabCRUD(t *testing.T) {
	e := newEnv(t)
	e.login()

	// kimliksiz oluştur: sunucu kimlik üretir
	topo := pcRouterPC("")
	var created model.Topology
	if err := json.Unmarshal(e.expect("POST", "/api/labs", topo, 201), &created); err != nil {
		t.Fatal(err)
	}
	if !model.ValidID(created.ID) || created.Version != 1 || created.CreatedAt.IsZero() {
		t.Fatalf("oluşturulan: %+v", created)
	}
	id := created.ID

	// aynı kimlik
	dup := pcRouterPC(id)
	e.expect("POST", "/api/labs", dup, 409)
	// geçersiz topoloji
	bad := pcRouterPC("kotu")
	bad.Links[0].B.Interface = "yok"
	if _, body := e.do("POST", "/api/labs", bad); !strings.Contains(string(body), "yok") {
		t.Errorf("doğrulama mesajı: %s", body)
	}
	e.expect("POST", "/api/labs", bad, 400)
	e.expect("POST", "/api/labs", []byte(`{bozuk`), 400)

	var got model.Topology
	json.Unmarshal(e.expect("GET", "/api/labs/"+id, nil, 200), &got)
	if got.Name != "deneme" || len(got.Nodes) != 3 {
		t.Errorf("GET: %+v", got)
	}
	e.expect("GET", "/api/labs/yok-lab", nil, 404)
	e.expect("GET", "/api/labs/BÜYÜK", nil, 400)

	// iyimser kilit
	got.Name = "yeni-ad"
	var upd model.Topology
	json.Unmarshal(e.expect("PUT", "/api/labs/"+id, got, 200), &upd)
	if upd.Version != 2 || upd.Name != "yeni-ad" || !upd.CreatedAt.Equal(created.CreatedAt) {
		t.Errorf("PUT sonrası: %+v", upd)
	}
	var conflict struct {
		Error          string `json:"error"`
		CurrentVersion int    `json:"currentVersion"`
	}
	json.Unmarshal(e.expect("PUT", "/api/labs/"+id, got /* version 1: eski */, 409), &conflict)
	if conflict.Error == "" || conflict.CurrentVersion != 2 {
		t.Errorf("409 gövdesi: %+v", conflict)
	}
	other := upd
	other.ID = "baska"
	e.expect("PUT", "/api/labs/"+id, other, 400)
	e.expect("PUT", "/api/labs/yok-lab", pcRouterPC("yok-lab"), 404)

	// liste
	var list []struct {
		ID, Name, Status string
	}
	json.Unmarshal(e.expect("GET", "/api/labs", nil, 200), &list)
	if len(list) != 1 || list[0].ID != id || list[0].Status != "stopped" || list[0].Name != "yeni-ad" {
		t.Errorf("liste: %+v", list)
	}

	e.expect("DELETE", "/api/labs/"+id, nil, 200)
	e.expect("GET", "/api/labs/"+id, nil, 404)
	e.expect("DELETE", "/api/labs/"+id, nil, 404)
	if string(e.expect("GET", "/api/labs", nil, 200)) != "[]\n" {
		t.Error("boş liste [] olmalı")
	}
}

func TestDeployStateDestroy(t *testing.T) {
	e := newEnv(t)
	e.login()
	e.expect("POST", "/api/labs", pcRouterPC("lab-a"), 201)

	var st stateResponse
	json.Unmarshal(e.expect("GET", "/api/labs/lab-a/state", nil, 200), &st)
	if st.Status != lab.StatusStopped || st.Nodes == nil || st.Links == nil {
		t.Errorf("deploy öncesi durum: %+v", st)
	}
	e.expect("POST", "/api/labs/yok-lab/deploy", nil, 404)

	e.expect("POST", "/api/labs/lab-a/deploy", nil, 202)
	st = e.waitStatus("lab-a", lab.StatusRunning)
	if len(st.Nodes) != 3 || len(st.Links) != 2 || st.Nodes["pc1"].Status != lab.StatusRunning {
		t.Errorf("running durum: %+v", st)
	}
	e.expect("POST", "/api/labs/lab-a/deploy", nil, 409)
	e.expect("DELETE", "/api/labs/lab-a", nil, 409) // çalışan lab silinmez

	var d lab.LabState
	json.Unmarshal(e.expect("POST", "/api/labs/lab-a/destroy", nil, 200), &d)
	if d.Status != lab.StatusStopped {
		t.Errorf("destroy sonrası: %+v", d)
	}
	e.expect("POST", "/api/labs/lab-a/destroy", nil, 200) // idempotent
	if hs, _ := e.rt.List(context.Background(), "lab-a"); len(hs) != 0 {
		t.Errorf("artık düğüm: %v", hs)
	}
	e.expect("DELETE", "/api/labs/lab-a", nil, 200)
}

func TestDeviceTypes(t *testing.T) {
	e := newEnv(t)
	e.login()
	var dts []deviceType
	if err := json.Unmarshal(e.expect("GET", "/api/devicetypes", nil, 200), &dts); err != nil {
		t.Fatal(err)
	}
	kinds := map[model.NodeKind]deviceType{}
	for _, d := range dts {
		kinds[d.Kind] = d
	}
	if len(dts) != 4 || kinds[model.KindPC].Label != "Bilgisayar" || kinds[model.KindPC].DefaultImage != "img-pc" ||
		len(kinds[model.KindPC].DefaultInterfaces) != 4 || kinds[model.KindInternet].DefaultInterfaces[0].Name != "nat0" ||
		kinds[model.KindSwitch].Icon == "" {
		t.Errorf("devicetypes: %+v", dts)
	}
}

func TestOriginAndCSRF(t *testing.T) {
	e := newEnv(t)
	e.login()
	evil := "http://evil.example"
	for _, h := range [][]string{{"Origin", evil}, {"Origin", "null"}, {"Referer", evil + "/x"}} {
		resp, body := e.do("POST", "/api/labs", pcRouterPC("csrf"), h...)
		if resp.StatusCode != 403 {
			t.Errorf("%v: %d %s", h, resp.StatusCode, body)
		}
	}
	if resp, _ := e.do("POST", "/api/login", map[string]string{"password": testPassword}, "Origin", evil); resp.StatusCode != 403 {
		t.Errorf("login CSRF: %d", resp.StatusCode)
	}
	host := strings.TrimPrefix(e.ts.URL, "http://")
	if resp, body := e.do("POST", "/api/labs", pcRouterPC("csrf-ok"), "Origin", "http://"+host); resp.StatusCode != 201 {
		t.Errorf("aynı origin: %d %s", resp.StatusCode, body)
	}
	e.expect("GET", "/api/labs", nil, 200) // GET'ler Origin'e bakmaz

	// WebSocket Origin (CSWSH)
	_, _, err := websocket.Dial(context.Background(), "ws"+strings.TrimPrefix(e.ts.URL, "http")+"/ws/events?lab=csrf-ok",
		&websocket.DialOptions{HTTPClient: e.cl, HTTPHeader: http.Header{"Origin": {evil}}})
	if err == nil || !strings.Contains(err.Error(), "403") {
		t.Errorf("kötü Origin'li WS kabul edildi: %v", err)
	}
}

func TestBodyLimitAndHeaders(t *testing.T) {
	e := newEnv(t)
	e.login()
	big := bytes.Repeat([]byte("a"), 2<<20)
	payload := append(append([]byte(`{"name":"`), big...), []byte(`"}`)...)
	e.expect("POST", "/api/labs", payload, 413)

	resp, _ := e.do("GET", "/api/me", nil)
	for h, want := range map[string]string{
		"X-Content-Type-Options": "nosniff", "X-Frame-Options": "DENY", "Referrer-Policy": "no-referrer",
	} {
		if resp.Header.Get(h) != want {
			t.Errorf("%s = %q", h, resp.Header.Get(h))
		}
	}
	csp := resp.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "default-src 'self'") || !strings.Contains(csp, "connect-src 'self' ws: wss:") {
		t.Errorf("CSP: %q", csp)
	}
}

func TestStaticSPA(t *testing.T) {
	e := newEnv(t)
	for _, p := range []string{"/", "/lab/abc", "/index.html"} {
		resp, body := e.do("GET", p, nil)
		if resp.StatusCode != 200 || !strings.Contains(string(body), `<div id="root">`) {
			t.Errorf("%s: %d %.60s", p, resp.StatusCode, body)
		}
		if resp.Header.Get("X-Frame-Options") != "DENY" {
			t.Errorf("%s: güvenlik başlığı yok", p)
		}
	}
	resp, body := e.do("GET", "/api/yok", nil)
	if resp.StatusCode != 404 || !strings.Contains(string(body), `"error"`) {
		t.Errorf("bilinmeyen api: %d %s", resp.StatusCode, body)
	}
}

func (e *env) dial(path string) (*websocket.Conn, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(e.ts.URL, "http")+path, &websocket.DialOptions{HTTPClient: e.cl})
	return c, err
}

type wsMsg struct {
	Kind  string          `json:"kind"`
	State json.RawMessage `json:"state"`
	Event json.RawMessage `json:"event"`
}

func readMsg(t *testing.T, c *websocket.Conn) wsMsg {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, data, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("WS okuma: %v", err)
	}
	var m wsMsg
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestWSEvents(t *testing.T) {
	e := newEnv(t)
	e.login()
	e.expect("POST", "/api/labs", pcRouterPC("lab-ev"), 201)
	e.expect("POST", "/api/labs", pcRouterPC("lab-diger"), 201)

	if _, err := e.dial("/ws/events?lab=BÜYÜK"); err == nil {
		t.Error("geçersiz lab kimliği kabul edildi")
	}
	c, err := e.dial("/ws/events?lab=lab-ev")
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()

	m := readMsg(t, c)
	var st lab.LabState
	json.Unmarshal(m.State, &st)
	if m.Kind != "state" || st.ID != "lab-ev" || st.Status != lab.StatusStopped {
		t.Fatalf("ilk mesaj: %+v %+v", m, st)
	}

	e.expect("POST", "/api/labs/lab-diger/deploy", nil, 202) // başka lab: gelmemeli
	e.expect("POST", "/api/labs/lab-ev/deploy", nil, 202)

	labRunning, nodeRunning := false, map[string]bool{}
	for !(labRunning && len(nodeRunning) == 3) {
		m := readMsg(t, c)
		var ev lab.Event
		json.Unmarshal(m.Event, &ev)
		if ev.LabID != "lab-ev" {
			t.Fatalf("başka lab'ın olayı geldi: %+v", ev)
		}
		switch m.Kind {
		case "lab":
			if ev.Type != lab.EventLabStatus {
				t.Errorf("lab olayı: %+v", ev)
			}
			labRunning = labRunning || ev.Status == "running"
		case "node":
			if ev.Status == "running" {
				nodeRunning[ev.NodeID] = true
			}
		default:
			t.Fatalf("beklenmeyen tür %q", m.Kind)
		}
	}

	// sahte trace olayları: önce başka lab'ınki (gelmemeli), sonra bizimki
	e.tr.hub.Publish(trace.Event{LabID: "lab-diger", LinkID: "l1"})
	e.tr.hub.Publish(trace.Event{LabID: "lab-ev", LinkID: "l1", From: "pc1", To: "r1", Type: trace.TypeEchoRequest, Session: "10.0.1.10>10.0.2.10", Seq: 7})
	e.tr.status.Publish(trace.LinkStatus{LabID: "lab-ev", LinkID: "l2", Error: "arayüz yok"})
	// iki kanalın göreli sırası belirsizdir; ikisini de topla
	got := map[string]json.RawMessage{}
	for i := 0; i < 2; i++ {
		m := readMsg(t, c)
		got[m.Kind] = m.Event
	}
	var te trace.Event
	json.Unmarshal(got["trace"], &te)
	if te.LabID != "lab-ev" || te.Seq != 7 || te.Session != "10.0.1.10>10.0.2.10" {
		t.Fatalf("trace mesajı: %+v (%v)", te, got)
	}
	var ls trace.LinkStatus
	json.Unmarshal(got["tracestatus"], &ls)
	if ls.LinkID != "l2" || ls.Error == "" {
		t.Fatalf("tracestatus mesajı: %+v", ls)
	}

	// yeni bağlanan ilk mesajda güncel durumu görür
	c2, err := e.dial("/ws/events?lab=lab-ev")
	if err != nil {
		t.Fatal(err)
	}
	defer c2.CloseNow()
	m = readMsg(t, c2)
	json.Unmarshal(m.State, &st)
	if st.Status != lab.StatusRunning || len(st.Nodes) != 3 {
		t.Errorf("güncel durum: %+v", st)
	}

	e.expect("POST", "/api/labs/lab-ev/destroy", nil, 200)
	e.expect("POST", "/api/labs/lab-diger/destroy", nil, 200)
}

func TestServerCloseDropsWebSockets(t *testing.T) {
	e := newEnv(t)
	e.login()
	c, err := e.dial("/ws/events?lab=lab-x")
	if err != nil {
		t.Fatal(err)
	}
	readMsg(t, c)
	done := make(chan struct{})
	go func() { e.srv.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Server.Close WS'leri kapatmadı")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, _, err := c.Read(ctx); err == nil {
		t.Error("kapanıştan sonra okuma başarılı")
	}
}

func TestWSConsole(t *testing.T) {
	e := newEnv(t)
	e.login()
	topo := pcRouterPC("lab-con")
	topo.Nodes[0].Config = map[string]string{"shell": "/bin/ozel -l"}
	e.expect("POST", "/api/labs", topo, 201)

	if _, err := e.dial("/ws/console/lab-con/pc1"); err == nil {
		t.Error("çalışmayan lab için konsol açıldı")
	}
	e.expect("POST", "/api/labs/lab-con/deploy", nil, 202)
	e.waitStatus("lab-con", lab.StatusRunning)

	if _, err := e.dial("/ws/console/lab-con/yok"); err == nil {
		t.Error("olmayan düğüm için konsol açıldı")
	}
	_, _, err := websocket.Dial(context.Background(), "ws"+strings.TrimPrefix(e.ts.URL, "http")+"/ws/console/lab-con/pc1",
		&websocket.DialOptions{HTTPClient: e.cl, HTTPHeader: http.Header{"Origin": {"http://evil.example"}}})
	if err == nil {
		t.Error("kötü Origin'li konsol kabul edildi")
	}

	c, err := e.dial("/ws/console/lab-con/pc1")
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := c.Write(ctx, websocket.MessageBinary, []byte("merhaba\n")); err != nil {
		t.Fatal(err)
	}
	typ, data, err := c.Read(ctx)
	if err != nil || typ != websocket.MessageBinary || string(data) != "merhaba\n" {
		t.Fatalf("yankı: %v %q %v", typ, data, err)
	}
	if err := c.Write(ctx, websocket.MessageText, []byte(`{"type":"resize","cols":132,"rows":43}`)); err != nil {
		t.Fatal(err)
	}
	pty := e.rt.last()
	deadline := time.Now().Add(3 * time.Second)
	for len(pty.Sizes()) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if s := pty.Sizes(); len(s) != 1 || s[0] != [2]uint16{132, 43} {
		t.Errorf("resize: %v", s)
	}
	// Config["shell"] komutu
	var attach []string
	for _, call := range e.rt.CallsTo("AttachPTY") {
		attach = call.Cmd
	}
	if len(attach) != 2 || attach[0] != "/bin/ozel" || attach[1] != "-l" {
		t.Errorf("shell komutu: %v", attach)
	}

	c.Close(websocket.StatusNormalClosure, "")
	// bağlantı kapanınca PTY de kapanır
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := pty.Write([]byte("x")); err != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := pty.Write([]byte("x")); err == nil {
		t.Error("bağlantı kapanınca PTY kapanmadı")
	}
	e.expect("POST", "/api/labs/lab-con/destroy", nil, 200)
}

func TestShellCommandDefault(t *testing.T) {
	cmd := shellCommand(nil)
	if len(cmd) != 3 || cmd[0] != "/bin/sh" || !strings.Contains(cmd[2], "/bin/bash") {
		t.Errorf("%v", cmd)
	}
	if got := shellCommand(&model.Node{Config: map[string]string{"shell": "  "}}); len(got) != 3 {
		t.Errorf("boş shell: %v", got)
	}
}

func TestShellCommandRouter(t *testing.T) {
	r := &model.Node{Kind: model.KindRouter}
	cmd := shellCommand(r)
	if len(cmd) != 3 || cmd[0] != "/bin/sh" || !strings.Contains(cmd[2], "exec vtysh") || !strings.Contains(cmd[2], "/bin/bash") {
		t.Errorf("router varsayılanı vtysh (bash yedekli) olmalı: %v", cmd)
	}
	if strings.Index(cmd[2], "vtysh") > strings.Index(cmd[2], "/bin/bash") {
		t.Errorf("vtysh bash'ten önce denenmeli: %v", cmd)
	}
	pc := shellCommand(&model.Node{Kind: model.KindPC})
	if strings.Contains(pc[2], "vtysh") {
		t.Errorf("pc için vtysh olmamalı: %v", pc)
	}
	r.Config = map[string]string{"shell": "bash"}
	if got := shellCommand(r); len(got) != 1 || got[0] != "bash" {
		t.Errorf("Config[shell] router'da da geçerli olmalı: %v", got)
	}
}

func TestKeyedMutex(t *testing.T) {
	var k keyedMutex
	un := k.lock("a")
	got := make(chan struct{})
	go func() { k.lock("a")(); close(got) }()
	select {
	case <-got:
		t.Fatal("kilit tutulurken alındı")
	case <-time.After(50 * time.Millisecond):
	}
	un()
	<-got
	k.lock("b")()
	if len(k.m) != 0 {
		t.Errorf("kilit tablosu temizlenmedi: %d", len(k.m))
	}
}

func TestUnknownFieldsRejected(t *testing.T) {
	e := newEnv(t)
	e.login()
	e.expect("POST", "/api/labs", []byte(`{"id":"x1","name":"a","nodes":[],"links":[],"bilinmeyen":1}`), 400)
	e.expect("POST", "/api/login", []byte(`{"password":"x","fazla":true}`), 400)
}

func TestStoreErrorsDoNotLeakPaths(t *testing.T) {
	e := newEnv(t)
	e.login()
	dir := e.srv.o.Store.Dir
	if err := os.WriteFile(filepath.Join(dir, "bozuk.json"), []byte("{bozuk"), 0o644); err != nil {
		t.Fatal(err)
	}
	resp, body := e.do("GET", "/api/labs/bozuk", nil)
	if resp.StatusCode != 500 {
		t.Fatalf("durum %d: %s", resp.StatusCode, body)
	}
	if strings.Contains(string(body), dir) || strings.Contains(string(body), "bozuk.json") {
		t.Errorf("yanıt iç yol sızdırıyor: %s", body)
	}
}
