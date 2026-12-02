//go:build integration && docker

package integration

import (
	"context"
	"fmt"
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
	"github.com/stewieko-lgtm/netlab/internal/trace"
)

// Bu dosyadaki testler NETLAB_TEST_IMAGE'den bağımsızdır: varsayılan cihaz
// imajlarını (netlab/alpine-pc, netlab/frr-router) kullanır. İmajlar yoksa
// Skip eder; `images/build.sh` (ya da `make images`) ile derlenir.

func needDeviceImages(t *testing.T) rt.Runtime {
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
	for _, img := range docker.DefaultImages {
		if exec.Command("docker", "image", "inspect", img).Run() != nil {
			t.Skipf("%s imajı yerelde yok; önce `images/build.sh` çalıştırın", img)
		}
	}
	return r
}

// startNode tek bir konteyner başlatır; cleanup'ta siler.
func startNode(t *testing.T, r rt.Runtime, labID, nodeID string, kind model.NodeKind) rt.Handle {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	t.Cleanup(func() {
		hs, _ := r.List(context.Background(), labID)
		for _, h := range hs {
			_ = r.Remove(context.Background(), h)
		}
	})
	h, err := r.Create(ctx, rt.NodeSpec{LabID: labID, NodeID: nodeID, Kind: kind})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Start(ctx, h); err != nil {
		t.Fatal(err)
	}
	return h
}

func execOut(t *testing.T, r rt.Runtime, h rt.Handle, cmd ...string) (string, int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, errb, code, err := r.Exec(ctx, h, cmd)
	if err != nil {
		t.Fatalf("%v: %v", cmd, err)
	}
	return string(out) + string(errb), code
}

func TestImagePC(t *testing.T) {
	r := needDeviceImages(t)
	h := startNode(t, r, "imgpc1", "pc1", model.KindPC)
	for _, c := range [][]string{
		{"ping", "-V"}, {"traceroute", "--version"}, {"tcpdump", "--version"},
		{"udhcpc", "--help"}, {"dig", "-v"}, {"iperf3", "--version"}, {"curl", "--version"},
	} {
		out, code := execOut(t, r, h, "sh", "-c", "command -v "+c[0]+" && { "+strings.Join(c, " ")+" >/dev/null 2>&1; true; }")
		if code != 0 {
			t.Errorf("%s imajda yok: %s", c[0], out)
		}
	}
	if out, code := execOut(t, r, h, "tcpdump", "--version"); code != 0 || !strings.Contains(out, "tcpdump version") {
		t.Errorf("tcpdump --version: %d %s", code, out)
	}
	if out, code := execOut(t, r, h, "bash", "-lc", "echo ok"); code != 0 || strings.TrimSpace(out) != "ok" {
		t.Errorf("bash -lc: %d %q", code, out)
	}
	if out, _ := execOut(t, r, h, "cat", "/etc/motd"); !strings.Contains(out, "NetLab PC") {
		t.Errorf("motd: %q", out)
	}
	// Etkileşimli bash: PS1 hostname:cwd# ve karşılama.
	out, _ := execOut(t, r, h, "bash", "-ic", `echo "[$PS1]"`)
	if !strings.Contains(out, `[\h:\w# ]`) || !strings.Contains(out, "NetLab PC") {
		t.Errorf("etkileşimli bash: %q", out)
	}
}

func vtyshWait(t *testing.T, r rt.Runtime, h rt.Handle, timeout time.Duration, ok func(string) bool, cmd ...string) string {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var out string
	for {
		out, _ = execOut(t, r, h, append([]string{"vtysh"}, cmd...)...)
		if ok(out) {
			return out
		}
		if time.Now().After(deadline) {
			t.Fatalf("vtysh %v zamanında beklenen çıktıyı vermedi:\n%s", cmd, out)
		}
		time.Sleep(time.Second)
	}
}

func TestImageRouter(t *testing.T) {
	r := needDeviceImages(t)
	h := startNode(t, r, "imgrt1", "r1", model.KindRouter)
	want := []string{"zebra", "staticd", "ospfd", "ospf6d", "bgpd", "ripd", "isisd"}
	out := vtyshWait(t, r, h, 60*time.Second, func(s string) bool {
		for _, d := range want {
			if !strings.Contains(s, d) {
				return false
			}
		}
		return true
	}, "-c", "show daemons")
	t.Logf("show daemons: %s", strings.TrimSpace(out))
	if out, code := execOut(t, r, h, "vtysh", "-c", "show version"); code != 0 || !strings.Contains(out, "FRRouting") {
		t.Errorf("show version: %d %s", code, out)
	} else {
		t.Logf("%s", strings.SplitN(out, "\n", 2)[0])
	}
	if out, _ := execOut(t, r, h, "cat", "/proc/sys/net/ipv4/ip_forward"); strings.TrimSpace(out) != "1" {
		t.Errorf("imaj init'i ip_forward=1 yapmalı: %q", out)
	}
	for _, b := range []string{"ip", "ping", "traceroute", "tcpdump", "bash"} {
		if out, code := execOut(t, r, h, "sh", "-c", "command -v "+b); code != 0 {
			t.Errorf("%s imajda yok: %s", b, out)
		}
	}
	if out, _ := execOut(t, r, h, "hostname"); strings.TrimSpace(out) != "r1" {
		t.Errorf("hostname: %q", out)
	}
}

func ospfTopo(id string) *model.Topology {
	return &model.Topology{ID: id, Name: id,
		Nodes: []model.Node{
			labNode("pc1", model.KindPC, map[string]string{"gateway": "10.0.1.1"}, labIf("eth0", "10.0.1.10/24")),
			labNode("r1", model.KindRouter, nil, labIf("eth0", "10.0.1.1/24"), labIf("eth1", "10.0.12.1/30")),
			labNode("r2", model.KindRouter, nil, labIf("eth0", "10.0.12.2/30"), labIf("eth1", "10.0.2.1/24")),
			labNode("pc2", model.KindPC, map[string]string{"gateway": "10.0.2.1"}, labIf("eth0", "10.0.2.10/24")),
		},
		Links: []model.Link{
			labLink("l1", "pc1", "eth0", "r1", "eth0"),
			labLink("l12", "r1", "eth1", "r2", "eth0"),
			labLink("l2", "r2", "eth1", "pc2", "eth0"),
		},
	}
}

func TestImageOSPF(t *testing.T) {
	r := needDeviceImages(t)
	m := lab.New(r, nil, "")
	fwd := readForward(t)
	topo := ospfTopo("imgospf")
	_, ch := traceLab(t, m, topo)
	pc1, r1, r2 := labHandle(t, m, topo.ID, "pc1"), labHandle(t, m, topo.ID, "r1"), labHandle(t, m, topo.ID, "r2")

	// r1-r2 arası noktadan noktaya: broadcast ağda DR seçimi ~40 sn bekletir.
	p2p := []string{"eth1", "eth0"}
	for i, rh := range []rt.Handle{r1, r2} {
		vtyshWait(t, r, rh, 60*time.Second, func(s string) bool {
			return strings.Contains(s, "zebra") && strings.Contains(s, "mgmtd") && strings.Contains(s, "ospfd")
		}, "-c", "show daemons")
		id := fmt.Sprintf("%d.%d.%d.%d", i+1, i+1, i+1, i+1)
		// mgmtd yapılandırma kilidi başlangıçta kısa süre meşgul olabilir: yeniden dene.
		var out string
		var code int
		for try := 0; try < 10; try++ {
			out, code = execOut(t, r, rh, "vtysh", "-c", "conf t", "-c", "interface "+p2p[i], "-c", "ip ospf network point-to-point",
				"-c", "exit", "-c", "router ospf", "-c", "ospf router-id "+id, "-c", "network 10.0.0.0/8 area 0")
			if code == 0 {
				break
			}
			time.Sleep(time.Second)
		}
		if code != 0 {
			t.Fatalf("OSPF yapılandırması (r%d): %d %s", i+1, code, out)
		}
	}
	nbr := vtyshWait(t, r, r1, 60*time.Second, func(s string) bool { return strings.Contains(s, "Full") }, "-c", "show ip ospf neighbor")
	t.Logf("r1 show ip ospf neighbor:\n%s", strings.TrimSpace(nbr))
	// İki yön de öğrenilmeli (yanıt yolu için r2'nin r1 tarafını da bilmesi gerekir).
	vtyshWait(t, r, r1, 30*time.Second, func(s string) bool { return strings.Contains(s, "10.0.2.0/24") && strings.Contains(s, "via 10.0.12.2") },
		"-c", "show ip route ospf")
	vtyshWait(t, r, r2, 30*time.Second, func(s string) bool { return strings.Contains(s, "10.0.1.0/24") && strings.Contains(s, "via 10.0.12.1") },
		"-c", "show ip route ospf")

	drain(ch)
	out := traceExec(t, r, pc1, "ping", "-c", "2", "-W", "3", "10.0.2.10")
	t.Logf("pc1 -> pc2 ping:\n%s", strings.TrimSpace(out))
	evs := drain(ch)
	expectPingPath3(t, evs, 2)

	tr := traceExec(t, r, pc1, "traceroute", "-n", "-m", "6", "-w", "2", "-q", "1", "10.0.2.10")
	t.Logf("pc1 traceroute:\n%s", strings.TrimSpace(tr))
	hops := hopRe.FindAllStringSubmatch(tr, -1)
	if len(hops) != 3 {
		t.Errorf("3 hop bekleniyordu (r1, r2, pc2): %d\n%s", len(hops), tr)
	}
	for _, ip := range []string{"10.0.1.1", "10.0.12.2", "10.0.2.10"} {
		if !strings.Contains(tr, ip) {
			t.Errorf("traceroute çıktısında %s yok:\n%s", ip, tr)
		}
	}

	if err := m.Destroy(context.Background(), topo.ID); err != nil {
		t.Fatal(err)
	}
	assertNoResidue(t, r, topo.ID, fwd)
}

// expectPingPath3 pc1 - r1 - r2 - pc2 (l1, l12, l2) yolunda her echo seq'i için
// 6 olayın beklenen sırada olduğunu doğrular (OSPF vb. diğer olaylar yok sayılır).
func expectPingPath3(t *testing.T, evs []trace.Event, count int) {
	t.Helper()
	want := []string{
		"l1 pc1->r1 echo-request", "l12 r1->r2 echo-request", "l2 r2->pc2 echo-request",
		"l2 pc2->r2 echo-reply", "l12 r2->r1 echo-reply", "l1 r1->pc1 echo-reply",
	}
	bySeq := map[uint16][]string{}
	var seqs []uint16
	for _, e := range evs {
		if e.Type != trace.TypeEchoRequest && e.Type != trace.TypeEchoReply {
			continue
		}
		if _, ok := bySeq[e.Seq]; !ok {
			seqs = append(seqs, e.Seq)
		}
		bySeq[e.Seq] = append(bySeq[e.Seq], fmt.Sprintf("%s %s->%s %s", e.LinkID, e.From, e.To, e.Type))
	}
	if len(seqs) != count {
		t.Fatalf("%d seq bekleniyordu, %d görüldü:\n%s", count, len(seqs), dump(evs))
	}
	for _, s := range seqs {
		if strings.Join(bySeq[s], "|") != strings.Join(want, "|") {
			t.Errorf("seq %d olay dizisi:\n got  %v\n want %v", s, bySeq[s], want)
		}
	}
	t.Logf("ping olayları (seq %d): %s", seqs[0], strings.Join(bySeq[seqs[0]], " > "))
}

var imgDHCPRe = regexp.MustCompile(`inet 10\.255\.0\.1\d\d/24`)

func TestImagePCInternetDHCP(t *testing.T) {
	needInternetTools(t)
	r := needDeviceImages(t)
	m := lab.New(r, nil, "")
	fwd := readForward(t)
	topo := &model.Topology{ID: "imgdhcp", Name: "d",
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
	st, _ := m.State(topo.ID)
	for _, w := range st.Warnings {
		t.Errorf("uyarı olmamalı (alpine-pc'de udhcpc çalışmalı): %s", w)
	}
	pc1, pc2 := labHandle(t, m, topo.ID, "pc1"), labHandle(t, m, topo.ID, "pc2")
	out, code := execOut(t, r, pc2, "ip", "-4", "addr", "show", "eth0")
	if code != 0 || !imgDHCPRe.MatchString(out) {
		t.Fatalf("pc2 DHCP adresi almadı:\n%s", out)
	}
	t.Logf("pc2 DHCP adresi: %s", imgDHCPRe.FindString(out))
	if routes, _ := execOut(t, r, pc2, "ip", "route"); !strings.Contains(routes, "default via 10.255.0.1") {
		t.Errorf("DHCP varsayılan rota vermedi:\n%s", routes)
	}
	if err := labPing(t, r, pc2, "10.255.0.10"); err != nil {
		t.Errorf("DHCP'li PC -> statik PC: %v", err)
	}
	if err := labPing(t, r, pc1, "10.255.0.1"); err != nil {
		t.Errorf("PC -> internet bulutu geçidi: %v", err)
	}
	if err := m.Destroy(context.Background(), topo.ID); err != nil {
		t.Fatal(err)
	}
	assertNoResidue(t, r, topo.ID, fwd)
}

// TestImageRouterConsole router konsol komutunun (api.shellCommand ile aynı)
// gerçek imajda vtysh açtığını doğrular.
func TestImageRouterConsole(t *testing.T) {
	r := needDeviceImages(t)
	h := startNode(t, r, "imgcon1", "r1", model.KindRouter)
	vtyshWait(t, r, h, 60*time.Second, func(s string) bool { return strings.Contains(s, "zebra") }, "-c", "show daemons")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pty, err := r.AttachPTY(ctx, h, []string{"/bin/sh", "-c",
		"command -v vtysh >/dev/null 2>&1 && exec vtysh; [ -x /bin/bash ] && exec /bin/bash; exec /bin/sh"})
	if err != nil {
		t.Fatal(err)
	}
	defer pty.Close()
	if _, err := pty.Write([]byte("show version\r")); err != nil {
		t.Fatal(err)
	}
	var got strings.Builder
	buf := make([]byte, 4096)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for !strings.Contains(got.String(), "FRRouting 10") {
			n, err := pty.Read(buf)
			got.Write(buf[:n])
			if err != nil {
				return
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
	}
	if !strings.Contains(got.String(), "FRRouting") || !strings.Contains(got.String(), "r1#") {
		t.Fatalf("vtysh konsolu beklenmedik çıktı: %q", got.String())
	}
	t.Logf("vtysh konsolu:\n%s", strings.TrimSpace(got.String()))
}
