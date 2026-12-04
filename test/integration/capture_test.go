//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/model"
	"github.com/stewieko-lgtm/netlab/internal/trace"
)

func TestCapturePingPcap(t *testing.T) {
	m, r := newLabManager(t, nil)
	topo := &model.Topology{ID: "labcap-a", Name: "labcap-a",
		Nodes: []model.Node{
			labNode("pc1", model.KindPC, nil, labIf("eth0", "10.9.1.1/24")),
			labNode("pc2", model.KindPC, nil, labIf("eth0", "10.9.1.2/24")),
		},
		Links: []model.Link{labLink("l1", "pc1", "eth0", "pc2", "eth0")},
	}
	deployCleanup(t, m, topo)
	pc1 := labHandle(t, m, topo.ID, "pc1")

	dir := t.TempDir()
	cm := trace.NewCaptureManager(trace.CaptureOptions{Dir: dir, Resolve: m.LinkEndpoint})
	stopAttach := trace.AttachCaptures(m, cm)
	t.Cleanup(func() { stopAttach(); cm.Close() })

	c, err := cm.Start(topo.ID, "l1", "a", 0, 60)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	sumCh, cancel, err := cm.Subscribe(topo.ID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()

	traceExec(t, r, pc1, "ping", "-c", "3", "-i", "0.2", "-W", "3", "10.9.1.2")

	var sums []trace.Summary
	for drained := false; !drained; {
		select {
		case s := <-sumCh:
			sums = append(sums, s)
		case <-time.After(300 * time.Millisecond):
			drained = true
		}
	}
	got, err := cm.Stop(topo.ID, c.ID)
	if err != nil || got.Status != trace.CaptureStopped || got.Reason != trace.ReasonUser {
		t.Fatalf("Stop: %+v %v", got, err)
	}

	path := filepath.Join(dir, topo.ID, c.ID+".pcap")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if int64(len(data)) != got.Bytes {
		t.Errorf("dosya %d bayt, Bytes=%d", len(data), got.Bytes)
	}
	icmp, req, rep := parsePcapICMP(t, data)
	t.Logf("%d paket, %d ICMP (istek %d, yanıt %d), %d özet", got.Packets, icmp, req, rep, len(sums))
	if req < 3 || rep < 3 {
		t.Errorf("3 echo isteği ve 3 yanıt bekleniyordu: istek=%d yanıt=%d (giden+gelen)", req, rep)
	}
	var sawICMP bool
	for _, s := range sums {
		if s.Proto == "icmp" && strings.Contains(s.Info, "echo-") {
			sawICMP = true
		}
	}
	if !sawICMP {
		t.Errorf("canlı özetlerde ICMP echo yok: %+v", sums)
	}

	if _, err := exec.LookPath("tcpdump"); err != nil {
		t.Log("tcpdump yok; harici doğrulama atlandı")
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "tcpdump", "-nn", "-r", path).CombinedOutput()
		if err != nil {
			t.Fatalf("tcpdump -r: %v\n%s", err, out)
		}
		if !bytes.Contains(out, []byte("ICMP echo request")) || !bytes.Contains(out, []byte("ICMP echo reply")) {
			t.Errorf("tcpdump çıktısında ICMP yok:\n%s", out)
		}
	}

	// lab durunca yeni yakalama kaynağı yok; çalışan oturum lab-stopped ile biter.
	c2, err := cm.Start(topo.ID, "l1", "b", 0, 0)
	if err != nil {
		t.Fatalf("Start b: %v", err)
	}
	if err := m.Destroy(context.Background(), topo.ID); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		x, _ := cm.Get(topo.ID, c2.ID)
		if x.Status == trace.CaptureStopped {
			if x.Reason != trace.ReasonLabStopped {
				t.Errorf("neden %q, beklenen lab-stopped", x.Reason)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("lab yıkılınca yakalama durmadı")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := cm.Start(topo.ID, "l1", "a", 0, 0); err == nil {
		t.Error("durmuş lab'da Start başarısız olmalıydı")
	}
}

// parsePcapICMP nanosaniye pcap'i ayrıştırır, ICMP echo isteği/yanıtı sayar.
func parsePcapICMP(t *testing.T, b []byte) (icmp, req, rep int) {
	t.Helper()
	le := binary.LittleEndian
	if len(b) < 24 || le.Uint32(b) != 0xa1b23c4d || le.Uint32(b[20:]) != 1 || le.Uint32(b[16:]) != 262144 {
		t.Fatalf("pcap başlığı geçersiz: % x", b[:min(24, len(b))])
	}
	for off := 24; off < len(b); {
		if off+16 > len(b) {
			t.Fatalf("kesik kayıt başlığı @%d", off)
		}
		n := int(le.Uint32(b[off+8:]))
		off += 16
		if off+n > len(b) {
			t.Fatalf("kesik kayıt @%d", off)
		}
		f := b[off : off+n]
		off += n
		if len(f) >= 35 && f[12] == 0x08 && f[13] == 0x00 && f[23] == 1 {
			ihl := int(f[14]&0x0f) * 4
			if len(f) > 14+ihl {
				icmp++
				switch f[14+ihl] {
				case 8:
					req++
				case 0:
					rep++
				}
			}
		}
	}
	return
}
