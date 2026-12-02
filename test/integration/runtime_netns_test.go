//go:build integration

package integration

import (
	"bytes"
	"context"
	"io"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/model"
	"github.com/stewieko-lgtm/netlab/internal/netplumb"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
	"github.com/stewieko-lgtm/netlab/internal/runtime/netnsrt"
	"github.com/vishvananda/netns"
)

func TestNetnsRuntime(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("root gerekli")
	}
	needPing(t)
	ctx := context.Background()
	r, err := netnsrt.New()
	if err != nil {
		t.Skip(err)
	}
	const lab = "rtitest1"
	n := netplumb.NewNamer(lab)
	t.Cleanup(func() {
		hs, _ := r.List(ctx, lab)
		for _, h := range hs {
			_ = r.Remove(ctx, h)
		}
		_ = netplumb.Teardown(n.Prefix())
	})

	var hs []rt.Handle
	var nss []netns.NsHandle
	for _, id := range []string{"pc1", "pc2"} {
		h, err := r.Create(ctx, rt.NodeSpec{LabID: lab, NodeID: id, Kind: model.KindPC})
		if err != nil {
			t.Fatalf("Create %s: %v", id, err)
		}
		if err := r.Start(ctx, h); err != nil {
			t.Fatal(err)
		}
		p, err := r.NetnsPath(ctx, h)
		if err != nil {
			t.Fatal(err)
		}
		ns, err := netns.GetFromPath(p)
		if err != nil {
			t.Fatal(err)
		}
		defer ns.Close()
		hs = append(hs, h)
		nss = append(nss, ns)
	}
	if _, err := r.Create(ctx, rt.NodeSpec{LabID: lab, NodeID: "pc1", Kind: model.KindPC}); err == nil {
		t.Error("çift Create hata vermeli")
	}
	if _, err := r.Create(ctx, rt.NodeSpec{LabID: lab, NodeID: "sw", Kind: model.KindSwitch}); err == nil {
		t.Error("switch Create hata vermeli")
	}
	if got, _ := r.List(ctx, lab); len(got) != 2 {
		t.Fatalf("List: %+v", got)
	}

	if err := netplumb.CreateVethPair(nss[0], "eth0", nss[1], "eth0", n.Temp("a"), n.Temp("b")); err != nil {
		t.Fatal(err)
	}
	if err := netplumb.SetAddr(nss[0], "eth0", "10.90.0.1/24"); err != nil {
		t.Fatal(err)
	}
	if err := netplumb.SetAddr(nss[1], "eth0", "10.90.0.2/24"); err != nil {
		t.Fatal(err)
	}
	out, errOut, code, err := r.Exec(ctx, hs[0], []string{"ping", "-c1", "-W3", "10.90.0.2"})
	if err != nil || code != 0 {
		t.Fatalf("ping: exit=%d err=%v out=%s err=%s", code, err, out, errOut)
	}
	// Sıfırdan farklı çıkış hata değil, kod olarak dönmeli.
	if _, _, code, err := r.Exec(ctx, hs[0], []string{"sh", "-c", "exit 7"}); err != nil || code != 7 {
		t.Errorf("exit 7: %d %v", code, err)
	}
	if out, _, _, _ := r.Exec(ctx, hs[0], []string{"ip", "-o", "link", "show", "lo"}); !bytes.Contains(out, []byte("UP")) {
		t.Errorf("lo up değil: %s", out)
	}

	p, err := r.AttachPTY(ctx, hs[0], nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Resize(120, 40); err != nil {
		t.Errorf("Resize: %v", err)
	}
	if _, err := p.Write([]byte("echo mer''haba\n")); err != nil {
		t.Fatal(err)
	}
	seen := make(chan bool, 1)
	go func() {
		var acc bytes.Buffer
		buf := make([]byte, 256)
		for {
			k, err := p.Read(buf)
			acc.Write(buf[:k])
			// Komutun yankısı "mer''haba"dır; çıktı ise ayrı satırda "merhaba".
			if strings.Contains(strings.ReplaceAll(acc.String(), "mer''haba", ""), "merhaba") {
				seen <- true
				return
			}
			if err != nil {
				seen <- false
				return
			}
		}
	}()
	select {
	case ok := <-seen:
		if !ok {
			t.Error("PTY çıktısında merhaba yok")
		}
	case <-time.After(5 * time.Second):
		t.Error("PTY zaman aşımı")
	}
	if err := p.Close(); err != nil {
		t.Logf("PTY Close: %v", err)
	}

	t.Run("exec-timeout-oldurur", func(t *testing.T) {
		execTimeoutKills(t, r, hs[0], "3012", "3013")
	})
	t.Run("pty-close-oldurur", func(t *testing.T) {
		ptyCloseKills(t, r, hs[0], "3021")
	})
	t.Run("pty-kabuk-cikti-oturum-uyeleri-olur", func(t *testing.T) {
		killLeftovers(t, "3041")
		// Kabuk çıkınca çekirdek tty'nin ön plan grubuna SIGHUP yollar; işin
		// oturumda yaşamaya devam etmesi için HUP yok sayılır (nohup benzeri).
		p, err := r.AttachPTY(ctx, hs[0], []string{"sh", "-c", "trap '' HUP; sleep 3041 & exit 0"})
		if err != nil {
			t.Fatal(err)
		}
		go func() { _, _ = io.Copy(io.Discard, p) }()
		deadline := time.Now().Add(3 * time.Second)
		for len(procsWith("3041")) == 0 && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		if len(procsWith("3041")) == 0 {
			t.Fatal("arka plan işi başlamadı")
		}
		time.Sleep(200 * time.Millisecond) // kabuk çıkıp biçilsin
		_ = p.Close()
		waitGone(t, 3*time.Second, "3041")
	})

	for _, h := range hs {
		if err := r.Remove(ctx, h); err != nil {
			t.Fatal(err)
		}
		if err := r.Remove(ctx, h); err != nil {
			t.Fatalf("Remove idempotent olmalı: %v", err)
		}
		if _, err := os.Stat("/run/netns/" + h.ID); !os.IsNotExist(err) {
			t.Errorf("netns kaldı: %s (%v)", h.ID, err)
		}
	}
	if got, _ := r.List(ctx, lab); len(got) != 0 {
		t.Errorf("List boş olmalı: %+v", got)
	}
	if left := nlLinks(t); len(left) != 0 {
		t.Errorf("host'ta artık link: %v", left)
	}
}

// procsWith host'ta cmdline'ı "sleep <tag>" içeren canlı (zombi olmayan) süreçleri döner.
func procsWith(tag string) []string {
	ents, _ := os.ReadDir("/proc")
	var out []string
	for _, e := range ents {
		b, err := os.ReadFile("/proc/" + e.Name() + "/cmdline")
		if err != nil || len(b) == 0 {
			continue
		}
		c := strings.TrimSpace(strings.ReplaceAll(string(b), "\x00", " "))
		if c == "sleep "+tag {
			out = append(out, e.Name()+": "+c)
		}
	}
	return out
}

// killLeftovers test sonunda (FAIL dahil) etiketli artık süreçleri öldürür.
func killLeftovers(t *testing.T, tags ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, tag := range tags {
			for _, l := range procsWith(tag) {
				pid, _ := strconv.Atoi(strings.SplitN(l, ":", 2)[0])
				if pid > 1 {
					_ = syscall.Kill(pid, syscall.SIGKILL)
				}
			}
		}
	})
}

// waitGone etiketli süreçler d içinde kaybolmazsa test hatası verir.
func waitGone(t *testing.T, d time.Duration, tags ...string) {
	t.Helper()
	deadline := time.Now().Add(d)
	for {
		var left []string
		for _, tag := range tags {
			left = append(left, procsWith(tag)...)
		}
		if len(left) == 0 {
			return
		}
		if time.Now().After(deadline) {
			for _, l := range left {
				st, _ := os.ReadFile("/proc/" + strings.SplitN(l, ":", 2)[0] + "/stat")
				t.Logf("stat: %s", st)
			}
			t.Fatalf("süreçler hâlâ yaşıyor: %v", left)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// execTimeoutKills: arka plan torunu olan komut bağlam süresi dolunca 3 sn
// içinde dönmeli ve tüm süreçler ölmeli.
func execTimeoutKills(t *testing.T, r rt.Runtime, h rt.Handle, bg, fg string) {
	t.Helper()
	killLeftovers(t, bg, fg)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	start := time.Now()
	_, _, code, err := r.Exec(ctx, h, []string{"sh", "-c", "sleep " + bg + " & sleep " + fg})
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("Exec %v sonra döndü (<=3s olmalı)", d)
	}
	if err == nil || code != -1 {
		t.Errorf("zaman aşımında hata ve -1 beklenirdi: %d %v", code, err)
	}
	waitGone(t, 3*time.Second, bg, fg)
}

// ptyCloseKills: PTY'de arka plan işi başlatılır; Close sonrası iş de ölmeli.
func ptyCloseKills(t *testing.T, r rt.Runtime, h rt.Handle, bg string) {
	t.Helper()
	killLeftovers(t, bg)
	p, err := r.AttachPTY(context.Background(), h, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Write([]byte("sleep " + bg + " &\necho ha''zir\n")); err != nil {
		t.Fatal(err)
	}
	ready := make(chan bool, 1)
	go func() {
		var acc bytes.Buffer
		buf := make([]byte, 256)
		for {
			k, err := p.Read(buf)
			acc.Write(buf[:k])
			if strings.Contains(strings.ReplaceAll(acc.String(), "ha''zir", ""), "hazir") {
				ready <- true
				// Close'a kadar okumaya devam et (tampon dolmasın).
				_, _ = io.Copy(io.Discard, p)
				return
			}
			if err != nil {
				ready <- false
				return
			}
		}
	}()
	select {
	case ok := <-ready:
		if !ok {
			t.Fatal("PTY hazır çıktısı alınamadı")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("PTY zaman aşımı")
	}
	if len(procsWith(bg)) == 0 {
		t.Fatal("arka plan işi başlamadı")
	}
	if err := p.Close(); err != nil {
		t.Logf("PTY Close: %v", err)
	}
	waitGone(t, 3*time.Second, bg)
}
