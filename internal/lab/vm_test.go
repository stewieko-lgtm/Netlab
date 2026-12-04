package lab

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/lab/fakeplumb"
	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
	"github.com/stewieko-lgtm/netlab/internal/runtime/fake"
)

func vmNode(id string, mgmt bool, ifs ...string) model.Node {
	n := model.Node{ID: id, Name: id, Kind: model.KindVM, Template: "tpl"}
	for _, i := range ifs {
		n.Interfaces = append(n.Interfaces, model.Interface{Name: i})
	}
	_ = mgmt // MgmtNIC şablondan (Resolve) gelir
	return n
}

func testResolve(ramMB int) func(string, model.Node) (rt.VMSpec, error) {
	return func(lab string, n model.Node) (rt.VMSpec, error) {
		var names []string
		for _, i := range n.Interfaces {
			names = append(names, i.Name)
		}
		return rt.VMSpec{
			Template: n.Template, ImagePath: "/var/lib/netlab/" + n.Template + ".qcow2", ImageFormat: "qcow2",
			CPUs: 1, RAMMB: ramMB, IfNames: names, MgmtNIC: n.Config["nomgmt"] == "", RequiresKVM: false,
		}, nil
	}
}

func newVMMgr(vs *VMSupport, opts ...fake.Option) (*Manager, *fake.Runtime, *fakeplumb.Plumber) {
	opts = append([]fake.Option{fake.WithKinds(model.KindPC, model.KindRouter, model.KindVM)}, opts...)
	r, p := fake.New(opts...), fakeplumb.New()
	m := New(r, p, "eth0")
	m.VM = vs
	return m, r, p
}

// mixedTopo: pc1 - vm1 ; vm1 - sw1 ; vm2 - sw1.
func mixedTopo(id string) *model.Topology {
	pc1 := node("pc1", model.KindPC, ifc("eth0", "10.0.1.10/24"))
	return &model.Topology{ID: id, Name: id,
		Nodes: []model.Node{pc1, vmNode("vm1", true, "eth0", "eth1"), node("sw1", model.KindSwitch, ifc("p1", ""), ifc("p2", "")), vmNode("vm2", true, "eth0")},
		Links: []model.Link{
			link("l1", "vm1", "eth0", "sw1", "p1"),
			link("l2", "vm2", "eth0", "sw1", "p2"),
			link("l3", "pc1", "eth0", "vm1", "eth1"),
		},
	}
}

func waitNode(t *testing.T, m *Manager, lab, node string, want Status) NodeState {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if st, _ := m.State(lab); st.Nodes[node].Status == want {
			return st.Nodes[node]
		}
	}
	st, _ := m.State(lab)
	t.Fatalf("%s/%s: %q bekleniyordu, durum %q", lab, node, want, st.Nodes[node].Status)
	return NodeState{}
}

func TestVMMixedDeploy(t *testing.T) {
	m, r, p := newVMMgr(&VMSupport{Resolve: testResolve(512)}, fake.WithReady(30*time.Millisecond, nil))
	ch, cancel := m.Subscribe()
	defer cancel()
	ctx := context.Background()
	if err := m.Deploy(ctx, mixedTopo("lab1")); err != nil {
		t.Fatal(err)
	}
	st, _ := m.State("lab1")
	if st.Status != StatusRunning {
		t.Fatalf("lab durumu %q", st.Status)
	}
	if st.Nodes["vm1"].Status != StatusBooting {
		t.Fatalf("vm1 durumu %q, booting bekleniyordu", st.Nodes["vm1"].Status)
	}
	h1, h2 := st.Nodes["vm1"].Handle, st.Nodes["vm2"].Handle
	if got := strings.Join(r.Binds(h1), ","); got != "mgmt0,eth0,eth1" {
		t.Errorf("vm1 binds: %s", got)
	}
	if got := strings.Join(r.Binds(h2), ","); got != "mgmt0,eth0" {
		t.Errorf("vm2 binds: %s", got)
	}
	if b := r.Binds(st.Nodes["pc1"].Handle); len(b) != 0 {
		t.Errorf("pc1 bind edilmemeli: %v", b)
	}
	// NodeSpec: vm için Kind vm + VM spec + MgmtMAC.
	for _, c := range r.CallsTo("Create") {
		if c.Handle.NodeID == "vm1" {
			if c.Spec.Kind != model.KindVM || c.Spec.VM == nil || c.Spec.VM.MgmtMAC != mgmtMAC("lab1", "vm1", 0) {
				t.Errorf("vm1 spec: %+v", c.Spec)
			}
			if !strings.HasPrefix(c.Spec.VM.MgmtMAC, "52:54:00:fe:") {
				t.Errorf("MAC öneki: %s", c.Spec.VM.MgmtMAC)
			}
		}
	}
	// Yönetim ağı.
	if st.Mgmt == nil || st.Mgmt.Hosts["vm1"] == "" || st.Mgmt.Hosts["vm2"] == "" || st.Mgmt.Hosts["pc1"] != "" {
		t.Fatalf("mgmt: %+v", st.Mgmt)
	}
	sub := netip.MustParsePrefix(st.Mgmt.Subnet)
	base := sub.Addr().As4()
	if st.Mgmt.Gateway != netip.AddrFrom4([4]byte{base[0], base[1], base[2], 1}).String() ||
		st.Mgmt.Hosts["vm1"] != netip.AddrFrom4([4]byte{base[0], base[1], base[2], 10}).String() ||
		st.Mgmt.Hosts["vm2"] != netip.AddrFrom4([4]byte{base[0], base[1], base[2], 11}).String() {
		t.Errorf("mgmt IP'leri: %+v", st.Mgmt)
	}
	setups := p.CallsTo("SetupMgmt")
	if len(setups) != 1 {
		t.Fatalf("SetupMgmt çağrıları: %v", setups)
	}
	a := setups[0].Args
	wantHosts := []string{mgmtMAC("lab1", "vm1", 0) + "," + st.Mgmt.Hosts["vm1"] + ",vm1", mgmtMAC("lab1", "vm2", 0) + "," + st.Mgmt.Hosts["vm2"] + ",vm2"}
	if a[1] != st.Mgmt.Gateway+"/24" || a[2] != "eth0" || strings.Join(a[3:], ";") != strings.Join(wantHosts, ";") {
		t.Errorf("SetupMgmt argümanları: %v", a)
	}
	mgmtBr := a[0]
	atts := p.CallsTo("AttachToBridge")
	nm := 0
	for _, c := range atts {
		if c.Args[0] == mgmtBr {
			nm++
			if c.Args[2] != rt.MgmtIfName {
				t.Errorf("mgmt attach arayüz adı: %v", c.Args)
			}
		}
	}
	if nm != 2 {
		t.Errorf("mgmt attach sayısı %d", nm)
	}
	// vm'ye IP/route/sysctl uygulanmadı; yalnızca pc1'e IP.
	for _, c := range p.Calls() {
		switch c.Method {
		case "SetAddr", "SetDefaultRoute", "SetSysctl":
			if strings.Contains(c.Args[0], "vm") {
				t.Errorf("vm'ye %s uygulandı: %v", c.Method, c.Args)
			}
		}
	}
	if n := len(p.CallsTo("SetAddr")); n != 1 {
		t.Errorf("SetAddr sayısı %d, 1 bekleniyordu", n)
	}
	if n := len(r.CallsTo("Exec")); n != 0 {
		t.Errorf("Exec çağrısı olmamalı (vm DHCP/yapılandırma yok): %d", n)
	}

	waitNode(t, m, "lab1", "vm1", StatusRunning)
	waitNode(t, m, "lab1", "vm2", StatusRunning)
	var seq []string
	for len(ch) > 0 {
		if ev := <-ch; ev.Type == EventNodeStatus && ev.NodeID == "vm1" {
			if len(seq) == 0 || seq[len(seq)-1] != ev.Status {
				seq = append(seq, ev.Status)
			}
		}
	}
	if got := strings.Join(seq, ","); got != "deploying,booting,running" {
		t.Errorf("vm1 olayları: %s", got)
	}

	// Destroy sonrası kaynak kalmaz.
	if err := m.Destroy(ctx, "lab1"); err != nil {
		t.Fatal(err)
	}
	if res := p.Resources(); len(res) != 0 {
		t.Errorf("artık plumber kaynakları: %v", res)
	}
	if hs, _ := r.List(ctx, "lab1"); len(hs) != 0 {
		t.Errorf("artık düğümler: %v", hs)
	}
	if p.InternetClosed() != 1 {
		t.Errorf("mgmt kapatılmadı: %d", p.InternetClosed())
	}
	if st, _ := m.State("lab1"); st.Status != StatusStopped || st.Mgmt != nil {
		t.Errorf("destroy sonrası durum: %+v", st)
	}
}

func TestVMNilSupport(t *testing.T) {
	m, r, _ := newVMMgr(nil)
	err := m.Deploy(context.Background(), mixedTopo("lab2"))
	if err == nil || !strings.Contains(err.Error(), "VM desteği yapılandırılmamış") {
		t.Fatalf("hata: %v", err)
	}
	if n := len(r.CallsTo("Create")); n != 0 {
		t.Errorf("Create çağrılmamalı: %d", n)
	}
	if st, _ := m.State("lab2"); st.Status != StatusError {
		t.Errorf("durum %q", st.Status)
	}
	// vm'siz lab VM nil ile çalışır.
	if err := m.Deploy(context.Background(), pcRouterPC("lab2b")); err != nil {
		t.Fatal(err)
	}
}

func TestVMResolveError(t *testing.T) {
	vs := &VMSupport{Resolve: func(lab string, n model.Node) (rt.VMSpec, error) {
		if n.ID == "vm2" {
			return rt.VMSpec{}, errBoom
		}
		return testResolve(256)(lab, n)
	}}
	m, r, _ := newVMMgr(vs)
	err := m.Deploy(context.Background(), mixedTopo("lab3"))
	if err == nil || !errors.Is(err, errBoom) || !strings.Contains(err.Error(), "vm2") {
		t.Fatalf("hata: %v", err)
	}
	if n := len(r.CallsTo("Create")); n != 0 {
		t.Errorf("Create çağrılmamalı: %d", n)
	}
}

func TestVMRAMCheck(t *testing.T) {
	free := uint64(3) << 30 // 3 GiB boş; 2 vm x 2048 MB = 4 GiB gerekli
	vs := &VMSupport{Resolve: testResolve(2048), RAMCheck: true, MemAvailable: func() (uint64, error) { return free, nil }}
	m, r, p := newVMMgr(vs)
	err := m.Deploy(context.Background(), mixedTopo("lab4"))
	if err == nil || !strings.Contains(err.Error(), "Yetersiz RAM: 4.0 GB gerekli, 3.0 GB boş") {
		t.Fatalf("hata: %v", err)
	}
	if n := len(r.CallsTo("Create")); n != 0 {
		t.Errorf("Create çağrılmamalı: %d", n)
	}
	if res := p.Resources(); len(res) != 0 {
		t.Errorf("artık: %v", res)
	}
	// Yeterli RAM (4 GiB = 4096 MB gerekli, %90 sınırı 4.5 GiB boşta geçer) ve RAMCheck kapalı.
	free = uint64(5) << 30
	if err := m.Deploy(context.Background(), mixedTopo("lab4")); err != nil {
		t.Fatalf("yeterli RAM: %v", err)
	}
	vs.RAMCheck = false
	free = 1
	if err := m.Deploy(context.Background(), mixedTopo("lab4b")); err != nil {
		t.Fatalf("RAMCheck kapalı: %v", err)
	}
}

func TestVMRAMReadErrorWarns(t *testing.T) {
	vs := &VMSupport{Resolve: testResolve(256), RAMCheck: true, MemAvailable: func() (uint64, error) { return 0, errBoom }}
	m, _, _ := newVMMgr(vs)
	if err := m.Deploy(context.Background(), mixedTopo("lab4c")); err != nil {
		t.Fatal(err)
	}
	st, _ := m.State("lab4c")
	if len(st.Warnings) == 0 || !strings.Contains(st.Warnings[0], "RAM") {
		t.Errorf("uyarılar: %v", st.Warnings)
	}
}

func TestVMReadyError(t *testing.T) {
	m, _, _ := newVMMgr(&VMSupport{Resolve: testResolve(256)}, fake.WithReady(0, errBoom))
	if err := m.Deploy(context.Background(), mixedTopo("lab5")); err != nil {
		t.Fatal(err)
	}
	ns := waitNode(t, m, "lab5", "vm1", StatusError)
	if !strings.Contains(ns.Error, "boom") {
		t.Errorf("hata: %q", ns.Error)
	}
	if st, _ := m.State("lab5"); st.Status != StatusRunning {
		t.Errorf("lab durumu %q", st.Status)
	}
}

func TestVMReadyTimeout(t *testing.T) {
	m, _, _ := newVMMgr(&VMSupport{Resolve: testResolve(256)}, fake.WithReady(time.Hour, nil))
	m.readyTimeout = 40 * time.Millisecond
	if err := m.Deploy(context.Background(), mixedTopo("lab6")); err != nil {
		t.Fatal(err)
	}
	ns := waitNode(t, m, "lab6", "vm1", StatusRunning)
	if ns.Warning == "" || ns.Error != "" {
		t.Errorf("zaman aşımında uyarı bekleniyordu: %+v", ns)
	}
	st, _ := m.State("lab6")
	if len(st.Warnings) != 2 {
		t.Errorf("lab uyarıları: %v", st.Warnings)
	}
}

func TestVMDestroyCancelsWatcher(t *testing.T) {
	m, _, _ := newVMMgr(&VMSupport{Resolve: testResolve(256)}, fake.WithReady(time.Hour, nil))
	ctx := context.Background()
	if err := m.Deploy(ctx, mixedTopo("lab7")); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- m.Destroy(ctx, "lab7") }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Destroy izleyicileri iptal edemedi")
	}
	st, _ := m.State("lab7")
	if st.Nodes["vm1"].Status != StatusStopped || st.Nodes["vm1"].Warning != "" {
		t.Errorf("vm1: %+v", st.Nodes["vm1"])
	}
}

func TestVMLinkBindError(t *testing.T) {
	m, r, p := newVMMgr(&VMSupport{Resolve: testResolve(256)})
	r.SetFail("BindInterface:vm2", errBoom)
	err := m.Deploy(context.Background(), mixedTopo("lab8"))
	if err == nil || !errors.Is(err, errBoom) {
		t.Fatalf("hata: %v", err)
	}
	if res := p.Resources(); len(res) != 0 {
		t.Errorf("geri alma sonrası artık: %v", res)
	}
}

func TestVMMgmtSubnetsDoNotCollide(t *testing.T) {
	pool := netip.MustParsePrefix("10.250.0.0/23") // yalnızca 2 alt ağ
	m, _, _ := newVMMgr(&VMSupport{Resolve: testResolve(256), MgmtPool: pool})
	ctx := context.Background()
	seen := map[string]string{}
	for _, id := range []string{"la", "lb"} {
		if err := m.Deploy(ctx, mixedTopo(id)); err != nil {
			t.Fatal(err)
		}
		st, _ := m.State(id)
		if other, dup := seen[st.Mgmt.Subnet]; dup {
			t.Fatalf("%s ve %s aynı alt ağı kullanıyor: %s", id, other, st.Mgmt.Subnet)
		}
		seen[st.Mgmt.Subnet] = id
	}
	err := m.Deploy(ctx, mixedTopo("lc"))
	if err == nil || !strings.Contains(err.Error(), "dolu") {
		t.Fatalf("havuz dolu hatası bekleniyordu: %v", err)
	}
	// Biri yıkılınca alt ağ serbest kalır.
	if err := m.Destroy(ctx, "la"); err != nil {
		t.Fatal(err)
	}
	if err := m.Deploy(ctx, mixedTopo("lc")); err != nil {
		t.Fatalf("serbest kalan alt ağ: %v", err)
	}
}

func TestVMMgmtSubnetKeptWhileError(t *testing.T) {
	pool := netip.MustParsePrefix("10.250.0.0/23")
	m, _, _ := newVMMgr(&VMSupport{Resolve: testResolve(256), MgmtPool: pool})
	ctx := context.Background()
	for _, id := range []string{"la", "lb"} {
		if err := m.Deploy(ctx, mixedTopo(id)); err != nil {
			t.Fatal(err)
		}
	}
	m.mu.Lock()
	m.labs["la"].state.Status = StatusError
	m.mu.Unlock()
	err := m.Deploy(ctx, mixedTopo("lc"))
	if err == nil || !strings.Contains(err.Error(), "dolu") {
		t.Fatalf("error durumundaki lab'ın alt ağı verilmemeli: %v", err)
	}
}

func TestVMMgmtIPOverride(t *testing.T) {
	m, _, p := newVMMgr(&VMSupport{Resolve: testResolve(256)})
	ctx := context.Background()
	// Önce alt ağı öğren.
	probe := mixedTopo("lip")
	if err := m.Deploy(ctx, probe); err != nil {
		t.Fatal(err)
	}
	st, _ := m.State("lip")
	sub := netip.MustParsePrefix(st.Mgmt.Subnet)
	if err := m.Destroy(ctx, "lip"); err != nil {
		t.Fatal(err)
	}
	b := sub.Addr().As4()
	ip := func(last byte) string { return netip.AddrFrom4([4]byte{b[0], b[1], b[2], last}).String() }

	topo := mixedTopo("lip")
	topo.Nodes[1].Config = map[string]string{"mgmtIp": ip(10)} // vm1 .10'u sabitler
	topo.Nodes[3].Config = map[string]string{"mgmtIp": ip(77)}
	if err := m.Deploy(ctx, topo); err != nil {
		t.Fatal(err)
	}
	st, _ = m.State("lip")
	if st.Mgmt.Hosts["vm1"] != ip(10) || st.Mgmt.Hosts["vm2"] != ip(77) {
		t.Errorf("hosts: %v", st.Mgmt.Hosts)
	}
	_ = p
	if err := m.Destroy(ctx, "lip"); err != nil {
		t.Fatal(err)
	}

	// Sıralı atama, sabitlenmiş adresi atlar.
	topo = mixedTopo("lip")
	topo.Nodes[3].Config = map[string]string{"mgmtIp": ip(10)} // vm2 .10'u alır, vm1 .11 olur
	if err := m.Deploy(ctx, topo); err != nil {
		t.Fatal(err)
	}
	st, _ = m.State("lip")
	if st.Mgmt.Hosts["vm1"] != ip(11) || st.Mgmt.Hosts["vm2"] != ip(10) {
		t.Errorf("hosts: %v", st.Mgmt.Hosts)
	}
	if err := m.Destroy(ctx, "lip"); err != nil {
		t.Fatal(err)
	}

	for name, val := range map[string]string{
		"bozuk": "abc", "ipv6": "fd00::1", "dışarıda": "192.0.2.5", "gateway": ip(1), "ağ": ip(0), "yayın": ip(255),
	} {
		topo = mixedTopo("lip")
		topo.Nodes[1].Config = map[string]string{"mgmtIp": val}
		err := m.Deploy(ctx, topo)
		if err == nil || !strings.Contains(err.Error(), "vm1") || !strings.Contains(err.Error(), "mgmtIp") {
			t.Errorf("%s (%q): hata bekleniyordu: %v", name, val, err)
		}
		if st, _ := m.State("lip"); st.Mgmt != nil {
			t.Errorf("%s: başarısız deploy mgmt ayırmış: %+v", name, st.Mgmt)
		}
	}
	// Aynı IP iki vm'ye verilemez.
	topo = mixedTopo("lip")
	topo.Nodes[1].Config = map[string]string{"mgmtIp": ip(50)}
	topo.Nodes[3].Config = map[string]string{"mgmtIp": ip(50)}
	if err := m.Deploy(ctx, topo); err == nil {
		t.Error("çift mgmtIp kabul edildi")
	}
}

func TestVMNoMgmtNIC(t *testing.T) {
	m, r, p := newVMMgr(&VMSupport{Resolve: testResolve(256)})
	topo := mixedTopo("lab9")
	topo.Nodes[1].Config = map[string]string{"nomgmt": "1"}
	topo.Nodes[3].Config = map[string]string{"nomgmt": "1"}
	if err := m.Deploy(context.Background(), topo); err != nil {
		t.Fatal(err)
	}
	st, _ := m.State("lab9")
	if st.Mgmt != nil || len(p.CallsTo("SetupMgmt")) != 0 {
		t.Errorf("mgmt kurulmamalıydı: %+v", st.Mgmt)
	}
	if got := strings.Join(r.Binds(st.Nodes["vm1"].Handle), ","); got != "eth0,eth1" {
		t.Errorf("vm1 binds: %s", got)
	}
}

func TestVMWithInternetCloud(t *testing.T) {
	m, _, p := newVMMgr(&VMSupport{Resolve: testResolve(256)})
	topo := mixedTopo("lab10")
	topo.Nodes = append(topo.Nodes, node("net", model.KindInternet, ifc("nat0", "")),
		node("sw2", model.KindSwitch, ifc("p1", ""), ifc("p2", "")))
	topo.Links = append(topo.Links, link("l4", "sw2", "p1", "net", "nat0"), link("l5", "sw2", "p2", "sw1", "p3"))
	topo.Nodes[2].Interfaces = append(topo.Nodes[2].Interfaces, ifc("p3", ""))
	if err := m.Deploy(context.Background(), topo); err != nil {
		t.Fatal(err)
	}
	if len(p.CallsTo("SetupInternet")) != 1 || len(p.CallsTo("SetupMgmt")) != 1 {
		t.Fatalf("çağrılar: internet=%d mgmt=%d", len(p.CallsTo("SetupInternet")), len(p.CallsTo("SetupMgmt")))
	}
	if p.CallsTo("SetupInternet")[0].Args[0] == p.CallsTo("SetupMgmt")[0].Args[0] {
		t.Error("internet ve mgmt aynı köprüyü kullanıyor")
	}
	if err := m.Destroy(context.Background(), "lab10"); err != nil {
		t.Fatal(err)
	}
	if res := p.Resources(); len(res) != 0 {
		t.Errorf("artık: %v", res)
	}
}

func TestMemAvailableParse(t *testing.T) {
	in := "MemTotal:       16000000 kB\nMemFree:  100 kB\nMemAvailable:    2048 kB\n"
	v, err := parseMemAvailable(bufio.NewScanner(strings.NewReader(in)))
	if err != nil || v != 2048*1024 {
		t.Errorf("v=%d err=%v", v, err)
	}
	if _, err := parseMemAvailable(bufio.NewScanner(strings.NewReader("MemTotal: 1 kB\n"))); err == nil {
		t.Error("MemAvailable yokken hata bekleniyordu")
	}
	if v, err := MemAvailableFromProc(); err != nil || v == 0 {
		t.Logf("/proc/meminfo: v=%d err=%v", v, err)
	}
}

func TestMgmtMACFormat(t *testing.T) {
	a, b := mgmtMAC("l", "vm1", 0), mgmtMAC("l", "vm1", 0)
	if a != b || mgmtMAC("l", "vm1", 1) == a {
		t.Errorf("MAC deterministik değil / tuz etkisiz: %s", a)
	}
	var x [6]int
	if _, err := fmt.Sscanf(a, "%x:%x:%x:%x:%x:%x", &x[0], &x[1], &x[2], &x[3], &x[4], &x[5]); err != nil || x[0] != 0x52 || x[3] != 0xfe {
		t.Errorf("MAC biçimi: %s", a)
	}
}

// Booting vm durdurulunca eski izleyici durumu bozmaz; yeniden başlatınca
// yeni izleyici running yapar.
func TestVMStopBootingWatcherThenRestart(t *testing.T) {
	m, _, _ := newVMMgr(&VMSupport{Resolve: testResolve(256)}, fake.WithReady(120*time.Millisecond, nil))
	ctx := context.Background()
	if err := m.Deploy(ctx, mixedTopo("lab9")); err != nil {
		t.Fatal(err)
	}
	if st, _ := m.State("lab9"); st.Nodes["vm1"].Status != StatusBooting {
		t.Fatalf("vm1 %q, booting bekleniyordu", st.Nodes["vm1"].Status)
	}
	if acc, rej, err := m.NodeAction(ctx, "lab9", ActionStop, []string{"vm1"}); err != nil || len(acc) != 1 {
		t.Fatalf("stop: %v %v %v", acc, rej, err)
	}
	waitNode(t, m, "lab9", "vm1", StatusStopped)
	time.Sleep(250 * time.Millisecond) // eski izleyicinin süresi dolar
	if st, _ := m.State("lab9"); st.Nodes["vm1"].Status != StatusStopped {
		t.Fatalf("eski izleyici durumu bozdu: %q", st.Nodes["vm1"].Status)
	}
	if acc, rej, err := m.NodeAction(ctx, "lab9", ActionStart, []string{"vm1"}); err != nil || len(acc) != 1 {
		t.Fatalf("start: %v %v %v", acc, rej, err)
	}
	waitNode(t, m, "lab9", "vm1", StatusRunning)
}
