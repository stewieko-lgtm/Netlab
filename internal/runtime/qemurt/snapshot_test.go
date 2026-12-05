package qemurt

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

func TestParseSnapshots(t *testing.T) {
	js := `{"format":"qcow2","snapshots":[
	 {"id":"2","name":"b","vm-state-size":1048576,"date-sec":1700000100,"date-nsec":5,"vm-clock-sec":3,"vm-clock-nsec":0},
	 {"id":"1","name":"a","vm-state-size":0,"date-sec":1700000000,"date-nsec":0,"vm-clock-sec":0,"vm-clock-nsec":0}]}`
	got, err := parseSnapshots([]byte(js))
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %v", got, err)
	}
	if got[0].Name != "a" || got[0].VMState || got[1].Name != "b" || !got[1].VMState || got[1].VMStateBytes != 1048576 ||
		got[1].Created.Unix() != 1700000100 {
		t.Fatalf("%+v", got)
	}
	if got, err := parseSnapshots([]byte(`{"format":"qcow2"}`)); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("snapshots yok: %#v %v", got, err)
	}
	if _, err := parseSnapshots([]byte("x")); err == nil {
		t.Fatal("hata bekleniyordu")
	}
}

func TestHMPClean(t *testing.T) {
	raw := "savevm s1\r\n\x1b[K\r\nError: Device 'pflash1' is writable but does not support snapshots\r\n(qemu) "
	out := hmpClean(raw, "savevm s1")
	if out != "Error: Device 'pflash1' is writable but does not support snapshots" {
		t.Fatalf("%q", out)
	}
	if hmpFailure(out) == nil {
		t.Fatal("hata algılanmadı")
	}
	if out := hmpClean("savevm s1\r\n(qemu) ", "savevm s1"); out != "" || hmpFailure(out) != nil {
		t.Fatalf("%q", out)
	}
	if hmpFailure("ID TAG VM SIZE\n1 s1 10 MiB") != nil {
		t.Fatal("yanlış pozitif")
	}
}

func TestHMPDo(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "m.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Skip(err)
	}
	defer l.Close()
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		c.Write([]byte("QEMU 8 monitor - type 'help'\r\n(qemu) "))
		b := make([]byte, 256)
		n, _ := c.Read(b)
		c.Write(append(b[:n-1], []byte("\r\n\x1b[Kerror: bad\r\n(qemu) ")...))
	}()
	out, err := hmpDo(context.Background(), sock, "delvm x", 5*time.Second)
	if err != nil || out != "error: bad" {
		t.Fatalf("%q %v", out, err)
	}
	if _, err := hmpDo(context.Background(), sock+"x", "info", time.Second); err == nil {
		t.Fatal("bağlantı hatası bekleniyordu")
	}
}

func TestSnapshotNameAndBusy(t *testing.T) {
	r := New(Options{VMsDir: t.TempDir()})
	for _, n := range []string{"", "-a", ".a", "a b", "a/b", "../x", "a;b", string(make([]byte, 33))} {
		if err := r.TakeSnapshot(context.Background(), "l", "n", n); !errors.Is(err, rt.ErrInvalidSnapshotName) {
			t.Errorf("%q: %v", n, err)
		}
	}
	for _, n := range []string{"a", "A1", "snap-1.x_y", "a123456789012345678901234567890b"} {
		if !snapNameRe.MatchString(n) {
			t.Errorf("%q geçerli olmalı", n)
		}
	}
	if _, err := r.Snapshots(context.Background(), "../l", "n"); err == nil {
		t.Error("yol geçişi kabul edildi")
	}
	if _, err := r.Snapshots(context.Background(), "l", "n"); !errors.Is(err, rt.ErrNotFound) {
		t.Errorf("disk yok: %v", err)
	}
	unlock, err := snapLock("/x/y")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := snapLock("/x/y"); !errors.Is(err, rt.ErrBusy) {
		t.Errorf("busy: %v", err)
	}
	unlock()
	if u, err := snapLock("/x/y"); err != nil {
		t.Errorf("serbest: %v", err)
	} else {
		u()
	}
}

// Düğüm kilidi tutulurken (uzun süren savevm benzetimi) tüm snapshot işlemleri ErrBusy döner.
func TestSnapshotBusyWhileLocked(t *testing.T) {
	r := New(Options{VMsDir: t.TempDir()})
	dir := r.dirFor("l", "n")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "overlay.qcow2"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	unlock, err := snapLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := r.TakeSnapshot(ctx, "l", "n", "s1"); !errors.Is(err, rt.ErrBusy) {
		t.Errorf("take: %v", err)
	}
	if err := r.RevertSnapshot(ctx, "l", "n", "s1"); !errors.Is(err, rt.ErrBusy) {
		t.Errorf("revert: %v", err)
	}
	if err := r.DeleteSnapshot(ctx, "l", "n", "s1"); !errors.Is(err, rt.ErrBusy) {
		t.Errorf("delete: %v", err)
	}
	unlock()
	if u, err := snapLock(dir); err != nil {
		t.Errorf("serbest: %v", err)
	} else {
		u()
	}
}

// Durmuş VM: gerçek qemu-img ile disk snapshot yaşam döngüsü.
func TestOfflineSnapshotLifecycle(t *testing.T) {
	if _, err := exec.LookPath("qemu-img"); err != nil {
		t.Skip("qemu-img yok")
	}
	r := New(Options{VMsDir: t.TempDir()})
	dir := r.dirFor("l", "n")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("qemu-img", "create", "-f", "qcow2", filepath.Join(dir, "overlay.qcow2"), "1M").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	ctx := context.Background()
	if err := r.TakeSnapshot(ctx, "l", "n", "s1"); err != nil {
		t.Fatal(err)
	}
	if err := r.TakeSnapshot(ctx, "l", "n", "s1"); !errors.Is(err, rt.ErrSnapshotRule) {
		t.Errorf("yinelenen ad: %v", err)
	}
	l, err := r.Snapshots(ctx, "l", "n")
	if err != nil || len(l) != 1 || l[0].Name != "s1" || l[0].VMState || l[0].Created.IsZero() {
		t.Fatalf("%+v %v", l, err)
	}
	if err := r.RevertSnapshot(ctx, "l", "n", "s1"); err != nil {
		t.Fatal(err)
	}
	if err := r.RevertSnapshot(ctx, "l", "n", "yok"); !errors.Is(err, rt.ErrNotFound) {
		t.Errorf("yok: %v", err)
	}
	if err := r.DeleteSnapshot(ctx, "l", "n", "s1"); err != nil {
		t.Fatal(err)
	}
	if l, _ := r.Snapshots(ctx, "l", "n"); len(l) != 0 {
		t.Fatalf("silinmedi: %+v", l)
	}
	if err := r.DeleteSnapshot(ctx, "l", "n", "s1"); !errors.Is(err, rt.ErrNotFound) {
		t.Errorf("ikinci silme: %v", err)
	}
}

// Durmuş UEFI VM: disk snapshot'ı OVMF_VARS.<snap>.fd kopyasını da alır/geri koyar/siler.
func TestOfflineSnapshotUEFIVars(t *testing.T) {
	if _, err := exec.LookPath("qemu-img"); err != nil {
		t.Skip("qemu-img yok")
	}
	r := New(Options{VMsDir: t.TempDir()})
	dir := r.dirFor("l", "n")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("qemu-img", "create", "-f", "qcow2", filepath.Join(dir, "overlay.qcow2"), "1M").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	ctx := context.Background()
	vars := filepath.Join(dir, "OVMF_VARS.fd")
	read := func(p string) string { b, _ := os.ReadFile(p); return string(b) }

	// UEFI olmayan: VARS kopyası oluşmaz, her işlem çalışır.
	if err := r.TakeSnapshot(ctx, "l", "n", "plain"); err != nil {
		t.Fatal(err)
	}
	if fileExists(snapVarsPath(dir, "plain")) {
		t.Error("VARS yokken kopya oluşmamalı")
	}
	if err := r.DeleteSnapshot(ctx, "l", "n", "plain"); err != nil {
		t.Fatal(err)
	}

	os.WriteFile(vars, []byte("V1"), 0o644)
	if err := r.TakeSnapshot(ctx, "l", "n", "s1"); err != nil {
		t.Fatal(err)
	}
	if read(snapVarsPath(dir, "s1")) != "V1" {
		t.Fatalf("VARS kopyası: %q", read(snapVarsPath(dir, "s1")))
	}
	os.WriteFile(vars, []byte("V2-changed"), 0o644)
	if err := r.RevertSnapshot(ctx, "l", "n", "s1"); err != nil {
		t.Fatal(err)
	}
	if read(vars) != "V1" {
		t.Errorf("VARS geri konmadı: %q", read(vars))
	}
	if err := r.DeleteSnapshot(ctx, "l", "n", "s1"); err != nil {
		t.Fatal(err)
	}
	if fileExists(snapVarsPath(dir, "s1")) {
		t.Error("VARS kopyası silinmedi")
	}
}
