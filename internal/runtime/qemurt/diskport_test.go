package qemurt

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

func portEnv(t *testing.T) (*Runtime, string) {
	t.Helper()
	for _, b := range []string{"qemu-img", "qemu-io"} {
		if _, err := exec.LookPath(b); err != nil {
			t.Skip(b + " yok")
		}
	}
	tmp := t.TempDir()
	return New(Options{VMsDir: filepath.Join(tmp, "vms")}), tmp
}

func sh(t *testing.T, name string, args ...string) string {
	t.Helper()
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v: %v: %s", name, args, err, out)
	}
	return string(out)
}

func TestDiskPortRoundTrip(t *testing.T) {
	r, tmp := portEnv(t)
	ctx := context.Background()
	base := filepath.Join(tmp, "base.qcow2")
	sh(t, "qemu-img", "create", "-q", "-f", "qcow2", base, "8M")
	sh(t, "qemu-io", "-c", "write -P 0xaa 0 64k", base)
	dir := r.dirFor("lab1", "vm1")
	os.MkdirAll(dir, 0o755)
	ov := filepath.Join(dir, "overlay.qcow2")
	sh(t, "qemu-img", "create", "-q", "-f", "qcow2", "-F", "qcow2", "-b", base, ov)
	sh(t, "qemu-io", "-c", "write -P 0xbb 64k 64k", ov)
	st, _ := os.Stat(base)
	if err := writeDiskMeta(dir, diskMeta{Backing: base, ImageSize: st.Size(), ImageMTime: st.ModTime().UnixNano()}); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "OVMF_VARS.fd"), []byte("VARS"), 0o644)

	if _, _, _, err := r.ExportDisk(ctx, "lab1", "nonode"); !errors.Is(err, rt.ErrNotFound) {
		t.Fatalf("ErrNotFound bekleniyordu: %v", err)
	}
	path, backing, cleanup, err := r.ExportDisk(ctx, "lab1", "vm1")
	if err != nil {
		t.Fatal(err)
	}
	if backing != base {
		t.Errorf("backing %q", backing)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw[:4096]), "base.qcow2") || strings.Contains(string(raw[:4096]), tmp) {
		t.Errorf("backing adı yalnızca dosya adı olmalı")
	}
	if b, _ := os.ReadFile(VarsSiblingForTest(path)); string(b) != "VARS" {
		t.Errorf("vars: %q", b)
	}
	if st, _ := os.Stat(path); st.Size() > 1<<20 {
		t.Errorf("yalnızca farklar bekleniyordu: %d", st.Size())
	}

	// Yeni lab'a içe aktar (aynı içerikte yerel imaj, farklı yol).
	base2 := filepath.Join(tmp, "lib", "base.qcow2")
	os.MkdirAll(filepath.Dir(base2), 0o755)
	sh(t, "cp", base, base2)
	// Dışa aktarılan dosyayı backing yanına koyup ImportDisk'e ver (src yanında vars).
	if err := r.ImportDisk(ctx, "lab2", "vm1", path, base2); err != nil {
		t.Fatal(err)
	}
	cleanup()
	dir2 := r.dirFor("lab2", "vm1")
	m, ok := readDiskMeta(dir2)
	st2, _ := os.Stat(base2)
	if !ok || m.Backing != base2 || m.ImageSize != st2.Size() || m.ImageMTime != st2.ModTime().UnixNano() || m.ISO {
		t.Fatalf("disk.json: %+v", m)
	}
	if b, _ := os.ReadFile(filepath.Join(dir2, "OVMF_VARS.fd")); string(b) != "VARS" {
		t.Errorf("vars içe aktarılmadı")
	}
	// Create'in yeniden kullanacağı: checkDisk.
	spec := &rt.VMSpec{ImagePath: base2}
	if reuse, err := checkDisk(r.pathsFor("lab2", "vm1", spec), spec); err != nil || !reuse {
		t.Fatalf("checkDisk reuse=%v err=%v", reuse, err)
	}
	ov2 := filepath.Join(dir2, "overlay.qcow2")
	if out := sh(t, "qemu-io", "-r", "-c", "read -P 0xaa 0 64k", "-c", "read -P 0xbb 64k 64k", ov2); !strings.Contains(out, "read 65536") {
		t.Errorf("içerik farklı: %s", out)
	}
}

func VarsSiblingForTest(p string) string { return strings.TrimSuffix(p, ".qcow2") + ".vars.fd" }

func TestDiskPortISOAndErrors(t *testing.T) {
	r, tmp := portEnv(t)
	ctx := context.Background()
	dir := r.dirFor("lab1", "vm1")
	os.MkdirAll(dir, 0o755)
	disk := filepath.Join(dir, "disk.qcow2")
	sh(t, "qemu-img", "create", "-q", "-f", "qcow2", disk, "4M")
	sh(t, "qemu-io", "-c", "write -P 0xcc 0 4k", disk)
	writeDiskMeta(dir, diskMeta{ISO: true, Backing: "/x/install.iso"})
	path, backing, cleanup, err := r.ExportDisk(ctx, "lab1", "vm1")
	if err != nil || backing != "" {
		t.Fatalf("iso export: %q %v", backing, err)
	}
	defer cleanup()
	if err := r.ImportDisk(ctx, "lab3", "vm1", path, ""); err != nil {
		t.Fatal(err)
	}
	if m, _ := readDiskMeta(r.dirFor("lab3", "vm1")); !m.ISO {
		t.Errorf("iso meta: %+v", m)
	}

	// Geçersiz kaynaklar reddedilir ve dizin bırakılmaz.
	junk := filepath.Join(tmp, "junk.qcow2")
	os.WriteFile(junk, []byte("this is not qcow2 at all, padding padding padding padding padding padding padding padding"), 0o644)
	if err := r.ImportDisk(ctx, "lab4", "vm1", junk, ""); err == nil {
		t.Error("qcow2 olmayan kabul edildi")
	}
	// Harici data-file bayrağı (incompatible_features bit 2).
	ext := filepath.Join(tmp, "ext.qcow2")
	sh(t, "cp", disk, ext)
	f, _ := os.OpenFile(ext, os.O_RDWR, 0)
	f.WriteAt([]byte{0, 0, 0, 0, 0, 0, 0, 4}, 72)
	f.Close()
	if err := r.ImportDisk(ctx, "lab4", "vm1", ext, ""); err == nil {
		t.Error("data-file kabul edildi")
	}
	if _, err := os.Stat(r.dirFor("lab4", "vm1")); err == nil {
		t.Error("hatalı içe aktarma dizin bıraktı")
	}
	// Çalışan (spec.json'lu) düğüm: ErrBusy.
	os.WriteFile(filepath.Join(dir, "spec.json"), []byte("{}"), 0o644)
	if _, _, _, err := r.ExportDisk(ctx, "lab1", "vm1"); !errors.Is(err, rt.ErrBusy) {
		t.Errorf("export ErrBusy: %v", err)
	}
	if err := r.ImportDisk(ctx, "lab1", "vm1", junk, ""); err == nil {
		t.Error("import busy")
	}
}
