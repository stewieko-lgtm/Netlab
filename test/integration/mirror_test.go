//go:build integration

package integration

import (
	"net"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/netplumb"
	"github.com/vishvananda/netns"
	"golang.org/x/sys/unix"
)

// openPacketIn ns içinde ifname'e bağlı AF_PACKET soketi açar (soket ns'e bağlı kalır).
func openPacketIn(t *testing.T, ns netns.NsHandle, ifname string) int {
	t.Helper()
	fd := -1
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
		fd, err = unix.Socket(unix.AF_PACKET, unix.SOCK_RAW|unix.SOCK_CLOEXEC, 0)
		if err == nil {
			var ifi int
			ifi, err = ifindexOf(ifname)
			if err == nil {
				err = unix.Bind(fd, &unix.SockaddrLinklayer{Protocol: 0x0300, Ifindex: ifi}) // htons(ETH_P_ALL)
			}
			if err == nil {
				tv := unix.NsecToTimeval(int64(200 * time.Millisecond))
				err = unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &tv)
			}
		}
		if netns.Set(orig) == nil {
			runtime.UnlockOSThread()
		}
	}()
	<-done
	if err != nil {
		t.Fatalf("AF_PACKET %s: %v", ifname, err)
	}
	t.Cleanup(func() { unix.Close(fd) })
	return fd
}

func ifindexOf(name string) (int, error) {
	ifc, err := net.InterfaceByName(name) // geçerli thread'in netns'i
	if err != nil {
		return 0, err
	}
	return ifc.Index, nil
}

// icmpSeen yönlere göre (outgoing=PACKET_OUTGOING) görülen ICMP echo tür sayıları.
type icmpSeen struct {
	mu  sync.Mutex
	got map[string]int // "out-req", "in-reply", ...
}

func collectICMP(fd int, stop <-chan struct{}, s *icmpSeen) {
	buf := make([]byte, 2048)
	for {
		select {
		case <-stop:
			return
		default:
		}
		n, from, err := unix.Recvfrom(fd, buf, 0)
		if err != nil || n < 35 {
			continue
		}
		if buf[12] != 0x08 || buf[13] != 0x00 || buf[23] != 1 { // IPv4 + ICMP
			continue
		}
		ihl := int(buf[14]&0x0f) * 4
		typ := buf[14+ihl]
		dir := "in"
		if ll, ok := from.(*unix.SockaddrLinklayer); ok && ll.Pkttype == unix.PACKET_OUTGOING {
			dir = "out"
		}
		kind := map[byte]string{8: "req", 0: "reply"}[typ]
		if kind == "" {
			continue
		}
		s.mu.Lock()
		s.got[dir+"-"+kind]++
		s.mu.Unlock()
	}
}

func TestMirrorPair(t *testing.T) {
	for _, tc := range []struct {
		name string
		u32  bool
	}{{"matchall", false}, {"u32", true}} {
		t.Run(tc.name, func(t *testing.T) {
			netplumb.SetMirrorForceU32ForTest(tc.u32)
			t.Cleanup(func() { netplumb.SetMirrorForceU32ForTest(false) })
			testMirrorPair(t)
		})
	}
}

func testMirrorPair(t *testing.T) {
	needPing(t)
	nsA := newNS(t, "nlmir-a")
	nsB := newNS(t, "nlmir-b")
	nsV := newNS(t, "nlmir-v")
	t.Cleanup(func() { _ = netplumb.UnmirrorPair("/run/netns/nlmir-v", "ethx", "tapy") })

	if err := netplumb.CreateVethPair(nsA, "eth0", nsV, "ethx", "nlmirh1", "nlmirh2"); err != nil {
		t.Fatal(err)
	}
	if err := netplumb.CreateVethPair(nsV, "tapy", nsB, "eth0", "nlmirh3", "nlmirh4"); err != nil {
		t.Fatal(err)
	}
	if err := netplumb.SetAddr(nsA, "eth0", "10.99.0.1/24"); err != nil {
		t.Fatal(err)
	}
	if err := netplumb.SetAddr(nsB, "eth0", "10.99.0.2/24"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ { // idempotent
		if err := netplumb.MirrorPair("/run/netns/nlmir-v", "ethx", "tapy"); err != nil {
			t.Fatalf("MirrorPair #%d: %v", i, err)
		}
	}

	seen := map[string]*icmpSeen{}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for _, ifn := range []string{"ethx", "tapy"} {
		s := &icmpSeen{got: map[string]int{}}
		seen[ifn] = s
		fd := openPacketIn(t, nsV, ifn)
		wg.Add(1)
		go func() { defer wg.Done(); collectICMP(fd, stop, s) }()
	}
	if err := ping(t, nsA, "10.99.0.2"); err != nil {
		close(stop)
		wg.Wait()
		t.Fatalf("A->B ping: %v", err)
	}
	time.Sleep(300 * time.Millisecond)
	close(stop)
	wg.Wait()
	for ifn, s := range seen {
		t.Logf("V/%s: %v", ifn, s.got)
	}
	e := seen["ethx"].got
	if e["in-req"] == 0 || e["out-reply"] == 0 {
		t.Errorf("ethx üzerinde gelen request ve giden reply görülmedi: %v", e)
	}

	if err := netplumb.UnmirrorPair("/run/netns/nlmir-v", "ethx", "tapy"); err != nil {
		t.Fatalf("UnmirrorPair: %v", err)
	}
	if err := ping(t, nsA, "10.99.0.2"); err == nil {
		t.Error("unmirror sonrası ping geçmemeliydi")
	}
	if err := netplumb.UnmirrorPair("/run/netns/nlmir-v", "ethx", "tapy"); err != nil {
		t.Errorf("UnmirrorPair tekrar: %v", err)
	}
}

func dnsmasqCmdlines(t *testing.T, needle string) []string {
	var r []string
	ents, _ := os.ReadDir("/proc")
	for _, e := range ents {
		b, err := os.ReadFile("/proc/" + e.Name() + "/cmdline")
		if err != nil {
			continue
		}
		c := strings.ReplaceAll(string(b), "\x00", " ")
		if strings.Contains(c, "dnsmasq") && strings.Contains(c, needle) {
			r = append(r, c)
		}
	}
	return r
}

func TestInternetOptsHosts(t *testing.T) {
	needInternetTools(t)
	prevFwd := readForward(t)
	n := netplumb.NewNamer("itest5")
	t.Cleanup(func() { _ = netplumb.Teardown(n.Prefix()) })
	br := n.Bridge("inet")
	h, err := netplumb.SetupInternetOpts(netplumb.InternetOpts{
		Bridge: br, CIDR: "10.82.0.1/24", Uplink: "lo", NoDHCPRange: true,
		Hosts: []netplumb.DHCPHost{{MAC: "52:54:00:11:22:33", IP: "10.82.0.10", Name: "vm1"}},
	})
	if err != nil {
		t.Fatalf("SetupInternetOpts: %v", err)
	}
	cl := dnsmasqCmdlines(t, "--interface="+br)
	if len(cl) != 1 || !strings.Contains(cl[0], "--dhcp-host=52:54:00:11:22:33,10.82.0.10,vm1") || !strings.Contains(cl[0], "10.82.0.0,static") {
		t.Fatalf("dnsmasq cmdline beklenen değil: %q", cl)
	}
	// Gerçek DHCP: udhcpc/dhclient varsa dene.
	if _, err := exec.LookPath("udhcpc"); err != nil {
		t.Log("udhcpc yok: gerçek DHCP alımı atlandı")
	}
	if err := h.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if cl := dnsmasqCmdlines(t, "--interface="+br); len(cl) != 0 {
		t.Errorf("Close sonrası dnsmasq kaldı: %q", cl)
	}
	if nftHasNetlab() {
		t.Error("nft tablosu kaldı")
	}
	if got := readForward(t); got != prevFwd {
		t.Errorf("ip_forward %q, beklenen %q", got, prevFwd)
	}
}
