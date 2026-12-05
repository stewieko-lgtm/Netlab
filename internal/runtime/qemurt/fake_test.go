package qemurt

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

func TestMain(m *testing.M) {
	if os.Getenv("FAKE_QEMU") == "1" {
		fakeQemu(os.Args[1:])
		return
	}
	os.Exit(m.Run())
}

// fakeQemu qemu gibi davranır: pidfile yazar, seri/monitor soketlerini dinler.
func fakeQemu(args []string) {
	var pidfile, serial, mon string
	var paused atomic.Bool
	sockPath := func(v string) string {
		v = strings.TrimPrefix(v, "unix:")
		return strings.SplitN(v, ",", 2)[0]
	}
	for i := 0; i+1 < len(args); i++ {
		switch args[i] {
		case "-S":
			paused.Store(true)
		case "-pidfile":
			pidfile = args[i+1]
		case "-serial":
			serial = sockPath(args[i+1])
		case "-monitor":
			mon = sockPath(args[i+1])
		}
	}
	if pidfile == "" || serial == "" || mon == "" {
		fmt.Fprintln(os.Stderr, "fake qemu: eksik argüman")
		os.Exit(2)
	}
	_ = os.WriteFile(pidfile, []byte(fmt.Sprint(os.Getpid())), 0o644)
	sl, err := net.Listen("unix", serial)
	if err != nil {
		os.Exit(3)
	}
	ml, err := net.Listen("unix", mon)
	if err != nil {
		os.Exit(3)
	}
	go func() {
		for {
			c, err := ml.Accept()
			if err != nil {
				return
			}
			go func() {
				_, _ = c.Write([]byte("(qemu) "))
				sc := bufio.NewScanner(c)
				for sc.Scan() {
					switch strings.TrimSpace(sc.Text()) {
					case "system_powerdown":
						if !paused.Load() {
							os.Exit(0)
						}
					case "cont":
						paused.Store(false)
						if f := os.Getenv("FAKE_QEMU_CONTLOG"); f != "" {
							_ = os.WriteFile(f, []byte("cont"), 0o644)
						}
					}
					_, _ = c.Write([]byte("(qemu) "))
				}
			}()
		}
	}()
	for {
		c, err := sl.Accept()
		if err != nil {
			os.Exit(4)
		}
		_, _ = c.Write([]byte("Booting...\nlogin: "))
		_, _ = io.Copy(c, c)
		c.Close()
	}
}

func readUntil(t *testing.T, p rt.PTY, sub string) string {
	t.Helper()
	var acc strings.Builder
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 256)
		for !strings.Contains(acc.String(), sub) {
			n, err := p.Read(buf)
			acc.Write(buf[:n])
			if err != nil {
				return
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
	}
	if !strings.Contains(acc.String(), sub) {
		t.Fatalf("%q beklenirken: %q", sub, acc.String())
	}
	return acc.String()
}

func TestFakeQemuLifecycle(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("root gerekli")
	}
	if _, err := exec.LookPath("qemu-img"); err != nil {
		t.Skip("qemu-img yok")
	}
	if _, err := exec.LookPath("nsenter"); err != nil {
		t.Skip("nsenter yok")
	}
	self, _ := os.Executable()
	t.Setenv("FAKE_QEMU", "1")
	tmp := t.TempDir()
	base := tmp + "/base.qcow2"
	if out, err := exec.Command("qemu-img", "create", "-f", "qcow2", base, "1M").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	vms := tmp + "/vms"
	r := New(Options{VMsDir: vms, QemuBinary: self, AllowTCG: true, KVMPath: tmp + "/yok",
		Log: t.Logf, StopTimeout: 5 * time.Second})
	ctx := context.Background()
	const lab = "qrtfake1"
	spec := rt.NodeSpec{LabID: lab, NodeID: "vm1", Kind: model.KindVM, VM: &rt.VMSpec{
		ImagePath: base, ImageFormat: "qcow2", CPUs: 1, RAMMB: 128, ReadyRegex: `login:\s*$`,
		IfNames: []string{"eth1"}, MgmtNIC: true, MgmtMAC: "52:54:00:00:00:01"}}
	h, err := r.Create(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Remove(ctx, h) })
	if !nsNameRe.MatchString(h.ID) || h.Runtime != "qemu" {
		t.Fatalf("handle: %+v", h)
	}
	if hs, _ := r.List(ctx, lab); len(hs) != 1 || hs[0].NodeID != "vm1" {
		t.Fatalf("List: %+v", hs)
	}
	if err := r.Start(ctx, h); err != nil {
		t.Fatal(err)
	}
	wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := r.WaitReady(wctx, h); err != nil {
		t.Fatal(err)
	}
	p, err := r.AttachPTY(ctx, h, nil)
	if err != nil {
		t.Fatal(err)
	}
	readUntil(t, p, "login:")
	if _, err := p.Write([]byte("root\n")); err != nil {
		t.Fatal(err)
	}
	readUntil(t, p, "root\n")
	_ = p.Close()
	if _, _, _, err := r.Exec(ctx, h, []string{"true"}); err != rt.ErrUnsupported {
		t.Errorf("Exec: %v", err)
	}
	if _, err := r.DialVNC(ctx, h); err != rt.ErrUnsupported {
		t.Errorf("DialVNC: %v", err)
	}
	if err := r.BindInterface(ctx, h, "yok"); err == nil {
		t.Error("bilinmeyen arayüz hata vermeli")
	}
	pid := ownedPid(r.pathsFor(lab, "vm1", spec.VM))
	if pid == 0 {
		t.Fatal("pid yok")
	}
	if err := r.Stop(ctx, h); err != nil {
		t.Fatal(err)
	}
	if ownedPid(r.pathsFor(lab, "vm1", spec.VM)) != 0 {
		t.Error("Stop sonrası süreç yaşıyor")
	}
	// Yeniden başlat, sonra Remove (zorla).
	if err := r.Start(ctx, h); err != nil {
		t.Fatal(err)
	}
	if err := r.Remove(ctx, h); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(nsPath(h.ID)); err == nil {
		t.Error("netns kaldı")
	}
	if _, err := os.Stat(vms + "/" + lab); err == nil {
		t.Error("dizin kaldı")
	}
	if _, err := os.Stat(fmt.Sprintf("/proc/%d", pid)); err == nil {
		t.Error("süreç kaldı")
	}
	if err := r.Remove(ctx, h); err != nil {
		t.Errorf("ikinci Remove: %v", err)
	}
}

func fakeEnv(t *testing.T) (r *Runtime, spec rt.NodeSpec, vms string) {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("root gerekli")
	}
	for _, b := range []string{"qemu-img", "nsenter"} {
		if _, err := exec.LookPath(b); err != nil {
			t.Skip(b + " yok")
		}
	}
	self, _ := os.Executable()
	t.Setenv("FAKE_QEMU", "1")
	tmp := t.TempDir()
	base := tmp + "/base.qcow2"
	if out, err := exec.Command("qemu-img", "create", "-f", "qcow2", base, "1M").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	vms = tmp + "/vms"
	r = New(Options{VMsDir: vms, QemuBinary: self, AllowTCG: true, KVMPath: tmp + "/yok",
		Log: t.Logf, StopTimeout: 5 * time.Second})
	spec = rt.NodeSpec{LabID: "qrtfake2", NodeID: "vm1", Kind: model.KindVM, VM: &rt.VMSpec{
		ImagePath: base, ImageFormat: "qcow2", CPUs: 1, RAMMB: 128, ReadyRegex: `login:\s*$`}}
	return r, spec, vms
}

func TestHubClosesWhenQemuDiesAndRestarts(t *testing.T) {
	r, spec, _ := fakeEnv(t)
	old := connectFor
	connectFor = 500 * time.Millisecond
	t.Cleanup(func() { connectFor = old })
	ctx := context.Background()
	h, err := r.Create(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Remove(ctx, h) })
	if err := r.Start(ctx, h); err != nil {
		t.Fatal(err)
	}
	p, err := r.AttachPTY(ctx, h, nil)
	if err != nil {
		t.Fatal(err)
	}
	readUntil(t, p, "login:")
	pid := ownedPid(r.pathsFor(spec.LabID, spec.NodeID, spec.VM))
	if pid == 0 {
		t.Fatal("pid yok")
	}
	_ = syscall.Kill(pid, syscall.SIGKILL)
	readErr := make(chan error, 1)
	go func() {
		buf := make([]byte, 64)
		for {
			if _, err := p.Read(buf); err != nil {
				readErr <- err
				return
			}
		}
	}()
	select {
	case err := <-readErr:
		if err != io.EOF {
			t.Fatalf("Read: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("hub kapanmadı, Read blokluyor")
	}
	_ = p.Close()
	// qemu'nun çıkışı gözlemlenene dek bekle, sonra yeniden başlat.
	v, _ := r.get(h)
	select {
	case <-v.exited:
	case <-time.After(5 * time.Second):
		t.Fatal("süreç bitmedi")
	}
	if err := r.Start(ctx, h); err != nil {
		t.Fatal(err)
	}
	wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := r.WaitReady(wctx, h); err != nil {
		t.Fatal(err)
	}
	p2, err := r.AttachPTY(ctx, h, nil)
	if err != nil {
		t.Fatal(err)
	}
	readUntil(t, p2, "login:")
	_ = p2.Close()
}

func TestRemoveKeepsStateWhenStopFails(t *testing.T) {
	r, spec, vms := fakeEnv(t)
	ctx := context.Background()
	h, err := r.Create(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	r.stopFn = func(context.Context, *vm, bool) error { return fmt.Errorf("öldürülemedi") }
	if err := r.Remove(ctx, h); err == nil {
		t.Fatal("hata bekleniyordu")
	}
	if _, err := os.Stat(nsPath(h.ID)); err != nil {
		t.Error("netns silinmemeliydi")
	}
	if _, err := os.Stat(vms + "/" + spec.LabID + "/vm1"); err != nil {
		t.Error("dizin silinmemeliydi")
	}
	r.mu.Lock()
	_, ok := r.vms[h.ID]
	r.mu.Unlock()
	if !ok {
		t.Error("durum korunmalı")
	}
	r.stopFn = nil
	if err := r.Remove(ctx, h); err != nil {
		t.Fatal(err)
	}
}

func TestOwnedPidExactDir(t *testing.T) {
	dir := t.TempDir()
	a := Paths{Dir: dir + "/lab/n1"}
	b := Paths{Dir: dir + "/lab/n10"}
	if err := os.MkdirAll(b.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// n10 pidfile'ını argüman olarak taşıyan, kendiliğinden çıkmayan bir süreç başlat
	// (eskiden "sleep 30 <yol>" geçersiz aralık yüzünden hemen çıkıp zombiye dönüyordu).
	cmd := exec.Command("sh", "-c", "while :; do sleep 1; done", "netlab-test", b.PidFile())
	if err := cmd.Start(); err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	_ = os.WriteFile(b.PidFile(), []byte(fmt.Sprint(cmd.Process.Pid)), 0o644)
	// /proc/<pid>/cmdline beklenen argümanı içerene kadar (en çok 15 sn) yokla.
	cmdlinePath := fmt.Sprintf("/proc/%d/cmdline", cmd.Process.Pid)
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if cl, err := os.ReadFile(cmdlinePath); err == nil && cmdlineHasPath(cl, b.PidFile()) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	_ = os.MkdirAll(a.Dir, 0o755)
	_ = os.WriteFile(a.PidFile(), []byte(fmt.Sprint(cmd.Process.Pid)), 0o644)
	if ownedPid(b) != cmd.Process.Pid {
		t.Error("n10 kendi sürecini bulmalı")
	}
	if ownedPid(a) != 0 {
		t.Error("n1, n10'un sürecini sahiplenmemeli")
	}
}

func TestSockDirFor(t *testing.T) {
	oldBase := sockBase
	sockBase = "/run/x"
	sockBaseOnce = sync.Once{}
	defer func() { sockBase = oldBase; sockBaseOnce = sync.Once{} }()
	short := "/v/lab/n1"
	if sockDirFor(short) != short {
		t.Errorf("kısa yol değişmemeli")
	}
	long := "/" + strings.Repeat("a", 120) + "/lab/n1"
	sd := sockDirFor(long)
	if !strings.HasPrefix(sd, "/run/x/") || sd != sockDirFor(long) || sd == sockDirFor(long+"2") {
		t.Errorf("uzun yol: %q", sd)
	}
	p := Paths{Dir: long, SockDir: sd}
	if len(p.SerialSock()) > 107 || p.PidFile() != long+"/qemu.pid" {
		t.Errorf("yollar: %q %q", p.SerialSock(), p.PidFile())
	}
}

// Uzun DataDir: soketler kısa dizinde; VM açılır, seri konsol çalışır, Remove temizler.
func TestLongVMsDirUsesShortSockets(t *testing.T) {
	r, spec, _ := fakeEnv(t)
	short, err := os.MkdirTemp("/tmp", "nlsock")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(short) })
	oldBase := sockBase
	sockBase = short
	sockBaseOnce = sync.Once{}
	t.Cleanup(func() { sockBase = oldBase; sockBaseOnce = sync.Once{} })

	long := filepath.Join(t.TempDir(), strings.Repeat("uzun-dizin-", 10)) // > 108 bayt
	opt := r.opt
	opt.VMsDir = long
	r = New(opt)
	ctx := context.Background()
	h, err := r.Create(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Remove(ctx, h) })
	dir := r.dirFor(spec.LabID, spec.NodeID)
	if len(filepath.Join(dir, "serial.sock")) <= 108 {
		t.Fatalf("test yolu yeterince uzun değil: %d", len(dir))
	}
	if err := r.Start(ctx, h); err != nil {
		t.Fatalf("uzun yolda Start: %v", err)
	}
	v, _ := r.get(h)
	sd := v.paths.sockDir()
	if sd == dir || !strings.HasPrefix(sd, short) {
		t.Fatalf("soket dizini kısa olmalı: %q", sd)
	}
	p, err := r.AttachPTY(ctx, h, nil)
	if err != nil {
		t.Fatal(err)
	}
	readUntil(t, p, "login:")
	p.Close()
	if err := r.Remove(ctx, h); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(sd); err == nil {
		t.Error("soket dizini Remove ile silinmeli")
	}
}
