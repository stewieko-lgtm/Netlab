package trace

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// fakeSrc elle beslenen sahte çerçeve kaynağıdır.
type fakeSrc struct {
	in   chan []byte
	quit chan struct{}
	once sync.Once
}

func newFakeSrc() *fakeSrc { return &fakeSrc{in: make(chan []byte, 1024), quit: make(chan struct{})} }

func (f *fakeSrc) Run(h func([]byte, time.Time)) error {
	for {
		select {
		case fr := <-f.in:
			h(fr, time.Now())
		case <-f.quit:
			return nil
		}
	}
}
func (f *fakeSrc) Close() error { f.once.Do(func() { close(f.quit) }); return nil }

type fakeEnv struct {
	mu   sync.Mutex
	srcs []*fakeSrc
}

func (e *fakeEnv) open(ns, ifname string) (PacketSource, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := newFakeSrc()
	e.srcs = append(e.srcs, s)
	return s, nil
}
func (e *fakeEnv) last() *fakeSrc {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.srcs[len(e.srcs)-1]
}

func newTestCM(t *testing.T, mod func(*CaptureOptions)) (*CaptureManager, *fakeEnv) {
	t.Helper()
	env := &fakeEnv{}
	o := CaptureOptions{Dir: t.TempDir(), Open: env.open,
		Resolve: func(lab, link, end string) (string, string, error) {
			if link == "nolink" {
				return "", "", errors.New("link yok")
			}
			return "/ns", "eth0", nil
		}}
	if mod != nil {
		mod(&o)
	}
	cm := NewCaptureManager(o)
	t.Cleanup(cm.Close)
	return cm, env
}

func frame(n int) []byte {
	f := make([]byte, n)
	f[12], f[13] = 0x08, 0x00
	return f
}

func capWait(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for i := 0; i < 400; i++ {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("zaman aşımı: %s", what)
}

func TestCaptureWritesPcapAndStops(t *testing.T) {
	cm, env := newTestCM(t, nil)
	c, err := cm.Start("lab1", "l1", "", 0, 0)
	if err != nil || c.Status != CaptureRunning || c.LinkID != "l1" {
		t.Fatalf("Start: %+v %v", c, err)
	}
	env.last().in <- frame(60)
	env.last().in <- frame(100)
	capWait(t, "2 paket", func() bool { x, _ := cm.Get("lab1", c.ID); return x.Packets == 2 })

	// running iken de okunabilir
	rc, size, err := cm.OpenPcap("lab1", c.ID)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(rc)
	rc.Close()
	if want := int64(24 + 16 + 60 + 16 + 100); size != want || int64(len(data)) != want {
		t.Fatalf("boyut %d/%d, beklenen %d", size, len(data), want)
	}
	if binary.LittleEndian.Uint32(data[:4]) != PcapMagicNano {
		t.Fatal("magic yanlış")
	}

	got, err := cm.Stop("lab1", c.ID)
	if err != nil || got.Status != CaptureStopped || got.Reason != ReasonUser || got.EndedAt == nil || got.Bytes != size {
		t.Fatalf("Stop: %+v %v", got, err)
	}
	if fi, _ := os.Stat(filepath.Join(cm.o.Dir, "lab1", c.ID+".pcap")); fi == nil || fi.Size() != size {
		t.Fatalf("dosya boyutu: %v", fi)
	}
	if n := len(cm.List("lab1")); n != 1 {
		t.Fatalf("List: %d", n)
	}
	if err := cm.Delete("lab1", c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(cm.o.Dir, "lab1", c.ID+".pcap")); !os.IsNotExist(err) {
		t.Fatal("dosya silinmedi")
	}
	if cm.used.Load() != 0 {
		t.Fatalf("used=%d", cm.used.Load())
	}
	if _, err := cm.Stop("lab1", c.ID); !errors.Is(err, ErrCaptureNotFound) {
		t.Fatalf("beklenen ErrCaptureNotFound: %v", err)
	}
}

func TestCaptureMaxBytes(t *testing.T) {
	cm, env := newTestCM(t, nil)
	c, _ := cm.Start("lab1", "l1", "a", 24+16+50+10, 0) // yalnızca bir 50 baytlık kayda yer var
	env.last().in <- frame(50)
	env.last().in <- frame(50)
	capWait(t, "durma", func() bool { x, _ := cm.Get("lab1", c.ID); return x.Status == CaptureStopped })
	x, _ := cm.Get("lab1", c.ID)
	if x.Reason != ReasonMaxBytes || x.Packets != 1 {
		t.Fatalf("%+v", x)
	}
}

func TestCaptureMaxSeconds(t *testing.T) {
	cm, _ := newTestCM(t, func(o *CaptureOptions) {}) // 1 sn'lik süre için iç alan
	cm.o.MaxSeconds = 1
	c, _ := cm.Start("lab1", "l1", "", 0, 1)
	capWait(t, "süre dolumu", func() bool { x, _ := cm.Get("lab1", c.ID); return x.Status == CaptureStopped })
	if x, _ := cm.Get("lab1", c.ID); x.Reason != ReasonMaxSeconds {
		t.Fatalf("%+v", x)
	}
}

func TestCaptureClampLimits(t *testing.T) {
	cm, _ := newTestCM(t, nil)
	b, s := cm.clampLimits(5<<30, 99999)
	if b != MaxCaptureBytes || s != MaxCaptureSeconds {
		t.Fatalf("%d %d", b, s)
	}
	b, s = cm.clampLimits(0, 0)
	if b != MaxCaptureBytes || s != MaxCaptureSeconds {
		t.Fatalf("varsayılan: %d %d", b, s)
	}
	if b, s = cm.clampLimits(1000, 5); b != 1000 || s != 5 {
		t.Fatalf("%d %d", b, s)
	}
}

func TestCaptureConcurrentLimit(t *testing.T) {
	cm, _ := newTestCM(t, nil)
	var ids []string
	for i := 0; i < MaxCaptureSessions; i++ {
		c, err := cm.Start("lab1", "l1", "", 0, 0)
		if err != nil {
			t.Fatalf("%d: %v", i, err)
		}
		ids = append(ids, c.ID)
	}
	if _, err := cm.Start("lab1", "l1", "", 0, 0); !errors.Is(err, ErrTooManySessions) {
		t.Fatalf("beklenen ErrTooManySessions: %v", err)
	}
	err := cm.Stream(context.Background(), "lab1", "l1", "", 1, io.Discard, nil)
	if !errors.Is(err, ErrTooManySessions) {
		t.Fatalf("stream sınıra sayılmalı: %v", err)
	}
	if _, err := cm.Stop("lab1", ids[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := cm.Start("lab1", "l1", "", 0, 0); err != nil {
		t.Fatalf("yuva boşalınca başlamalı: %v", err)
	}
}

func TestCaptureQuota(t *testing.T) {
	cm, env := newTestCM(t, func(o *CaptureOptions) { o.Quota = 24 + 16 + 100 })
	c, err := cm.Start("lab1", "l1", "", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	env.last().in <- frame(100)
	env.last().in <- frame(100) // kotayı aşar
	capWait(t, "kota durması", func() bool { x, _ := cm.Get("lab1", c.ID); return x.Status == CaptureStopped })
	if x, _ := cm.Get("lab1", c.ID); x.Packets != 1 || x.Reason != ReasonMaxBytes {
		t.Fatalf("%+v", x)
	}
	if _, err := cm.Start("lab1", "l1", "", 0, 0); !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("beklenen ErrQuotaExceeded: %v", err)
	}
	// silince kota açılır; en eskiler otomatik silinmez
	if err := cm.Delete("lab1", c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := cm.Start("lab1", "l1", "", 0, 0); err != nil {
		t.Fatal(err)
	}
}

func TestCaptureResolveError(t *testing.T) {
	cm, _ := newTestCM(t, nil)
	if _, err := cm.Start("lab1", "nolink", "", 0, 0); err == nil {
		t.Fatal("hata bekleniyordu")
	}
	if len(cm.List("lab1")) != 0 || cm.active != 0 {
		t.Fatal("artık oturum")
	}
}

func TestCaptureStopLabAndDeleteLab(t *testing.T) {
	cm, _ := newTestCM(t, nil)
	a, _ := cm.Start("lab1", "l1", "", 0, 0)
	b, _ := cm.Start("lab2", "l1", "", 0, 0)
	cm.StopLab("lab1", ReasonLabStopped)
	if x, _ := cm.Get("lab1", a.ID); x.Status != CaptureStopped || x.Reason != ReasonLabStopped {
		t.Fatalf("%+v", x)
	}
	if x, _ := cm.Get("lab2", b.ID); x.Status != CaptureRunning {
		t.Fatalf("diğer lab etkilenmemeli: %+v", x)
	}
	cm.DeleteLab("lab1")
	if len(cm.List("lab1")) != 0 {
		t.Fatal("lab1 yakalamaları silinmeli")
	}
	if _, err := os.Stat(filepath.Join(cm.o.Dir, "lab1")); !os.IsNotExist(err) {
		t.Fatal("lab1 dizini kalmış")
	}
}

func TestCaptureSourceFailureIsError(t *testing.T) {
	cm, env := newTestCM(t, func(o *CaptureOptions) { o.ErrGrace = 20 * time.Millisecond })
	c, _ := cm.Start("lab1", "l1", "", 0, 0)
	env.last().Close() // kaynak kendiliğinden kapandı
	capWait(t, "durma", func() bool { x, _ := cm.Get("lab1", c.ID); return x.Status == CaptureStopped })
	if x, _ := cm.Get("lab1", c.ID); x.Reason != ReasonError {
		t.Fatalf("%+v", x)
	}
}

func TestCaptureSubscribeRateLimit(t *testing.T) {
	cm, env := newTestCM(t, nil)
	c, _ := cm.Start("lab1", "l1", "", 0, 0)
	ch, cancel, err := cm.Subscribe("lab1", c.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	for i := 0; i < 200; i++ {
		env.last().in <- frame(60)
	}
	capWait(t, "200 paket", func() bool { x, _ := cm.Get("lab1", c.ID); return x.Packets == 200 })
	if len(ch) < 1 || len(ch) > SummaryPerSecond+1 { // 1 sn penceresi sınırı aşılabilir (yalnız çok yavaş makinede)
		t.Fatalf("özet sayısı %d, ≤ %d bekleniyordu", len(ch), SummaryPerSecond)
	}
	if cm.SummaryDropped() < 100 {
		t.Fatalf("düşen sayaç: %d", cm.SummaryDropped())
	}
	cm.Stop("lab1", c.ID)
	for range ch { // kanal kapanmalı
	}
}

func TestStreamWritesPcapAndStopsOnCancel(t *testing.T) {
	cm, env := newTestCM(t, nil)
	var buf lockedBuf
	started := false
	ctx, cancel := contextWithCancel(t)
	done := make(chan error, 1)
	go func() {
		done <- cm.Stream(ctx, "lab1", "l1", "b", 10, &buf, func() { started = true })
	}()
	capWait(t, "kaynak", func() bool { env.mu.Lock(); defer env.mu.Unlock(); return len(env.srcs) == 1 })
	env.last().in <- frame(64)
	capWait(t, "veri", func() bool { return buf.Len() == 24+16+64 })
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !started {
		t.Fatal("onStart çağrılmadı")
	}
	if cm.active != 0 {
		t.Fatalf("yuva sızdı: %d", cm.active)
	}
	if entries, _ := os.ReadDir(cm.o.Dir); len(entries) != 0 {
		t.Fatal("stream diske yazmamalı")
	}
}

func TestLoadExisting(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "lab1"), 0o750)
	os.WriteFile(filepath.Join(dir, "lab1", "cabc.pcap"), make([]byte, 100), 0o640)
	cm := NewCaptureManager(CaptureOptions{Dir: dir})
	c, ok := cm.Get("lab1", "cabc")
	if !ok || c.Status != CaptureStopped || c.Bytes != 100 || cm.used.Load() != 100 {
		t.Fatalf("%+v %v %d", c, ok, cm.used.Load())
	}
}

func TestSummarizeICMPAndARP(t *testing.T) {
	ip := []byte{
		0xaa, 0xaa, 0xaa, 0xaa, 0xaa, 0xaa, 0xbb, 0xbb, 0xbb, 0xbb, 0xbb, 0xbb, 0x08, 0x00,
		0x45, 0, 0, 28, 0, 0, 0, 0, 64, 1, 0, 0, 10, 0, 0, 1, 10, 0, 0, 2,
		8, 0, 0, 0, 0, 7, 0, 3,
	}
	s := Summarize(ip, time.Unix(1, 0))
	if s.Src != "10.0.0.1" || s.Dst != "10.0.0.2" || s.Proto != "icmp" || s.Len != len(ip) || !bytes.Contains([]byte(s.Info), []byte("echo-request")) {
		t.Fatalf("%+v", s)
	}
	arp := make([]byte, 14+28)
	arp[12], arp[13] = 0x08, 0x06
	arp[14+7] = 1
	copy(arp[14+14:], []byte{10, 0, 0, 1})
	copy(arp[14+24:], []byte{10, 0, 0, 9})
	if s := Summarize(arp, time.Unix(1, 0)); s.Proto != "arp" || s.Info != "who has 10.0.0.9? tell 10.0.0.1" {
		t.Fatalf("%+v", s)
	}
}

type lockedBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}
func (l *lockedBuf) Len() int { l.mu.Lock(); defer l.mu.Unlock(); return l.b.Len() }

func contextWithCancel(t *testing.T) (ctx context.Context, cancel context.CancelFunc) {
	ctx, cancel = context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return
}

func TestCaptureSourceFailureThenLabStopped(t *testing.T) {
	cm, env := newTestCM(t, func(o *CaptureOptions) { o.ErrGrace = 2 * time.Second })
	c, _ := cm.Start("lab1", "l1", "", 0, 0)
	env.last().Close() // arayüz yok oldu
	time.Sleep(20 * time.Millisecond)
	cm.StopLab("lab1", ReasonLabStopped) // durma olayı biraz sonra gelir
	if x, _ := cm.Get("lab1", c.ID); x.Status != CaptureStopped || x.Reason != ReasonLabStopped {
		t.Fatalf("%+v", x)
	}
}

func TestLoadedSessionsLifecycleNoPanic(t *testing.T) {
	dir := t.TempDir()
	for _, l := range []string{"lab1", "lab2"} {
		os.MkdirAll(filepath.Join(dir, l), 0o750)
		for _, id := range []string{"ca", "cb"} {
			os.WriteFile(filepath.Join(dir, l, id+".pcap"), make([]byte, 10), 0o640)
		}
	}
	cm := NewCaptureManager(CaptureOptions{Dir: dir})
	c, err := cm.Stop("lab1", "ca")
	if err != nil || c.Status != CaptureStopped {
		t.Fatalf("stop: %+v %v", c, err)
	}
	if err := cm.Delete("lab1", "ca"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "lab1", "ca.pcap")); !os.IsNotExist(err) {
		t.Fatalf("dosya silinmedi: %v", err)
	}
	cm.StopLab("lab1", ReasonLabStopped)
	cm.DeleteLab("lab1")
	if _, err := os.Stat(filepath.Join(dir, "lab1")); !os.IsNotExist(err) {
		t.Fatalf("lab dizini silinmedi: %v", err)
	}
	cm.Close()
	if _, err := os.Stat(filepath.Join(dir, "lab2", "ca.pcap")); err != nil {
		t.Fatalf("Close dosyaları korumalı: %v", err)
	}
}
