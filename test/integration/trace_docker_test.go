//go:build integration && docker

package integration

import (
	"context"
	"strings"
	"testing"

	"github.com/stewieko-lgtm/netlab/internal/trace"
)

func TestTraceDockerPCRouterPC(t *testing.T) {
	m, r, img := newDockerLabManager(t)
	topo := withImage(pcRouterPCTopo("labtrdk-a"), img)
	_, ch := traceLab(t, m, topo)
	pc1 := labHandle(t, m, topo.ID, "pc1")

	traceExec(t, r, pc1, "ping", "-c", "2", "-W", "3", "10.1.2.10")
	evs := drain(ch)
	t.Logf("docker ping olayları:\n%s", dump(evs))
	expectPingPath(t, evs, [2]string{"l1", "l2"}, [3]string{"pc1", "r1", "pc2"}, 2)

	// busybox traceroute (UDP): TTL=1 probe yalnızca l1'de, time-exceeded r1->pc1.
	if out, _, code, err := r.Exec(context.Background(), pc1, []string{"traceroute", "-n", "-m", "1", "-w", "1", "-q", "1", "10.1.2.10"}); err != nil || code != 0 {
		t.Skipf("imajda traceroute çalışmadı: %v %d %s", err, code, out)
	}
	drain(ch)
	traceExec(t, r, pc1, "traceroute", "-n", "-m", "5", "-w", "2", "-q", "1", "10.1.2.10")
	evs = drain(ch)
	t.Logf("docker traceroute olayları:\n%s", dump(evs))
	var te, probes int
	for _, e := range evs {
		switch e.Type {
		case trace.TypeTimeExceeded:
			te++
			if e.LinkID != "l1" || e.From != "r1" || e.To != "pc1" {
				t.Errorf("time-exceeded yanlış: %s", evStr(e))
			}
		case trace.TypeUDPProbe:
			probes++
		}
	}
	if te != 1 || probes < 3 || !strings.Contains(dump(evs), "dest-unreachable") {
		t.Errorf("beklenmeyen olaylar (te=%d probes=%d):\n%s", te, probes, dump(evs))
	}
}
