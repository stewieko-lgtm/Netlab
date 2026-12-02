package lab

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/lab/fakeplumb"
	"github.com/stewieko-lgtm/netlab/internal/model"
	"github.com/stewieko-lgtm/netlab/internal/netplumb"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
	"github.com/stewieko-lgtm/netlab/internal/runtime/fake"
)

var errBoom = errors.New("boom")

func node(id string, kind model.NodeKind, ifs ...model.Interface) model.Node {
	return model.Node{ID: id, Name: id, Kind: kind, Interfaces: ifs}
}

func ifc(name, ip string) model.Interface { return model.Interface{Name: name, IPv4: ip} }

func link(id, a, ai, b, bi string) model.Link {
	return model.Link{ID: id, A: model.Endpoint{NodeID: a, Interface: ai}, B: model.Endpoint{NodeID: b, Interface: bi}}
}

// pcRouterPC: pc1 - r1 - pc2 (iki alt ağ, gateway'li).
func pcRouterPC(id string) *model.Topology {
	pc1 := node("pc1", model.KindPC, ifc("eth0", "10.0.1.10/24"))
	pc1.Config = map[string]string{"gateway": "10.0.1.1"}
	pc2 := node("pc2", model.KindPC, ifc("eth0", "10.0.2.10/24"))
	pc2.Config = map[string]string{"gateway": "10.0.2.1"}
	return &model.Topology{ID: id, Name: id,
		Nodes: []model.Node{pc1, node("r1", model.KindRouter, ifc("eth0", "10.0.1.1/24"), ifc("eth1", "10.0.2.1/24")), pc2},
		Links: []model.Link{link("l1", "pc1", "eth0", "r1", "eth0"), link("l2", "r1", "eth1", "pc2", "eth0")},
	}
}

func newMgr(uplink string) (*Manager, *fake.Runtime, *fakeplumb.Plumber) {
	r, p := fake.New(), fakeplumb.New()
	return New(r, p, uplink), r, p
}

func idx(calls []fakeplumb.Call, method string) int {
	for i, c := range calls {
		if c.Method == method {
			return i
		}
	}
	return -1
}

func TestDeployOrderAndState(t *testing.T) {
	m, r, p := newMgr("eth0")
	topo := pcRouterPC("lab1")
	if err := m.Deploy(context.Background(), topo); err != nil {
		t.Fatal(err)
	}
	st, ok := m.State("lab1")
	if !ok || st.Status != StatusRunning || st.StartedAt.IsZero() {
		t.Fatalf("durum: %+v", st)
	}
	// Her düğüm için Create, Start'tan önce.
	seen := map[string]string{}
	for _, c := range r.Calls() {
		switch c.Method {
		case "Create":
			seen[c.Handle.NodeID] = "created"
		case "Start":
			if seen[c.Handle.NodeID] != "created" {
				t.Errorf("%s: Start, Create'ten önce", c.Handle.NodeID)
			}
			seen[c.Handle.NodeID] = "started"
		case "NetnsPath":
			if seen[c.Handle.NodeID] != "started" {
				t.Errorf("%s: NetnsPath, Start'tan önce", c.Handle.NodeID)
			}
		}
	}
	// Tesisat sırası: linkler < adresler < yönlendirme.
	calls := p.Calls()
	if !(idx(calls, "CreateVethPair") < idx(calls, "SetAddr") && idx(calls, "SetAddr") < idx(calls, "SetDefaultRoute")) {
		t.Errorf("tesisat sırası yanlış: %+v", calls)
	}
	if n := len(p.CallsTo("CreateVethPair")); n != 2 {
		t.Errorf("CreateVethPair=%d", n)
	}
	if n := len(p.CallsTo("SetAddr")); n != 4 {
		t.Errorf("SetAddr=%d", n)
	}
	if n := len(p.CallsTo("SetDefaultRoute")); n != 2 {
		t.Errorf("SetDefaultRoute=%d", n)
	}
	// ip_forward yalnızca router'da.
	sc := p.CallsTo("SetSysctl")
	if len(sc) != 1 || sc[0].Args[1] != "net.ipv4.ip_forward" || sc[0].Args[2] != "1" || sc[0].Args[0] != st.Nodes["r1"].NetnsPath {
		t.Errorf("sysctl: %+v", sc)
	}
	for id, n := range st.Nodes {
		if n.Status != StatusRunning || n.NetnsPath == "" || n.Handle.ID == "" {
			t.Errorf("düğüm %s: %+v", id, n)
		}
	}
	// Her linkte yakalama noktası.
	for id, ls := range st.Links {
		if ls.Capture.Netns == "" || ls.Capture.Ifname == "" {
			t.Errorf("link %s yakalama noktası yok: %+v", id, ls)
		}
	}
	l1 := st.Links["l1"]
	if l1.Capture.Netns != st.Nodes["pc1"].NetnsPath || l1.Capture.Ifname != "eth0" || len(l1.HostIfs) != 0 {
		t.Errorf("l1: %+v", l1)
	}
	if got, ok := m.State("yok"); ok {
		t.Errorf("olmayan lab: %+v", got)
	}
	if l := m.List(); len(l) != 1 || l[0].ID != "lab1" {
		t.Errorf("List: %+v", l)
	}
}

func TestStateIsCopy(t *testing.T) {
	m, _, _ := newMgr("eth0")
	if err := m.Deploy(context.Background(), pcRouterPC("lab1")); err != nil {
		t.Fatal(err)
	}
	st, _ := m.State("lab1")
	delete(st.Nodes, "pc1")
	st.Warnings = append(st.Warnings, "x")
	again, _ := m.State("lab1")
	if _, ok := again.Nodes["pc1"]; !ok || len(again.Warnings) != 0 {
		t.Fatal("State bir kopya değil")
	}
}

func TestLinkSelection(t *testing.T) {
	m, _, p := newMgr("eth0")
	topo := &model.Topology{ID: "lab2", Name: "lab2",
		Nodes: []model.Node{
			node("pc1", model.KindPC, ifc("eth0", "10.255.0.10/24")),
			node("pc2", model.KindPC, ifc("eth0", ""), ifc("eth1", "")),
			node("pc3", model.KindPC, ifc("eth0", "")),
			node("sw1", model.KindSwitch, ifc("p1", ""), ifc("p2", ""), ifc("p3", "")),
			node("sw2", model.KindSwitch, ifc("p1", ""), ifc("p2", "")),
			node("net", model.KindInternet, ifc("nat0", "")),
		},
		Links: []model.Link{
			link("l1", "pc1", "eth0", "sw1", "p1"), // cihaz-bridge (cihaz A)
			link("l2", "sw1", "p2", "pc2", "eth0"), // bridge-cihaz (cihaz B)
			link("l3", "sw1", "p3", "sw2", "p1"),   // bridge-bridge
			link("l4", "sw2", "p2", "net", "nat0"), // bridge-internet
			link("l5", "pc2", "eth1", "pc3", "eth0"),
		},
	}
	if err := m.Deploy(context.Background(), topo); err != nil {
		t.Fatal(err)
	}
	st, _ := m.State("lab2")
	nm := netplumb.NewNamer("lab2")
	if n := len(p.CallsTo("CreateBridge")); n != 2 {
		t.Errorf("CreateBridge=%d (iki switch)", n)
	}
	si := p.CallsTo("SetupInternet")
	if len(si) != 1 || si[0].Args[0] != nm.Bridge("net") || si[0].Args[1] != "10.255.0.1/24" || si[0].Args[2] != "eth0" {
		t.Errorf("SetupInternet: %+v", si)
	}
	if n := len(p.CallsTo("AttachToBridge")); n != 2 {
		t.Errorf("AttachToBridge=%d", n)
	}
	if n := len(p.CallsTo("ConnectBridges")); n != 2 {
		t.Errorf("ConnectBridges=%d", n)
	}
	if n := len(p.CallsTo("CreateVethPair")); n != 1 {
		t.Errorf("CreateVethPair=%d", n)
	}
	l1 := st.Links["l1"]
	if l1.Endpoints[1].NetnsPath != HostNetns || l1.Endpoints[1].Ifname != nm.Veth("sw1", "p1") ||
		l1.Capture != (Capture{Netns: st.Nodes["pc1"].NetnsPath, Ifname: "eth0"}) {
		t.Errorf("l1: %+v", l1)
	}
	l2 := st.Links["l2"] // cihaz uç B
	if l2.Endpoints[0].Ifname != nm.Veth("sw1", "p2") || l2.Endpoints[1].NetnsPath != st.Nodes["pc2"].NetnsPath ||
		l2.Capture.Netns != st.Nodes["pc2"].NetnsPath {
		t.Errorf("l2: %+v", l2)
	}
	l3 := st.Links["l3"]
	if len(l3.HostIfs) != 2 || l3.Capture != (Capture{Netns: HostNetns, Ifname: nm.Veth("sw1", "p3")}) {
		t.Errorf("l3: %+v", l3)
	}
	l4 := st.Links["l4"]
	if l4.Endpoints[1].Ifname != nm.Veth("net", "nat0") {
		t.Errorf("l4: %+v", l4)
	}
	if st.Nodes["sw1"].Bridge != nm.Bridge("sw1") || st.Nodes["net"].Bridge != nm.Bridge("net") {
		t.Errorf("bridge adları: %+v", st.Nodes)
	}
	// Adlar önekli ve çakışmasız.
	seen := map[string]bool{}
	for _, name := range p.Resources() {
		if !strings.HasPrefix(name, nm.Prefix()) || seen[name] {
			t.Errorf("kaynak adı %q", name)
		}
		seen[name] = true
	}
}

func TestInternetSubnetAndUplink(t *testing.T) {
	m, _, p := newMgr("") // uplink boş: UplinkInterface() kullanılmalı
	p.Uplink = "enp3s0"
	inet := node("net", model.KindInternet, ifc("nat0", ""))
	inet.Config = map[string]string{"subnet": "192.168.77.0/24"}
	topo := &model.Topology{ID: "lab3", Name: "x", Nodes: []model.Node{inet}}
	if err := m.Deploy(context.Background(), topo); err != nil {
		t.Fatal(err)
	}
	si := p.CallsTo("SetupInternet")[0]
	if si.Args[1] != "192.168.77.1/24" || si.Args[2] != "enp3s0" {
		t.Errorf("SetupInternet: %+v", si)
	}
	inet.Config["subnet"] = "bozuk"
	if err := m.Destroy(context.Background(), "lab3"); err != nil {
		t.Fatal(err)
	}
	if err := m.Deploy(context.Background(), topo); err == nil || !strings.Contains(err.Error(), "subnet") {
		t.Errorf("geçersiz subnet kabul edildi: %v", err)
	}
}

func TestRollbackOnRuntimeFailure(t *testing.T) {
	m, r, p := newMgr("eth0")
	r.SetFail("Start:pc2", errBoom)
	err := m.Deploy(context.Background(), pcRouterPC("lab4"))
	if !errors.Is(err, errBoom) {
		t.Fatalf("hata: %v", err)
	}
	if hs, _ := r.List(context.Background(), "lab4"); len(hs) != 0 {
		t.Errorf("artık düğüm: %+v", hs)
	}
	st, _ := m.State("lab4")
	if st.Status != StatusError || !strings.Contains(st.Error, "boom") || st.Nodes["pc2"].Status != StatusError {
		t.Errorf("durum: %+v", st)
	}
	if len(p.Teardowns()) != 1 || len(p.CallsTo("CreateVethPair")) != 0 {
		t.Errorf("teardown=%v", p.Teardowns())
	}
	// Hata giderilince yeniden deploy olur.
	r.SetFail("Start:pc2", nil)
	if err := m.Deploy(context.Background(), pcRouterPC("lab4")); err != nil {
		t.Fatalf("yeniden deploy: %v", err)
	}
}

func TestRollbackOnPlumbFailure(t *testing.T) {
	for _, key := range []string{"AttachToBridge", "SetAddr", "SetSysctl", "ConnectBridges", "CreateBridge:" + netplumb.NewNamer("lab5").Bridge("sw2")} {
		t.Run(key, func(t *testing.T) {
			m, r, p := newMgr("eth0")
			p.SetFail(key, errBoom)
			topo := &model.Topology{ID: "lab5", Name: "x",
				Nodes: []model.Node{
					node("pc1", model.KindPC, ifc("eth0", "10.255.0.10/24")),
					node("r1", model.KindRouter, ifc("eth0", "")),
					node("sw1", model.KindSwitch, ifc("p1", ""), ifc("p2", ""), ifc("p3", "")),
					node("sw2", model.KindSwitch, ifc("p1", ""), ifc("p2", "")),
					node("net", model.KindInternet, ifc("nat0", "")),
				},
				Links: []model.Link{
					link("l1", "pc1", "eth0", "sw1", "p1"),
					link("l2", "sw1", "p2", "sw2", "p1"),
					link("l3", "sw1", "p3", "net", "nat0"),
					link("l4", "r1", "eth0", "sw2", "p2"),
				},
			}
			err := m.Deploy(context.Background(), topo)
			if !errors.Is(err, errBoom) {
				t.Fatalf("hata: %v", err)
			}
			if hs, _ := r.List(context.Background(), "lab5"); len(hs) != 0 {
				t.Errorf("artık düğüm: %+v", hs)
			}
			if res := p.Resources(); len(res) != 0 {
				t.Errorf("artık kaynak: %v", res)
			}
			if p.InternetClosed() != len(p.CallsTo("SetupInternet")) {
				t.Errorf("internet kapatılmadı: kapanan=%d kurulan=%d", p.InternetClosed(), len(p.CallsTo("SetupInternet")))
			}
		})
	}
}

func TestRollbackWorksAfterCanceledContext(t *testing.T) {
	m, r, p := newMgr("eth0")
	ctx, cancel := context.WithCancel(context.Background())
	p.SetFail("CreateVethPair", errors.New("iptal"))
	r.SetExecFunc(nil)
	go func() { time.Sleep(0); cancel() }()
	_ = m.Deploy(ctx, pcRouterPC("lab6"))
	if hs, _ := r.List(context.Background(), "lab6"); len(hs) != 0 {
		t.Errorf("artık düğüm: %+v", hs)
	}
}

func TestDestroyIdempotent(t *testing.T) {
	m, r, p := newMgr("eth0")
	ctx := context.Background()
	if err := m.Deploy(ctx, pcRouterPC("lab7")); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := m.Destroy(ctx, "lab7"); err != nil {
			t.Fatalf("Destroy #%d: %v", i, err)
		}
	}
	if hs, _ := r.List(ctx, "lab7"); len(hs) != 0 {
		t.Errorf("artık: %+v", hs)
	}
	st, ok := m.State("lab7")
	if !ok || st.Status != StatusStopped || len(st.Links) != 0 {
		t.Errorf("durum: %+v", st)
	}
	for id, n := range st.Nodes {
		if n.Status != StatusStopped || n.Handle.ID != "" {
			t.Errorf("düğüm %s: %+v", id, n)
		}
	}
	if err := m.Destroy(ctx, "hic-yok"); err != nil {
		t.Fatalf("bilinmeyen lab: %v", err)
	}
	if _, ok := m.State("hic-yok"); ok {
		t.Error("deploy edilmemiş lab görünür oldu")
	}
	if err := m.Destroy(ctx, "../x"); err == nil {
		t.Error("geçersiz kimlik kabul edildi")
	}
	_ = p
	// Yıkıldıktan sonra yeniden deploy edilebilir.
	if err := m.Deploy(ctx, pcRouterPC("lab7")); err != nil {
		t.Fatalf("yeniden deploy: %v", err)
	}
}

func TestDestroyContinuesOnPartialFailure(t *testing.T) {
	m, r, p := newMgr("eth0")
	ctx := context.Background()
	if err := m.Deploy(ctx, pcRouterPC("lab8")); err != nil {
		t.Fatal(err)
	}
	r.SetFail("Remove:pc1", errBoom)
	p.SetFail("Teardown", errors.New("tesisat"))
	err := m.Destroy(ctx, "lab8")
	if !errors.Is(err, errBoom) || !strings.Contains(err.Error(), "tesisat") {
		t.Fatalf("hata birleştirilmedi: %v", err)
	}
	// Diğer düğümler yine de kaldırıldı.
	hs, _ := r.List(ctx, "lab8")
	if len(hs) != 1 || hs[0].NodeID != "pc1" {
		t.Errorf("kalanlar: %+v", hs)
	}
	if st, _ := m.State("lab8"); st.Status != StatusError {
		t.Errorf("durum: %v", st.Status)
	}
	// Hata giderilince tekrar Destroy temizler.
	r.SetFail("Remove:pc1", nil)
	p.SetFail("Teardown", nil)
	if err := m.Destroy(ctx, "lab8"); err != nil {
		t.Fatal(err)
	}
	if hs, _ := r.List(ctx, "lab8"); len(hs) != 0 {
		t.Errorf("kalanlar: %+v", hs)
	}
}

func TestDestroyRemovesOrphansFoundByList(t *testing.T) {
	m, r, _ := newMgr("eth0")
	ctx := context.Background()
	// Bellekte durum yok ama runtime'da lab'a ait düğüm var.
	h, _ := r.Create(ctx, rt.NodeSpec{LabID: "lab9", NodeID: "pc1", Kind: model.KindPC})
	if err := m.Destroy(ctx, "lab9"); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.State(h); ok {
		t.Error("artık düğüm silinmedi")
	}
}

func TestAlreadyDeployed(t *testing.T) {
	m, _, _ := newMgr("eth0")
	ctx := context.Background()
	if err := m.Deploy(ctx, pcRouterPC("lab10")); err != nil {
		t.Fatal(err)
	}
	if err := m.Deploy(ctx, pcRouterPC("lab10")); !errors.Is(err, ErrAlreadyDeployed) {
		t.Fatalf("beklenen ErrAlreadyDeployed: %v", err)
	}
	if st, _ := m.State("lab10"); st.Status != StatusRunning {
		t.Errorf("ikinci Deploy çalışan labı bozdu: %v", st.Status)
	}
}

func TestInvalidTopology(t *testing.T) {
	m, r, _ := newMgr("eth0")
	topo := pcRouterPC("lab11")
	topo.Links[0].A.Interface = "yok"
	if err := m.Deploy(context.Background(), topo); err == nil {
		t.Fatal("geçersiz topoloji kabul edildi")
	}
	if len(r.Calls()) != 0 {
		t.Error("geçersiz topoloji runtime'a ulaştı")
	}
	if err := m.Deploy(context.Background(), nil); err == nil {
		t.Fatal("nil kabul edildi")
	}
}

func dhcpTopo(id string) *model.Topology {
	return &model.Topology{ID: id, Name: id,
		Nodes: []model.Node{node("pc1", model.KindPC, ifc("eth0", "dhcp"), ifc("eth1", "10.1.1.2/24")), node("sw1", model.KindSwitch, ifc("p1", ""))},
		Links: []model.Link{link("l1", "pc1", "eth0", "sw1", "p1")},
	}
}

func TestDHCPWarning(t *testing.T) {
	m, r, p := newMgr("eth0")
	r.SetExecFunc(func(h rt.Handle, cmd []string) ([]byte, []byte, int, error) {
		return nil, []byte("sh: not found"), 127, nil
	})
	if err := m.Deploy(context.Background(), dhcpTopo("lab12")); err != nil {
		t.Fatalf("DHCP hatası Deploy'u düşürmemeli: %v", err)
	}
	st, _ := m.State("lab12")
	if st.Status != StatusRunning {
		t.Fatalf("durum %v", st.Status)
	}
	var dh, unlinked int
	for _, w := range st.Warnings {
		if strings.Contains(w, "DHCP") && strings.Contains(w, "pc1/eth0") {
			dh++
		}
		if strings.Contains(w, "pc1/eth1") && strings.Contains(w, "bağlı değil") {
			unlinked++
		}
	}
	if dh != 1 || unlinked != 1 {
		t.Errorf("uyarılar: %v", st.Warnings)
	}
	for _, c := range p.CallsTo("SetAddr") {
		t.Errorf("bağlı olmayan/dhcp arayüze SetAddr: %+v", c)
	}
	// udhcpc önce, dhclient yedek denenir.
	var cmds []string
	for _, c := range r.CallsTo("Exec") {
		cmds = append(cmds, c.Cmd[0])
	}
	if strings.Join(cmds, ",") != "udhcpc,dhclient" {
		t.Errorf("Exec sırası: %v", cmds)
	}
}

func TestDHCPSuccessNoWarning(t *testing.T) {
	m, r, _ := newMgr("eth0")
	r.SetExecFunc(func(h rt.Handle, cmd []string) ([]byte, []byte, int, error) {
		if cmd[0] == "udhcpc" && strings.Join(cmd[1:], " ") == "-i eth0 -q -n" {
			return nil, nil, 0, nil
		}
		return nil, nil, 1, nil
	})
	topo := dhcpTopo("lab13")
	topo.Nodes[0].Interfaces = topo.Nodes[0].Interfaces[:1]
	if err := m.Deploy(context.Background(), topo); err != nil {
		t.Fatal(err)
	}
	if st, _ := m.State("lab13"); len(st.Warnings) != 0 {
		t.Errorf("uyarı olmamalı: %v", st.Warnings)
	}
}

func TestEvents(t *testing.T) {
	m, _, _ := newMgr("eth0")
	ch, cancel := m.Subscribe()
	defer cancel()
	ctx := context.Background()
	if err := m.Deploy(ctx, pcRouterPC("lab14")); err != nil {
		t.Fatal(err)
	}
	if err := m.Destroy(ctx, "lab14"); err != nil {
		t.Fatal(err)
	}
	var lab []string
	nodeRunning := map[string]bool{}
	nodeStopped := map[string]bool{}
	for len(ch) > 0 {
		ev := <-ch
		if ev.LabID != "lab14" || ev.Time.IsZero() {
			t.Fatalf("olay: %+v", ev)
		}
		switch ev.Type {
		case EventLabStatus:
			lab = append(lab, ev.Status)
		case EventNodeStatus:
			if ev.Status == "running" {
				nodeRunning[ev.NodeID] = true
			}
			if ev.Status == "stopped" {
				nodeStopped[ev.NodeID] = true
			}
		default:
			t.Fatalf("tür: %q", ev.Type)
		}
	}
	if strings.Join(lab, ",") != "deploying,running,stopped" {
		t.Errorf("lab olayları: %v", lab)
	}
	if len(nodeRunning) != 3 || len(nodeStopped) != 3 {
		t.Errorf("düğüm olayları: %v %v", nodeRunning, nodeStopped)
	}
}

func TestEventsOnFailure(t *testing.T) {
	m, r, _ := newMgr("eth0")
	r.SetFail("Start:pc1", errBoom)
	ch, cancel := m.Subscribe()
	defer cancel()
	_ = m.Deploy(context.Background(), pcRouterPC("lab15"))
	var lab []string
	for len(ch) > 0 {
		if ev := <-ch; ev.Type == EventLabStatus {
			lab = append(lab, ev.Status)
		}
	}
	if strings.Join(lab, ",") != "deploying,error" {
		t.Errorf("lab olayları: %v", lab)
	}
}

func TestSlowSubscriberDoesNotBlock(t *testing.T) {
	m, _, _ := newMgr("eth0")
	_, cancel := m.Subscribe() // hiç okunmayan abone
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 40; i++ {
			topo := pcRouterPC("lab16")
			if err := m.Deploy(context.Background(), topo); err != nil {
				t.Error(err)
				return
			}
			_ = m.Destroy(context.Background(), "lab16")
		}
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("yavaş abone Deploy'u bloke etti")
	}
	if m.DroppedEvents() == 0 {
		t.Error("atılan olay sayacı artmadı")
	}
}

func TestCleanup(t *testing.T) {
	m, r, p := newMgr("eth0")
	ctx := context.Background()
	// Çalışan bir lab (korunmalı) ve yetim bir lab.
	if err := m.Deploy(ctx, pcRouterPC("canli")); err != nil {
		t.Fatal(err)
	}
	h, _ := r.Create(ctx, rt.NodeSpec{LabID: "yetim", NodeID: "pc1", Kind: model.KindPC})
	orphan := netplumb.NewNamer("yetim").Prefix()
	live := netplumb.NewNamer("canli").Prefix()
	p.SetPrefixes(orphan, live, "nlzzzz", "nl00000000")
	if err := m.Cleanup(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.State(h); ok {
		t.Error("yetim düğüm silinmedi")
	}
	if hs, _ := r.List(ctx, "canli"); len(hs) != 3 {
		t.Errorf("çalışan lab etkilendi: %+v", hs)
	}
	got := map[string]bool{}
	for _, tp := range p.Teardowns() {
		got[tp] = true
	}
	if !got[orphan] || !got["nl00000000"] || got[live] || got["nlzzzz"] {
		t.Errorf("Teardown önekleri: %v", p.Teardowns())
	}
	// Cleanup hatasını birleştirir.
	r.SetFail("ListAll", errBoom)
	if err := m.Cleanup(ctx); !errors.Is(err, errBoom) {
		t.Errorf("hata: %v", err)
	}
}

func TestCleanupWithoutState(t *testing.T) {
	// Yeni süreç: Manager boş; runtime'da ve host'ta artıklar var.
	r, p := fake.New(), fakeplumb.New()
	ctx := context.Background()
	h, _ := r.Create(ctx, rt.NodeSpec{LabID: "eski", NodeID: "pc1", Kind: model.KindPC})
	pre := netplumb.NewNamer("eski").Prefix()
	_ = p.CreateBridge(pre + "b1234")
	p.SetPrefixes(pre)
	if err := New(r, p, "eth0").Cleanup(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.State(h); ok || len(p.Resources()) != 0 {
		t.Errorf("artık kaldı: %v", p.Resources())
	}
}

func TestConcurrentLabs(t *testing.T) {
	m, _, p := newMgr("eth0")
	var wg sync.WaitGroup
	for _, id := range []string{"a1", "a2", "a3", "a4"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx := context.Background()
			if err := m.Deploy(ctx, pcRouterPC(id)); err != nil {
				t.Error(err)
			}
			_, _ = m.State(id)
			_ = m.List()
		}()
	}
	wg.Wait()
	if l := m.List(); len(l) != 4 {
		t.Fatalf("List: %d", len(l))
	}
	for _, id := range []string{"a1", "a2", "a3", "a4"} {
		wg.Add(1)
		go func() { defer wg.Done(); _ = m.Destroy(context.Background(), id) }()
	}
	wg.Wait()
	if len(p.Resources()) != 0 {
		t.Errorf("artık: %v", p.Resources())
	}
}

// slowStartRuntime Start'ı bağlam iptal edilene kadar bekleten sahte runtime'dır.
type slowStartRuntime struct {
	*fake.Runtime
	started chan struct{}
	once    sync.Once
}

func (s *slowStartRuntime) Start(ctx context.Context, h rt.Handle) error {
	s.once.Do(func() { close(s.started) })
	<-ctx.Done()
	return ctx.Err()
}

func TestDestroyCancelsInFlightDeploy(t *testing.T) {
	sr := &slowStartRuntime{Runtime: fake.New(), started: make(chan struct{})}
	p := fakeplumb.New()
	m := New(sr, p, "eth0")
	done := make(chan error, 1)
	go func() { done <- m.Deploy(context.Background(), pcRouterPC("lab-cancel")) }()
	select {
	case <-sr.started:
	case <-time.After(5 * time.Second):
		t.Fatal("Start çağrılmadı")
	}
	destroyed := make(chan error, 1)
	go func() { destroyed <- m.Destroy(context.Background(), "lab-cancel") }()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("Deploy hatası = %v, context.Canceled bekleniyordu", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Deploy iptal edilmedi")
	}
	select {
	case err := <-destroyed:
		if err != nil {
			t.Errorf("Destroy: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Destroy dönmedi")
	}
	if hs, _ := sr.List(context.Background(), "lab-cancel"); len(hs) != 0 {
		t.Errorf("artık düğüm: %+v", hs)
	}
	if st, _ := m.State("lab-cancel"); st.Status != StatusStopped {
		t.Errorf("durum = %s, stopped bekleniyordu", st.Status)
	}
	// Deploy bittikten sonra tekrar deploy edilebilmeli (iptal kalıntısı yok).
	m2 := New(fake.New(), fakeplumb.New(), "eth0")
	if err := m2.Deploy(context.Background(), pcRouterPC("lab-cancel2")); err != nil {
		t.Fatal(err)
	}
}

func TestFirewallWarningSurfaced(t *testing.T) {
	m, _, p := newMgr("eth0")
	p.Warning = "güvenlik duvarı uyarısı"
	topo := &model.Topology{ID: "labfw", Name: "fw",
		Nodes: []model.Node{node("sw1", model.KindSwitch, ifc("p1", ""))}}
	if err := m.Deploy(context.Background(), topo); err != nil {
		t.Fatal(err)
	}
	st, _ := m.State("labfw")
	if len(st.Warnings) != 1 || st.Warnings[0] != "güvenlik duvarı uyarısı" {
		t.Errorf("uyarılar: %v", st.Warnings)
	}
	// switch yoksa uyarı verilmez
	m2, _, p2 := newMgr("eth0")
	p2.Warning = "x"
	if err := m2.Deploy(context.Background(), pcRouterPC("labfw2")); err != nil {
		t.Fatal(err)
	}
	if st, _ := m2.State("labfw2"); len(st.Warnings) != 0 {
		t.Errorf("uyarı olmamalı: %v", st.Warnings)
	}
}
