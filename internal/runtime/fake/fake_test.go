package fake

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"testing"

	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

func TestLifecycle(t *testing.T) {
	ctx := context.Background()
	r := New()
	h, err := r.Create(ctx, rt.NodeSpec{LabID: "lab1", NodeID: "pc1", Kind: model.KindPC})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.NetnsPath(ctx, h); err == nil {
		t.Error("başlatılmadan NetnsPath hata vermeli")
	}
	if _, err := r.Create(ctx, rt.NodeSpec{LabID: "lab1", NodeID: "pc1", Kind: model.KindPC}); err == nil {
		t.Error("çift Create hata vermeli")
	}
	if err := r.Start(ctx, h); err != nil {
		t.Fatal(err)
	}
	if p, err := r.NetnsPath(ctx, h); err != nil || p == "" {
		t.Fatalf("NetnsPath: %q %v", p, err)
	}
	if err := r.Stop(ctx, h); err != nil {
		t.Fatal(err)
	}
	if st, _ := r.State(h); st != Stopped {
		t.Errorf("durum %s", st)
	}
	if err := r.Remove(ctx, h); err != nil {
		t.Fatal(err)
	}
	if err := r.Remove(ctx, h); err != nil {
		t.Fatalf("Remove idempotent olmalı: %v", err)
	}
	if err := r.Start(ctx, h); !errors.Is(err, rt.ErrNotFound) {
		t.Errorf("Start: %v", err)
	}
}

func TestUnsupportedKindAndList(t *testing.T) {
	ctx := context.Background()
	r := New()
	for _, k := range []model.NodeKind{model.KindSwitch, model.KindInternet} {
		if _, err := r.Create(ctx, rt.NodeSpec{LabID: "l", NodeID: "x", Kind: k}); !errors.Is(err, rt.ErrUnsupportedKind) {
			t.Errorf("%s: %v", k, err)
		}
	}
	r.Create(ctx, rt.NodeSpec{LabID: "a", NodeID: "n1", Kind: model.KindPC})
	r.Create(ctx, rt.NodeSpec{LabID: "a", NodeID: "n2", Kind: model.KindRouter})
	r.Create(ctx, rt.NodeSpec{LabID: "b", NodeID: "n1", Kind: model.KindPC})
	hs, _ := r.List(ctx, "a")
	if len(hs) != 2 || hs[0].NodeID != "n1" || hs[1].NodeID != "n2" {
		t.Fatalf("List: %+v", hs)
	}
}

func TestExecFuncCallsAndFail(t *testing.T) {
	ctx := context.Background()
	r := New()
	h, _ := r.Create(ctx, rt.NodeSpec{LabID: "l", NodeID: "pc1", Kind: model.KindPC})
	r.SetExecFunc(func(h rt.Handle, cmd []string) ([]byte, []byte, int, error) {
		return []byte("out:" + cmd[0]), []byte("e"), 3, nil
	})
	o, e, x, err := r.Exec(ctx, h, []string{"ping"})
	if err != nil || string(o) != "out:ping" || string(e) != "e" || x != 3 {
		t.Fatalf("Exec: %q %q %d %v", o, e, x, err)
	}
	if n := len(r.CallsTo("Exec")); n != 1 {
		t.Errorf("Exec çağrı sayısı %d", n)
	}
	r.SetFail("Start:pc1", errors.New("boom"))
	if err := r.Start(ctx, h); err == nil || err.Error() != "boom" {
		t.Errorf("Fail: %v", err)
	}
	r.SetFail("Start:pc1", nil)
	if err := r.Start(ctx, h); err != nil {
		t.Errorf("Fail kaldırılmalıydı: %v", err)
	}
	if _, _, _, err := r.Exec(ctx, rt.Handle{ID: "yok"}, nil); !errors.Is(err, rt.ErrNotFound) {
		t.Errorf("Exec yok: %v", err)
	}
}

func TestPTYEcho(t *testing.T) {
	ctx := context.Background()
	r := New()
	h, _ := r.Create(ctx, rt.NodeSpec{LabID: "l", NodeID: "pc1", Kind: model.KindPC})
	p, err := r.AttachPTY(ctx, h, nil)
	if err != nil {
		t.Fatal(err)
	}
	go p.Write([]byte("merhaba"))
	buf := make([]byte, 7)
	if _, err := io.ReadFull(p, buf); err != nil || string(buf) != "merhaba" {
		t.Fatalf("%q %v", buf, err)
	}
	p.Resize(100, 30)
	if s := p.(*PTY).Sizes(); len(s) != 1 || s[0] != [2]uint16{100, 30} {
		t.Errorf("sizes %v", s)
	}
	p.Close()
}

func TestConcurrent(t *testing.T) {
	ctx := context.Background()
	r := New()
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			h, err := r.Create(ctx, rt.NodeSpec{LabID: "l", NodeID: fmt.Sprintf("n%d", i), Kind: model.KindPC})
			if err != nil {
				t.Error(err)
				return
			}
			r.Start(ctx, h)
			r.Exec(ctx, h, []string{"x"})
			r.List(ctx, "l")
		}(i)
	}
	wg.Wait()
	if hs, _ := r.List(ctx, "l"); len(hs) != 20 {
		t.Fatalf("%d", len(hs))
	}
}

func TestResumeBoot(t *testing.T) {
	ctx := context.Background()
	want := errors.New("devam hatası")
	r := New(WithKinds(model.KindVM), WithResume(0, want))
	h, err := r.Create(ctx, rt.NodeSpec{LabID: "l", NodeID: "vm1", Kind: model.KindVM, VM: &rt.VMSpec{
		CPUs: 1, RAMMB: 128, ImagePath: "/x.qcow2", ImageFormat: "qcow2", StartPaused: true}})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.ResumeBoot(ctx, h); !errors.Is(err, want) {
		t.Errorf("ResumeBoot = %v", err)
	}
	cs := r.CallsTo("ResumeBoot")
	if len(cs) != 1 || cs[0].Handle != h {
		t.Errorf("çağrılar: %+v", cs)
	}
	if c := r.CallsTo("Create"); len(c) != 1 || !c[0].Spec.VM.StartPaused {
		t.Error("Create spec'inde StartPaused kaydedilmedi")
	}
}
