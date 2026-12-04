//go:build integration

package integration

import (
	"context"
	"testing"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/lab"
)

func waitNodeStatus(t *testing.T, m *lab.Manager, labID, nodeID string, want lab.Status) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for {
		st, _ := m.State(labID)
		if st.Nodes[nodeID].Status == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("düğüm %s durumu %q, beklenen %q (hata: %q)", nodeID, st.Nodes[nodeID].Status, want, st.Nodes[nodeID].Error)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestLabNodeOps(t *testing.T) {
	m, r := newLabManager(t, nil)
	fwd := readForward(t)
	topo := pcRouterPCTopo("labit-nodeops")
	deployCleanup(t, m, topo)
	ctx := context.Background()
	act := func(action string) {
		t.Helper()
		acc, rej, err := m.NodeAction(ctx, topo.ID, action, []string{"r1"})
		if err != nil || len(acc) != 1 || len(rej) != 0 {
			t.Fatalf("%s: %v %v %v", action, acc, rej, err)
		}
	}
	pc1 := labHandle(t, m, topo.ID, "pc1")
	if err := labPing(t, r, pc1, "10.1.2.10"); err != nil {
		t.Fatalf("başlangıç ping: %v", err)
	}

	act("stop")
	waitNodeStatus(t, m, topo.ID, "r1", lab.StatusStopped)
	if st, _ := m.State(topo.ID); st.Status != lab.StatusRunning {
		t.Fatalf("lab durumu %s", st.Status)
	}
	if err := labPing(t, r, pc1, "10.1.2.10"); err == nil {
		t.Fatal("r1 durdurulmuşken ping başarılı olmamalıydı")
	}

	act("start")
	waitNodeStatus(t, m, topo.ID, "r1", lab.StatusRunning)
	// Yönlendirme ve adresler yeniden kurulmalı.
	var err error
	for i := 0; i < 5; i++ {
		if err = labPing(t, r, pc1, "10.1.2.10"); err == nil {
			break
		}
		time.Sleep(time.Second)
	}
	if err != nil {
		t.Fatalf("r1 başlatıldıktan sonra ping: %v", err)
	}

	ch, cancel := m.Subscribe()
	defer cancel()
	act("restart")
	// Durum zaten running olduğundan stopped sonrası ikinci lab.links olayı
	// (başlatma tamamlandı) beklenir; düğüm running olayı linklerden önce gelir.
	seenStopped, links := false, 0
	timeout := time.After(60 * time.Second)
	for done := false; !done; {
		select {
		case ev := <-ch:
			switch {
			case ev.Type == lab.EventNodeStatus && ev.NodeID == "r1" && ev.Status == string(lab.StatusStopped):
				seenStopped = true
			case ev.Type == lab.EventLinksChanged && seenStopped:
				if links++; links == 2 {
					done = true
				}
			}
		case <-timeout:
			t.Fatal("restart olayları gelmedi")
		}
	}
	if err := labPing(t, r, pc1, "10.1.2.10"); err != nil {
		t.Fatalf("restart sonrası ping: %v", err)
	}

	if err := m.Destroy(ctx, topo.ID); err != nil {
		t.Fatal(err)
	}
	assertNoResidue(t, r, topo.ID, fwd)
}
