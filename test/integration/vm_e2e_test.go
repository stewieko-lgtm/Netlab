//go:build integration

package integration

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/api"
	"github.com/stewieko-lgtm/netlab/internal/images"
	"github.com/stewieko-lgtm/netlab/internal/lab"
	"github.com/stewieko-lgtm/netlab/internal/model"
	"github.com/stewieko-lgtm/netlab/internal/netplumb"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
	"github.com/stewieko-lgtm/netlab/internal/runtime/netnsrt"
	"github.com/stewieko-lgtm/netlab/internal/runtime/qemurt"
	"github.com/stewieko-lgtm/netlab/internal/runtime/router"
	"github.com/stewieko-lgtm/netlab/internal/templates"
	"github.com/stewieko-lgtm/netlab/internal/trace"
)

const alpineISOIndex = "https://dl-cdn.alpinelinux.org/alpine/v3.20/releases/x86_64/"

// vmE2EISO Alpine virt ISO'sunun yolunu döner; indirilemezse Skip eder.
func vmE2EISO(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("NETLAB_TEST_ISO"); p != "" {
		if _, err := os.Stat(p); err != nil {
			t.Skipf("NETLAB_TEST_ISO: %v", err)
		}
		return p
	}
	dst := filepath.Join(alpineDir, "alpine-virt.iso")
	if _, err := os.Stat(dst); err == nil {
		return dst
	}
	if err := os.MkdirAll(alpineDir, 0o755); err != nil {
		t.Skip(err)
	}
	out, err := exec.Command("curl", "-fsS", "-m", "60", alpineISOIndex).Output()
	if err != nil {
		t.Skipf("imaj dizini alınamadı: %v", err)
	}
	rx := regexp.MustCompile(`alpine-virt-3\.20\.(\d+)-x86_64\.iso`)
	best, bestN := "", -1
	for _, m := range rx.FindAllStringSubmatch(string(out), -1) {
		if n, _ := strconv.Atoi(m[1]); n > bestN {
			best, bestN = m[0], n
		}
	}
	if best == "" {
		t.Skip("alpine-virt ISO adı bulunamadı")
	}
	tmp := dst + ".part"
	if o, err := exec.Command("curl", "-fsS", "-m", "600", "-o", tmp, alpineISOIndex+best).CombinedOutput(); err != nil {
		t.Skipf("ISO indirilemedi: %v: %s", err, o)
	}
	if err := os.Rename(tmp, dst); err != nil {
		t.Skip(err)
	}
	return dst
}

// vmE2ELib ISO'yu yükleme akışından geçirip generic-linux şablonuyla hazır imaj yapar.
func vmE2ELib(t *testing.T, iso string) *images.Library {
	t.Helper()
	lib := &images.Library{Dir: filepath.Join(t.TempDir(), "images")}
	if err := lib.Init(); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(iso)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	up, err := lib.NewUpload(filepath.Base(iso), st.Size())
	if err != nil {
		t.Fatal(err)
	}
	const chunk = 16 << 20
	for off := int64(0); off < st.Size(); {
		n := min(int64(chunk), st.Size()-off)
		if _, err := lib.WriteChunk(up.ID, off, io.LimitReader(f, n)); err != nil {
			t.Fatalf("WriteChunk@%d: %v", off, err)
		}
		off += n
	}
	if _, err := lib.Complete(up.ID, "generic-linux", "3.20"); err != nil {
		t.Fatal(err)
	}
	lib.Wait()
	im, ok := lib.Get(up.ID)
	if !ok || im.Status != images.StatusReady {
		t.Fatalf("imaj hazır değil: %+v", im)
	}
	if _, format, err := lib.Resolve(im.ID); err != nil || format != "iso" {
		t.Fatalf("Resolve: format=%q err=%v", format, err)
	}
	return lib
}

// qemuProcs komut satırında dizin geçen qemu süreçlerini listeler.
func qemuProcs(dir string) []string {
	out, _ := exec.Command("pgrep", "-af", "qemu-system").Output()
	var l []string
	for _, ln := range strings.Split(string(out), "\n") {
		if strings.Contains(ln, dir) {
			l = append(l, ln)
		}
	}
	return l
}

func tapLinks(t *testing.T, pre string) []string {
	t.Helper()
	var l []string
	for _, n := range nlLinks(t) {
		if strings.HasPrefix(n, pre) || strings.HasPrefix(n, "tap") {
			l = append(l, n)
		}
	}
	return l
}

// vmLogin seri konsolda root ile oturum açar ve komut istemini bekler.
func vmLogin(t *testing.T, c *console, name string) {
	t.Helper()
	c.send("\n")
	if s, ok := c.expect(`login:\s*$`, 90*time.Second); !ok {
		t.Fatalf("%s: seri konsolda login: gelmedi:\n%s", name, s)
	}
	c.reset()
	c.send("root\n")
	s, ok := c.expect(`(?m)(#\s*(\x1b\[[0-9;?]*[A-Za-z]\s*)*$|Password:)`, 90*time.Second)
	if !ok || strings.Contains(s, "Password:") {
		t.Fatalf("%s: root girişi olmadı:\n%s", name, s)
	}
}

// vmRun komutu konsolda çalıştırır; RC<n>END işaretçisine kadar çıktıyı döner.
func vmRun(t *testing.T, c *console, name, cmd string, d time.Duration) string {
	t.Helper()
	c.reset()
	c.send(cmd + "; echo RC$?END\n")
	s, ok := c.expect(`RC\d+END`, d)
	if !ok {
		t.Fatalf("%s: %q zaman aşımı:\n%s", name, cmd, s)
	}
	return s
}

func TestVME2E(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("root gerekli")
	}
	for _, b := range []string{"qemu-system-x86_64", "qemu-img", "nsenter", "ping"} {
		if _, err := exec.LookPath(b); err != nil {
			t.Skip(b + " yok")
		}
	}
	iso := vmE2EISO(t)
	lib := vmE2ELib(t, iso)

	pcRT, err := netnsrt.New()
	if err != nil {
		t.Skip(err)
	}
	vmsDir := t.TempDir()
	qrt := qemurt.New(qemurt.Options{VMsDir: vmsDir, AllowTCG: true, Log: t.Logf, StopTimeout: 10 * time.Second})
	r, err := router.New(map[model.NodeKind]rt.Runtime{model.KindPC: pcRT, model.KindRouter: pcRT, model.KindVM: qrt})
	if err != nil {
		t.Fatal(err)
	}
	m := lab.New(r, nil, "")
	m.VM = &lab.VMSupport{
		Resolve:      api.NewVMResolver(templates.Catalog(), lib),
		MemAvailable: lab.MemAvailableFromProc,
		RAMCheck:     true,
		MgmtPool:     netip.MustParsePrefix("172.30.0.0/16"),
	}

	vmCfg := map[string]string{"cpus": "1", "ramMb": "256"}
	vmNode := func(id string) model.Node {
		n := labNode(id, model.KindVM, vmCfg, labIf("eth0", ""))
		n.Template = "generic-linux"
		return n
	}
	topo := &model.Topology{ID: "vme2e", Name: "vme2e",
		Nodes: []model.Node{
			vmNode("vm1"), vmNode("vm2"),
			labNode("pc1", model.KindPC, nil, labIf("eth0", "10.77.0.3/24")),
			labNode("sw1", model.KindSwitch, nil, labIf("p1", ""), labIf("p2", ""), labIf("p3", "")),
		},
		Links: []model.Link{
			labLink("l1", "vm1", "eth0", "sw1", "p1"),
			labLink("l2", "vm2", "eth0", "sw1", "p2"),
			labLink("l3", "pc1", "eth0", "sw1", "p3"),
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	start := time.Now()
	tr, ch := traceLab(t, m, topo)
	_ = tr
	t.Logf("Deploy tamam (%s)", time.Since(start).Round(time.Second))

	// Durum: booting -> running.
	st, _ := m.State(topo.ID)
	for _, id := range []string{"vm1", "vm2"} {
		if s := st.Nodes[id].Status; s != lab.StatusBooting && s != lab.StatusRunning {
			t.Errorf("%s ilk durum %q, booting/running bekleniyordu", id, s)
		}
	}
	waitDeadline := time.Now().Add(6 * time.Minute)
	for {
		st, _ = m.State(topo.ID)
		if st.Nodes["vm1"].Status == lab.StatusRunning && st.Nodes["vm2"].Status == lab.StatusRunning {
			break
		}
		for _, id := range []string{"vm1", "vm2"} {
			if st.Nodes[id].Status == lab.StatusError {
				t.Fatalf("%s hata: %s", id, st.Nodes[id].Error)
			}
		}
		if time.Now().After(waitDeadline) {
			t.Fatalf("VM'ler 6 dk içinde running olmadı: vm1=%s vm2=%s", st.Nodes["vm1"].Status, st.Nodes["vm2"].Status)
		}
		time.Sleep(time.Second)
	}
	t.Logf("iki VM running (%s)", time.Since(start).Round(time.Second))

	// Seri konsol: giriş + IP.
	cons := map[string]*console{}
	for i, id := range []string{"vm1", "vm2"} {
		h := labHandle(t, m, topo.ID, id)
		p, err := r.AttachPTY(ctx, h, nil)
		if err != nil {
			t.Fatalf("AttachPTY %s: %v", id, err)
		}
		defer p.Close()
		c := newConsole(p)
		cons[id] = c
		vmLogin(t, c, id)
		out := vmRun(t, c, id, fmt.Sprintf("ip link set eth0 up; ip addr add 10.77.0.%d/24 dev eth0", i+1), 30*time.Second)
		if !strings.Contains(out, "RC0END") {
			t.Fatalf("%s ip komutu: %s", id, out)
		}
	}
	time.Sleep(3 * time.Second)
	drain(ch) // ısınma/ARP olaylarını at

	for _, dst := range []string{"10.77.0.2", "10.77.0.3"} {
		out := vmRun(t, cons["vm1"], "vm1", "ping -c 3 -W 5 "+dst, 90*time.Second)
		t.Logf("vm1 -> %s:\n%s", dst, out)
		if !strings.Contains(out, "0% packet loss") || !strings.Contains(out, "RC0END") {
			t.Errorf("vm1 -> %s ping başarısız", dst)
		}
	}
	evs := drain(ch)
	req, rep := 0, 0
	for _, e := range evs {
		if e.LinkID != "l1" {
			continue
		}
		switch e.Type {
		case trace.TypeEchoRequest:
			req++
		case trace.TypeEchoReply:
			rep++
		}
	}
	t.Logf("trace: toplam %d olay; l1 (vm1-sw1) echo-request=%d echo-reply=%d", len(evs), req, rep)
	if req == 0 || rep == 0 {
		t.Errorf("l1 üzerinde ICMP echo olayı yok:\n%s", dump(evs))
	}

	// pc1 -> vm1.
	pc := labHandle(t, m, topo.ID, "pc1")
	pctx, pcancel := context.WithTimeout(ctx, 30*time.Second)
	out, errb, code, err := r.Exec(pctx, pc, []string{"ping", "-c", "2", "-W", "5", "10.77.0.1"})
	pcancel()
	t.Logf("pc1 -> vm1 (çıkış %d):\n%s%s", code, bytes.TrimSpace(out), errb)
	if err != nil || code != 0 || !strings.Contains(string(out), "0% packet loss") {
		t.Errorf("pc1 -> vm1 ping başarısız: err=%v code=%d", err, code)
	}

	// Destroy + artık denetimi.
	handles := []rt.Handle{labHandle(t, m, topo.ID, "vm1"), labHandle(t, m, topo.ID, "vm2")}
	if err := m.Destroy(context.Background(), topo.ID); err != nil {
		t.Errorf("Destroy: %v", err)
	}
	if err := m.Cleanup(context.Background()); err != nil {
		t.Errorf("Cleanup: %v", err)
	}
	// Destroy kalıcı diskleri bilerek korur; lab silinmiş gibi onları da temizle.
	if err := m.PurgeLab(context.Background(), topo.ID); err != nil {
		t.Errorf("PurgeLab: %v", err)
	}
	time.Sleep(time.Second)
	assertNoResidue(t, r, topo.ID, "")
	if q := qemuProcs(vmsDir); len(q) != 0 {
		t.Errorf("artık qemu süreci: %v", q)
	}
	for _, h := range handles {
		if _, err := os.Stat("/run/netns/" + h.ID); err == nil {
			t.Errorf("netns %s kaldı", h.ID)
		}
	}
	if out, _ := exec.Command("ip", "netns", "list").Output(); strings.Contains(string(out), netplumb.NewNamer(topo.ID).Prefix()) {
		t.Errorf("artık netns:\n%s", out)
	}
	if l := tapLinks(t, "tap"); len(l) != 0 {
		sort.Strings(l)
		t.Errorf("artık tap/link: %v", l)
	}
	if ents, _ := os.ReadDir(vmsDir); len(ents) != 0 {
		var n []string
		for _, e := range ents {
			n = append(n, e.Name())
		}
		t.Errorf("VMsDir'de artık: %v", n)
	}
	t.Logf("toplam süre %s", time.Since(start).Round(time.Second))
}
