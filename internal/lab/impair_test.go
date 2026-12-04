package lab

import (
	"context"
	"sync"
	"testing"

	"github.com/stewieko-lgtm/netlab/internal/model"
)

func TestDeployAppliesImpairBothEnds(t *testing.T) {
	m, _, p := newMgr("eth0")
	topo := pcRouterPC("lab1")
	topo.Links[0].Impair = &model.Impairment{DelayMs: 10, LossPct: 1.5}
	if err := m.Deploy(context.Background(), topo); err != nil {
		t.Fatal(err)
	}
	c := p.CallsTo("SetImpairment")
	if len(c) != 2 {
		t.Fatalf("SetImpairment çağrıları = %+v", c)
	}
	for _, x := range c {
		if x.Args[1] != "eth0" || x.Args[2] != "delay=10" || x.Args[4] != "loss=1.5" {
			t.Errorf("çağrı: %+v", x)
		}
	}
	if c[0].Args[0] == c[1].Args[0] {
		t.Errorf("iki uç aynı ns'te: %+v", c)
	}
}

func TestDeployImpairFailureIsWarning(t *testing.T) {
	m, _, p := newMgr("eth0")
	p.SetFail("SetImpairment", errBoom)
	topo := pcRouterPC("lab1")
	topo.Links[1].Impair = &model.Impairment{RateMbit: 5}
	if err := m.Deploy(context.Background(), topo); err != nil {
		t.Fatalf("deploy bozulmamalı: %v", err)
	}
	st, _ := m.State("lab1")
	if st.Status != StatusRunning || len(st.Warnings) != 2 {
		t.Errorf("durum: %s uyarılar: %v", st.Status, st.Warnings)
	}
}

func TestSetLinkImpairLive(t *testing.T) {
	m, _, p := newMgr("eth0")
	ctx := context.Background()
	// lab çalışmıyor
	if ap, _, err := m.SetLinkImpairLive(ctx, "lab1", "l1", &model.Impairment{DelayMs: 5}); err != nil || ap {
		t.Fatalf("çalışmayan lab: applied=%v err=%v", ap, err)
	}
	if err := m.Deploy(ctx, pcRouterPC("lab1")); err != nil {
		t.Fatal(err)
	}
	if n := len(p.CallsTo("SetImpairment")); n != 0 {
		t.Fatalf("deploy'da impair çağrısı = %d", n)
	}
	ap, w, err := m.SetLinkImpairLive(ctx, "lab1", "l1", &model.Impairment{DelayMs: 30, JitterMs: 3})
	if err != nil || !ap || len(w) != 0 {
		t.Fatalf("applied=%v warn=%v err=%v", ap, w, err)
	}
	if c := p.CallsTo("SetImpairment"); len(c) != 2 || c[0].Args[2] != "delay=30" {
		t.Errorf("çağrılar: %+v", c)
	}
	m.mu.Lock()
	got := m.labs["lab1"].topo.Links[0].Impair
	m.mu.Unlock()
	if got == nil || got.DelayMs != 30 {
		t.Errorf("entry.topo güncellenmedi: %+v", got)
	}
	// kaldırma: sıfır impair gönderilir
	if ap, _, err := m.SetLinkImpairLive(ctx, "lab1", "l1", nil); err != nil || !ap {
		t.Fatal(ap, err)
	}
	c := p.CallsTo("SetImpairment")
	if len(c) != 4 || c[3].Args[2] != "delay=0" {
		t.Errorf("kaldırma çağrıları: %+v", c)
	}
	if _, _, err := m.SetLinkImpairLive(ctx, "lab1", "yok", &model.Impairment{}); err == nil {
		t.Error("olmayan link için hata beklenirdi")
	}
	if _, _, err := m.SetLinkImpairLive(ctx, "lab1", "l1", &model.Impairment{LossPct: 200}); err == nil {
		t.Error("geçersiz değer için hata beklenirdi")
	}
}

// Canlı impair güncellemesi ile eşzamanlı NodeAction restart'ı -race altında
// veri yarışı üretmemeli; çağıranın topolojisi de değişmemeli.
func TestSetLinkImpairLiveConcurrentWithNodeAction(t *testing.T) {
	m, _, _ := newMgr("eth0")
	ctx := context.Background()
	topo := pcRouterPC("race1")
	if err := m.Deploy(ctx, topo); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			var imp *model.Impairment
			if i%3 != 0 {
				imp = &model.Impairment{DelayMs: i%50 + 1}
			}
			if _, _, err := m.SetLinkImpairLive(ctx, "race1", "l1", imp); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			if _, _, err := m.NodeAction(ctx, "race1", ActionRestart, []string{"pc1", "r1"}); err != nil {
				t.Error(err)
				return
			}
			m.waitNodeOps("race1")
		}
	}()
	wg.Wait()
	m.waitNodeOps("race1")
	if topo.Links[0].Impair != nil {
		t.Errorf("çağıranın topolojisi değiştirildi: %+v", topo.Links[0].Impair)
	}
	if err := m.Destroy(ctx, "race1"); err != nil {
		t.Fatal(err)
	}
}
