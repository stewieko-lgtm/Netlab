//go:build integration

package integration

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/lab"
	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
	"github.com/stewieko-lgtm/netlab/internal/trace"
)

// traceLab topolojiyi Deploy eder ve trace.Attach ile Tracer'ı bağlar;
// Tracer hazır olana kadar bekler. Cleanup'ta önce Tracer, sonra lab kapanır.
func traceLab(t *testing.T, m *lab.Manager, topo *model.Topology) (*trace.Tracer, <-chan trace.Event) {
	t.Helper()
	tr := trace.New()
	stopAttach := trace.Attach(m, tr)
	deployCleanup(t, m, topo) // Destroy cleanup'u kaydeder (LIFO: aşağıdaki önce çalışır)
	t.Cleanup(func() {
		stopAttach()
		tr.Close()
	})
	deadline := time.Now().Add(10 * time.Second)
	for !tr.Running(topo.ID) {
		if err := tr.LastError(topo.ID); err != nil {
			t.Fatalf("Tracer başlatılamadı: %v", err)
		}
		if time.Now().After(deadline) {
			t.Fatal("Tracer başlamadı")
		}
		time.Sleep(20 * time.Millisecond)
	}
	ch, cancel := tr.Subscribe()
	t.Cleanup(cancel)
	return tr, ch
}

// drain kanal 400 ms sessiz kalana kadar olayları toplar, zamana göre sıralar.
func drain(ch <-chan trace.Event) []trace.Event {
	var out []trace.Event
	for {
		select {
		case ev := <-ch:
			out = append(out, ev)
		case <-time.After(400 * time.Millisecond):
			sort.SliceStable(out, func(i, j int) bool { return out[i].Time.Before(out[j].Time) })
			return out
		}
	}
}

func evStr(e trace.Event) string {
	return fmt.Sprintf("%s %s->%s %s seq=%d ttl=%d", e.LinkID, e.From, e.To, e.Type, e.Seq, e.TTL)
}

func dump(evs []trace.Event) string {
	var b strings.Builder
	for _, e := range evs {
		b.WriteString(evStr(e) + "\n")
	}
	return b.String()
}

func traceExec(t *testing.T, r rt.Runtime, h rt.Handle, cmd ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, errb, code, err := r.Exec(ctx, h, cmd)
	if err != nil {
		t.Fatalf("%v: %v", cmd, err)
	}
	if code != 0 {
		t.Fatalf("%v çıkış %d: %s%s", cmd, code, out, errb)
	}
	return string(out)
}

// expectPingPath her echo seq'i için 4 olayın beklenen sırada olduğunu doğrular.
// hops: [ilk link, ikinci link] ve düğümler [src, mid, dst].
func expectPingPath(t *testing.T, evs []trace.Event, links [2]string, nodes [3]string, count int) {
	t.Helper()
	bySeq := map[uint16][]trace.Event{}
	var seqs []int
	for _, e := range evs {
		if e.Type != trace.TypeEchoRequest && e.Type != trace.TypeEchoReply {
			continue
		}
		if len(bySeq[e.Seq]) == 0 {
			seqs = append(seqs, int(e.Seq))
		}
		bySeq[e.Seq] = append(bySeq[e.Seq], e)
	}
	if len(seqs) != count {
		t.Fatalf("%d seq bekleniyordu, %d görüldü:\n%s", count, len(seqs), dump(evs))
	}
	want := []string{
		fmt.Sprintf("%s %s->%s echo-request", links[0], nodes[0], nodes[1]),
		fmt.Sprintf("%s %s->%s echo-request", links[1], nodes[1], nodes[2]),
		fmt.Sprintf("%s %s->%s echo-reply", links[1], nodes[2], nodes[1]),
		fmt.Sprintf("%s %s->%s echo-reply", links[0], nodes[1], nodes[0]),
	}
	for _, seq := range seqs {
		var got []string
		flows := map[string]bool{}
		for _, e := range bySeq[uint16(seq)] {
			got = append(got, fmt.Sprintf("%s %s->%s %s", e.LinkID, e.From, e.To, e.Type))
			flows[e.Flow] = true
		}
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("seq %d olay dizisi:\n got  %v\n want %v", seq, got, want)
		}
		if len(flows) != 1 {
			t.Errorf("seq %d tek flow olmalı: %v", seq, flows)
		}
	}
}

func TestTracePingAndTraceroute(t *testing.T) {
	m, r := newLabManager(t, nil)
	topo := pcRouterPCTopo("labtr-a")
	_, ch := traceLab(t, m, topo)
	pc1 := labHandle(t, m, topo.ID, "pc1")

	t.Run("ping", func(t *testing.T) {
		traceExec(t, r, pc1, "ping", "-c", "2", "-i", "0.3", "-W", "3", "10.1.2.10")
		evs := drain(ch)
		t.Logf("ping olayları:\n%s", dump(evs))
		expectPingPath(t, evs, [2]string{"l1", "l2"}, [3]string{"pc1", "r1", "pc2"}, 2)
	})

	t.Run("traceroute-udp", func(t *testing.T) {
		if !haveTraceroute(t) {
			t.Skip("traceroute yok")
		}
		drain(ch)
		traceExec(t, r, pc1, "traceroute", "-n", "-N", "1", "-q1", "-w1", "-m", "5", "10.1.2.10")
		evs := drain(ch)
		t.Logf("traceroute olayları:\n%s", dump(evs))
		checkUDPTraceroute(t, evs, "l1", "l2", "pc1", "r1", "pc2")
	})

	t.Run("traceroute-icmp", func(t *testing.T) {
		if !haveTraceroute(t) {
			t.Skip("traceroute yok")
		}
		drain(ch)
		traceExec(t, r, pc1, "traceroute", "-I", "-n", "-N", "1", "-q1", "-w1", "-m", "5", "10.1.2.10")
		evs := drain(ch)
		t.Logf("traceroute -I olayları:\n%s", dump(evs))
		flows := map[string]bool{}
		var te int
		for _, e := range evs {
			flows[e.Flow] = true
			if e.Type == trace.TypeTimeExceeded {
				te++
				if e.LinkID != "l1" || e.From != "r1" || e.To != "pc1" {
					t.Errorf("time-exceeded yanlış: %s", evStr(e))
				}
			}
		}
		if te != 1 {
			t.Errorf("1 time-exceeded bekleniyordu, %d:\n%s", te, dump(evs))
		}
		if len(flows) != 1 {
			t.Errorf("tüm ICMP traceroute olayları tek flow olmalı: %v", flows)
		}
	})
}

// checkUDPTraceroute 2 hoplu UDP traceroute olay beklentilerini doğrular.
func checkUDPTraceroute(t *testing.T, evs []trace.Event, l1, l2, src, mid, dst string) {
	t.Helper()
	var probes []trace.Event // l1'deki udp-probe'lar (kaynaktan çıkanlar), dport = Seq
	for _, e := range evs {
		if e.Type == trace.TypeUDPProbe && e.LinkID == l1 && e.From == src {
			probes = append(probes, e)
		}
	}
	if len(probes) < 2 {
		t.Fatalf("en az 2 probe bekleniyordu:\n%s", dump(evs))
	}
	p1, p2 := probes[0], probes[1]
	if p1.TTL != 1 || p2.TTL != 2 {
		t.Fatalf("probe TTL'leri 1,2 bekleniyordu: %d,%d", p1.TTL, p2.TTL)
	}
	// Her probe kendi flow'una sahiptir (traceroute probe başına kaynak portu
	// değiştirir); yanıtlar iç başlıktan türetilen flow ile probe'a eşleşir.
	forSeq := func(p trace.Event) (out []trace.Event) {
		for _, e := range evs {
			if e.Seq == p.Seq && e.Flow == p.Flow {
				out = append(out, e)
			}
		}
		return
	}
	// TTL=1 probe: yalnızca ilk linkte; time-exceeded mid->src.
	var got1 []string
	for _, e := range forSeq(p1) {
		got1 = append(got1, fmt.Sprintf("%s %s->%s %s ttl=%d", e.LinkID, e.From, e.To, e.Type, e.TTL))
	}
	if len(got1) != 2 || got1[0] != fmt.Sprintf("%s %s->%s udp-probe ttl=1", l1, src, mid) ||
		!strings.HasPrefix(got1[1], fmt.Sprintf("%s %s->%s time-exceeded", l1, mid, src)) {
		t.Errorf("TTL=1 probe olayları: %v", got1)
	}
	// TTL=2 probe: iki linkte; ardından hedeften dest-unreachable (port) geri döner.
	var got2 []string
	for _, e := range forSeq(p2) {
		got2 = append(got2, fmt.Sprintf("%s %s->%s %s ttl=%d", e.LinkID, e.From, e.To, e.Type, e.TTL))
	}
	want2 := []string{
		fmt.Sprintf("%s %s->%s udp-probe ttl=2", l1, src, mid),
		fmt.Sprintf("%s %s->%s udp-probe ttl=1", l2, mid, dst),
		fmt.Sprintf("%s %s->%s dest-unreachable ttl=64", l2, dst, mid),
		fmt.Sprintf("%s %s->%s dest-unreachable ttl=63", l1, mid, src),
	}
	if strings.Join(got2, "|") != strings.Join(want2, "|") {
		t.Errorf("TTL=2 probe olayları:\n got  %v\n want %v", got2, want2)
	}
}

func TestTraceSwitch(t *testing.T) {
	m, r := newLabManager(t, nil)
	topo := &model.Topology{ID: "labtr-b", Name: "b",
		Nodes: []model.Node{
			labNode("pc1", model.KindPC, nil, labIf("eth0", "10.3.0.1/24")),
			labNode("pc2", model.KindPC, nil, labIf("eth0", "10.3.0.2/24")),
			labNode("sw1", model.KindSwitch, nil, labIf("p1", ""), labIf("p2", "")),
		},
		Links: []model.Link{
			labLink("l1", "pc1", "eth0", "sw1", "p1"),
			labLink("l2", "sw1", "p2", "pc2", "eth0"),
		},
	}
	_, ch := traceLab(t, m, topo)
	traceExec(t, r, labHandle(t, m, topo.ID, "pc1"), "ping", "-c", "2", "-i", "0.3", "-W", "3", "10.3.0.2")
	evs := drain(ch)
	t.Logf("switch ping olayları:\n%s", dump(evs))
	expectPingPath(t, evs, [2]string{"l1", "l2"}, [3]string{"pc1", "sw1", "pc2"}, 2)
}
