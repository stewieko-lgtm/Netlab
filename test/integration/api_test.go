//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/crypto/bcrypt"

	"github.com/stewieko-lgtm/netlab/internal/api"
	"github.com/stewieko-lgtm/netlab/internal/lab"
	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
	"github.com/stewieko-lgtm/netlab/internal/store"
	"github.com/stewieko-lgtm/netlab/internal/trace"
)

// apiScenario `netlab serve` bileşenlerini (gerçek Manager + Tracer + API) kurar,
// REST ile PC1-R1-PC2 oluşturup deploy eder, konsol WS'sinden ping atar,
// events WS'sinde trace olaylarını doğrular, yıkar ve artık kaynak olmadığını denetler.
// img boş değilse pc/router düğümlerinin imajı olarak yazılır.
func apiScenario(t *testing.T, m *lab.Manager, r rt.Runtime, id, img string) {
	t.Helper()
	fwd := readForward(t)
	tr := trace.New()
	stopAttach := trace.Attach(m, tr)
	hash, _ := bcrypt.GenerateFromPassword([]byte("entegrasyon-1"), bcrypt.MinCost)
	srv := api.New(api.Options{
		Store: &store.Store{Dir: t.TempDir()}, Manager: m, Tracer: tr, Runtime: r,
		PasswordHash: string(hash), SessionSecret: []byte("integration-secret"),
	})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		_ = m.Destroy(context.Background(), id)
		ts.Close()
		srv.Close()
		stopAttach()
		tr.Close()
	})
	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar}

	call := func(method, path string, body any, want int) []byte {
		t.Helper()
		var rd io.Reader
		if body != nil {
			j, _ := json.Marshal(body)
			rd = bytes.NewReader(j)
		}
		req, _ := http.NewRequest(method, ts.URL+path, rd)
		resp, err := cl.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != want {
			t.Fatalf("%s %s: %d (beklenen %d): %s", method, path, resp.StatusCode, want, data)
		}
		return data
	}
	call("POST", "/api/login", map[string]string{"password": "entegrasyon-1"}, 200)

	topo := pcRouterPCTopo(id)
	for i := range topo.Nodes {
		if k := topo.Nodes[i].Kind; img != "" && (k == model.KindPC || k == model.KindRouter) {
			topo.Nodes[i].Image = img
		}
	}
	call("POST", "/api/labs", topo, 201)

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	ev, _, err := websocket.Dial(ctx, wsURL+"/ws/events?lab="+id, &websocket.DialOptions{HTTPClient: cl})
	if err != nil {
		t.Fatal(err)
	}
	defer ev.CloseNow()
	ev.SetReadLimit(1 << 20)

	type msg struct {
		Kind  string          `json:"kind"`
		Event json.RawMessage `json:"event"`
	}
	next := func() msg {
		t.Helper()
		_, data, err := ev.Read(ctx)
		if err != nil {
			t.Fatalf("events WS: %v", err)
		}
		var m msg
		_ = json.Unmarshal(data, &m)
		return m
	}
	if m := next(); m.Kind != "state" {
		t.Fatalf("ilk mesaj state olmalı: %s", m.Kind)
	}

	call("POST", "/api/labs/"+id+"/deploy", nil, 202)
	for running := false; !running; {
		m := next()
		if m.Kind == "lab" {
			var e lab.Event
			_ = json.Unmarshal(m.Event, &e)
			if e.Status == "error" {
				t.Fatalf("deploy hatası: %s", e.Message)
			}
			running = e.Status == "running"
		}
	}
	for deadline := time.Now().Add(15 * time.Second); !tr.Running(id); {
		if err := tr.LastError(id); err != nil || time.Now().After(deadline) {
			t.Fatalf("Tracer başlamadı: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Konsol WS: PC1'den PC2'ye ping.
	con, _, err := websocket.Dial(ctx, wsURL+"/ws/console/"+id+"/pc1", &websocket.DialOptions{HTTPClient: cl})
	if err != nil {
		t.Fatal(err)
	}
	defer con.CloseNow()
	if err := con.Write(ctx, websocket.MessageText, []byte(`{"type":"resize","cols":120,"rows":30}`)); err != nil {
		t.Fatal(err)
	}
	if err := con.Write(ctx, websocket.MessageBinary, []byte("ping -c1 -W3 10.1.2.10\n")); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	rctx, rcancel := context.WithTimeout(ctx, 30*time.Second)
	for !strings.Contains(out.String(), "1 packets received") && !strings.Contains(out.String(), "1 received") {
		_, data, err := con.Read(rctx)
		if err != nil {
			rcancel()
			t.Fatalf("konsol çıktısı gelmedi (%v):\n%s", err, out.String())
		}
		out.Write(data)
	}
	rcancel()
	if strings.Contains(out.String(), "100% packet loss") {
		t.Fatalf("ping başarısız:\n%s", out.String())
	}

	// events WS: ping'in trace olayları, aynı oturum anahtarıyla.
	const session = "10.1.1.10>10.1.2.10"
	seen := map[string]bool{}
	tctx, tcancel := context.WithTimeout(ctx, 10*time.Second)
	defer tcancel()
	for !(seen[trace.TypeEchoRequest] && seen[trace.TypeEchoReply]) {
		_, data, err := ev.Read(tctx)
		if err != nil {
			t.Fatalf("trace olayları gelmedi: %v (görülen %v)", err, seen)
		}
		var m msg
		_ = json.Unmarshal(data, &m)
		if m.Kind != "trace" {
			continue
		}
		var te trace.Event
		_ = json.Unmarshal(m.Event, &te)
		if te.LabID != id {
			t.Fatalf("başka lab'ın olayı: %+v", te)
		}
		if te.Session == session {
			seen[te.Type] = true
		}
	}

	call("POST", "/api/labs/"+id+"/destroy", nil, 200)
	assertNoResidue(t, r, id, fwd)
}

func TestAPIPCRouterPC(t *testing.T) {
	m, r := newLabManager(t, nil)
	apiScenario(t, m, r, "apiit-a", "")
}
