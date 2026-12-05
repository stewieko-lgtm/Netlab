package qemurt

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"

	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

// fakePlacer CgroupPlacer'ın kayıt tutan sahtesidir.
type fakePlacer struct {
	mu        sync.Mutex
	avail     bool
	dir       string // Create'in fd olarak açacağı dizin ("" = nil fd)
	created   []string
	pcts      []int
	added     map[string]int
	removed   []string
	createErr error
}

func (f *fakePlacer) Available() bool { return f.avail }
func (f *fakePlacer) Create(name string, pct int) (*os.File, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.created = append(f.created, name)
	f.pcts = append(f.pcts, pct)
	if f.createErr != nil {
		return nil, f.createErr
	}
	if f.dir == "" {
		return nil, nil
	}
	return os.Open(f.dir)
}
func (f *fakePlacer) AddProc(name string, pid int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.added == nil {
		f.added = map[string]int{}
	}
	f.added[name] = pid
	return nil
}
func (f *fakePlacer) Remove(name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removed = append(f.removed, name)
	return nil
}

func TestCgBeforeUnavailableWarns(t *testing.T) {
	spec := rt.NodeSpec{LabID: "l1", NodeID: "n1", VM: &rt.VMSpec{CPULimitPct: 50}}
	for name, p := range map[string]CgroupPlacer{"nil": nil, "kullanılamaz": &fakePlacer{avail: false}} {
		r := New(Options{Cgroups: p})
		if f := r.cgBefore(&vm{name: "x", spec: spec}); f != nil {
			t.Errorf("%s: fd nil olmalı", name)
		}
		w := r.TakeWarnings("l1", "n1")
		if len(w) != 1 || !strings.Contains(w[0], "CPU tavanı uygulanamadı") {
			t.Errorf("%s: uyarı = %v", name, w)
		}
		if len(r.TakeWarnings("l1", "n1")) != 0 {
			t.Errorf("%s: TakeWarnings temizlemeli", name)
		}
	}
	// limit yoksa uyarı yok
	r := New(Options{})
	r.cgBefore(&vm{spec: rt.NodeSpec{LabID: "l1", NodeID: "n1", VM: &rt.VMSpec{}}})
	if w := r.TakeWarnings("l1", "n1"); len(w) != 0 {
		t.Errorf("uyarı beklenmiyordu: %v", w)
	}
}

func TestCgBeforeCreatesAndRemoves(t *testing.T) {
	fp := &fakePlacer{avail: true, dir: t.TempDir()}
	r := New(Options{Cgroups: fp})
	f := r.cgBefore(&vm{spec: rt.NodeSpec{LabID: "l1", NodeID: "n1", VM: &rt.VMSpec{CPULimitPct: 150}}})
	if f == nil {
		t.Fatal("fd bekleniyordu")
	}
	f.Close()
	want := cgName("l1", "n1")
	if len(fp.created) != 1 || fp.created[0] != want || fp.pcts[0] != 150 {
		t.Errorf("Create çağrıları: %v %v", fp.created, fp.pcts)
	}
	r.cgRemove("l1", "n1")
	if len(fp.removed) != 1 || fp.removed[0] != want {
		t.Errorf("Remove çağrıları: %v", fp.removed)
	}
}

// Geçerli bir cgroup dizini olmayan fd ile clone3 başarısız olur (EBADF/EINVAL...);
// Start fd'siz yeniden başlatıp pid'i AddProc ile eklemelidir.
func TestStartFallsBackToAddProc(t *testing.T) {
	r, spec, _ := fakeEnv(t)
	spec.VM.CPULimitPct = 50
	fp := &fakePlacer{avail: true, dir: t.TempDir()}
	r.opt.Cgroups = fp
	ctx := context.Background()
	h, err := r.Create(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Remove(ctx, h) })
	if err := r.Start(ctx, h); err != nil {
		t.Fatal(err)
	}
	v, _ := r.get(h)
	pid := v.cmd.Process.Pid
	name := cgName(spec.LabID, spec.NodeID)
	if got := fp.added[name]; got != pid {
		t.Errorf("AddProc(%s) pid = %d, beklenen %d (added=%v)", name, got, pid, fp.added)
	}
}
