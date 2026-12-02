//go:build integration

package integration

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/lab"
	"github.com/stewieko-lgtm/netlab/internal/model"
	"github.com/stewieko-lgtm/netlab/internal/netplumb"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
	"github.com/stewieko-lgtm/netlab/internal/runtime/netnsrt"
)

func labNode(id string, kind model.NodeKind, cfg map[string]string, ifs ...model.Interface) model.Node {
	return model.Node{ID: id, Name: id, Kind: kind, Interfaces: ifs, Config: cfg}
}

func labIf(name, ip string) model.Interface { return model.Interface{Name: name, IPv4: ip} }

func labLink(id, a, ai, b, bi string) model.Link {
	return model.Link{ID: id, A: model.Endpoint{NodeID: a, Interface: ai}, B: model.Endpoint{NodeID: b, Interface: bi}}
}

// newLabManager netnsrt ile bir Manager kurur; root/araçlar yoksa Skip eder.
func newLabManager(t *testing.T, p lab.Plumber) (*lab.Manager, rt.Runtime) {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("root gerekli")
	}
	needPing(t)
	r, err := netnsrt.New()
	if err != nil {
		t.Skip(err)
	}
	return lab.New(r, p, ""), r
}

func labHandle(t *testing.T, m *lab.Manager, labID, nodeID string) rt.Handle {
	t.Helper()
	st, ok := m.State(labID)
	if !ok {
		t.Fatalf("lab %s durumu yok", labID)
	}
	return st.Nodes[nodeID].Handle
}

// labPing düğümden dst'ye tek ICMP yollar.
func labPing(t *testing.T, r rt.Runtime, h rt.Handle, dst string) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, errb, code, err := r.Exec(ctx, h, []string{"ping", "-c", "1", "-W", "3", dst})
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("ping %s çıkış %d: %s%s", dst, code, out, errb)
	}
	return nil
}

func deployCleanup(t *testing.T, m *lab.Manager, topo *model.Topology) {
	t.Helper()
	t.Cleanup(func() { _ = m.Destroy(context.Background(), topo.ID) })
	if err := m.Deploy(context.Background(), topo); err != nil {
		t.Fatalf("Deploy: %v", err)
	}
}

// assertNoResidue lab'a ait hiçbir link/netns/nft/dnsmasq/düğüm kalmadığını doğrular.
func assertNoResidue(t *testing.T, r rt.Runtime, labID string, wantForward string) {
	t.Helper()
	pre := netplumb.NewNamer(labID).Prefix()
	for _, l := range nlLinks(t) {
		if strings.HasPrefix(l, pre) {
			t.Errorf("artık link: %s", l)
		}
	}
	ents, _ := os.ReadDir("/run/netns")
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), pre) {
			t.Errorf("artık netns: %s", e.Name())
		}
	}
	if hs, _ := r.List(context.Background(), labID); len(hs) != 0 {
		t.Errorf("artık düğüm: %+v", hs)
	}
	if nftHasNetlab() {
		out, _ := exec.Command("nft", "list", "table", "ip", "netlab").CombinedOutput()
		t.Errorf("artık nft tablosu:\n%s", out)
	}
	if p := dnsmasqPIDs(t, pre); len(p) != 0 {
		t.Errorf("artık dnsmasq: %v", p)
	}
	if wantForward != "" {
		if got := readForward(t); got != wantForward {
			t.Errorf("ip_forward=%s, %s olmalıydı", got, wantForward)
		}
	}
}

func pcRouterPCTopo(id string) *model.Topology {
	return &model.Topology{ID: id, Name: id,
		Nodes: []model.Node{
			labNode("pc1", model.KindPC, map[string]string{"gateway": "10.1.1.1"}, labIf("eth0", "10.1.1.10/24")),
			labNode("r1", model.KindRouter, nil, labIf("eth0", "10.1.1.1/24"), labIf("eth1", "10.1.2.1/24")),
			labNode("pc2", model.KindPC, map[string]string{"gateway": "10.1.2.1"}, labIf("eth0", "10.1.2.10/24")),
		},
		Links: []model.Link{labLink("l1", "pc1", "eth0", "r1", "eth0"), labLink("l2", "r1", "eth1", "pc2", "eth0")},
	}
}

var hopRe = regexp.MustCompile(`(?m)^\s*(\d+)\s`)

func haveTraceroute(t *testing.T) bool {
	t.Helper()
	if _, err := exec.LookPath("traceroute"); err == nil {
		return true
	}
	if out, err := exec.Command("apt-get", "install", "-y", "traceroute").CombinedOutput(); err != nil {
		t.Logf("traceroute kurulamadı: %v: %.200s", err, out)
		return false
	}
	_, err := exec.LookPath("traceroute")
	return err == nil
}

func TestLabPCRouterPC(t *testing.T) {
	m, r := newLabManager(t, nil)
	fwd := readForward(t)
	topo := pcRouterPCTopo("labit-a")
	deployCleanup(t, m, topo)
	pc1, pc2 := labHandle(t, m, topo.ID, "pc1"), labHandle(t, m, topo.ID, "pc2")

	if err := labPing(t, r, pc1, "10.1.2.10"); err != nil {
		t.Fatalf("PC1 -> PC2: %v", err)
	}
	if err := labPing(t, r, pc2, "10.1.1.10"); err != nil {
		t.Fatalf("PC2 -> PC1: %v", err)
	}
	st, _ := m.State(topo.ID)
	for id, ls := range st.Links {
		if ls.Capture.Netns == "" || ls.Capture.Ifname == "" {
			t.Errorf("link %s yakalama noktası yok", id)
		}
	}

	t.Run("traceroute", func(t *testing.T) {
		if !haveTraceroute(t) {
			t.Skip("traceroute yok")
		}
		out, _, code, err := r.Exec(context.Background(), pc1, []string{"traceroute", "-n", "-m", "5", "-w", "2", "-q", "1", "10.1.2.10"})
		if err != nil || code != 0 {
			t.Fatalf("traceroute: %v %d %s", err, code, out)
		}
		hops := hopRe.FindAllStringSubmatch(string(out), -1)
		if len(hops) != 2 || !strings.Contains(string(out), "10.1.1.1") || !strings.Contains(string(out), "10.1.2.10") {
			t.Fatalf("2 hop bekleniyordu:\n%s", out)
		}
	})

	if err := m.Destroy(context.Background(), topo.ID); err != nil {
		t.Fatal(err)
	}
	assertNoResidue(t, r, topo.ID, fwd)
	if err := m.Destroy(context.Background(), topo.ID); err != nil {
		t.Fatalf("ikinci Destroy: %v", err)
	}
}

func TestLabThreePCSwitch(t *testing.T) {
	m, r := newLabManager(t, nil)
	topo := &model.Topology{ID: "labit-b", Name: "b",
		Nodes: []model.Node{
			labNode("pc1", model.KindPC, nil, labIf("eth0", "10.2.0.1/24")),
			labNode("pc2", model.KindPC, nil, labIf("eth0", "10.2.0.2/24")),
			labNode("pc3", model.KindPC, nil, labIf("eth0", "10.2.0.3/24")),
			labNode("sw1", model.KindSwitch, nil, labIf("p1", ""), labIf("p2", ""), labIf("p3", "")),
		},
		Links: []model.Link{
			labLink("l1", "pc1", "eth0", "sw1", "p1"),
			labLink("l2", "pc2", "eth0", "sw1", "p2"),
			labLink("l3", "sw1", "p3", "pc3", "eth0"),
		},
	}
	deployCleanup(t, m, topo)
	ips := map[string]string{"pc1": "10.2.0.1", "pc2": "10.2.0.2", "pc3": "10.2.0.3"}
	for src := range ips {
		for dst, ip := range ips {
			if src == dst {
				continue
			}
			if err := labPing(t, r, labHandle(t, m, topo.ID, src), ip); err != nil {
				t.Errorf("%s -> %s: %v", src, dst, err)
			}
		}
	}
	_ = m.Destroy(context.Background(), topo.ID)
	assertNoResidue(t, r, topo.ID, "")
}

func TestLabSwitchToSwitch(t *testing.T) {
	m, r := newLabManager(t, nil)
	topo := &model.Topology{ID: "labit-f", Name: "f",
		Nodes: []model.Node{
			labNode("pc1", model.KindPC, nil, labIf("eth0", "10.6.0.1/24")),
			labNode("pc2", model.KindPC, nil, labIf("eth0", "10.6.0.2/24")),
			labNode("sw1", model.KindSwitch, nil, labIf("p1", ""), labIf("p2", "")),
			labNode("sw2", model.KindSwitch, nil, labIf("p1", ""), labIf("p2", "")),
		},
		Links: []model.Link{
			labLink("l1", "pc1", "eth0", "sw1", "p1"),
			labLink("l2", "sw1", "p2", "sw2", "p1"),
			labLink("l3", "sw2", "p2", "pc2", "eth0"),
		},
	}
	deployCleanup(t, m, topo)
	if err := labPing(t, r, labHandle(t, m, topo.ID, "pc1"), "10.6.0.2"); err != nil {
		t.Fatal(err)
	}
	st, _ := m.State(topo.ID)
	if ls := st.Links["l2"]; len(ls.HostIfs) != 2 || ls.Capture.Netns != lab.HostNetns {
		t.Errorf("l2: %+v", ls)
	}
	_ = m.Destroy(context.Background(), topo.ID)
	assertNoResidue(t, r, topo.ID, "")
}

func TestLabInternet(t *testing.T) {
	needInternetTools(t)
	m, r := newLabManager(t, nil)
	fwd := readForward(t)
	topo := &model.Topology{ID: "labit-c", Name: "c",
		Nodes: []model.Node{
			labNode("pc1", model.KindPC, map[string]string{"gateway": "10.255.0.1"}, labIf("eth0", "10.255.0.10/24")),
			labNode("pc2", model.KindPC, nil, labIf("eth0", "dhcp")),
			labNode("sw1", model.KindSwitch, nil, labIf("p1", ""), labIf("p2", ""), labIf("p3", "")),
			labNode("net", model.KindInternet, nil, labIf("nat0", "")),
		},
		Links: []model.Link{
			labLink("l1", "pc1", "eth0", "sw1", "p1"),
			labLink("l2", "pc2", "eth0", "sw1", "p2"),
			labLink("l3", "sw1", "p3", "net", "nat0"),
		},
	}
	deployCleanup(t, m, topo)
	pc1 := labHandle(t, m, topo.ID, "pc1")
	if err := labPing(t, r, pc1, "10.255.0.1"); err != nil {
		t.Fatalf("gateway'e ping: %v", err)
	}
	st, _ := m.State(topo.ID)
	t.Logf("uyarılar: %v", st.Warnings)
	t.Run("gercek-internet", func(t *testing.T) {
		if err := labPing(t, r, pc1, "1.1.1.1"); err != nil {
			t.Skipf("gerçek internete çıkış bu ortamda yok: %v", err)
		}
	})
	if err := m.Destroy(context.Background(), topo.ID); err != nil {
		t.Fatal(err)
	}
	assertNoResidue(t, r, topo.ID, fwd)
}

// failingPlumber belirli bir işlemde hata veren gerçek Plumber sarmalayıcısıdır.
type failingPlumber struct {
	lab.Plumber
	failSetAddr bool
}

func (f failingPlumber) SetAddr(ns, ifName, cidr string) error {
	if f.failSetAddr {
		return errors.New("enjekte edilen SetAddr hatası")
	}
	return f.Plumber.SetAddr(ns, ifName, cidr)
}

// failStartRuntime belirli bir düğümün Start'ında hata verir.
type failStartRuntime struct {
	rt.Runtime
	node string
}

func (f failStartRuntime) Start(ctx context.Context, h rt.Handle) error {
	if h.NodeID == f.node {
		return errors.New("enjekte edilen Start hatası")
	}
	return f.Runtime.Start(ctx, h)
}

func midFailTopo(id string) *model.Topology {
	return &model.Topology{ID: id, Name: id,
		Nodes: []model.Node{
			labNode("pc1", model.KindPC, nil, labIf("eth0", "10.255.0.10/24")),
			labNode("pc2", model.KindPC, nil, labIf("eth0", "10.255.0.11/24")),
			labNode("sw1", model.KindSwitch, nil, labIf("p1", ""), labIf("p2", ""), labIf("p3", "")),
			labNode("net", model.KindInternet, nil, labIf("nat0", "")),
		},
		Links: []model.Link{
			labLink("l1", "pc1", "eth0", "sw1", "p1"),
			labLink("l2", "pc2", "eth0", "sw1", "p2"),
			labLink("l3", "sw1", "p3", "net", "nat0"),
		},
	}
}

func TestLabDeployFailureRollsBack(t *testing.T) {
	needInternetTools(t)
	fwd := readForward(t)
	t.Run("ip-atama-hatasi", func(t *testing.T) {
		// Köprüler, internet (nft/dnsmasq/ip_forward) ve vethler kurulduktan sonra hata.
		m, r := newLabManager(t, failingPlumber{Plumber: lab.NewPlumber(), failSetAddr: true})
		topo := midFailTopo("labit-e1")
		t.Cleanup(func() { _ = m.Destroy(context.Background(), topo.ID) })
		if err := m.Deploy(context.Background(), topo); err == nil {
			t.Fatal("hata bekleniyordu")
		}
		if st, _ := m.State(topo.ID); st.Status != lab.StatusError {
			t.Errorf("durum %v", st.Status)
		}
		assertNoResidue(t, r, topo.ID, fwd)
	})
	t.Run("gecersiz-subnet", func(t *testing.T) {
		m, r := newLabManager(t, nil)
		topo := midFailTopo("labit-e2")
		topo.Nodes[3].Config = map[string]string{"subnet": "10.255.0.0/33"}
		t.Cleanup(func() { _ = m.Destroy(context.Background(), topo.ID) })
		if err := m.Deploy(context.Background(), topo); err == nil {
			t.Fatal("hata bekleniyordu")
		}
		assertNoResidue(t, r, topo.ID, fwd)
	})
	t.Run("start-hatasi", func(t *testing.T) {
		_, r := newLabManager(t, nil)
		m2 := lab.New(failStartRuntime{Runtime: r, node: "pc2"}, nil, "")
		topo := midFailTopo("labit-e3")
		t.Cleanup(func() { _ = m2.Destroy(context.Background(), topo.ID) })
		if err := m2.Deploy(context.Background(), topo); err == nil {
			t.Fatal("hata bekleniyordu")
		}
		assertNoResidue(t, r, topo.ID, fwd)
	})
}

func TestLabCleanupAfterRestart(t *testing.T) {
	needInternetTools(t)
	m, r := newLabManager(t, nil)
	fwd := readForward(t)
	topo := midFailTopo("labit-g")
	if err := m.Deploy(context.Background(), topo); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Destroy(context.Background(), topo.ID) })
	// "Süreç yeniden başladı": bellekte durumu olmayan yeni Manager.
	fresh := lab.New(r, nil, "")
	if err := fresh.Cleanup(context.Background()); err != nil {
		t.Fatalf("Cleanup: %v", err)
	}
	// dnsmasq ve nft artıkları da gitmeli (ip_forward geri yüklenemez; bilinen sınır).
	assertNoResidue(t, r, topo.ID, "")
	// ip_forward, m'in InternetHandle'ı Cleanup'ta Close edilince geri yüklenir.
	if err := m.Destroy(context.Background(), topo.ID); err != nil {
		t.Fatal(err)
	}
	assertNoResidue(t, r, topo.ID, fwd)
}
