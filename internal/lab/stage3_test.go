package lab

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/stewieko-lgtm/netlab/internal/lab/fakeplumb"
	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
	"github.com/stewieko-lgtm/netlab/internal/runtime/fake"
)

// persistRT fake runtime'a Persister.Release ekler (Release/Remove ayrımı için).
type persistRT struct {
	*fake.Runtime
	mu       sync.Mutex
	released []string
}

func (p *persistRT) releasedList() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.released...)
}

func (p *persistRT) Release(ctx context.Context, h rt.Handle) error {
	p.mu.Lock()
	p.released = append(p.released, h.NodeID)
	p.mu.Unlock()
	return p.Runtime.Remove(ctx, h)
}
func (p *persistRT) ResetNode(context.Context, string, string) error { return nil }
func (p *persistRT) PurgeLab(context.Context, string) error          { return nil }
func (p *persistRT) Persisted(context.Context, string) ([]rt.PersistInfo, error) {
	return nil, nil
}

func TestDestroyUsesRemoveWithoutPersister(t *testing.T) {
	m, r, _ := newMgr("eth0")
	ctx := context.Background()
	if err := m.Deploy(ctx, pcRouterPC("lab1")); err != nil {
		t.Fatal(err)
	}
	if err := m.Destroy(ctx, "lab1"); err != nil {
		t.Fatal(err)
	}
	if n := len(r.CallsTo("Remove")); n != 3 {
		t.Errorf("Remove çağrısı = %d, want 3", n)
	}
}

func TestDestroyAndCleanupUseReleaseWithPersister(t *testing.T) {
	pr := &persistRT{Runtime: fake.New()}
	m := New(pr, fakeplumb.New(), "eth0")
	ctx := context.Background()
	if err := m.Deploy(ctx, pcRouterPC("lab1")); err != nil {
		t.Fatal(err)
	}
	if err := m.Destroy(ctx, "lab1"); err != nil {
		t.Fatal(err)
	}
	if got := pr.releasedList(); len(got) != 3 {
		t.Errorf("Release = %v, want 3 düğüm", got)
	}
	// Cleanup: artakalan düğüm Release ile bırakılır.
	pr.mu.Lock()
	pr.released = nil
	pr.mu.Unlock()
	if _, err := pr.Create(ctx, rt.NodeSpec{LabID: "lab2", NodeID: "pc1", Kind: model.KindPC}); err != nil {
		t.Fatal(err)
	}
	if err := m.Cleanup(ctx); err != nil {
		t.Fatal(err)
	}
	if got := pr.releasedList(); len(got) != 1 {
		t.Errorf("Cleanup Release = %v, want 1", got)
	}
}

func TestDeployStoresTopoAndNamer(t *testing.T) {
	m, _, _ := newMgr("eth0")
	topo := pcRouterPC("lab1")
	if err := m.Deploy(context.Background(), topo); err != nil {
		t.Fatal(err)
	}
	e := m.entry("lab1")
	m.mu.Lock()
	defer m.mu.Unlock()
	if e.topo == nil || e.topo == topo || e.namer == nil {
		t.Errorf("entry topo (derin kopya)/namer saklanmadı: %v %v", e.topo, e.namer)
	}
	if e.topo.ID != topo.ID || len(e.topo.Nodes) != len(topo.Nodes) || len(e.topo.Links) != len(topo.Links) {
		t.Errorf("kopya özgün topolojiye eşit değil")
	}
}

func TestFakePlumberRecordsImpairAndLinkUp(t *testing.T) {
	p := fakeplumb.New()
	if err := p.SetImpairment("/ns", "eth0", model.Impairment{DelayMs: 10, LossPct: 1.5}); err != nil {
		t.Fatal(err)
	}
	if err := p.SetLinkUp("/ns", "eth0", false); err != nil {
		t.Fatal(err)
	}
	if c := p.CallsTo("SetImpairment"); len(c) != 1 || c[0].Args[2] != "delay=10" || c[0].Args[4] != "loss=1.5" {
		t.Errorf("SetImpairment kaydı: %+v", c)
	}
	if c := p.CallsTo("SetLinkUp"); len(c) != 1 || c[0].Args[2] != "down" {
		t.Errorf("SetLinkUp kaydı: %+v", c)
	}
	var _ Plumber = p
}

func TestTopoNamerClearedAfterDestroyAndFailedDeploy(t *testing.T) {
	m, r, _ := newMgr("eth0")
	ctx := context.Background()
	if err := m.Deploy(ctx, pcRouterPC("lab1")); err != nil {
		t.Fatal(err)
	}
	if err := m.Destroy(ctx, "lab1"); err != nil {
		t.Fatal(err)
	}
	e := m.entry("lab1")
	m.mu.Lock()
	if e.topo != nil || e.namer != nil {
		t.Errorf("destroy sonrası topo/namer nil olmalı: %v %v", e.topo, e.namer)
	}
	m.mu.Unlock()

	r.SetFail("Start", errors.New("boom"))
	if err := m.Deploy(ctx, pcRouterPC("lab2")); err == nil {
		t.Fatal("deploy başarısız olmalıydı")
	}
	e2 := m.entry("lab2")
	m.mu.Lock()
	defer m.mu.Unlock()
	if e2.topo != nil || e2.namer != nil {
		t.Errorf("başarısız deploy sonrası topo/namer nil olmalı: %v %v", e2.topo, e2.namer)
	}
}

func TestStartNodeCollectsRuntimeWarnings(t *testing.T) {
	m, r, _ := newMgr("eth0")
	ctx := context.Background()
	r.AddWarning("lab1", "pc1", "konteyner yeniden oluşturuldu")
	if err := m.Deploy(ctx, pcRouterPC("lab1")); err != nil {
		t.Fatal(err)
	}
	st, _ := m.State("lab1")
	found := false
	for _, w := range st.Warnings {
		if strings.Contains(w, "pc1") && strings.Contains(w, "konteyner yeniden oluşturuldu") {
			found = true
		}
	}
	if !found {
		t.Errorf("runtime uyarısı lab uyarılarına eklenmedi: %v", st.Warnings)
	}
}

// Start hata verse de runtime uyarıları alınır ve lab uyarısına eklenir.
func TestStartFailureDrainsWarnings(t *testing.T) {
	m, r, _ := newMgr("eth0")
	r.SetFail("Start:r1", errors.New("boom"))
	r.AddWarning("lab1", "r1", "uyari-x")
	if err := m.Deploy(context.Background(), pcRouterPC("lab1")); err == nil {
		t.Fatal("hata bekleniyordu")
	}
	if w := r.TakeWarnings("lab1", "r1"); len(w) != 0 {
		t.Errorf("uyarılar birikti: %v", w)
	}
	st, _ := m.State("lab1")
	if !strings.Contains(strings.Join(st.Warnings, "|"), "uyari-x") {
		t.Errorf("lab uyarıları: %v", st.Warnings)
	}
}

func TestResetNodeOnRunningLab(t *testing.T) {
	pr := &persistRT{Runtime: fake.New()}
	m := New(pr, fakeplumb.New(), "eth0")
	ctx := context.Background()
	if err := m.Deploy(ctx, pcRouterPC("lab1")); err != nil {
		t.Fatal(err)
	}
	// Çalışan düğüm: meşgul.
	if err := m.ResetNode(ctx, "lab1", "pc1"); !errors.Is(err, rt.ErrBusy) {
		t.Fatalf("çalışan düğüm: %v", err)
	}
	if _, rej, err := m.NodeAction(ctx, "lab1", ActionStop, []string{"pc1"}); err != nil || len(rej) != 0 {
		t.Fatalf("stop: %v %v", rej, err)
	}
	m.waitNodeOps("lab1")
	if err := m.ResetNode(ctx, "lab1", "pc1"); err != nil {
		t.Fatalf("durmuş düğüm sıfırlanmalı: %v", err)
	}
	// Başka çalışan düğüm hâlâ meşgul; lab düzeyi PurgeLab de.
	if err := m.ResetNode(ctx, "lab1", "pc2"); !errors.Is(err, rt.ErrBusy) {
		t.Fatalf("pc2: %v", err)
	}
	if err := m.PurgeLab(ctx, "lab1"); !errors.Is(err, rt.ErrBusy) {
		t.Fatalf("PurgeLab: %v", err)
	}
	// İşlemi süren (busy) düğüm reddedilir.
	m.mu.Lock()
	e := m.labs["lab1"]
	e.busy = map[string]bool{"pc1": true}
	m.mu.Unlock()
	if err := m.ResetNode(ctx, "lab1", "pc1"); !errors.Is(err, rt.ErrBusy) {
		t.Fatalf("busy düğüm: %v", err)
	}
	m.mu.Lock()
	delete(e.busy, "pc1")
	m.mu.Unlock()
}
