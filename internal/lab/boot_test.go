package lab

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
	"github.com/stewieko-lgtm/netlab/internal/runtime/fake"
)

func vmsTopo(id string, ids ...string) *model.Topology {
	t := &model.Topology{ID: id, Name: id}
	for _, i := range ids {
		n := vmNode(i, false, "eth0")
		n.Config = map[string]string{"nomgmt": "1"}
		t.Nodes = append(t.Nodes, n)
	}
	return t
}

// newBootMgr BootConcurrency=limit olan yönetici döner; ReadyRegex ayarlıdır.
func newBootMgr(limit int, regex string, opts ...fake.Option) (*Manager, *fake.Runtime) {
	res := testResolve(256)
	vs := &VMSupport{Resolve: func(l string, n model.Node) (rt.VMSpec, error) {
		s, err := res(l, n)
		s.ReadyRegex = regex
		return s, err
	}}
	m, r, _ := newVMMgr(vs, opts...)
	m.BootConcurrency = limit
	return m, r
}

type statusLog struct {
	mu  sync.Mutex
	seq map[string][]string // düğüm -> durumlar (ardışık tekrarlar atılır)
	pos map[string][]int
}

func collectStatus(m *Manager) (*statusLog, func()) {
	ch, cancel := m.Subscribe()
	sl := &statusLog{seq: map[string][]string{}, pos: map[string][]int{}}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ev := range ch {
			if ev.Type != EventNodeStatus {
				continue
			}
			sl.mu.Lock()
			s := sl.seq[ev.NodeID]
			if len(s) == 0 || s[len(s)-1] != ev.Status {
				sl.seq[ev.NodeID] = append(s, ev.Status)
			}
			if ev.Status == string(StatusQueued) && ev.QueuePos > 0 {
				sl.pos[ev.NodeID] = append(sl.pos[ev.NodeID], ev.QueuePos)
			}
			sl.mu.Unlock()
		}
	}()
	return sl, func() { cancel(); <-done }
}

func TestBootQueueDeployFlow(t *testing.T) {
	m, r := newBootMgr(1, "login:", fake.WithReady(40*time.Millisecond, nil), fake.WithResume(0, nil))
	sl, stop := collectStatus(m)
	if err := m.Deploy(context.Background(), vmsTopo("bq1", "vm1", "vm2", "vm3")); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"vm1", "vm2", "vm3"} {
		waitNode(t, m, "bq1", id, StatusRunning)
	}
	waitUntil(t, "yer serbest", func() bool { _, a, w := m.BootStats(); return a == 0 && w == 0 })
	stop()
	sl.mu.Lock()
	defer sl.mu.Unlock()
	want := "deploying,queued,booting,running"
	for _, id := range []string{"vm1", "vm2", "vm3"} {
		if got := strings.Join(sl.seq[id], ","); got != want {
			t.Errorf("%s durumları: %s", id, got)
		}
	}
	// vm2: 1. sırada başladı (vm1 yer almış, vm2 ve vm3 bekliyor => 1 ve 2).
	if p := sl.pos["vm2"]; len(p) == 0 || p[0] != 1 {
		t.Errorf("vm2 konumları: %v", p)
	}
	if p := sl.pos["vm3"]; len(p) == 0 || p[0] != 2 {
		t.Errorf("vm3 konumları: %v", p)
	}
	var order []string
	for _, c := range r.CallsTo("ResumeBoot") {
		order = append(order, c.Handle.ID)
	}
	if len(order) != 3 {
		t.Fatalf("ResumeBoot=%v", order)
	}
	st, _ := m.State("bq1")
	for i, id := range []string{"vm1", "vm2", "vm3"} {
		if st.Nodes[id].Handle.ID != order[i] {
			t.Errorf("ResumeBoot sırası: %v (vm%d beklenen %s)", order, i+1, st.Nodes[id].Handle.ID)
		}
		if st.Nodes[id].QueuePos != 0 {
			t.Errorf("%s QueuePos=%d", id, st.Nodes[id].QueuePos)
		}
	}
	for _, c := range r.CallsTo("Create") {
		if !c.Spec.VM.StartPaused {
			t.Errorf("StartPaused olmalı: %+v", c.Spec.NodeID)
		}
	}
}

func TestBootQueueStopQueuedNode(t *testing.T) {
	m, _ := newBootMgr(1, "login:", fake.WithReady(time.Hour, nil))
	ctx := context.Background()
	if err := m.Deploy(ctx, vmsTopo("bq2", "vm1", "vm2")); err != nil {
		t.Fatal(err)
	}
	waitNode(t, m, "bq2", "vm1", StatusBooting)
	st := waitNode(t, m, "bq2", "vm2", StatusQueued)
	if st.QueuePos != 1 {
		t.Errorf("QueuePos=%d", st.QueuePos)
	}
	if l, a, w := m.BootStats(); l != 1 || a != 1 || w != 1 {
		t.Errorf("stats %d %d %d", l, a, w)
	}
	// queued düğüm start reddedilir, stop kabul edilir.
	if _, rej := action(t, m, "bq2", "start", "vm2"); rej["vm2"] == "" {
		t.Error("queued start reddedilmeliydi")
	}
	if acc, rej := action(t, m, "bq2", "stop", "vm2"); len(acc) != 1 || len(rej) != 0 {
		t.Fatalf("stop: %v %v", acc, rej)
	}
	if _, a, w := m.BootStats(); a != 1 || w != 0 {
		t.Errorf("stop sonrası active=%d waiting=%d", a, w)
	}
	if st := waitNode(t, m, "bq2", "vm2", StatusStopped); st.QueuePos != 0 {
		t.Errorf("durmuş vm2 QueuePos=%d", st.QueuePos)
	}
	if acc, _ := action(t, m, "bq2", "stop", "vm1"); len(acc) != 1 {
		t.Fatal("vm1 stop")
	}
	if l, a, w := m.BootStats(); l != 1 || a != 0 || w != 0 {
		t.Errorf("stats %d %d %d", l, a, w)
	}
}

func TestBootQueueRestartQueuedNode(t *testing.T) {
	m, _ := newBootMgr(1, "login:", fake.WithReady(time.Hour, nil))
	if err := m.Deploy(context.Background(), vmsTopo("bq3", "vm1", "vm2")); err != nil {
		t.Fatal(err)
	}
	waitNode(t, m, "bq3", "vm2", StatusQueued)
	if acc, rej := action(t, m, "bq3", "restart", "vm2"); len(acc) != 1 || len(rej) != 0 {
		t.Fatalf("restart: %v %v", acc, rej)
	}
	waitNode(t, m, "bq3", "vm2", StatusQueued)
	if _, a, w := m.BootStats(); a != 1 || w != 1 {
		t.Errorf("active=%d waiting=%d", a, w)
	}
}

func TestBootQueueDestroyNoLeak(t *testing.T) {
	m, _ := newBootMgr(1, "login:", fake.WithReady(time.Hour, nil))
	ctx := context.Background()
	if err := m.Deploy(ctx, vmsTopo("bq4", "vm1", "vm2", "vm3")); err != nil {
		t.Fatal(err)
	}
	waitNode(t, m, "bq4", "vm3", StatusQueued)
	done := make(chan error, 1)
	go func() { done <- m.Destroy(ctx, "bq4") }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Destroy takıldı")
	}
	if l, a, w := m.BootStats(); l != 1 || a != 0 || w != 0 {
		t.Errorf("sızıntı: %d %d %d", l, a, w)
	}
}

func TestBootQueueHoldWithoutReadyRegex(t *testing.T) {
	m, _ := newBootMgr(1, "", fake.WithReady(0, nil))
	m.bootHold = 250 * time.Millisecond
	if err := m.Deploy(context.Background(), vmsTopo("bq5", "vm1", "vm2")); err != nil {
		t.Fatal(err)
	}
	waitNode(t, m, "bq5", "vm1", StatusRunning)
	// vm1 running olsa da yer bootHold boyunca tutulur: vm2 hâlâ sırada.
	if st, _ := m.State("bq5"); st.Nodes["vm2"].Status != StatusQueued {
		t.Errorf("vm2: %s", st.Nodes["vm2"].Status)
	}
	start := time.Now()
	waitNode(t, m, "bq5", "vm2", StatusRunning)
	if time.Since(start) > 2*time.Second {
		t.Error("bootHold sonrası yer serbest kalmadı")
	}
	waitUntil(t, "yer serbest", func() bool { _, a, w := m.BootStats(); return a == 0 && w == 0 })
}

func TestBootQueueResumeError(t *testing.T) {
	boom := errors.New("cont başarısız")
	m, r := newBootMgr(1, "login:", fake.WithReady(0, nil), fake.WithResume(0, boom))
	if err := m.Deploy(context.Background(), vmsTopo("bq6", "vm1", "vm2")); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"vm1", "vm2"} {
		st := waitNode(t, m, "bq6", id, StatusError)
		if !strings.Contains(st.Error, "cont başarısız") {
			t.Errorf("%s hata: %q", id, st.Error)
		}
	}
	if n := len(r.CallsTo("ResumeBoot")); n != 2 {
		t.Errorf("ResumeBoot=%d", n)
	}
	waitUntil(t, "yer serbest", func() bool { _, a, w := m.BootStats(); return a == 0 && w == 0 })
	if st, _ := m.State("bq6"); len(st.Warnings) == 0 {
		t.Error("uyarı bekleniyordu")
	}
}

func TestBootQueueSlotMax(t *testing.T) {
	m, _ := newBootMgr(1, "login:", fake.WithReady(time.Hour, nil))
	m.bootSlotMax = 80 * time.Millisecond
	if err := m.Deploy(context.Background(), vmsTopo("bq7", "vm1", "vm2")); err != nil {
		t.Fatal(err)
	}
	waitNode(t, m, "bq7", "vm1", StatusBooting)
	// vm1 hâlâ booting (WaitReady 1 saat) ama yer bootSlotMax sonunda vm2'ye geçer.
	waitNode(t, m, "bq7", "vm2", StatusBooting)
	if st, _ := m.State("bq7"); st.Nodes["vm1"].Status != StatusBooting {
		t.Errorf("vm1: %s", st.Nodes["vm1"].Status)
	}
}

func TestBootQueueSnapshotRule(t *testing.T) {
	m, _ := newBootMgr(1, "login:", fake.WithReady(time.Hour, nil))
	if err := m.Deploy(context.Background(), vmsTopo("bq8", "vm1", "vm2")); err != nil {
		t.Fatal(err)
	}
	waitNode(t, m, "bq8", "vm1", StatusBooting)
	waitNode(t, m, "bq8", "vm2", StatusQueued)
	ctx := context.Background()
	for name, err := range map[string]error{
		"take":   m.TakeSnapshot(ctx, "bq8", "vm2", "s1"),
		"revert": m.RevertSnapshot(ctx, "bq8", "vm2", "s1"),
		"delete": m.DeleteSnapshot(ctx, "bq8", "vm2", "s1"),
	} {
		if !errors.Is(err, rt.ErrSnapshotRule) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// booting düğümde kural devreye girmez (hata ErrSnapshotRule olmamalı).
	if err := m.TakeSnapshot(ctx, "bq8", "vm1", "s1"); errors.Is(err, rt.ErrSnapshotRule) {
		t.Errorf("vm1: %v", err)
	}
}

func TestLinkLiveQueued(t *testing.T) {
	e := &entry{}
	e.state.Nodes = map[string]NodeState{"a": {Status: StatusQueued}, "b": {Status: StatusStopped}}
	nodes := map[string]model.Node{"a": {ID: "a", Kind: model.KindVM}, "b": {ID: "b", Kind: model.KindVM}}
	if !linkLive(e, nodes, "a") || linkLive(e, nodes, "b") {
		t.Error("linkLive yanlış")
	}
}
