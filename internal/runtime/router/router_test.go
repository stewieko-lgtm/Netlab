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
