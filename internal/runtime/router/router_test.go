package router

import (
	"context"
	"errors"
	"testing"

	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
	"github.com/stewieko-lgtm/netlab/internal/runtime/fake"
)

// plain yalnızca rt.Runtime'ı uygular (isteğe bağlı arayüzler yok).
type plain struct{ rt.Runtime }

func vmSpec(lab, node string) rt.NodeSpec {
	return rt.NodeSpec{LabID: lab, NodeID: node, Kind: model.KindVM, VM: &rt.VMSpec{
		CPUs: 1, RAMMB: 128, ImagePath: "/x.qcow2", ImageFormat: "qcow2"}}
}

func setup(t *testing.T) (*Router, *fake.Runtime, *fake.Runtime) {
	t.Helper()
	d := fake.New(fake.WithName("docker"))
	q := fake.New(fake.WithName("qemu"), fake.WithKinds(model.KindVM))
	r, err := New(map[model.NodeKind]rt.Runtime{model.KindPC: d, model.KindRouter: d, model.KindVM: q})
	if err != nil {
		t.Fatal(err)
	}
	return r, d, q
}

func TestRoutingAndLabel(t *testing.T) {
	ctx := context.Background()
	r, d, q := setup(t)
	if r.Name() != "docker+qemu" {
		t.Errorf("Name = %q", r.Name())
	}
	hp, err := r.Create(ctx, rt.NodeSpec{LabID: "l", NodeID: "pc1", Kind: model.KindPC})
	if err != nil || hp.Runtime != "docker" {
		t.Fatalf("pc: %+v %v", hp, err)
	}
	hv, err := r.Create(ctx, vmSpec("l", "vm1"))
	if err != nil || hv.Runtime != "qemu" {
		t.Fatalf("vm: %+v %v", hv, err)
	}
	if len(d.CallsTo("Create")) != 1 || len(q.CallsTo("Create")) != 1 {
		t.Error("Create yanlış yönlendirildi")
	}
	if err := r.Start(ctx, hv); err != nil {
		t.Fatal(err)
	}
	if st, _ := q.State(hv); st != fake.Running {
		t.Errorf("vm state %s", st)
	}
	if st, _ := d.State(hp); st != fake.Created {
		t.Errorf("pc state %s", st)
	}
	if _, err := r.Create(ctx, rt.NodeSpec{LabID: "l", NodeID: "sw", Kind: model.KindSwitch}); !errors.Is(err, rt.ErrUnsupportedKind) {
		t.Errorf("switch: %v", err)
	}
	if err := r.Remove(ctx, hp); err != nil {
		t.Fatal(err)
	}
	if _, ok := d.State(hp); ok {
		t.Error("pc kaldırılmadı")
	}
}

func TestLegacyHandle(t *testing.T) {
	ctx := context.Background()
	r, d, _ := setup(t)
	h, _ := r.Create(ctx, rt.NodeSpec{LabID: "l", NodeID: "pc1", Kind: model.KindPC})
	old := h
	old.Runtime = ""
	if err := r.Start(ctx, old); err != nil {
		t.Fatalf("eski handle: %v", err)
	}
	if st, _ := d.State(h); st != fake.Running {
		t.Errorf("state %s", st)
	}
	// iki farklı pc/router runtime'ı: belirsiz
	d2 := fake.New(fake.WithName("other"))
	r2, err := New(map[model.NodeKind]rt.Runtime{model.KindPC: d, model.KindRouter: d2})
	if err != nil {
		t.Fatal(err)
	}
	if err := r2.Start(ctx, old); err == nil {
		t.Error("belirsiz eski handle hata vermeli")
	}
	// yalnızca vm runtime'ı: hata
	q := fake.New(fake.WithName("qemu"), fake.WithKinds(model.KindVM))
	r3, _ := New(map[model.NodeKind]rt.Runtime{model.KindVM: q})
	if err := r3.Start(ctx, old); err == nil {
		t.Error("pc/router runtime'ı yokken hata vermeli")
	}
	if err := r.Start(ctx, rt.Handle{ID: "x", Runtime: "nope"}); err == nil {
		t.Error("bilinmeyen runtime hata vermeli")
	}
}

func TestListMerge(t *testing.T) {
	ctx := context.Background()
	r, _, _ := setup(t)
	r.Create(ctx, rt.NodeSpec{LabID: "l", NodeID: "pc1", Kind: model.KindPC})
	r.Create(ctx, vmSpec("l", "vm1"))
	r.Create(ctx, vmSpec("other", "vm2"))
	hs, err := r.List(ctx, "l")
	if err != nil || len(hs) != 2 {
		t.Fatalf("List: %v %v", hs, err)
	}
	for _, h := range hs {
		if h.Runtime == "" {
			t.Errorf("etiket yok: %+v", h)
		}
	}
	all, err := r.ListAll(ctx)
	if err != nil || len(all) != 3 {
		t.Fatalf("ListAll: %v %v", all, err)
	}
}

func TestOptionalForwarding(t *testing.T) {
	ctx := context.Background()
	r, d, q := setup(t)
	hv, _ := r.Create(ctx, vmSpec("l", "vm1"))
	if err := r.BindInterface(ctx, hv, "eth0"); err != nil {
		t.Fatal(err)
	}
	if b := q.Binds(hv); len(b) != 1 || b[0] != "eth0" {
		t.Errorf("binds %v", b)
	}
	if err := r.WaitReady(ctx, hv); err != nil {
		t.Fatal(err)
	}
	c, err := r.DialVNC(ctx, hv)
	if err != nil || c == nil {
		t.Fatalf("DialVNC: %v", err)
	}
	c.Close()
	if err := r.ResumeBoot(ctx, hv); err != nil {
		t.Fatal(err)
	}
	if len(q.CallsTo("ResumeBoot")) != 1 || len(d.CallsTo("ResumeBoot")) != 0 {
		t.Error("ResumeBoot yanlış iletildi")
	}
	if len(q.CallsTo("WaitReady")) != 1 || len(d.CallsTo("WaitReady")) != 0 {
		t.Error("WaitReady yanlış iletildi")
	}

	// desteklemeyen runtime
	p := plain{fake.New(fake.WithName("plain"))}
	r2, _ := New(map[model.NodeKind]rt.Runtime{model.KindPC: p})
	hp, _ := r2.Create(ctx, rt.NodeSpec{LabID: "l", NodeID: "pc1", Kind: model.KindPC})
	if err := r2.BindInterface(ctx, hp, "eth0"); err != nil {
		t.Errorf("BindInterface no-op olmalı: %v", err)
	}
	if err := r2.WaitReady(ctx, hp); err != nil {
		t.Errorf("WaitReady no-op olmalı: %v", err)
	}
	if _, err := r2.DialVNC(ctx, hp); !errors.Is(err, rt.ErrUnsupported) {
		t.Errorf("DialVNC: %v", err)
	}
	if err := r2.ResumeBoot(ctx, hp); !errors.Is(err, rt.ErrUnsupported) {
		t.Errorf("ResumeBoot: %v", err)
	}
}

func TestNew(t *testing.T) {
	if _, err := New(nil); err == nil {
		t.Error("boş map hata vermeli")
	}
	a, b := fake.New(), fake.New()
	if _, err := New(map[model.NodeKind]rt.Runtime{model.KindPC: a, model.KindVM: b}); err == nil {
		t.Error("aynı ad iki nesne hata vermeli")
	}
	if _, err := New(map[model.NodeKind]rt.Runtime{model.KindPC: a, model.KindRouter: a}); err != nil {
		t.Errorf("aynı nesne serbest: %v", err)
	}
}

// ext fake runtime'a isteğe bağlı genişletme arayüzlerini ekler ve çağrıları kaydeder.
type ext struct {
	*fake.Runtime
	calls   []string
	infos   []rt.PersistInfo
	resetEr error
}

func (e *ext) Release(ctx context.Context, h rt.Handle) error {
	e.calls = append(e.calls, "Release:"+h.NodeID)
	return nil
}
func (e *ext) ResetNode(ctx context.Context, l, n string) error {
	e.calls = append(e.calls, "Reset:"+l+"/"+n)
	return e.resetEr
}
func (e *ext) PurgeLab(ctx context.Context, l string) error {
	e.calls = append(e.calls, "Purge:"+l)
	return nil
}
func (e *ext) Persisted(ctx context.Context, l string) ([]rt.PersistInfo, error) {
	return e.infos, nil
}
func (e *ext) Snapshots(ctx context.Context, l, n string) ([]rt.Snapshot, error) {
	return []rt.Snapshot{{Name: "s1"}}, nil
}
func (e *ext) TakeSnapshot(ctx context.Context, l, n, name string) error {
	e.calls = append(e.calls, "Take:"+name)
	return nil
}
func (e *ext) RevertSnapshot(ctx context.Context, l, n, name string) error {
	e.calls = append(e.calls, "Revert:"+name)
	return nil
}
func (e *ext) DeleteSnapshot(ctx context.Context, l, n, name string) error {
	e.calls = append(e.calls, "Delete:"+name)
	return nil
}
func (e *ext) ExportDisk(ctx context.Context, l, n string) (string, string, func(), error) {
	return "/d.qcow2", "/b.qcow2", nil, nil
}
func (e *ext) ImportDisk(ctx context.Context, l, n, src, b string) error {
	e.calls = append(e.calls, "Import:"+src)
	return nil
}

func setupExt(t *testing.T) (*Router, *fake.Runtime, *ext) {
	t.Helper()
	d := fake.New(fake.WithName("docker"))
	q := &ext{Runtime: fake.New(fake.WithName("qemu"), fake.WithKinds(model.KindVM))}
	r, err := New(map[model.NodeKind]rt.Runtime{model.KindPC: d, model.KindRouter: d, model.KindVM: q})
	if err != nil {
		t.Fatal(err)
	}
	return r, d, q
}

func TestExtensionsFallbacks(t *testing.T) {
	ctx := context.Background()
	// Hiçbir runtime genişletme uygulamıyor (plain arayüzleri gizler).
	d := fake.New(fake.WithName("docker"))
	q := fake.New(fake.WithName("qemu"), fake.WithKinds(model.KindVM))
	r, err := New(map[model.NodeKind]rt.Runtime{model.KindPC: plain{d}, model.KindVM: plain{q}})
	if err != nil {
		t.Fatal(err)
	}
	hp, _ := r.Create(ctx, rt.NodeSpec{LabID: "l", NodeID: "pc1", Kind: model.KindPC})
	hv, _ := r.Create(ctx, vmSpec("l", "vm1"))
	if err := r.Release(ctx, hp); err != nil {
		t.Fatal(err)
	}
	if len(d.CallsTo("Remove")) != 1 {
		t.Error("Release, Remove'a düşmedi")
	}
	if _, err := r.Usage(ctx, hv); !errors.Is(err, rt.ErrUnsupported) {
		t.Errorf("Usage: %v", err)
	}
	if err := r.ResetNode(ctx, "l", "vm1"); err != nil {
		t.Error(err)
	}
	if err := r.PurgeLab(ctx, "l"); err != nil {
		t.Error(err)
	}
	if infos, err := r.Persisted(ctx, "l"); err != nil || len(infos) != 0 {
		t.Errorf("Persisted: %v %v", infos, err)
	}
	if _, err := r.Snapshots(ctx, "l", "vm1"); !errors.Is(err, rt.ErrUnsupported) {
		t.Errorf("Snapshots: %v", err)
	}
	if err := r.TakeSnapshot(ctx, "l", "vm1", "a"); !errors.Is(err, rt.ErrUnsupported) {
		t.Errorf("TakeSnapshot: %v", err)
	}
	if err := r.RevertSnapshot(ctx, "l", "vm1", "a"); !errors.Is(err, rt.ErrUnsupported) {
		t.Errorf("RevertSnapshot: %v", err)
	}
	if err := r.DeleteSnapshot(ctx, "l", "vm1", "a"); !errors.Is(err, rt.ErrUnsupported) {
		t.Errorf("DeleteSnapshot: %v", err)
	}
	if _, _, _, err := r.ExportDisk(ctx, "l", "vm1"); !errors.Is(err, rt.ErrUnsupported) {
		t.Errorf("ExportDisk: %v", err)
	}
	if err := r.ImportDisk(ctx, "l", "vm1", "/s", ""); !errors.Is(err, rt.ErrUnsupported) {
		t.Errorf("ImportDisk: %v", err)
	}
	_ = q
}

func TestExtensionsDispatch(t *testing.T) {
	ctx := context.Background()
	r, d, q := setupExt(t)
	hp, _ := r.Create(ctx, rt.NodeSpec{LabID: "l", NodeID: "pc1", Kind: model.KindPC})
	hv, _ := r.Create(ctx, vmSpec("l", "vm1"))

	// Usage: pick(h).
	d.SetUsage(hp, rt.Usage{CPUNanos: 5, RSSBytes: 7})
	if u, err := r.Usage(ctx, hp); err != nil || u.CPUNanos != 5 || u.RSSBytes != 7 {
		t.Errorf("Usage: %+v %v", u, err)
	}

	// Release: Persister'a gider (Remove çağrılmaz); uygulamayan docker Remove'a düşer.
	if err := r.Release(ctx, hv); err != nil {
		t.Fatal(err)
	}
	if len(q.CallsTo("Remove")) != 0 || len(q.calls) != 1 || q.calls[0] != "Release:vm1" {
		t.Errorf("vm Release: %v", q.calls)
	}
	if err := r.Release(ctx, hp); err != nil || len(d.CallsTo("Remove")) != 1 {
		t.Errorf("pc Release: %v", err)
	}

	// ResetNode / PurgeLab / Persisted.
	q.calls = nil
	if err := r.ResetNode(ctx, "l", "vm1"); err != nil {
		t.Error(err)
	}
	if err := r.PurgeLab(ctx, "l"); err != nil {
		t.Error(err)
	}
	if len(q.calls) != 2 || q.calls[0] != "Reset:l/vm1" || q.calls[1] != "Purge:l" {
		t.Errorf("dağıtım: %v", q.calls)
	}
	q.resetEr = rt.ErrBusy
	if err := r.ResetNode(ctx, "l", "vm1"); !errors.Is(err, rt.ErrBusy) {
		t.Errorf("ErrBusy iletilmedi: %v", err)
	}
	q.infos = []rt.PersistInfo{{NodeID: "vm1", SizeBytes: 9}, {NodeID: "vm2", Runtime: "x"}}
	infos, err := r.Persisted(ctx, "l")
	if err != nil || len(infos) != 2 || infos[0].Runtime != "qemu" || infos[1].Runtime != "x" {
		t.Errorf("Persisted: %+v %v", infos, err)
	}

	// Snapshot ve disk: byKind[vm].
	q.calls = nil
	if ss, err := r.Snapshots(ctx, "l", "vm1"); err != nil || len(ss) != 1 {
		t.Errorf("Snapshots: %v %v", ss, err)
	}
	_ = r.TakeSnapshot(ctx, "l", "vm1", "a")
	_ = r.RevertSnapshot(ctx, "l", "vm1", "a")
	_ = r.DeleteSnapshot(ctx, "l", "vm1", "a")
	if p, b, _, err := r.ExportDisk(ctx, "l", "vm1"); err != nil || p != "/d.qcow2" || b != "/b.qcow2" {
		t.Errorf("ExportDisk: %v %v %v", p, b, err)
	}
	_ = r.ImportDisk(ctx, "l", "vm1", "/s", "")
	want := []string{"Take:a", "Revert:a", "Delete:a", "Import:/s"}
	if len(q.calls) != len(want) {
		t.Fatalf("çağrılar: %v", q.calls)
	}
	for i := range want {
		if q.calls[i] != want[i] {
			t.Errorf("çağrı %d = %s, want %s", i, q.calls[i], want[i])
		}
	}
}

func TestTakeWarningsAggregates(t *testing.T) {
	d := fake.New(fake.WithName("docker"))
	q := fake.New(fake.WithName("qemu"), fake.WithKinds(model.KindVM))
	p := plain{fake.New(fake.WithName("plain"))}
	r, err := New(map[model.NodeKind]rt.Runtime{model.KindPC: d, model.KindVM: q, model.KindRouter: p})
	if err != nil {
		t.Fatal(err)
	}
	d.AddWarning("l", "n1", "docker uyarısı")
	q.AddWarning("l", "n1", "qemu uyarısı")
	q.AddWarning("l", "diger", "başka düğüm")
	got := r.TakeWarnings("l", "n1")
	if len(got) != 2 || got[0] != "docker uyarısı" || got[1] != "qemu uyarısı" {
		t.Errorf("TakeWarnings = %v", got)
	}
	if again := r.TakeWarnings("l", "n1"); len(again) != 0 {
		t.Errorf("ikinci çağrı boş olmalı: %v", again)
	}
	if other := r.TakeWarnings("l", "diger"); len(other) != 1 {
		t.Errorf("diğer düğüm: %v", other)
	}
}
