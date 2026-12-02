//go:build integration

package integration

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"github.com/stewieko-lgtm/netlab/internal/netplumb"
	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netns"
)

// newNS adlandırılmış bir netns oluşturur; çağıran iş parçacığının netns'i değişmez.
func newNS(t *testing.T, name string) netns.NsHandle {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("root gerekli")
	}
	var h netns.NsHandle
	var err error
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread()
		orig, e := netns.Get()
		if e != nil {
			err = e
			runtime.UnlockOSThread()
			return
		}
		defer orig.Close()
		h, err = netns.NewNamed(name)
		if serr := netns.Set(orig); serr != nil {
			// İş parçacığı kirlendi; kilidi açmadan çık (iş parçacığı sonlanır).
			return
		}
		runtime.UnlockOSThread()
	}()
	<-done
	if err != nil {
		t.Skipf("netns oluşturulamıyor: %v", err)
	}
	t.Cleanup(func() {
		h.Close()
		_ = netns.DeleteNamed(name)
	})
	return h
}

// runInNS komutu ns içinde çalıştırır (iş parçacığı kilitlenir, sonra geri alınır).
func runInNS(ns netns.NsHandle, name string, args ...string) ([]byte, error) {
	var out []byte
	var err error
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread()
		orig, e := netns.Get()
		if e != nil {
			err = e
			runtime.UnlockOSThread()
			return
		}
		defer orig.Close()
		if e := netns.Set(ns); e != nil {
			err = e
			runtime.UnlockOSThread()
			return
		}
		out, err = exec.Command(name, args...).CombinedOutput()
		if netns.Set(orig) == nil {
			runtime.UnlockOSThread()
		}
	}()
	<-done
	return out, err
}

// ping ns içinden dst'ye bir ICMP echo gönderir.
func ping(t *testing.T, ns netns.NsHandle, dst string) error {
	t.Helper()
	var out []byte
	var err error
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread()
		orig, e := netns.Get()
		if e != nil {
			err = e
			runtime.UnlockOSThread()
			return
		}
		defer orig.Close()
		if e := netns.Set(ns); e != nil {
			err = e
			runtime.UnlockOSThread()
			return
		}
		out, err = exec.Command("ping", "-c", "1", "-W", "3", dst).CombinedOutput()
		if netns.Set(orig) == nil {
			runtime.UnlockOSThread()
		}
	}()
	<-done
	if err != nil {
		return fmt.Errorf("ping %s: %w: %s", dst, err, out)
	}
	return nil
}

func needPing(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("ping"); err != nil {
		t.Skip("ping bulunamadı")
	}
}

func nlLinks(t *testing.T) []string {
	t.Helper()
	links, err := netlink.LinkList()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, l := range links {
		if strings.HasPrefix(l.Attrs().Name, netplumb.NamePrefix) {
			out = append(out, l.Attrs().Name)
		}
	}
	return out
}

func TestVethPing(t *testing.T) {
	needPing(t)
	a, b := newNS(t, "nltest-a"), newNS(t, "nltest-b")
	n := netplumb.NewNamer("itest1")
	t.Cleanup(func() { _ = netplumb.Teardown(n.Prefix()) })

	if err := netplumb.CreateVethPair(a, "eth0", b, "eth0", n.Temp("a"), n.Temp("b")); err != nil {
		t.Fatal(err)
	}
	if err := netplumb.SetAddr(a, "eth0", "10.77.0.1/24"); err != nil {
		t.Fatal(err)
	}
	if err := netplumb.SetAddr(b, "eth0", "10.77.0.2/24"); err != nil {
		t.Fatal(err)
	}
	if err := ping(t, a, "10.77.0.2"); err != nil {
		t.Fatal(err)
	}
	if left := nlLinks(t); len(left) != 0 {
		t.Fatalf("host'ta geçici uç kaldı: %v", left)
	}
}

func TestBridgeThreeNS(t *testing.T) {
	needPing(t)
	n := netplumb.NewNamer("itest2")
	t.Cleanup(func() { _ = netplumb.Teardown(n.Prefix()) })
	br := n.Bridge("sw1")
	if err := netplumb.CreateBridge(br); err != nil {
		t.Skipf("bridge oluşturulamıyor: %v", err)
	}
	var nss []netns.NsHandle
	for i := 1; i <= 3; i++ {
		ns := newNS(t, fmt.Sprintf("nltest-pc%d", i))
		nss = append(nss, ns)
		if err := netplumb.AttachToBridge(br, ns, "eth0", n.Veth(fmt.Sprintf("pc%d", i), "eth0")); err != nil {
			t.Fatal(err)
		}
		if err := netplumb.SetAddr(ns, "eth0", fmt.Sprintf("10.78.0.%d/24", i)); err != nil {
			t.Fatal(err)
		}
	}
	for i, ns := range nss {
		for j := range nss {
			if i == j {
				continue
			}
			if err := ping(t, ns, fmt.Sprintf("10.78.0.%d", j+1)); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestTeardownNoResidue(t *testing.T) {
	a, b := newNS(t, "nltest-ta"), newNS(t, "nltest-tb")
	n := netplumb.NewNamer("itest3")
	br := n.Bridge("sw1")
	if err := netplumb.CreateBridge(br); err != nil {
		t.Skipf("bridge oluşturulamıyor: %v", err)
	}
	if err := netplumb.AttachToBridge(br, a, "eth0", n.Veth("a", "eth0")); err != nil {
		t.Fatal(err)
	}
	if err := netplumb.AttachToBridge(br, b, "eth0", n.Veth("b", "eth0")); err != nil {
		t.Fatal(err)
	}
	if len(nlLinks(t)) != 3 {
		t.Fatalf("3 kaynak bekleniyordu: %v", nlLinks(t))
	}
	if err := netplumb.Teardown(n.Prefix()); err != nil {
		t.Fatal(err)
	}
	if left := nlLinks(t); len(left) != 0 {
		t.Fatalf("artık kaynak: %v", left)
	}
	if out, _ := exec.Command("nft", "list", "tables").CombinedOutput(); strings.Contains(string(out), "netlab") {
		t.Fatalf("netlab nft tablosu kaldı: %s", out)
	}
}

func dnsmasqPIDs(t *testing.T, needle string) []string {
	t.Helper()
	ents, _ := os.ReadDir("/proc")
	var out []string
	for _, e := range ents {
		b, err := os.ReadFile("/proc/" + e.Name() + "/cmdline")
		if err != nil {
			continue
		}
		c := strings.ReplaceAll(string(b), "\x00", " ")
		if strings.Contains(c, "dnsmasq") && strings.Contains(c, needle) {
			out = append(out, e.Name())
		}
	}
	return out
}

func readForward(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("/proc/sys/net/ipv4/ip_forward")
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

func nftHasNetlab() bool {
	out, _ := exec.Command("nft", "list", "tables").CombinedOutput()
	return strings.Contains(string(out), "netlab")
}

func needInternetTools(t *testing.T) {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("root gerekli")
	}
	for _, b := range []string{"dnsmasq", "nft"} {
		if _, err := exec.LookPath(b); err != nil {
			t.Skipf("%s bulunamadı", b)
		}
	}
}

// forceDockerLikeFirewall iptables varsa FORWARD politikasını DROP yapar ve
// DOCKER-USER zincirini (yoksa) kurar; test sonunda eski hale getirir.
func forceDockerLikeFirewall(t *testing.T) bool {
	t.Helper()
	if _, err := exec.LookPath("iptables"); err != nil {
		return false
	}
	out, err := exec.Command("iptables", "-S", "FORWARD").Output()
	if err != nil {
		return false
	}
	policy := "ACCEPT"
	for _, l := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(l, "-P FORWARD ") {
			policy = strings.Fields(l)[2]
		}
	}
	createdChain := false
	createdFilter := exec.Command("nft", "list", "table", "ip", "filter").Run() != nil
	if exec.Command("iptables", "-n", "-L", "DOCKER-USER").Run() != nil {
		if exec.Command("iptables", "-N", "DOCKER-USER").Run() != nil {
			return false
		}
		if exec.Command("iptables", "-I", "FORWARD", "-j", "DOCKER-USER").Run() != nil {
			_ = exec.Command("iptables", "-X", "DOCKER-USER").Run()
			return false
		}
		createdChain = true
	}
	if err := exec.Command("iptables", "-P", "FORWARD", "DROP").Run(); err != nil {
		return false
	}
	t.Cleanup(func() {
		_ = exec.Command("iptables", "-P", "FORWARD", policy).Run()
		defer func() {
			// iptables-nft test sırasında "ip filter" tablosunu oluşturduysa artığı sil.
			if createdFilter {
				_ = exec.Command("nft", "delete", "table", "ip", "filter").Run()
			}
		}()
		if createdChain {
			_ = exec.Command("iptables", "-D", "FORWARD", "-j", "DOCKER-USER").Run()
			_ = exec.Command("iptables", "-F", "DOCKER-USER").Run()
			_ = exec.Command("iptables", "-X", "DOCKER-USER").Run()
		}
	})
	return true
}

func TestSetupInternet(t *testing.T) {
	needInternetTools(t)
	needPing(t)
	prevFwd := readForward(t)
	dropped := forceDockerLikeFirewall(t)
	if !dropped {
		t.Log("iptables yok/çalışmıyor: FORWARD DROP senaryosu atlandı")
	}

	n := netplumb.NewNamer("itest4")
	t.Cleanup(func() { _ = netplumb.Teardown(n.Prefix()) })

	// "Uplink" rolündeki netns: host'a veth ile bağlı, 10.79.0.0/24'ü bilmiyor,
	// yani cevapları yalnızca masquerade ile dönebilir.
	up := newNS(t, "nltest-up")
	hostNS, err := netns.Get()
	if err != nil {
		t.Fatal(err)
	}
	defer hostNS.Close()
	upHost := n.Veth("up", "host")
	if err := netplumb.CreateVethPair(hostNS, upHost, up, "eth0", n.Temp("ua"), n.Temp("ub")); err != nil {
		t.Fatal(err)
	}
	if err := netplumb.SetAddr(hostNS, upHost, "10.99.0.1/30"); err != nil {
		t.Fatal(err)
	}
	if err := netplumb.SetAddr(up, "eth0", "10.99.0.2/30"); err != nil {
		t.Fatal(err)
	}
	if err := netplumb.SetDefaultRoute(up, "10.99.0.1"); err != nil {
		t.Fatal(err)
	}

	br := n.Bridge("inet")
	h, err := netplumb.SetupInternet(br, "10.79.0.1/24", upHost)
	if err != nil {
		t.Fatalf("SetupInternet: %v", err)
	}
	closed := false
	t.Cleanup(func() {
		if !closed {
			_ = h.Close()
		}
	})
	if readForward(t) != "1" {
		t.Error("ip_forward 1 olmalı")
	}
	if len(dnsmasqPIDs(t, "--interface="+br)) == 0 {
		t.Error("dnsmasq çalışmıyor")
	}
	out, _ := exec.Command("nft", "list", "table", "ip", "netlab").CombinedOutput()
	for _, w := range []string{"masquerade", "hook forward", `iifname "` + br + `" accept`} {
		if !strings.Contains(string(out), w) {
			t.Errorf("nft çıktısında %q yok:\n%s", w, out)
		}
	}

	pc := newNS(t, "nltest-pc")
	if err := netplumb.AttachToBridge(br, pc, "eth0", n.Veth("pc", "eth0")); err != nil {
		t.Fatal(err)
	}
	if err := netplumb.SetAddr(pc, "eth0", "10.79.0.10/24"); err != nil {
		t.Fatal(err)
	}
	if err := netplumb.SetDefaultRoute(pc, "10.79.0.1"); err != nil {
		t.Fatal(err)
	}
	if err := ping(t, pc, "10.79.0.1"); err != nil {
		t.Fatalf("gateway ping: %v", err)
	}
	// Gateway ötesi: host üzerinden forward + NAT ile uplink netns'ine.
	if err := ping(t, pc, "10.99.0.2"); err != nil {
		t.Fatalf("uçtan uca NAT/forward (FORWARD DROP=%v): %v", dropped, err)
	}

	t.Run("dhcp", func(t *testing.T) {
		if _, err := exec.LookPath("dhclient"); err != nil {
			t.Skip("dhclient yok (udhcpc/busybox da kullanılmadı): DHCP istemci testi atlandı")
		}
		c := newNS(t, "nltest-dhcp")
		if err := netplumb.AttachToBridge(br, c, "eth0", n.Veth("dh", "eth0")); err != nil {
			t.Fatal(err)
		}
		if out, err := runInNS(c, "dhclient", "-1", "-v", "eth0"); err != nil {
			t.Fatalf("dhclient: %v: %s", err, out)
		}
		out, _ := runInNS(c, "ip", "-4", "-o", "addr", "show", "eth0")
		if !strings.Contains(string(out), "10.79.0.") {
			t.Fatalf("DHCP adresi alınamadı: %s", out)
		}
	})

	if err := h.Close(); err != nil {
		t.Fatal(err)
	}
	closed = true
	if err := h.Close(); err != nil {
		t.Fatalf("ikinci Close: %v", err)
	}
	if len(dnsmasqPIDs(t, "--interface="+br)) != 0 {
		t.Error("Close sonrası dnsmasq yaşıyor")
	}
	if nftHasNetlab() {
		out, _ := exec.Command("nft", "list", "table", "ip", "netlab").CombinedOutput()
		t.Errorf("Close sonrası netlab tablosu kaldı:\n%s", out)
	}
	if got := readForward(t); got != prevFwd {
		t.Errorf("ip_forward %q -> %q geri alınmadı", prevFwd, got)
	}
	if out, _ := exec.Command("iptables", "-S", "DOCKER-USER").Output(); strings.Contains(string(out), "nl") {
		t.Errorf("DOCKER-USER'da artık kural: %s", out)
	}
}

func TestTeardownPrefixKeepsOtherLabs(t *testing.T) {
	needInternetTools(t)
	prevFwd := readForward(t)
	forceDockerLikeFirewall(t)
	n1, n2 := netplumb.NewNamer("itest5"), netplumb.NewNamer("itest6")
	t.Cleanup(func() { _ = netplumb.Teardown(n1.Prefix()); _ = netplumb.Teardown(n2.Prefix()) })
	h1, err := netplumb.SetupInternet(n1.Bridge("inet"), "10.80.0.1/24", "lo")
	if err != nil {
		t.Fatal(err)
	}
	h2, err := netplumb.SetupInternet(n2.Bridge("inet"), "10.81.0.1/24", "lo")
	if err != nil {
		t.Fatal(err)
	}
	if err := netplumb.Teardown(n1.Prefix()); err != nil {
		t.Fatal(err)
	}
	out, _ := exec.Command("nft", "list", "table", "ip", "netlab").CombinedOutput()
	if strings.Contains(string(out), n1.Bridge("inet")) || !strings.Contains(string(out), n2.Bridge("inet")) {
		t.Fatalf("Teardown yalnızca lab1 kurallarını silmeli:\n%s", out)
	}
	if readForward(t) != "1" {
		t.Fatal("ip_forward hâlâ 1 olmalı")
	}
	_ = h1.Close() // bridge zaten silindi; hata önemsiz
	if err := h2.Close(); err != nil {
		t.Fatal(err)
	}
	if nftHasNetlab() {
		t.Fatal("son Close sonrası tablo kalmamalı")
	}
	if got := readForward(t); got != prevFwd {
		t.Fatalf("ip_forward %q -> %q", prevFwd, got)
	}
}
