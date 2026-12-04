//go:build integration

package integration

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
	"github.com/stewieko-lgtm/netlab/internal/runtime/qemurt"
	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netns"
)

const (
	alpineDir   = "/var/tmp/netlab-test"
	alpineIndex = "https://dl-cdn.alpinelinux.org/alpine/v3.20/releases/cloud/"
)

// qemurtImage test imajının yolunu döner; bulunamaz/indirilemezse Skip.
func qemurtImage(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("NETLAB_TEST_QCOW2"); p != "" {
		if _, err := os.Stat(p); err != nil {
			t.Skipf("NETLAB_TEST_QCOW2: %v", err)
		}
		return p
	}
	dst := filepath.Join(alpineDir, "alpine.qcow2")
	if _, err := os.Stat(dst); err == nil {
		return dst
	}
	if err := os.MkdirAll(alpineDir, 0o755); err != nil {
		t.Skip(err)
	}
	out, err := exec.Command("curl", "-fsS", "-m", "60", alpineIndex).Output()
	if err != nil {
		t.Skipf("imaj dizini alınamadı: %v", err)
	}
	re := regexp.MustCompile(`nocloud_alpine-(3\.20\.\d+)-x86_64-bios-tiny-r0\.qcow2`)
	var names []string
	for _, m := range re.FindAllStringSubmatch(string(out), -1) {
		names = append(names, m[0])
	}
	if len(names) == 0 {
		t.Skip("imaj adı bulunamadı")
	}
	patch := func(s string) int {
		n, _ := strconv.Atoi(strings.Split(re.FindStringSubmatch(s)[1], ".")[2])
		return n
	}
	sort.Slice(names, func(i, j int) bool { return patch(names[i]) < patch(names[j]) })
	tmp := dst + ".part"
	if out, err := exec.Command("curl", "-fsS", "-m", "600", "-o", tmp, alpineIndex+names[len(names)-1]).CombinedOutput(); err != nil {
		t.Skipf("imaj indirilemedi: %v: %s", err, out)
	}
	if err := os.Rename(tmp, dst); err != nil {
		t.Skip(err)
	}
	return dst
}

func qemurtNew(t *testing.T) *qemurt.Runtime {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("root gerekli")
	}
	for _, b := range []string{"qemu-system-x86_64", "qemu-img", "nsenter"} {
		if _, err := exec.LookPath(b); err != nil {
			t.Skip(b + " yok")
		}
	}
	return qemurt.New(qemurt.Options{VMsDir: t.TempDir(), AllowTCG: true, Log: t.Logf, StopTimeout: 5 * time.Second})
}

func qemurtSpec(lab, node, img string) rt.NodeSpec {
	return rt.NodeSpec{LabID: lab, NodeID: node, Kind: model.KindVM, VM: &rt.VMSpec{
		ImagePath: img, ImageFormat: "qcow2", CPUs: 1, RAMMB: 256, DiskBus: "virtio",
		NICModel: "virtio-net-pci", IfNames: []string{"eth0"}, ReadyRegex: `login:\s*$`}}
}

// qemurtCleanup Remove sonrası artık (netns, dizin) olmadığını doğrular.
func qemurtCleanup(t *testing.T, r *qemurt.Runtime, lab string, hs ...rt.Handle) {
	t.Helper()
	ctx := context.Background()
	for _, h := range hs {
		if err := r.Remove(ctx, h); err != nil {
			t.Errorf("Remove %s: %v", h.ID, err)
		}
		if _, err := os.Stat("/run/netns/" + h.ID); err == nil {
			t.Errorf("netns %s kaldı", h.ID)
		}
	}
	if left, _ := r.List(ctx, lab); len(left) != 0 {
		t.Errorf("artık: %+v", left)
	}
}

type lockedBuf struct {
	mu sync.Mutex
	b  []byte
}

func (l *lockedBuf) Write(p []byte) { l.mu.Lock(); l.b = append(l.b, p...); l.mu.Unlock() }
func (l *lockedBuf) String() string { l.mu.Lock(); defer l.mu.Unlock(); return string(l.b) }

// console bir PTY'yi arka planda okuyup tamponlar.
type console struct {
	p   rt.PTY
	buf *lockedBuf
}

func newConsole(p rt.PTY) *console {
	c := &console{p: p, buf: &lockedBuf{}}
	go func() {
		b := make([]byte, 1024)
		for {
			n, err := p.Read(b)
			c.buf.Write(b[:n])
			if err != nil {
				return
			}
		}
	}()
	return c
}

// expect tamponda pattern (regex) görülene dek bekler; görülen kısımdan sonrasını tüketmez.
func (c *console) expect(re string, d time.Duration) (string, bool) {
	rx := regexp.MustCompile(re)
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if s := c.buf.String(); rx.MatchString(s) {
			return s, true
		}
		time.Sleep(200 * time.Millisecond)
	}
	return c.buf.String(), false
}

func (c *console) reset()        { c.buf.mu.Lock(); c.buf.b = nil; c.buf.mu.Unlock() }
func (c *console) send(s string) { _, _ = c.p.Write([]byte(s)) }

func TestQemurtBoot(t *testing.T) {
	r := qemurtNew(t)
	img := qemurtImage(t)
	ctx := context.Background()
	const lab = "qrtboot1"
	h, err := r.Create(ctx, qemurtSpec(lab, "vm1", img))
	if err != nil {
		t.Fatal(err)
	}
	removed := false
	t.Cleanup(func() {
		if !removed {
			_ = r.Remove(ctx, h)
		}
	})
	start := time.Now()
	if err := r.Start(ctx, h); err != nil {
		t.Fatal(err)
	}
	wctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if err := r.WaitReady(wctx, h); err != nil {
		p, _ := r.AttachPTY(ctx, h, nil)
		if p != nil {
			c := newConsole(p)
			time.Sleep(500 * time.Millisecond)
			t.Logf("konsol:\n%s", c.buf.String())
		}
		t.Fatalf("login: görülmedi: %v", err)
	}
	t.Logf("TCG boot süresi (login: görülene dek): %s", time.Since(start).Round(time.Second))
	removed = true
	qemurtCleanup(t, r, lab, h)
}

// TestQemurtUEFI Alpine virt ISO'sunu OVMF (UEFI) ile TCG'de açar; seri konsolda login: bekler.
func TestQemurtUEFI(t *testing.T) {
	r := qemurtNew(t)
	iso := filepath.Join(alpineDir, "alpine-virt.iso")
	if _, err := os.Stat(iso); err != nil {
		t.Skipf("alpine-virt.iso yok: %v", err)
	}
	if _, err := os.Stat("/usr/share/OVMF/OVMF_CODE_4M.fd"); err != nil {
		if _, err := os.Stat("/usr/share/OVMF/OVMF_CODE.fd"); err != nil {
			t.Skip("OVMF kurulu değil (apt install ovmf)")
		}
	}
	ctx := context.Background()
	const lab = "qrtuefi1"
	spec := rt.NodeSpec{LabID: lab, NodeID: "vm1", Kind: model.KindVM, VM: &rt.VMSpec{
		ImagePath: iso, ImageFormat: "iso", ISO: true, CPUs: 1, RAMMB: 512, DiskGB: 1,
		Machine: "q35", DiskBus: "sata", NICModel: "e1000", Firmware: "uefi",
		ReadyRegex: `login:\s*$`}}
	h, err := r.Create(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	removed := false
	t.Cleanup(func() {
		if !removed {
			_ = r.Remove(ctx, h)
		}
	})
	if err := r.Start(ctx, h); err != nil {
		t.Fatal(err)
	}
	wctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if err := r.WaitReady(wctx, h); err != nil {
		if p, _ := r.AttachPTY(ctx, h, nil); p != nil {
			c := newConsole(p)
			time.Sleep(500 * time.Millisecond)
			t.Logf("konsol:\n%s", c.buf.String())
		}
		t.Fatalf("UEFI ile login: görülmedi: %v", err)
	}
	removed = true
	qemurtCleanup(t, r, lab, h)
}

func TestQemurtPing(t *testing.T) {
	r := qemurtNew(t)
	img := qemurtImage(t)
	ctx := context.Background()
	const lab = "qrtping1"
	var hs []rt.Handle
	t.Cleanup(func() {
		for _, h := range hs {
			_ = r.Remove(ctx, h)
		}
	})
	var nss []netns.NsHandle
	for _, id := range []string{"vm1", "vm2"} {
		h, err := r.Create(ctx, qemurtSpec(lab, id, img))
		if err != nil {
			t.Fatal(err)
		}
		hs = append(hs, h)
		ns, err := netns.GetFromName(h.ID)
		if err != nil {
			t.Fatal(err)
		}
		defer ns.Close()
		nss = append(nss, ns)
	}
	// vm1ns:eth0 <-> vm2ns:eth0 tek veth çifti.
	h1, err := netlink.NewHandleAt(nss[0])
	if err != nil {
		t.Fatal(err)
	}
	defer h1.Close()
	la := netlink.NewLinkAttrs()
	la.Name = "eth0"
	if err := h1.LinkAdd(&netlink.Veth{LinkAttrs: la, PeerName: "eth0", PeerNamespace: netlink.NsFd(int(nss[1]))}); err != nil {
		t.Fatal(err)
	}
	for _, h := range hs {
		if err := r.Start(ctx, h); err != nil {
			t.Fatal(err)
		}
		if err := r.BindInterface(ctx, h, "eth0"); err != nil {
			t.Fatalf("BindInterface %s: %v", h.NodeID, err)
		}
	}
	var cons []*console
	for _, h := range hs {
		p, err := r.AttachPTY(ctx, h, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer p.Close()
		cons = append(cons, newConsole(p))
	}
	for i, c := range cons {
		if s, ok := c.expect(`login:\s*$`, 5*time.Minute); !ok {
			t.Fatalf("vm%d login: görülmedi:\n%s", i+1, s)
		}
	}
	t.Log("iki VM de login: istemine ulaştı")
	// root girişi (parolasız mı?).
	for i, c := range cons {
		c.reset()
		c.send("root\n")
		s, ok := c.expect(`(?m)(# ?$|Password:)`, 60*time.Second)
		if !ok || strings.Contains(s, "Password:") {
			// Alpine nocloud imajında root kilitli (cidata olmadan giriş yok): ping
			// yerine L2 yolunu doğrula. Konuk (DHCP/IPv6 RS) çerçeveleri
			// tap -> mirror -> veth üzerinden çıkmalı; iki ns'te de veth tx > 0.
			t.Logf("vm%d konsol girişi mümkün değil (root parolalı); ping atlandı. Konsol:\n%s", i+1, s)
			for j, ns := range nss {
				nh, err := netlink.NewHandleAt(ns)
				if err != nil {
					t.Fatal(err)
				}
				l, err := nh.LinkByName("eth0")
				if err != nil {
					nh.Close()
					t.Fatal(err)
				}
				st := l.Attrs().Statistics
				nh.Close()
				t.Logf("vm%d ns eth0: rx=%d tx=%d", j+1, st.RxPackets, st.TxPackets)
				if st.TxPackets == 0 {
					t.Errorf("vm%d konuğundan veth'e çerçeve gelmedi (tap->mirror yolu)", j+1)
				}
			}
			for _, h := range hs {
				_ = r.Stop(ctx, h)
			}
			cp := hs
			hs = nil
			qemurtCleanup(t, r, lab, cp...)
			return
		}
	}
	for i, c := range cons {
		c.reset()
		c.send(fmt.Sprintf("ip addr add 192.168.77.%d/24 dev eth0; ip link set eth0 up; echo DONE$((1+1))\n", i+1))
		if s, ok := c.expect(`DONE2`, 30*time.Second); !ok {
			t.Fatalf("vm%d ip komutu: %s", i+1, s)
		}
	}
	time.Sleep(3 * time.Second)
	cons[0].reset()
	cons[0].send("ping -c 3 -W 5 192.168.77.2; echo RC$?END\n")
	s, ok := cons[0].expect(`RC\d+END`, 60*time.Second)
	t.Logf("ping çıktısı:\n%s", s)
	if !ok || !strings.Contains(s, "RC0END") {
		t.Fatalf("ping başarısız")
	}
	for _, h := range hs {
		_ = r.Stop(ctx, h)
	}
	cp := hs
	hs = nil
	qemurtCleanup(t, r, lab, cp...)
}

// TestQemurtPersist Release sonrası kalıcı overlay'in yeniden Create'te aynen
// kullanıldığını, imaj değişince ErrDiskImageMismatch döndüğünü ve ResetNode'u doğrular.
func TestQemurtPersist(t *testing.T) {
	qemurtNew(t) // root/qemu kontrolü (yoksa Skip)
	img := qemurtImage(t)
	ctx := context.Background()
	vms := t.TempDir()
	r := qemurt.New(qemurt.Options{VMsDir: vms, AllowTCG: true, Log: t.Logf, StopTimeout: 3 * time.Second})
	const lab = "qrtpers1"
	spec := qemurtSpec(lab, "vm1", img)
	h, err := r.Create(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Remove(ctx, h); _ = r.PurgeLab(ctx, lab) })
	ov := filepath.Join(vms, lab, "vm1", "overlay.qcow2")
	// Overlay'e iz bırak (qemu-io yoksa yalnızca dosya kimliği/mtime doğrulanır).
	_, ioErr := exec.LookPath("qemu-io")
	if ioErr == nil {
		if out, err := exec.Command("qemu-io", "-c", "write -P 0xab 0 4k", ov).CombinedOutput(); err != nil {
			t.Fatalf("qemu-io write: %v: %s", err, out)
		}
	}
	// Kısa süre çalıştır, sonra Release (süreç durur, netns silinir).
	if err := r.Start(ctx, h); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Second)
	if err := r.Release(ctx, h); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat("/run/netns/" + h.ID); err == nil {
		t.Errorf("netns %s kaldı", h.ID)
	}
	if left, _ := r.List(ctx, lab); len(left) != 0 {
		t.Errorf("Release sonrası düğüm listede: %+v", left)
	}
	st2, err := os.Stat(ov)
	if err != nil {
		t.Fatalf("overlay Release'te silindi: %v", err)
	}
	pi, err := r.Persisted(ctx, lab)
	if err != nil || len(pi) != 1 || pi[0].NodeID != "vm1" || pi[0].SizeBytes <= 0 {
		t.Fatalf("Persisted: %+v %v", pi, err)
	}
	if err := r.ResetNode(ctx, lab, "nonexistent"); err != nil {
		t.Errorf("olmayan düğüm reset: %v", err)
	}

	// Yeniden Create: aynı overlay.
	h2, err := r.Create(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	st3, err := os.Stat(ov)
	if err != nil || !os.SameFile(st2, st3) || !st2.ModTime().Equal(st3.ModTime()) || st2.Size() != st3.Size() {
		t.Fatalf("overlay yeniden kullanılmadı: %v / %v (%v)", st2, st3, err)
	}
	if ioErr == nil {
		if out, err := exec.Command("qemu-io", "-c", "read -P 0xab 0 4k", ov).CombinedOutput(); err != nil || strings.Contains(string(out), "Pattern verification failed") {
			t.Fatalf("overlay izi kayboldu: %v: %s", err, out)
		}
	}
	// Çalışırken ResetNode ErrBusy; Release sonrası imaj değişince uyuşmazlık.
	if err := r.ResetNode(ctx, lab, "vm1"); !errors.Is(err, rt.ErrBusy) {
		t.Errorf("kurulu düğüm reset: ErrBusy bekleniyordu: %v", err)
	}
	if err := r.Release(ctx, h2); err != nil {
		t.Fatal(err)
	}
	imgSt, err := os.Stat(img)
	if err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(img, later, later); err != nil {
		t.Skipf("imaj mtime değiştirilemedi: %v", err)
	}
	defer func() { _ = os.Chtimes(img, imgSt.ModTime(), imgSt.ModTime()) }()
	if _, err := r.Create(ctx, spec); !errors.Is(err, qemurt.ErrDiskImageMismatch) {
		t.Fatalf("ErrDiskImageMismatch bekleniyordu: %v", err)
	}
	if err := r.ResetNode(ctx, lab, "vm1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ov); err == nil {
		t.Error("reset overlay'i silmedi")
	}
}
