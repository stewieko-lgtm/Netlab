//go:build integration

package integration

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/model"
	"github.com/stewieko-lgtm/netlab/internal/netplumb"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

var rttRe = regexp.MustCompile(`time=([0-9.]+) ms`)

func parseRTT(out string) (float64, error) {
	m := rttRe.FindStringSubmatch(out)
	if m == nil {
		return 0, fmt.Errorf("RTT bulunamadı: %s", out)
	}
	return strconv.ParseFloat(m[1], 64)
}

// labRTT düğümden dst'ye 3 ICMP yollar; en küçük RTT'yi (ms) döner.
func labRTT(t *testing.T, r rt.Runtime, h rt.Handle, dst string) float64 {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, errb, code, err := r.Exec(ctx, h, []string{"ping", "-c", "3", "-i", "0.3", "-W", "3", dst})
	if err != nil || code != 0 {
		t.Fatalf("ping %s: %v kod=%d %s%s", dst, err, code, out, errb)
	}
	best := -1.0
	for _, m := range rttRe.FindAllStringSubmatch(string(out), -1) {
		v, _ := strconv.ParseFloat(m[1], 64)
		if best < 0 || v < best {
			best = v
		}
	}
	if best < 0 {
		t.Fatalf("RTT bulunamadı: %s", out)
	}
	return best
}

// needNetem çekirdekte sch_netem yoksa testi atlar (bazı minimal çekirdeklerde yoktur).
func needNetem(t *testing.T) {
	t.Helper()
	ns := newNS(t, "nlimp-probe")
	if err := netplumb.CreateVethPair(ns, "pa", ns, "pb", "nlimpp1", "nlimpp2"); err != nil {
		t.Skipf("veth kurulamadı: %v", err)
	}
	if err := netplumb.SetImpairment(ns, "pa", model.Impairment{DelayMs: 1}); err != nil {
		t.Skipf("çekirdekte netem yok: %v", err)
	}
}

func TestLinkImpairRTT(t *testing.T) {
	needNetem(t)
	m, r := newLabManager(t, nil)
	topo := &model.Topology{ID: "labit-imp",
		Name: "imp",
		Nodes: []model.Node{
			labNode("pc1", model.KindPC, nil, labIf("eth0", "10.7.1.10/24")),
			labNode("pc2", model.KindPC, nil, labIf("eth0", "10.7.1.20/24")),
		},
		Links: []model.Link{labLink("l1", "pc1", "eth0", "pc2", "eth0")},
	}
	deployCleanup(t, m, topo)
	pc1 := labHandle(t, m, topo.ID, "pc1")
	ctx := context.Background()

	if v := labRTT(t, r, pc1, "10.7.1.20"); v > 20 {
		t.Fatalf("başlangıç RTT = %.1f ms", v)
	}
	ap, w, err := m.SetLinkImpairLive(ctx, topo.ID, "l1", &model.Impairment{DelayMs: 50})
	if err != nil || !ap || len(w) != 0 {
		t.Fatalf("SetLinkImpairLive: applied=%v warn=%v err=%v", ap, w, err)
	}
	if v := labRTT(t, r, pc1, "10.7.1.20"); v < 95 || v > 200 {
		t.Fatalf("delay 50ms sonrası RTT = %.1f ms, ~100 bekleniyordu", v)
	}
	// idempotent yeniden uygulama
	if _, _, err := m.SetLinkImpairLive(ctx, topo.ID, "l1", &model.Impairment{DelayMs: 50}); err != nil {
		t.Fatal(err)
	}
	// sıfırlama: yoksa hata vermez, RTT düşer
	if _, w, err := m.SetLinkImpairLive(ctx, topo.ID, "l1", nil); err != nil || len(w) != 0 {
		t.Fatalf("kaldırma: %v %v", w, err)
	}
	if _, w, err := m.SetLinkImpairLive(ctx, topo.ID, "l1", nil); err != nil || len(w) != 0 {
		t.Fatalf("ikinci kaldırma: %v %v", w, err)
	}
	if v := labRTT(t, r, pc1, "10.7.1.20"); v > 20 {
		t.Fatalf("kaldırma sonrası RTT = %.1f ms", v)
	}
}

func TestLinkImpairAtDeploy(t *testing.T) {
	needNetem(t)
	m, r := newLabManager(t, nil)
	topo := &model.Topology{ID: "labit-imp2",
		Name: "imp2",
		Nodes: []model.Node{
			labNode("pc1", model.KindPC, nil, labIf("eth0", "10.7.2.10/24")),
			labNode("sw1", model.KindSwitch, nil, labIf("p1", ""), labIf("p2", "")),
			labNode("pc2", model.KindPC, nil, labIf("eth0", "10.7.2.20/24")),
		},
		Links: []model.Link{
			{ID: "l1", A: model.Endpoint{NodeID: "pc1", Interface: "eth0"}, B: model.Endpoint{NodeID: "sw1", Interface: "p1"},
				Impair: &model.Impairment{DelayMs: 40}},
			labLink("l2", "pc2", "eth0", "sw1", "p2"),
		},
	}
	deployCleanup(t, m, topo)
	st, _ := m.State(topo.ID)
	if len(st.Warnings) != 0 {
		t.Fatalf("uyarılar: %v", st.Warnings)
	}
	// l1 iki ucu da 40 ms: gidiş-dönüş 2x40 = 80 ms
	if v := labRTT(t, r, labHandle(t, m, topo.ID, "pc1"), "10.7.2.20"); v < 75 {
		t.Fatalf("deploy'da impair RTT = %.1f ms, >= ~80 bekleniyordu", v)
	}
}

// Kök netem qdisc, mirror'ın ingress mirred filtreleriyle çakışmamalı (VM tap yolu).
func TestLinkImpairWithMirror(t *testing.T) {
	needNetem(t)
	nsA, nsV, nsB := newNS(t, "nlimp-a"), newNS(t, "nlimp-v"), newNS(t, "nlimp-b")
	if err := netplumb.CreateVethPair(nsA, "eth0", nsV, "ethx", "nlimph1", "nlimph2"); err != nil {
		t.Fatal(err)
	}
	if err := netplumb.CreateVethPair(nsV, "tapy", nsB, "eth0", "nlimph3", "nlimph4"); err != nil {
		t.Fatal(err)
	}
	if err := netplumb.SetAddr(nsA, "eth0", "10.98.0.1/24"); err != nil {
		t.Fatal(err)
	}
	if err := netplumb.SetAddr(nsB, "eth0", "10.98.0.2/24"); err != nil {
		t.Fatal(err)
	}
	if err := netplumb.MirrorPair("/run/netns/nlimp-v", "ethx", "tapy"); err != nil {
		t.Fatal(err)
	}
	needPing(t)
	if err := ping(t, nsA, "10.98.0.2"); err != nil {
		t.Fatalf("mirror ping: %v", err)
	}
	imp := model.Impairment{DelayMs: 50}
	for _, n := range []string{"ethx", "tapy"} {
		if err := netplumb.SetImpairment(nsV, n, imp); err != nil {
			t.Fatal(err)
		}
	}
	out, err := runInNS(nsA, "ping", "-c", "3", "-i", "0.3", "-W", "3", "10.98.0.2")
	if err != nil {
		t.Fatalf("impair+mirror ping: %v %s", err, out)
	}
	// A->B tapy egress (50) + B->A ethx egress (50) = ~100 ms
	best := 1e9
	for _, m := range rttRe.FindAllStringSubmatch(string(out), -1) {
		v, _ := strconv.ParseFloat(m[1], 64)
		if v < best {
			best = v
		}
	}
	if best < 95 {
		t.Fatalf("mirror üstünde impair RTT = %.1f ms (~100 bekleniyordu): %s", best, out)
	}
	// ingress qdisc (mirred) hâlâ duruyor mu
	tcOut, err := runInNS(nsV, "tc", "qdisc", "show", "dev", "ethx")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`ingress`).Match(tcOut) || !regexp.MustCompile(`netem`).Match(tcOut) {
		t.Fatalf("ethx qdisc: %s", tcOut)
	}
	for _, n := range []string{"ethx", "tapy"} {
		if err := netplumb.SetImpairment(nsV, n, model.Impairment{}); err != nil {
			t.Fatal(err)
		}
	}
	if err := ping(t, nsA, "10.98.0.2"); err != nil {
		t.Fatalf("kaldırma sonrası ping: %v", err)
	}
}

// Sıfır impair, qdisc yokken de hata vermemeli (netem çekirdek desteği gerekmez).
func TestLinkImpairZeroNoQdisc(t *testing.T) {
	ns := newNS(t, "nlimp-zero")
	if err := netplumb.CreateVethPair(ns, "pa", ns, "pb", "nlimpz1", "nlimpz2"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := netplumb.SetImpairment(ns, "pa", model.Impairment{}); err != nil {
			t.Fatalf("sıfır impair #%d: %v", i, err)
		}
	}
	if err := netplumb.SetImpairment(ns, "yok0", model.Impairment{}); err == nil {
		t.Error("olmayan arayüz için hata beklenirdi")
	}
}
