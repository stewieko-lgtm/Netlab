package docker

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

type reqRec struct {
	Method, Path, RawQuery string
	Body                   []byte
}

type fakeAPI struct {
	mu    sync.Mutex
	reqs  []reqRec
	kills []int
	h     func(w http.ResponseWriter, r *http.Request, body []byte)
}

func (f *fakeAPI) killed() []int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]int(nil), f.kills...)
}

func (f *fakeAPI) last(t *testing.T, pathSuffix string) reqRec {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.reqs) - 1; i >= 0; i-- {
		if strings.HasSuffix(f.reqs[i].Path, pathSuffix) {
			return f.reqs[i]
		}
	}
	t.Fatalf("%s isteği yok: %+v", pathSuffix, f.reqs)
	return reqRec{}
}

// newFake sahte bir Docker API'yi Unix soketinde sunar ve ona bağlı Runtime döner.
func newFake(t *testing.T, h func(w http.ResponseWriter, r *http.Request, body []byte)) (*Runtime, *fakeAPI) {
	t.Helper()
	f := &fakeAPI{h: h}
	sock := filepath.Join(t.TempDir(), "d.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Skipf("unix soket açılamıyor: %v", err)
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.reqs = append(f.reqs, reqRec{r.Method, r.URL.Path, r.URL.RawQuery, b})
		f.mu.Unlock()
		f.h(w, r, b)
	}))
	srv.Listener = l
	srv.Start()
	t.Cleanup(srv.Close)
	r := New(sock)
	// Sahte pid'ler gerçek süreçlere gitmesin.
	r.kill = func(pid int) error {
		f.mu.Lock()
		f.kills = append(f.kills, pid)
		f.mu.Unlock()
		return nil
	}
	return r, f
}

func jsonOK(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func TestCreateRequest(t *testing.T) {
	r, f := newFake(t, func(w http.ResponseWriter, req *http.Request, b []byte) {
		jsonOK(w, 201, map[string]string{"Id": "abc123"})
	})
	h, err := r.Create(context.Background(), rt.NodeSpec{LabID: "lab1", NodeID: "pc1", Kind: model.KindPC, Env: map[string]string{"B": "2", "A": "1"}})
	if err != nil {
		t.Fatal(err)
	}
	if h != (rt.Handle{LabID: "lab1", NodeID: "pc1", ID: "abc123"}) {
		t.Fatalf("handle %+v", h)
	}
	rq := f.last(t, "/containers/create")
	if rq.Method != "POST" || rq.RawQuery != "name=netlab-lab1-pc1" {
		t.Errorf("istek: %+v", rq)
	}
	var body map[string]any
	if err := json.Unmarshal(rq.Body, &body); err != nil {
		t.Fatal(err)
	}
	hc := body["HostConfig"].(map[string]any)
	if hc["NetworkMode"] != "none" || hc["Privileged"] != true || hc["Init"] != true ||
		hc["RestartPolicy"].(map[string]any)["Name"] != "no" {
		t.Errorf("HostConfig: %v", hc)
	}
	lb := body["Labels"].(map[string]any)
	if lb["netlab.lab"] != "lab1" || lb["netlab.node"] != "pc1" {
		t.Errorf("Labels: %v", lb)
	}
	if body["Image"] != "netlab/alpine-pc:latest" || body["Hostname"] != "pc1" {
		t.Errorf("Image/Hostname: %v %v", body["Image"], body["Hostname"])
	}
	if env := body["Env"].([]any); len(env) != 2 || env[0] != "A=1" || env[1] != "B=2" {
		t.Errorf("Env: %v", env)
	}
}

func TestCreateImageAndKinds(t *testing.T) {
	r, f := newFake(t, func(w http.ResponseWriter, req *http.Request, b []byte) {
		jsonOK(w, 201, map[string]string{"Id": "x"})
	})
	ctx := context.Background()
	if _, err := r.Create(ctx, rt.NodeSpec{LabID: "l", NodeID: "r1", Kind: model.KindRouter, Hostname: "rtr"}); err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	json.Unmarshal(f.last(t, "/containers/create").Body, &body)
	if body["Image"] != "netlab/frr-router:latest" || body["Hostname"] != "rtr" {
		t.Errorf("%v", body)
	}
	if _, err := r.Create(ctx, rt.NodeSpec{LabID: "l", NodeID: "p", Kind: model.KindPC, Image: "my/img:1"}); err != nil {
		t.Fatal(err)
	}
	json.Unmarshal(f.last(t, "/containers/create").Body, &body)
	if body["Image"] != "my/img:1" {
		t.Errorf("%v", body["Image"])
	}
	n := len(f.reqs)
	for _, k := range []model.NodeKind{model.KindSwitch, model.KindInternet} {
		if _, err := r.Create(ctx, rt.NodeSpec{LabID: "l", NodeID: "s", Kind: k}); !errors.Is(err, rt.ErrUnsupportedKind) {
			t.Errorf("%s: %v", k, err)
		}
	}
	if len(f.reqs) != n {
		t.Error("desteklenmeyen tür için API çağrılmamalı")
	}
	if _, err := r.Create(ctx, rt.NodeSpec{LabID: "l/../x", NodeID: "p", Kind: model.KindPC}); err == nil {
		t.Error("güvensiz ad reddedilmeli")
	}
}

func TestCreateImageMissing(t *testing.T) {
	r, _ := newFake(t, func(w http.ResponseWriter, req *http.Request, b []byte) {
		jsonOK(w, 404, map[string]string{"message": "No such image: netlab/frr-router:latest"})
	})
	_, err := r.Create(context.Background(), rt.NodeSpec{LabID: "l", NodeID: "r1", Kind: model.KindRouter})
	if !errors.Is(err, rt.ErrImageNotFound) {
		t.Fatalf("ErrImageNotFound bekleniyordu: %v", err)
	}
	want := "netlab/frr-router:latest imajı bulunamadı — `images/build.sh` çalıştırın"
	if !strings.Contains(err.Error(), want) {
		t.Errorf("mesaj %q içermeli: %v", want, err)
	}
	_, err = r.Create(context.Background(), rt.NodeSpec{LabID: "l", NodeID: "p", Kind: model.KindPC, Image: "x/y:1"})
	if err == nil || !strings.Contains(err.Error(), "x/y:1 imajı bulunamadı") || strings.Contains(err.Error(), "build.sh") {
		t.Errorf("özel imaj için docker pull ipucu bekleniyordu: %v", err)
	}
}

func TestStartStopRemove(t *testing.T) {
	r, f := newFake(t, func(w http.ResponseWriter, req *http.Request, b []byte) {
		switch {
		case strings.HasSuffix(req.URL.Path, "/containers/gone/start"):
			jsonOK(w, 404, map[string]string{"message": "No such container: gone"})
		case strings.HasSuffix(req.URL.Path, "/containers/gone"):
			jsonOK(w, 404, map[string]string{"message": "No such container: gone"})
		case strings.HasSuffix(req.URL.Path, "/stop"), strings.HasSuffix(req.URL.Path, "/containers/up/start"):
			w.WriteHeader(304)
		default:
			w.WriteHeader(204)
		}
	})
	ctx := context.Background()
	if err := r.Start(ctx, rt.Handle{ID: "up"}); err != nil {
		t.Errorf("Start 304: %v", err)
	}
	if err := r.Stop(ctx, rt.Handle{ID: "up"}); err != nil {
		t.Errorf("Stop 304: %v", err)
	}
	if err := r.Start(ctx, rt.Handle{ID: "gone"}); !errors.Is(err, rt.ErrNotFound) {
		t.Errorf("Start 404: %v", err)
	}
	if err := r.Remove(ctx, rt.Handle{ID: "gone"}); err != nil {
		t.Errorf("Remove 404 idempotent olmalı: %v", err)
	}
	if err := r.Remove(ctx, rt.Handle{ID: "ok"}); err != nil {
		t.Fatal(err)
	}
	rq := f.last(t, "/containers/ok")
	if rq.Method != "DELETE" || !strings.Contains(rq.RawQuery, "force=true") {
		t.Errorf("Remove isteği: %+v", rq)
	}
}

func TestNetnsPath(t *testing.T) {
	r, _ := newFake(t, func(w http.ResponseWriter, req *http.Request, b []byte) {
		switch {
		case strings.Contains(req.URL.Path, "/containers/run/json"):
			jsonOK(w, 200, map[string]any{"State": map[string]any{"Running": true, "Pid": 4242}})
		case strings.Contains(req.URL.Path, "/containers/stp/json"):
			jsonOK(w, 200, map[string]any{"State": map[string]any{"Running": false, "Pid": 0}})
		default:
			jsonOK(w, 404, map[string]string{"message": "yok"})
		}
	})
	ctx := context.Background()
	if p, err := r.NetnsPath(ctx, rt.Handle{ID: "run"}); err != nil || p != "/proc/4242/ns/net" {
		t.Errorf("%q %v", p, err)
	}
	if _, err := r.NetnsPath(ctx, rt.Handle{ID: "stp"}); err == nil {
		t.Error("durmuş konteyner hata vermeli")
	}
	if _, err := r.NetnsPath(ctx, rt.Handle{ID: "x"}); !errors.Is(err, rt.ErrNotFound) {
		t.Errorf("%v", err)
	}
}

func frame(kind byte, s string) []byte {
	b := make([]byte, 8, 8+len(s))
	b[0] = kind
	binary.BigEndian.PutUint32(b[4:], uint32(len(s)))
	return append(b, s...)
}

// hijackHandler exec start isteğine 101 + akış verisi ile yanıt verir.
func hijackHandler(w http.ResponseWriter, data []byte) {
	hj := w.(http.Hijacker)
	conn, buf, _ := hj.Hijack()
	buf.WriteString("HTTP/1.1 101 UPGRADED\r\nContent-Type: application/vnd.docker.raw-stream\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
	buf.Write(data)
	buf.Flush()
	conn.Close()
}

func TestExec(t *testing.T) {
	r, f := newFake(t, func(w http.ResponseWriter, req *http.Request, b []byte) {
		switch {
		case strings.HasSuffix(req.URL.Path, "/containers/c1/exec"):
			jsonOK(w, 201, map[string]string{"Id": "e1"})
		case strings.HasSuffix(req.URL.Path, "/exec/e1/start"):
			hijackHandler(w, append(frame(1, "merhaba\n"), frame(2, "uyari\n")...))
		case strings.HasSuffix(req.URL.Path, "/exec/e1/json"):
			jsonOK(w, 200, map[string]any{"ExitCode": 3, "Running": false})
		default:
			w.WriteHeader(404)
		}
	})
	o, e, x, err := r.Exec(context.Background(), rt.Handle{ID: "c1"}, []string{"echo", "merhaba"})
	if err != nil || string(o) != "merhaba\n" || string(e) != "uyari\n" || x != 3 {
		t.Fatalf("Exec: %q %q %d %v", o, e, x, err)
	}
	var body execCreateReq
	json.Unmarshal(f.last(t, "/containers/c1/exec").Body, &body)
	if body.Tty || !body.AttachStdout || !body.AttachStderr || strings.Join(body.Cmd, " ") != "echo merhaba" {
		t.Errorf("exec create: %+v", body)
	}
}

func TestAttachPTYAndResize(t *testing.T) {
	var got bytes.Buffer
	var gmu sync.Mutex
	r, f := newFake(t, func(w http.ResponseWriter, req *http.Request, b []byte) {
		switch {
		case strings.HasSuffix(req.URL.Path, "/containers/c1/exec"):
			jsonOK(w, 201, map[string]string{"Id": "e2"})
		case strings.HasSuffix(req.URL.Path, "/exec/e2/start"):
			// Yankı: gelen baytları geri yaz.
			hj := w.(http.Hijacker)
			conn, buf, _ := hj.Hijack()
			buf.WriteString("HTTP/1.1 101 UPGRADED\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
			buf.Flush()
			go func() {
				defer conn.Close()
				br := bufio.NewReader(buf)
				for {
					p := make([]byte, 64)
					n, err := br.Read(p)
					if n > 0 {
						gmu.Lock()
						got.Write(p[:n])
						gmu.Unlock()
						conn.Write(p[:n])
					}
					if err != nil {
						return
					}
				}
			}()
		case strings.HasSuffix(req.URL.Path, "/exec/e2/resize"):
			w.WriteHeader(200)
		}
	})
	p, err := r.AttachPTY(context.Background(), rt.Handle{ID: "c1"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if _, err := p.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(p, buf); err != nil || string(buf) != "ping" {
		t.Fatalf("%q %v", buf, err)
	}
	if err := p.Resize(120, 40); err != nil {
		t.Fatal(err)
	}
	rq := f.last(t, "/exec/e2/resize")
	if rq.RawQuery != "h=40&w=120" {
		t.Errorf("resize sorgusu: %s", rq.RawQuery)
	}
	var body execCreateReq
	json.Unmarshal(f.last(t, "/containers/c1/exec").Body, &body)
	if !body.Tty || !body.AttachStdin || len(body.Cmd) != 1 || body.Cmd[0] != "/bin/sh" {
		t.Errorf("exec create: %+v", body)
	}
}

func TestList(t *testing.T) {
	r, f := newFake(t, func(w http.ResponseWriter, req *http.Request, b []byte) {
		jsonOK(w, 200, []map[string]any{
			{"Id": "i2", "Labels": map[string]string{"netlab.lab": "L", "netlab.node": "r1"}},
			{"Id": "i1", "Labels": map[string]string{"netlab.lab": "L", "netlab.node": "pc1"}},
		})
	})
	hs, err := r.List(context.Background(), "L")
	if err != nil || len(hs) != 2 || hs[0].NodeID != "pc1" || hs[0].ID != "i1" || hs[1].NodeID != "r1" {
		t.Fatalf("%+v %v", hs, err)
	}
	rq := f.last(t, "/containers/json")
	if !strings.Contains(rq.RawQuery, "all=true") || !strings.Contains(rq.RawQuery, "netlab.lab%3DL") {
		t.Errorf("sorgu: %s", rq.RawQuery)
	}
}

func TestListAll(t *testing.T) {
	r, f := newFake(t, func(w http.ResponseWriter, req *http.Request, b []byte) {
		jsonOK(w, 200, []map[string]any{
			{"Id": "i1", "Labels": map[string]string{"netlab.lab": "A", "netlab.node": "pc1"}},
			{"Id": "i2", "Labels": map[string]string{"netlab.lab": "B", "netlab.node": "pc1"}},
		})
	})
	hs, err := r.ListAll(context.Background())
	if err != nil || len(hs) != 2 || hs[0].LabID != "A" || hs[1].LabID != "B" {
		t.Fatalf("%+v %v", hs, err)
	}
	rq := f.last(t, "/containers/json")
	if !strings.Contains(rq.RawQuery, "netlab.lab%22%5D") || strings.Contains(rq.RawQuery, "%3D") {
		t.Errorf("sorgu yalnızca etiket anahtarını filtrelemeli: %s", rq.RawQuery)
	}
}

func TestDaemonDown(t *testing.T) {
	r := New(filepath.Join(t.TempDir(), "yok.sock"))
	if err := r.Ping(context.Background()); err == nil {
		t.Error("daemon yokken Ping hata vermeli")
	}
}

func TestVersionNegotiation(t *testing.T) {
	for _, tc := range []struct {
		hdr  string
		code int
		want string
	}{
		{"1.56", 200, "/v1.45/"},
		{"1.43", 200, "/v1.43/"},
		{"", 200, "/v1.41/"},
		{"1.56", 500, "/v1.41/"},
	} {
		r, f := newFake(t, func(w http.ResponseWriter, req *http.Request, b []byte) {
			if req.URL.Path == "/_ping" {
				if tc.hdr != "" {
					w.Header().Set("API-Version", tc.hdr)
				}
				w.WriteHeader(tc.code)
				return
			}
			jsonOK(w, 200, []any{})
		})
		if _, err := r.List(context.Background(), "L"); err != nil {
			t.Fatal(err)
		}
		if p := f.last(t, "/containers/json").Path; !strings.HasPrefix(p, tc.want) {
			t.Errorf("başlık %q/%d: yol %s, beklenen önek %s", tc.hdr, tc.code, p, tc.want)
		}
	}
}

func TestMinVersion(t *testing.T) {
	for _, c := range [][3]string{{"1.56", "1.45", "1.45"}, {"1.9", "1.45", "1.9"}, {"x", "1.45", "1.45"}, {"2.0", "1.45", "1.45"}} {
		if got := minVersion(c[0], c[1]); got != c[2] {
			t.Errorf("minVersion(%s,%s)=%s", c[0], c[1], got)
		}
	}
}

// TestExecCtxTimeoutKills: akış hiç bitmezse Exec bağlam süresinde dönmeli ve
// exec sürecini (inspect Pid) öldürmeli.
func TestExecCtxTimeoutKills(t *testing.T) {
	r, f := newFake(t, func(w http.ResponseWriter, req *http.Request, b []byte) {
		switch {
		case strings.HasSuffix(req.URL.Path, "/containers/c1/exec"):
			jsonOK(w, 201, map[string]string{"Id": "e3"})
		case strings.HasSuffix(req.URL.Path, "/exec/e3/start"):
			conn, buf, _ := w.(http.Hijacker).Hijack()
			buf.WriteString("HTTP/1.1 101 UPGRADED\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
			buf.Flush()
			go func() { io.Copy(io.Discard, conn); conn.Close() }() // istemci kapatana dek açık
		case strings.HasSuffix(req.URL.Path, "/exec/e3/json"):
			jsonOK(w, 200, map[string]any{"Running": true, "Pid": 4242})
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, _, code, err := r.Exec(ctx, rt.Handle{ID: "c1"}, []string{"sleep", "30"})
	if !errors.Is(err, context.DeadlineExceeded) || code != -1 {
		t.Fatalf("Exec: %d %v", code, err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("Exec %v sürdü", d)
	}
	if k := f.killed(); len(k) != 1 || k[0] != 4242 {
		t.Fatalf("öldürülen pid'ler %v", k)
	}
}

// TestHijackCtxCancel: daemon el sıkışmayı hiç yanıtlamazsa (deadline'sız) iptal etkili olmalı.
func TestHijackCtxCancel(t *testing.T) {
	block := make(chan struct{})
	r, _ := newFake(t, func(w http.ResponseWriter, req *http.Request, b []byte) {
		switch {
		case strings.HasSuffix(req.URL.Path, "/containers/c1/exec"):
			jsonOK(w, 201, map[string]string{"Id": "e5"})
		case strings.HasSuffix(req.URL.Path, "/exec/e5/start"):
			<-block
		}
	})
	// srv.Close'dan (daha önce kaydedildi) önce çalışmalı: işleyici serbest kalsın.
	t.Cleanup(func() { close(block) })
	ctx, cancel := context.WithCancel(context.Background())
	r.c.version(ctx) // pazarlığı önceden yap
	go func() { time.Sleep(150 * time.Millisecond); cancel() }()
	done := make(chan error, 1)
	go func() { _, err := r.AttachPTY(ctx, rt.Handle{ID: "c1"}, nil); done <- err }()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("hata %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("hijack iptalde dönmedi")
	}
}

func TestExecRunningPoll(t *testing.T) {
	var n int
	var mu sync.Mutex
	r, _ := newFake(t, func(w http.ResponseWriter, req *http.Request, b []byte) {
		switch {
		case strings.HasSuffix(req.URL.Path, "/containers/c1/exec"):
			jsonOK(w, 201, map[string]string{"Id": "e4"})
		case strings.HasSuffix(req.URL.Path, "/exec/e4/start"):
			hijackHandler(w, frame(1, "x"))
		case strings.HasSuffix(req.URL.Path, "/exec/e4/json"):
			mu.Lock()
			n++
			running := n < 3
			mu.Unlock()
			jsonOK(w, 200, map[string]any{"Running": running, "ExitCode": 5})
		}
	})
	_, _, code, err := r.Exec(context.Background(), rt.Handle{ID: "c1"}, []string{"x"})
	if err != nil || code != 5 {
		t.Fatalf("%d %v", code, err)
	}
}

func TestPTYCloseKills(t *testing.T) {
	r, f := newFake(t, func(w http.ResponseWriter, req *http.Request, b []byte) {
		switch {
		case strings.HasSuffix(req.URL.Path, "/containers/c1/exec"):
			jsonOK(w, 201, map[string]string{"Id": "e6"})
		case strings.HasSuffix(req.URL.Path, "/exec/e6/start"):
			conn, buf, _ := w.(http.Hijacker).Hijack()
			buf.WriteString("HTTP/1.1 101 UPGRADED\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
			buf.Flush()
			go func() { io.Copy(io.Discard, conn); conn.Close() }()
		case strings.HasSuffix(req.URL.Path, "/exec/e6/json"):
			jsonOK(w, 200, map[string]any{"Running": true, "Pid": 777})
		}
	})
	p, err := r.AttachPTY(context.Background(), rt.Handle{ID: "c1"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	_ = p.Close() // ikinci Close güvenli
	if k := f.killed(); len(k) != 1 || k[0] != 777 {
		t.Fatalf("öldürülen pid'ler %v", k)
	}
}

// TestVersionRetryAfterPingFailure: ilk ping başarısızsa sonuç önbelleğe
// alınmamalı; sonraki istekte yeniden pazarlık yapılmalı.
func TestVersionRetryAfterPingFailure(t *testing.T) {
	var mu sync.Mutex
	pings := 0
	r, f := newFake(t, func(w http.ResponseWriter, req *http.Request, b []byte) {
		if req.URL.Path == "/_ping" {
			mu.Lock()
			pings++
			n := pings
			mu.Unlock()
			if n == 1 {
				w.WriteHeader(500)
				return
			}
			w.Header().Set("API-Version", "1.44")
			w.WriteHeader(200)
			return
		}
		jsonOK(w, 200, []any{})
	})
	ctx := context.Background()
	r.List(ctx, "L")
	if p := f.last(t, "/containers/json").Path; !strings.HasPrefix(p, "/v1.41/") {
		t.Fatalf("ilk istek yedek sürümle gitmeli: %s", p)
	}
	r.List(ctx, "L")
	r.List(ctx, "L")
	if p := f.last(t, "/containers/json").Path; !strings.HasPrefix(p, "/v1.44/") {
		t.Fatalf("yeniden pazarlık yapılmalı: %s", p)
	}
	mu.Lock()
	defer mu.Unlock()
	if pings != 2 {
		t.Fatalf("başarılı pazarlıktan sonra ping tekrarlanmamalı: %d", pings)
	}
}
