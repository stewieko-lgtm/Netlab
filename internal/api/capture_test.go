package api

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stewieko-lgtm/netlab/internal/lab"
	"github.com/stewieko-lgtm/netlab/internal/trace"
)

type capSrc struct {
	in   chan []byte
	quit chan struct{}
	once sync.Once
}

func (s *capSrc) Run(h func([]byte, time.Time)) error {
	for {
		select {
		case f := <-s.in:
			h(f, time.Now())
		case <-s.quit:
			return nil
		}
	}
}
func (s *capSrc) Close() error { s.once.Do(func() { close(s.quit) }); return nil }

type capEnv struct {
	*env
	cm   *trace.CaptureManager
	mu   sync.Mutex
	srcs []*capSrc
}

func (c *capEnv) last() *capSrc {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.srcs[len(c.srcs)-1]
}

func newCapEnv(t *testing.T, quota int64) *capEnv {
	t.Helper()
	e := newEnv(t)
	ce := &capEnv{env: e}
	ce.cm = trace.NewCaptureManager(trace.CaptureOptions{
		Dir:   t.TempDir(),
		Quota: quota,
		Resolve: func(labID, linkID, end string) (string, string, error) {
			switch linkID {
			case "nolink":
				return "", "", lab.ErrCaptureLinkNotFound
			case "stopped":
				return "", "", lab.ErrCaptureLabNotRunning
			}
			return "/ns", "eth0", nil
		},
		Open: func(ns, ifname string) (trace.PacketSource, error) {
			s := &capSrc{in: make(chan []byte, 64), quit: make(chan struct{})}
			ce.mu.Lock()
			ce.srcs = append(ce.srcs, s)
			ce.mu.Unlock()
			return s, nil
		},
	})
	t.Cleanup(ce.cm.Close)
	e.srv.o.Captures = ce.cm
	e.login()
	return ce
}

func icmpFrame() []byte {
	return []byte{
		0xaa, 0xaa, 0xaa, 0xaa, 0xaa, 0xaa, 0xbb, 0xbb, 0xbb, 0xbb, 0xbb, 0xbb, 0x08, 0x00,
		0x45, 0, 0, 28, 0, 0, 0, 0, 64, 1, 0, 0, 10, 0, 0, 1, 10, 0, 0, 2,
		8, 0, 0, 0, 0, 7, 0, 3,
	}
}

func capWaitPackets(t *testing.T, e *env, lab, id string, n int64) trace.Capture {
	t.Helper()
	for i := 0; i < 400; i++ {
		var c trace.Capture
		var list struct {
			Captures []trace.Capture `json:"captures"`
		}
		json.Unmarshal(e.expect("GET", "/api/labs/"+lab+"/captures", nil, 200), &list)
		for _, x := range list.Captures {
			if x.ID == id {
				c = x
			}
		}
		if c.Packets >= n {
			return c
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("%d paket görülmedi", n)
	return trace.Capture{}
}

func TestCaptureAPIFlow(t *testing.T) {
	e := newCapEnv(t, 0)

	// geçersiz istekler
	e.expect("POST", "/api/labs/lab1/links/l1/captures", map[string]any{"end": "x"}, 400)
	e.expect("POST", "/api/labs/lab1/links/l1/captures", map[string]any{"maxBytes": -1}, 400)
	e.expect("POST", "/api/labs/lab1/links/nolink/captures", nil, 404)
	e.expect("POST", "/api/labs/lab1/links/stopped/captures", nil, 409)
	e.expect("GET", "/api/labs/lab1/captures/yok/pcap", nil, 404)
	e.expect("POST", "/api/labs/lab1/captures/yok/stop", nil, 404)
	e.expect("DELETE", "/api/labs/lab1/captures/yok", nil, 404)

	var c trace.Capture
	body := e.expect("POST", "/api/labs/lab1/links/l1/captures", map[string]any{"end": "b", "maxSeconds": 60}, 201)
	if err := json.Unmarshal(body, &c); err != nil || c.ID == "" || c.Status != "running" || c.LinkID != "l1" {
		t.Fatalf("%s %v", body, err)
	}

	// WS canlı özet
	ws, err := e.dial("/ws/capture/lab1/" + c.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	time.Sleep(50 * time.Millisecond)
	for i := 0; i < 3; i++ {
		e.last().in <- icmpFrame()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, data, err := ws.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var sum trace.Summary
	if err := json.Unmarshal(data, &sum); err != nil || sum.Src != "10.0.0.1" || sum.Dst != "10.0.0.2" || sum.Proto != "icmp" || sum.Len != 42 || sum.T == "" {
		t.Fatalf("özet: %s %v", data, err)
	}

	got := capWaitPackets(t, e.env, "lab1", c.ID, 3)
	if got.Status != "running" || got.Bytes != 24+3*(16+42) {
		t.Fatalf("%+v", got)
	}

	// running iken pcap indir
	resp, pcap := e.do("GET", "/api/labs/lab1/captures/"+c.ID+"/pcap", nil)
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/vnd.tcpdump.pcap" ||
		!strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment;") {
		t.Fatalf("%d %v", resp.StatusCode, resp.Header)
	}
	if len(pcap) < 24 || binary.LittleEndian.Uint32(pcap) != 0xa1b23c4d || binary.LittleEndian.Uint32(pcap[20:]) != 1 {
		t.Fatalf("pcap başlığı: % x", pcap[:min(24, len(pcap))])
	}

	// durdur
	var st trace.Capture
	json.Unmarshal(e.expect("POST", "/api/labs/lab1/captures/"+c.ID+"/stop", nil, 200), &st)
	if st.Status != "stopped" || st.Reason != "user" || st.EndedAt == nil {
		t.Fatalf("%+v", st)
	}
	// WS kapanır
	for { // kalan özetler okunur, sonra bağlantı kapanmalı
		if _, _, err := ws.Read(ctx); err != nil {
			if ctx.Err() != nil {
				t.Fatal("WS kapanmadı")
			}
			break
		}
	}

	// sil
	e.expect("DELETE", "/api/labs/lab1/captures/"+c.ID, nil, 200)
	e.expect("GET", "/api/labs/lab1/captures/"+c.ID+"/pcap", nil, 404)
	var list struct {
		Captures []trace.Capture `json:"captures"`
	}
	json.Unmarshal(e.expect("GET", "/api/labs/lab1/captures", nil, 200), &list)
	if list.Captures == nil || len(list.Captures) != 0 {
		t.Fatalf("boş liste [] olmalı: %+v", list)
	}
}

func TestCaptureAPILimits(t *testing.T) {
	e := newCapEnv(t, 0)
	for i := 0; i < trace.MaxCaptureSessions; i++ {
		e.expect("POST", "/api/labs/lab1/links/l1/captures", nil, 201)
	}
	e.expect("POST", "/api/labs/lab1/links/l1/captures", nil, 409)
	e.expect("GET", "/api/labs/lab1/links/l1/pcap-stream", nil, 409)

	q := newCapEnv(t, 24+16+100)
	var c trace.Capture
	json.Unmarshal(q.expect("POST", "/api/labs/lab1/links/l1/captures", nil, 201), &c)
	q.last().in <- make([]byte, 100)
	capWaitPackets(t, q.env, "lab1", c.ID, 1)
	for i := 0; i < 400; i++ {
		if x, _ := q.cm.Get("lab1", c.ID); x.Status == "stopped" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	q.expect("POST", "/api/labs/lab1/links/l1/captures", nil, 507)
}

func TestPcapStreamAPI(t *testing.T) {
	e := newCapEnv(t, 0)
	req, _ := http.NewRequest("GET", e.ts.URL+"/api/labs/lab1/links/l1/pcap-stream?maxSeconds=30", nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	resp, err := e.cl.Do(req.WithContext(ctx))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/vnd.tcpdump.pcap" ||
		!strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment;") {
		t.Fatalf("%d %v", resp.StatusCode, resp.Header)
	}
	hdr := make([]byte, 24)
	if _, err := io.ReadFull(resp.Body, hdr); err != nil || binary.LittleEndian.Uint32(hdr) != 0xa1b23c4d {
		t.Fatalf("başlık: % x %v", hdr, err)
	}
	e.last().in <- icmpFrame()
	rec := make([]byte, 16+42)
	if _, err := io.ReadFull(resp.Body, rec); err != nil || !bytes.Equal(rec[16:], icmpFrame()) {
		t.Fatalf("kayıt: %v", err)
	}
	cancel() // istemci kopar -> akış durmalı, yuva boşalmalı
	for i := 0; i < 400; i++ {
		if _, err := e.cm.Start("lab1", "l1", "", 0, 0); err == nil && !errors.Is(err, trace.ErrTooManySessions) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("akış kapanınca yuva boşalmadı")
}

func TestCaptureNotConfigured(t *testing.T) {
	e := newEnv(t)
	e.login()
	e.expect("GET", "/api/labs/lab1/captures", nil, 501)
}

// delLabCap DeleteLab çağrılarını kaydeden sahte CaptureService'tir.
type delLabCap struct {
	CaptureService
	deleted []string
}

func (d *delLabCap) DeleteLab(labID string) { d.deleted = append(d.deleted, labID) }

func TestDeleteLabDeletesCaptures(t *testing.T) {
	e := newEnv(t)
	fc := &delLabCap{}
	e.srv.o.Captures = fc
	e.login()
	id := "cap-del"
	e.expect("POST", "/api/labs", map[string]any{"id": id, "name": "x"}, 201)
	e.expect("DELETE", "/api/labs/"+id, nil, 200)
	if len(fc.deleted) != 1 || fc.deleted[0] != id {
		t.Errorf("Captures.DeleteLab çağrıları = %v, beklenen [%s]", fc.deleted, id)
	}
}

// teeConn istemci tarafında okunan tüm baytları kaydeder.
type teeConn struct {
	net.Conn
	mu  *sync.Mutex
	buf *bytes.Buffer
}

func (c teeConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.mu.Lock()
	c.buf.Write(p[:n])
	c.mu.Unlock()
	return n, err
}

// countServerCloseFrames ham akıştan (HTTP 101 yanıtından sonra) sunucunun
// gönderdiği kapanış (opcode 8) çerçevelerini sayar.
func countServerCloseFrames(raw []byte) int {
	i := bytes.Index(raw, []byte("\r\n\r\n"))
	if i < 0 {
		return -1
	}
	b, n := raw[i+4:], 0
	for len(b) >= 2 {
		op, l, off := b[0]&0x0f, int(b[1]&0x7f), 2
		if l == 126 && len(b) >= 4 {
			l, off = int(binary.BigEndian.Uint16(b[2:4])), 4
		} else if l >= 126 {
			return -1
		}
		if op == 8 {
			n++
		}
		if len(b) < off+l {
			break
		}
		b = b[off+l:]
	}
	return n
}

// Sunucu başlatan kapanışta (yakalama bitti) tek kapanış çerçevesi gönderilir:
// önce {"event":"end"} metni, ardından istemcinin kapanışına tek yanıt.
func TestCaptureWSServerCloseSingleCloseFrame(t *testing.T) {
	old := wsEndWait
	wsEndWait = 3 * time.Second
	defer func() { wsEndWait = old }()
	e := newCapEnv(t, 0)
	var c trace.Capture
	json.Unmarshal(e.expect("POST", "/api/labs/lab1/links/l1/captures", map[string]any{"end": "b", "maxSeconds": 60}, 201), &c)

	var mu sync.Mutex
	var raw bytes.Buffer
	cl := &http.Client{Jar: e.cl.Jar, Transport: &http.Transport{
		DialContext: func(ctx context.Context, nw, addr string) (net.Conn, error) {
			cn, err := (&net.Dialer{}).DialContext(ctx, nw, addr)
			return teeConn{cn, &mu, &raw}, err
		}}}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(e.ts.URL, "http")+"/ws/capture/lab1/"+c.ID,
		&websocket.DialOptions{HTTPClient: cl})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	time.Sleep(50 * time.Millisecond)
	e.last().in <- icmpFrame()
	e.expect("POST", "/api/labs/lab1/captures/"+c.ID+"/stop", nil, 200)

	sawEnd := false
	for !sawEnd {
		_, data, err := ws.Read(ctx)
		if err != nil {
			t.Fatalf("end mesajı gelmeden kapandı: %v", err)
		}
		var m struct{ Event, Reason string }
		if json.Unmarshal(data, &m) == nil && m.Event == "end" {
			sawEnd = true
		}
	}
	if err := ws.Close(websocket.StatusNormalClosure, ""); err != nil {
		t.Fatalf("istemci kapanışı: %v", err)
	}
	time.Sleep(200 * time.Millisecond)
	mu.Lock()
	n := countServerCloseFrames(raw.Bytes())
	mu.Unlock()
	if n != 1 {
		t.Errorf("sunucu %d kapanış çerçevesi gönderdi, 1 olmalı", n)
	}
}
