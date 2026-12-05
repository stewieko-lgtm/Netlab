//go:build integration

package integration

import (
	"context"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/api"
	"github.com/stewieko-lgtm/netlab/internal/lab"
	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
	"github.com/stewieko-lgtm/netlab/internal/runtime/netnsrt"
	"github.com/stewieko-lgtm/netlab/internal/runtime/qemurt"
	"github.com/stewieko-lgtm/netlab/internal/runtime/router"
	"github.com/stewieko-lgtm/netlab/internal/templates"
)

// bootQueueEnv BootConcurrency=1 ile gerçek qemu'lu Manager ve 2 VM'li topoloji kurar.
func bootQueueEnv(t *testing.T, labID string) (*lab.Manager, rt.Runtime, string, *model.Topology) {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("root gerekli")
	}
	for _, b := range []string{"qemu-system-x86_64", "qemu-img", "nsenter", "pgrep"} {
		if _, err := exec.LookPath(b); err != nil {
			t.Skip(b + " yok")
		}
	}
	lib := vmE2ELib(t, vmE2EISO(t))
	pcRT, err := netnsrt.New()
	if err != nil {
		t.Skip(err)
	}
	vmsDir := t.TempDir()
	qrt := qemurt.New(qemurt.Options{VMsDir: vmsDir, AllowTCG: true, Log: t.Logf, StopTimeout: 10 * time.Second})
	r, err := router.New(map[model.NodeKind]rt.Runtime{model.KindPC: pcRT, model.KindRouter: pcRT, model.KindVM: qrt})
	if err != nil {
		t.Fatal(err)
	}
	m := lab.New(r, nil, "")
	m.BootConcurrency = 1
	m.VM = &lab.VMSupport{
		Resolve:      api.NewVMResolver(templates.Catalog(), lib),
		MemAvailable: lab.MemAvailableFromProc,
		RAMCheck:     true,
		MgmtPool:     netip.MustParsePrefix("172.30.0.0/16"),
	}
	vmCfg := map[string]string{"cpus": "1", "ramMb": "256"}
	vmNode := func(id string) model.Node {
		n := labNode(id, model.KindVM, vmCfg, labIf("eth0", ""))
		n.Template = "generic-linux"
		return n
	}
	topo := &model.Topology{ID: labID, Name: labID,
		Nodes: []model.Node{vmNode("vm1"), vmNode("vm2"), labNode("sw1", model.KindSwitch, nil, labIf("p1", ""), labIf("p2", ""))},
		Links: []model.Link{labLink("l1", "vm1", "eth0", "sw1", "p1"), labLink("l2", "vm2", "eth0", "sw1", "p2")},
	}
	return m, r, vmsDir, topo
}

func bootStatus(m *lab.Manager, labID, id string) lab.NodeState {
	st, _ := m.State(labID)
	return st.Nodes[id]
}

// bootWaitFor koşul sağlanana kadar bekler; düğüm error olursa test düşer.
func bootWaitFor(t *testing.T, m *lab.Manager, labID, what string, d time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for !cond() {
		for _, id := range []string{"vm1", "vm2"} {
			if s := bootStatus(m, labID, id); s.Status == lab.StatusError {
				t.Fatalf("%s hata: %s", id, s.Error)
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: %s içinde olmadı: vm1=%s vm2=%s", what, d,
				bootStatus(m, labID, "vm1").Status, bootStatus(m, labID, "vm2").Status)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func bootResidue(t *testing.T, m *lab.Manager, r rt.Runtime, labID, vmsDir string) {
	t.Helper()
	if err := m.Destroy(context.Background(), labID); err != nil {
		t.Errorf("Destroy: %v", err)
	}
	if err := m.PurgeLab(context.Background(), labID); err != nil {
		t.Errorf("PurgeLab: %v", err)
	}
	time.Sleep(time.Second)
	assertNoResidue(t, r, labID, "")
	if q := qemuProcs(vmsDir); len(q) != 0 {
		t.Errorf("artık qemu süreci: %v", q)
	}
	if ents, _ := os.ReadDir(vmsDir); len(ents) != 0 {
		var n []string
		for _, e := range ents {
			n = append(n, e.Name())
		}
		t.Errorf("VMsDir'de artık: %v", n)
	}
}

func TestVMBootQueue(t *testing.T) {
	m, r, vmsDir, topo := bootQueueEnv(t, "vmbq")
	start := time.Now()
	t.Cleanup(func() { _ = m.Destroy(context.Background(), topo.ID) })
	if err := m.Deploy(context.Background(), topo); err != nil {
		t.Fatalf("Deploy: %v", err)
	}
	t.Logf("Deploy tamam (%s)", time.Since(start).Round(time.Second))

	// Deploy sonrası: vm1 booting/running, vm2 queued (QueuePos 1) ya da (vm1 çok hızlıysa) ilerlemiş.
	// vm1 slotu goroutine'de alır; kısa süre queued görünebilir.
	bootWaitFor(t, m, topo.ID, "vm1 booting", 15*time.Second, func() bool {
		return bootStatus(m, topo.ID, "vm1").Status != lab.StatusQueued
	})
	s1, s2 := bootStatus(m, topo.ID, "vm1"), bootStatus(m, topo.ID, "vm2")
	t.Logf("deploy sonrası vm1=%s vm2=%s pos=%d", s1.Status, s2.Status, s2.QueuePos)
	if s1.Status != lab.StatusBooting && s1.Status != lab.StatusRunning {
		t.Errorf("vm1 durum %q, booting/running bekleniyordu", s1.Status)
	}
	if s2.Status != lab.StatusQueued || s2.QueuePos != 1 {
		t.Errorf("vm2 durum %q pos %d, queued/1 bekleniyordu", s2.Status, s2.QueuePos)
	}
	if _, active, queued := m.BootStats(); active != 1 || queued != 1 {
		t.Errorf("BootStats active=%d queued=%d, 1/1 bekleniyordu", active, queued)
	}

	// Her iki qemu cmdline'ında -S olmalı (vm2 henüz duraklatılmış, vm1 başlatılırken -S ile açıldı).
	procs := qemuProcs(vmsDir)
	if len(procs) != 2 {
		t.Errorf("2 qemu süreci bekleniyordu, %d: %v", len(procs), procs)
	}
	for _, p := range procs {
		if !strings.Contains(p, " -S") {
			t.Errorf("qemu cmdline'ında -S yok: %s", p)
		}
	}

	// vm1 running olunca vm2 booting -> running; vm2 queued iken vm1 running görülmeden booting'e geçemez.
	sawBooting := false
	bootWaitFor(t, m, topo.ID, "vm1 running", 8*time.Minute, func() bool {
		if bootStatus(m, topo.ID, "vm1").Status == lab.StatusRunning {
			return true
		}
		if bootStatus(m, topo.ID, "vm2").Status != lab.StatusQueued {
			t.Errorf("vm1 henüz running değilken vm2 queued dışı: %s", bootStatus(m, topo.ID, "vm2").Status)
		}
		return false
	})
	t.Logf("vm1 running (%s)", time.Since(start).Round(time.Second))
	bootWaitFor(t, m, topo.ID, "vm2 running", 8*time.Minute, func() bool {
		switch bootStatus(m, topo.ID, "vm2").Status {
		case lab.StatusBooting:
			sawBooting = true
		case lab.StatusRunning:
			return true
		}
		return false
	})
	t.Logf("vm2 running (%s) booting görüldü=%v", time.Since(start).Round(time.Second), sawBooting)
	if !sawBooting {
		t.Log("not: vm2 booting durumu yoklamada yakalanmadı (olay penceresi kısa olabilir)")
	}
	if s := bootStatus(m, topo.ID, "vm2"); s.QueuePos != 0 {
		t.Errorf("vm2 running iken QueuePos=%d", s.QueuePos)
	}
	// Slot bırakma (readiness bittikten sonra) için kısa süre tanı.
	bootWaitFor(t, m, topo.ID, "BootStats 0/0", 30*time.Second, func() bool {
		_, a, q := m.BootStats()
		return a == 0 && q == 0
	})

	bootResidue(t, m, r, topo.ID, vmsDir)
}

func TestVMBootQueueStopQueued(t *testing.T) {
	m, r, vmsDir, topo := bootQueueEnv(t, "vmbqs")
	t.Cleanup(func() { _ = m.Destroy(context.Background(), topo.ID) })
	if err := m.Deploy(context.Background(), topo); err != nil {
		t.Fatalf("Deploy: %v", err)
	}
	bootWaitFor(t, m, topo.ID, "vm1 booting", 15*time.Second, func() bool {
		return bootStatus(m, topo.ID, "vm1").Status != lab.StatusQueued
	})
	if s := bootStatus(m, topo.ID, "vm2"); s.Status != lab.StatusQueued {
		t.Fatalf("vm2 durum %q, queued bekleniyordu", s.Status)
	}
	if s := bootStatus(m, topo.ID, "vm1"); s.Status != lab.StatusBooting {
		t.Fatalf("vm1 durum %q, booting bekleniyordu (alt test yarışı)", s.Status)
	}

	t0 := time.Now()
	acc, rej, err := m.NodeAction(context.Background(), topo.ID, lab.ActionStop, []string{"vm2"})
	if err != nil || len(acc) != 1 || len(rej) != 0 {
		t.Fatalf("NodeAction stop: acc=%v rej=%v err=%v", acc, rej, err)
	}
	bootWaitFor(t, m, topo.ID, "vm2 stopped", 5*time.Second, func() bool {
		return bootStatus(m, topo.ID, "vm2").Status == lab.StatusStopped
	})
	t.Logf("queued düğüm %s içinde durdu", time.Since(t0).Round(time.Millisecond))
	if _, _, q := m.BootStats(); q != 0 {
		t.Errorf("stop sonrası queued=%d, 0 bekleniyordu", q)
	}
	if _, a, _ := m.BootStats(); a != 1 {
		t.Errorf("stop sonrası active=%d, vm1 için 1 bekleniyordu", a)
	}
	if s := bootStatus(m, topo.ID, "vm2"); s.QueuePos != 0 {
		t.Errorf("durmuş vm2 QueuePos=%d", s.QueuePos)
	}
	if st := bootStatus(m, topo.ID, "vm1").Status; st != lab.StatusBooting && st != lab.StatusRunning {
		t.Errorf("vm1 durum %q", st)
	}

	bootResidue(t, m, r, topo.ID, vmsDir)
	if _, a, q := m.BootStats(); a != 0 || q != 0 {
		t.Errorf("Destroy sonrası BootStats active=%d queued=%d", a, q)
	}
}
