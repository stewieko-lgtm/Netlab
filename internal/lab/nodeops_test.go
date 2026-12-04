package lab

import (
	"context"
	"errors"
	"testing"

	"github.com/stewieko-lgtm/netlab/internal/lab/fakeplumb"
)

func action(t *testing.T, m *Manager, id, act string, nodes ...string) ([]string, map[string]string) {
	t.Helper()
	acc, rej, err := m.NodeAction(context.Background(), id, act, nodes)
	if err != nil {
		t.Fatal(err)
	}
	m.waitNodeOps(id)
	return acc, rej
}

func linkCalls(p *fakeplumb.Plumber, state string) map[string]int {
	out := map[string]int{}
	for _, c := range p.CallsTo("SetLinkUp") {
		if c.Args[2] == state {
			out[c.Args[0]+"|"+c.Args[1]]++
		}
	}
	return out
}

func TestNodeActionStopStartRestart(t *testing.T) {
	m, r, p := newMgr("eth0")
	ctx := context.Background()
	if err := m.Deploy(ctx, pcRouterPC("na1")); err != nil {
		t.Fatal(err)
	}
	ch, cancel := m.Subscribe()
	defer cancel()
	before, _ := m.State("na1")
	pc1ns, pc2ns := before.Nodes["pc1"].NetnsPath, before.Nodes["pc2"].NetnsPath

	acc, rej := action(t, m, "na1", "stop", "r1")
	if len(acc) != 1 || acc[0] != "r1" || len(rej) != 0 {
		t.Fatalf("stop: %v %v", acc, rej)
	}
	st, _ := m.State("na1")
	if st.Status != StatusRunning {
		t.Errorf("lab durumu: %s", st.Status)
	}
	if n := st.Nodes["r1"]; n.Status != StatusStopped || n.Handle.ID != "" || n.NetnsPath != "" {
		t.Errorf("r1: %+v", n)
	}
	if len(st.Links) != 0 {
		t.Errorf("linkler kalmamalıydı: %v", st.Links)
	}
	if n := len(r.CallsTo("Remove")); n != 1 {
		t.Errorf("Remove=%d", n)
	}
	down := linkCalls(p, "down")
	if down[pc1ns+"|eth0"] != 1 || down[pc2ns+"|eth0"] != 1 || len(down) != 2 {
		t.Errorf("down çağrıları: %v", down)
	}
	if st.Nodes["pc1"].Status != StatusRunning || st.Nodes["pc2"].Status != StatusRunning {
		t.Errorf("pc'ler: %+v", st.Nodes)
	}
	ev := drain(ch)
	if !ev["node.status:r1:stopped"] || !ev["lab.links"] {
		t.Errorf("olaylar: %v", ev)
	}

	vethBefore := len(p.CallsTo("CreateVethPair"))
	addrBefore := len(p.CallsTo("SetAddr"))
	acc, rej = action(t, m, "na1", "start", "r1")
	if len(acc) != 1 || len(rej) != 0 {
		t.Fatalf("start: %v %v", acc, rej)
	}
	st, _ = m.State("na1")
	if n := st.Nodes["r1"]; n.Status != StatusRunning || n.Handle.ID == "" || n.NetnsPath == "" {
		t.Errorf("r1: %+v", n)
	}
	if len(st.Links) != 2 {
		t.Errorf("linkler: %v", st.Links)
	}
	if n := len(p.CallsTo("CreateVethPair")) - vethBefore; n != 2 {
		t.Errorf("yeni veth çiftleri=%d", n)
	}
	// r1: 2 adres + pc1/pc2 yeniden adreslenir: 4.
	if n := len(p.CallsTo("SetAddr")) - addrBefore; n != 4 {
		t.Errorf("SetAddr=%d", n)
	}
	up := linkCalls(p, "up")
	if up[pc1ns+"|eth0"] != 1 || up[pc2ns+"|eth0"] != 1 || up[st.Nodes["r1"].NetnsPath+"|eth0"] != 1 {
		t.Errorf("up çağrıları: %v", up)
	}
	ev = drain(ch)
	if !ev["node.status:r1:running"] || !ev["lab.links"] {
		t.Errorf("olaylar: %v", ev)
	}

	acc, _ = action(t, m, "na1", "restart", "r1")
	if len(acc) != 1 {
		t.Fatalf("restart: %v", acc)
	}
	st, _ = m.State("na1")
	if st.Nodes["r1"].Status != StatusRunning || len(st.Links) != 2 {
		t.Errorf("restart sonrası: %+v", st)
	}
	if n := len(r.CallsTo("Remove")); n != 2 {
		t.Errorf("Remove=%d", n)
	}
	if err := m.Destroy(ctx, "na1"); err != nil {
		t.Fatal(err)
	}
}

func drain(ch <-chan Event) map[string]bool {
	out := map[string]bool{}
	for len(ch) > 0 {
		ev := <-ch
		switch ev.Type {
		case EventNodeStatus:
			out["node.status:"+ev.NodeID+":"+ev.Status] = true
		default:
			out[ev.Type] = true
		}
	}
	return out
}

func TestNodeActionRejections(t *testing.T) {
	m, _, _ := newMgr("eth0")
	topo := pcRouterPC("na2")
	topo.Nodes = append(topo.Nodes, node("sw1", "switch"))
	if err := m.Deploy(context.Background(), topo); err != nil {
		t.Fatal(err)
	}
	acc, rej, err := m.NodeAction(context.Background(), "na2", "start", []string{"pc1", "zz", "sw1", "pc1"})
	if err != nil {
		t.Fatal(err)
	}
	m.waitNodeOps("na2")
	if len(acc) != 0 || rej["pc1"] == "" || rej["zz"] == "" || rej["sw1"] == "" {
		t.Errorf("start: %v %v", acc, rej)
	}
	action(t, m, "na2", "stop", "pc2")
	if _, rej := action(t, m, "na2", "stop", "pc2"); rej["pc2"] == "" {
		t.Errorf("çift stop reddedilmedi: %v", rej)
	}
	if _, _, err := m.NodeAction(context.Background(), "na2", "dans", []string{"pc1"}); !errors.Is(err, ErrInvalidAction) {
		t.Errorf("geçersiz eylem: %v", err)
	}
	if _, _, err := m.NodeAction(context.Background(), "yok", "stop", []string{"pc1"}); !errors.Is(err, ErrNotRunning) {
		t.Errorf("bilinmeyen lab: %v", err)
	}
	if err := m.Destroy(context.Background(), "na2"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.NodeAction(context.Background(), "na2", "stop", []string{"pc1"}); !errors.Is(err, ErrNotRunning) {
		t.Errorf("yıkılmış lab: %v", err)
	}
}

func TestNodeActionBusy(t *testing.T) {
	m, r, _ := newMgr("eth0")
	if err := m.Deploy(context.Background(), pcRouterPC("na3")); err != nil {
		t.Fatal(err)
	}
	e := m.entry("na3")
	e.op.Lock() // sürmekte olan bir işlemi taklit eder: goroutine kuyrukta bekler
	acc, _, err := m.NodeAction(context.Background(), "na3", "stop", []string{"r1"})
	if err != nil || len(acc) != 1 {
		t.Fatalf("%v %v", acc, err)
	}
	acc2, rej, err := m.NodeAction(context.Background(), "na3", "restart", []string{"r1", "pc1"})
	if err != nil {
		t.Fatal(err)
	}
	if rej["r1"] != "meşgul" || len(acc2) != 1 || acc2[0] != "pc1" {
		t.Errorf("eşzamanlı: %v %v", acc2, rej)
	}
	e.op.Unlock()
	m.waitNodeOps("na3")
	st, _ := m.State("na3")
	if st.Nodes["r1"].Status != StatusStopped || st.Nodes["pc1"].Status != StatusRunning {
		t.Errorf("durum: %+v", st.Nodes)
	}
	// Meşgul işareti temizlendi: tekrar başlatılabilir.
	if acc, rej := action(t, m, "na3", "start", "r1"); len(acc) != 1 {
		t.Errorf("start: %v %v", acc, rej)
	}
	_ = r
}

func TestNodeActionPeerStoppedThenStarted(t *testing.T) {
	m, _, p := newMgr("eth0")
	if err := m.Deploy(context.Background(), pcRouterPC("na4")); err != nil {
		t.Fatal(err)
	}
	action(t, m, "na4", "stop", "r1", "pc1")
	v0 := len(p.CallsTo("CreateVethPair"))
	action(t, m, "na4", "start", "pc1") // karşı uç (r1) durdurulmuş: link kurulmaz
	st, _ := m.State("na4")
	if len(p.CallsTo("CreateVethPair")) != v0 || len(st.Links) != 0 || st.Nodes["pc1"].Status != StatusRunning {
		t.Errorf("pc1 start: links=%v", st.Links)
	}
	if len(st.Warnings) != 0 {
		t.Errorf("uyarı: %v", st.Warnings)
	}
	action(t, m, "na4", "start", "r1")
	st, _ = m.State("na4")
	if len(p.CallsTo("CreateVethPair"))-v0 != 2 || len(st.Links) != 2 {
		t.Errorf("r1 start: links=%v", st.Links)
	}
	if st.Status != StatusRunning {
		t.Errorf("lab: %s", st.Status)
	}
}

func TestNodeActionStartFailureAndDestroyCleanup(t *testing.T) {
	m, r, p := newMgr("eth0")
	ctx := context.Background()
	if err := m.Deploy(ctx, pcRouterPC("na5")); err != nil {
		t.Fatal(err)
	}
	action(t, m, "na5", "stop", "r1")
	p.Fail = map[string]error{"CreateVethPair": errBoom}
	action(t, m, "na5", "start", "r1")
	st, _ := m.State("na5")
	if n := st.Nodes["r1"]; n.Status != StatusStopped || n.Error == "" || n.Handle.ID != "" {
		t.Errorf("başarısız start: %+v", n)
	}
	if st.Status != StatusRunning {
		t.Errorf("lab: %s", st.Status)
	}
	p.Fail = nil
	action(t, m, "na5", "stop", "pc1")
	removes := len(r.CallsTo("Remove"))
	if err := m.Destroy(ctx, "na5"); err != nil {
		t.Fatalf("Destroy: %v", err)
	}
	// Yalnızca hâlâ çalışan pc2 yıkımda bırakılır (durdurulanlar çift release edilmez).
	if n := len(r.CallsTo("Remove")) - removes; n != 1 {
		t.Errorf("yıkımda Remove=%d", n)
	}
	st, _ = m.State("na5")
	if st.Status != StatusStopped {
		t.Errorf("lab: %s", st.Status)
	}
	for id, n := range st.Nodes {
		if n.Status != StatusStopped || n.Handle.ID != "" {
			t.Errorf("%s: %+v", id, n)
		}
	}
}

// Başlatmada karşı uçtaki (asenkron yıkılan netns'ten kalmış olabilecek) aynı adlı
// arayüz plugLink öncesi silinir.
func TestNodeActionStartDeletesStalePeerIface(t *testing.T) {
	m, _, p := newMgr("eth0")
	ctx := context.Background()
	if err := m.Deploy(ctx, pcRouterPC("na-del")); err != nil {
		t.Fatal(err)
	}
	st, _ := m.State("na-del")
	pc1ns, pc2ns := st.Nodes["pc1"].NetnsPath, st.Nodes["pc2"].NetnsPath
	if n := len(p.CallsTo("DeleteLink")); n != 0 {
		t.Fatalf("deploy DeleteLink çağırmamalı: %d", n)
	}
	action(t, m, "na-del", "stop", "r1")
	action(t, m, "na-del", "start", "r1")
	got := map[string]bool{}
	for _, c := range p.CallsTo("DeleteLink") {
		got[c.Args[0]+"|"+c.Args[1]] = true
	}
	if len(got) != 2 || !got[pc1ns+"|eth0"] || !got[pc2ns+"|eth0"] {
		t.Errorf("DeleteLink çağrıları: %v", got)
	}
}
