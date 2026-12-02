//go:build integration && docker

package integration

import (
	"context"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/lab"
	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
	"github.com/stewieko-lgtm/netlab/internal/runtime/docker"
)

// newDockerLabManager gerçek Docker runtime'lı bir Manager ve test imajını döner.
// İmaj: NETLAB_TEST_IMAGE (varsayılan alpine:3.20, yerelde bulunmalı).
func newDockerLabManager(t *testing.T) (*lab.Manager, rt.Runtime, string) {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("root gerekli")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	r := docker.New(os.Getenv("NETLAB_SOCK"))
	if err := r.Ping(ctx); err != nil {
		t.Skipf("docker daemon yok: %v", err)
	}
	img := os.Getenv("NETLAB_TEST_IMAGE")
	if img == "" {
		img = "alpine:3.20"
	}
	if exec.Command("docker", "image", "inspect", img).Run() != nil {
		t.Skipf("test imajı %s yerelde yok", img)
	}
	return lab.New(r, nil, ""), r, img
}

func withImage(topo *model.Topology, img string) *model.Topology {
	for i := range topo.Nodes {
		if k := topo.Nodes[i].Kind; k == model.KindPC || k == model.KindRouter {
			topo.Nodes[i].Image = img
		}
	}
	return topo
}

func TestLabDockerPCRouterPC(t *testing.T) {
	m, r, img := newDockerLabManager(t)
	fwd := readForward(t)
	topo := withImage(pcRouterPCTopo("labdk-a"), img)
	deployCleanup(t, m, topo)
	pc1, pc2 := labHandle(t, m, topo.ID, "pc1"), labHandle(t, m, topo.ID, "pc2")
	if err := labPing(t, r, pc1, "10.1.2.10"); err != nil {
		t.Fatalf("PC1 -> PC2: %v", err)
	}
	if err := labPing(t, r, pc2, "10.1.1.10"); err != nil {
		t.Fatalf("PC2 -> PC1: %v", err)
	}
	t.Run("traceroute", func(t *testing.T) {
		out, _, code, err := r.Exec(context.Background(), pc1, []string{"traceroute", "-n", "-m", "5", "-w", "2", "-q", "1", "10.1.2.10"})
		if err != nil || code != 0 {
			t.Skipf("imajda traceroute çalışmadı: %v %d %s", err, code, out)
		}
		if hops := hopRe.FindAllStringSubmatch(string(out), -1); len(hops) != 2 || !strings.Contains(string(out), "10.1.1.1") {
			t.Fatalf("2 hop bekleniyordu:\n%s", out)
		}
	})
	if err := m.Destroy(context.Background(), topo.ID); err != nil {
		t.Fatal(err)
	}
	assertNoResidue(t, r, topo.ID, fwd)
}

var dhcpAddrRe = regexp.MustCompile(`inet 10\.255\.0\.(\d+)/24`)

func TestLabDockerInternetDHCP(t *testing.T) {
	needInternetTools(t)
	m, r, img := newDockerLabManager(t)
	fwd := readForward(t)
	topo := withImage(&model.Topology{ID: "labdk-c", Name: "c",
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
	}, img)
	deployCleanup(t, m, topo)
	st, _ := m.State(topo.ID)
	for _, w := range st.Warnings {
		t.Errorf("uyarı olmamalı (DHCP çalışmalı): %s", w)
	}
	pc1, pc2 := labHandle(t, m, topo.ID, "pc1"), labHandle(t, m, topo.ID, "pc2")

	// Uçtan uca DHCP: pc2 .100-.199 arasında bir adres almış olmalı.
	out, _, code, err := r.Exec(context.Background(), pc2, []string{"ip", "-4", "addr", "show", "eth0"})
	if err != nil || code != 0 {
		t.Fatalf("ip addr: %v %d", err, code)
	}
	mm := dhcpAddrRe.FindStringSubmatch(string(out))
	if mm == nil {
		t.Fatalf("pc2 DHCP adresi almadı:\n%s", out)
	}
	t.Logf("pc2 DHCP adresi: %s", mm[0])
	if n := mm[1]; len(n) != 3 || n[0] != '1' {
		t.Errorf("adres .100-.199 aralığında değil: %s", n)
	}
	routes, _, _, _ := r.Exec(context.Background(), pc2, []string{"ip", "route"})
	if !strings.Contains(string(routes), "default via 10.255.0.1") {
		t.Errorf("DHCP varsayılan rota vermedi:\n%s", routes)
	}
	for _, c := range []struct {
		from rt.Handle
		to   string
	}{{pc1, "10.255.0.1"}, {pc2, "10.255.0.1"}, {pc1, "10.255.0.10"}} {
		if err := labPing(t, r, c.from, c.to); err != nil {
			t.Errorf("ping: %v", err)
		}
	}
	if err := labPing(t, r, pc2, "10.255.0.10"); err != nil {
		t.Errorf("DHCP'li PC -> statik PC: %v", err)
	}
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
