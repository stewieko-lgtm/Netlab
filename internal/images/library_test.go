package images

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newLib(t *testing.T) *Library {
	t.Helper()
	l := &Library{Dir: filepath.Join(t.TempDir(), "images"), ChunkMax: 1 << 20}
	if err := l.Init(); err != nil {
		t.Fatal(err)
	}
	return l
}

func needQemu(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("qemu-img"); err != nil {
		t.Skip("qemu-img yok")
	}
}

func qemuCreate(t *testing.T, args ...string) {
	t.Helper()
	if out, err := exec.Command("qemu-img", append([]string{"create"}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("qemu-img create: %v: %s", err, out)
	}
}

func upload(t *testing.T, l *Library, name string, data []byte, chunk int) Image {
	t.Helper()
	u, err := l.NewUpload(name, int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	off := int64(0)
	for off < int64(len(data)) {
		end := int(off) + chunk
		if end > len(data) {
			end = len(data)
		}
		off, err = l.WriteChunk(u.ID, off, bytes.NewReader(data[off:end]))
		if err != nil {
			t.Fatal(err)
		}
	}
	img, err := l.Complete(u.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	l.Wait()
	got, _ := l.Get(img.ID)
	return got
}

func TestUploadQcow2Chunks(t *testing.T) {
	needQemu(t)
	l := newLib(t)
	p := filepath.Join(t.TempDir(), "x.qcow2")
	qemuCreate(t, "-f", "qcow2", p, "1M")
	data, _ := os.ReadFile(p)
	l.Suggest = func(string) []string { return []string{"linux"} }
	u, _ := l.NewUpload("x.qcow2", int64(len(data)))
	third := len(data) / 3
	off := int64(0)
	var err error
	for _, part := range [][]byte{data[:third], data[third : 2*third], data[2*third:]} {
		if off, err = l.WriteChunk(u.ID, off, bytes.NewReader(part)); err != nil {
			t.Fatal(err)
		}
	}
	img, err := l.Complete(u.ID, "", "1.0")
	if err != nil {
		t.Fatal(err)
	}
	l.Wait()
	img, _ = l.Get(img.ID)
	sum := sha256.Sum256(data)
	if img.Status != StatusReady || img.Format != "qcow2" || img.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("beklenmeyen: %+v", img)
	}
	if img.Template != "" && img.Template != "linux" {
		t.Fatal(img.Template)
	}
	path, f, err := l.Resolve(img.ID)
	if err != nil || f != "qcow2" {
		t.Fatal(path, f, err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func TestOffsetMismatchAndResume(t *testing.T) {
	l := newLib(t)
	data := bytes.Repeat([]byte("abcd"), 100)
	u, err := l.NewUpload("a.raw", int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.WriteChunk(u.ID, 0, bytes.NewReader(data[:150])); err != nil {
		t.Fatal(err)
	}
	_, err = l.WriteChunk(u.ID, 10, bytes.NewReader(data[10:20]))
	var om *OffsetMismatch
	if !errors.As(err, &om) || om.Have != 150 {
		t.Fatalf("OffsetMismatch bekleniyordu: %v", err)
	}
	if _, err := l.Complete(u.ID, "", ""); err == nil {
		t.Fatal("eksik yükleme tamamlanmamalı")
	}
	cur, _ := l.Offset(u.ID)
	if _, err := l.WriteChunk(u.ID, cur.Offset, bytes.NewReader(data[cur.Offset:])); err != nil {
		t.Fatal(err)
	}
	if _, err := l.WriteChunk(u.ID, 400, bytes.NewReader([]byte("x"))); err == nil {
		t.Fatal("boyut aşımı hata vermeli")
	}
}

func TestISO(t *testing.T) {
	needQemu(t)
	l := newLib(t)
	data := make([]byte, 0x8001+5+100)
	copy(data[0x8001:], "CD001")
	img := upload(t, l, "d.iso", data, 1<<20)
	if img.Status != StatusReady || img.Format != "iso" {
		t.Fatalf("%+v", img)
	}
}

func TestBackingRejected(t *testing.T) {
	needQemu(t)
	l := newLib(t)
	d := t.TempDir()
	qemuCreate(t, "-f", "qcow2", filepath.Join(d, "base.qcow2"), "1M")
	qemuCreate(t, "-f", "qcow2", "-b", filepath.Join(d, "base.qcow2"), "-F", "qcow2", filepath.Join(d, "over.qcow2"))
	data, _ := os.ReadFile(filepath.Join(d, "over.qcow2"))
	img := upload(t, l, "over.qcow2", data, 1<<20)
	if img.Status != StatusError || !strings.Contains(img.Error, "backing") {
		t.Fatalf("%+v", img)
	}
	if _, _, err := l.Resolve(img.ID); err == nil {
		t.Fatal("Resolve error imajda hata vermeli")
	}
}

func TestOVA(t *testing.T) {
	needQemu(t)
	l := newLib(t)
	d := t.TempDir()
	qemuCreate(t, "-f", "vmdk", filepath.Join(d, "disk.vmdk"), "1M")
	vm, _ := os.ReadFile(filepath.Join(d, "disk.vmdk"))
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, e := range []struct {
		n string
		b []byte
	}{{"x.ovf", []byte("<ovf/>")}, {"../../evil/disk.vmdk", vm}} {
		tw.WriteHeader(&tar.Header{Name: e.n, Mode: 0o644, Size: int64(len(e.b)), Typeflag: tar.TypeReg})
		tw.Write(e.b)
	}
	tw.Close()
	img := upload(t, l, "r.ova", buf.Bytes(), 1<<20)
	if img.Status != StatusReady || img.Format != "qcow2" || img.File != "r.qcow2" {
		t.Fatalf("%+v", img)
	}
	p, _, _ := l.Resolve(img.ID)
	entries, _ := os.ReadDir(filepath.Dir(p))
	if len(entries) != 1 {
		t.Fatalf("yalnızca qcow2 kalmalı: %v", entries)
	}
}

func TestOVANoVMDK(t *testing.T) {
	needQemu(t)
	l := newLib(t)
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	tw.WriteHeader(&tar.Header{Name: "a.ovf", Mode: 0o644, Size: 1, Typeflag: tar.TypeReg})
	tw.Write([]byte("x"))
	tw.Close()
	img := upload(t, l, "r.ova", buf.Bytes(), 1<<20)
	if img.Status != StatusError || img.Error == "" {
		t.Fatalf("%+v", img)
	}
}

func TestVMDKConverted(t *testing.T) {
	needQemu(t)
	l := newLib(t)
	p := filepath.Join(t.TempDir(), "v.vmdk")
	qemuCreate(t, "-f", "vmdk", p, "1M")
	data, _ := os.ReadFile(p)
	img := upload(t, l, "v.VMDK", data, 1<<20)
	if img.Status != StatusReady || img.Format != "qcow2" {
		t.Fatalf("%+v", img)
	}
}

func TestNameAndExt(t *testing.T) {
	l := newLib(t)
	u, err := l.NewUpload("../../etc/my disk (1).QCOW2", 10)
	if err != nil {
		t.Fatal(err)
	}
	if u.Name != "my_disk__1_.QCOW2" {
		t.Fatal(u.Name)
	}
	if _, err := l.NewUpload("a.exe", 10); !errors.Is(err, ErrBadExt) {
		t.Fatal(err)
	}
	if _, err := l.NewUpload("a.qcow2", 0); err == nil {
		t.Fatal("size 0 reddedilmeli")
	}
	if _, err := l.NewUpload("..", 10); err == nil {
		t.Fatal("kötü ad")
	}
	long, _ := l.NewUpload(strings.Repeat("a", 300)+".iso", 10)
	if len(long.Name) > 128 || !strings.HasSuffix(long.Name, ".iso") {
		t.Fatal(len(long.Name))
	}
	if _, err := l.NewUpload("a.iso", 1<<62); !errors.Is(err, ErrNoSpace) {
		t.Fatal(err)
	}
}

func TestBadID(t *testing.T) {
	l := newLib(t)
	for _, id := range []string{"../x", "", "ABCDEF0123456789", "a/b"} {
		if _, err := l.Offset(id); !errors.Is(err, ErrBadID) {
			t.Fatal(id, err)
		}
		if _, err := l.WriteChunk(id, 0, strings.NewReader("x")); !errors.Is(err, ErrBadID) {
			t.Fatal(id, err)
		}
		if err := l.Abort(id); !errors.Is(err, ErrBadID) {
			t.Fatal(id, err)
		}
		if err := l.Delete(id, nil); !errors.Is(err, ErrBadID) {
			t.Fatal(id, err)
		}
		if _, _, err := l.Resolve(id); !errors.Is(err, ErrBadID) {
			t.Fatal(id, err)
		}
	}
}

func TestDeletePatchAbort(t *testing.T) {
	needQemu(t)
	l := newLib(t)
	data := bytes.Repeat([]byte{1}, 1000)
	img := upload(t, l, "a.raw", data, 300)
	if img.Status != StatusReady || img.Format != "raw" {
		t.Fatalf("%+v", img)
	}
	tpl, nm := "chr", "yeni.raw"
	p, err := l.Patch(img.ID, &tpl, nil, &nm)
	if err != nil || p.Template != "chr" || p.Name != "yeni.raw" {
		t.Fatal(p, err)
	}
	err = l.Delete(img.ID, func(string) []string { return []string{"lab1"} })
	var iu *InUseError
	if !errors.As(err, &iu) || iu.Labs[0] != "lab1" {
		t.Fatal(err)
	}
	if err := l.Delete(img.ID, func(string) []string { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, ok := l.Get(img.ID); ok || len(l.List()) != 0 {
		t.Fatal("silinmeliydi")
	}
	if err := l.Delete(img.ID, nil); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	u, _ := l.NewUpload("b.img", 10)
	if err := l.Abort(u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Offset(u.ID); err == nil {
		t.Fatal("abort sonrası bulunmamalı")
	}
}

func TestInitProcessingToError(t *testing.T) {
	l := newLib(t)
	id := "0123456789abcdef"
	im := Image{ID: id, Name: "a.raw", Status: StatusProcessing, CreatedAt: time.Now()}
	if err := writeJSON(l.metaPath(id), im); err != nil {
		t.Fatal(err)
	}
	l2 := &Library{Dir: l.Dir}
	if err := l2.Init(); err != nil {
		t.Fatal(err)
	}
	got, ok := l2.Get(id)
	if !ok || got.Status != StatusError || got.Error != "sunucu yeniden başladı" {
		t.Fatalf("%+v", got)
	}
	l3 := &Library{Dir: l.Dir}
	l3.Init()
	if g, _ := l3.Get(id); g.Status != StatusError {
		t.Fatal("kalıcı olmalı")
	}
}

func TestCleanupStale(t *testing.T) {
	l := newLib(t)
	old, _ := l.NewUpload("old.raw", 10)
	l.WriteChunk(old.ID, 0, strings.NewReader("abc"))
	fresh, _ := l.NewUpload("new.raw", 10)
	past := time.Now().Add(-48 * time.Hour)
	os.Chtimes(l.partPath(old.ID), past, past)
	os.Chtimes(l.upMetaPath(old.ID), past, past)
	l.CleanupStale(24 * time.Hour)
	if _, err := l.Offset(old.ID); err == nil {
		t.Fatal("eski yükleme silinmeliydi")
	}
	if _, err := os.Stat(l.partPath(old.ID)); !os.IsNotExist(err) {
		t.Fatal("parça silinmeliydi")
	}
	if _, err := l.Offset(fresh.ID); err != nil {
		t.Fatal(err)
	}
}

func TestCheckVMDKExtents(t *testing.T) {
	d := t.TempDir()
	self := filepath.Join(d, "disk.vmdk")
	cases := []struct {
		name string
		ext  []string
		ok   bool
	}{
		{"kendisi mutlak", []string{self}, true},
		{"kendisi göreli", []string{"disk.vmdk"}, true},
		{"boş", []string{""}, true},
		{"aynı taban ad başka dizin", []string{"../x/disk.vmdk"}, false},
		{"başka dosya", []string{"other-flat.vmdk"}, false},
		{"başka mutlak yol", []string{"/etc/passwd"}, false},
		{"başka dizinde mutlak aynı ad", []string{"/x/disk.vmdk"}, false},
	}
	for _, c := range cases {
		err := checkVMDKExtents(self, c.ext)
		if (err == nil) != c.ok {
			t.Errorf("%s: err=%v", c.name, err)
		}
	}
}

func TestOVAVMDKLimit(t *testing.T) {
	d := t.TempDir()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	data := bytes.Repeat([]byte("x"), 4096)
	tw.WriteHeader(&tar.Header{Name: "d.vmdk", Mode: 0o644, Size: int64(len(data)), Typeflag: tar.TypeReg})
	tw.Write(data)
	tw.Close()
	p := filepath.Join(d, "a.ova")
	os.WriteFile(p, buf.Bytes(), 0o644)
	if _, err := extractVMDK(p, d, 1000); err == nil {
		t.Fatal("sınır aşımı hata vermeli")
	}
	if _, err := os.Stat(filepath.Join(d, "ova-d.vmdk")); !os.IsNotExist(err) {
		t.Fatal("kısmi dosya silinmeliydi")
	}
	if _, err := extractVMDK(p, d, 4096); err != nil {
		t.Fatal(err)
	}
}

func TestUploadLimits(t *testing.T) {
	l := newLib(t)
	l.MaxUploadBytes = 100
	if _, err := l.NewUpload("a.raw", 101); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("ErrTooLarge bekleniyordu: %v", err)
	}
	l.MaxPending = 2
	for i := 0; i < 2; i++ {
		if _, err := l.NewUpload("a.raw", 10); err != nil {
			t.Fatal(err)
		}
	}
	_, err := l.NewUpload("a.raw", 10)
	if !errors.Is(err, ErrTooManyUploads) || !errors.Is(err, ErrBusy) {
		t.Fatalf("ErrTooManyUploads bekleniyordu: %v", err)
	}
}

func TestUploadPendingCountsTowardSpace(t *testing.T) {
	l := newLib(t)
	free, err := freeBytes(l.Dir)
	if err != nil {
		t.Fatal(err)
	}
	// ilk yükleme sığar; kalan baytları ikinciyi sığdırmamalı
	big := int64(free) / 2
	if big < 2<<30 {
		t.Skip("yeterli boş alan yok")
	}
	if _, err := l.NewUpload("a.raw", big); err != nil {
		t.Fatal(err)
	}
	if _, err := l.NewUpload("b.raw", big); !errors.Is(err, ErrNoSpace) {
		t.Fatalf("ErrNoSpace bekleniyordu: %v", err)
	}
}

func TestCompleteSaveFailureRestoresPart(t *testing.T) {
	l := newLib(t)
	u, _ := l.NewUpload("a.raw", 4)
	l.WriteChunk(u.ID, 0, strings.NewReader("abcd"))
	l.saveHook = func(Image) error { return errors.New("disk dolu") }
	if _, err := l.Complete(u.ID, "", ""); err == nil {
		t.Fatal("hata bekleniyordu")
	}
	if _, err := os.Stat(l.partPath(u.ID)); err != nil {
		t.Fatalf(".part geri taşınmalıydı: %v", err)
	}
	if _, err := os.Stat(l.imgDir(u.ID)); !os.IsNotExist(err) {
		t.Fatal("imaj dizini kalmamalı")
	}
	l.saveHook = nil
	if _, err := l.Complete(u.ID, "", ""); err != nil {
		t.Fatalf("yeniden deneme: %v", err)
	}
	l.Wait()
}

func TestInitCleansOrphans(t *testing.T) {
	l := newLib(t)
	orphan := filepath.Join(l.Dir, "0123456789abcdef")
	os.MkdirAll(orphan, 0o755)
	os.WriteFile(filepath.Join(orphan, "x.raw"), []byte("x"), 0o644)
	keep := filepath.Join(l.Dir, "fedcba9876543210")
	os.MkdirAll(keep, 0o755)
	writeJSON(l.metaPath("fedcba9876543210"), Image{ID: "fedcba9876543210", Status: StatusReady})
	os.WriteFile(filepath.Join(l.Dir, ".tmp-123"), nil, 0o644)
	os.WriteFile(filepath.Join(l.uploadsDir(), ".tmp-456"), nil, 0o644)
	var logs []string
	l2 := &Library{Dir: l.Dir, Log: func(f string, a ...any) { logs = append(logs, f) }}
	if err := l2.Init(); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{orphan, filepath.Join(l.Dir, ".tmp-123"), filepath.Join(l.uploadsDir(), ".tmp-456")} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s silinmeliydi", p)
		}
	}
	if _, err := os.Stat(keep); err != nil {
		t.Error("metalı dizin korunmalı")
	}
	if len(logs) == 0 {
		t.Error("log bekleniyordu")
	}
}

func TestCleanupStaleSkipsTouched(t *testing.T) {
	l := newLib(t)
	u, _ := l.NewUpload("a.raw", 10)
	past := time.Now().Add(-48 * time.Hour)
	os.Chtimes(l.upMetaPath(u.ID), past, past) // meta eski, part taze
	l.WriteChunk(u.ID, 0, strings.NewReader("abc"))
	os.Chtimes(l.upMetaPath(u.ID), past, past)
	l.CleanupStale(24 * time.Hour)
	if _, err := os.Stat(l.partPath(u.ID)); err != nil {
		t.Fatal("taze parça silinmemeliydi")
	}
}

func TestDeleteDiskInUse(t *testing.T) {
	needQemu(t)
	l := newLib(t)
	img := upload(t, l, "a.raw", bytes.Repeat([]byte{1}, 1000), 300)
	var gotPath string
	l.DiskInUse = func(p string) []string { gotPath = p; return []string{"lab1/vm1"} }
	err := l.Delete(img.ID, nil)
	var iu *InUseError
	if !errors.As(err, &iu) || len(iu.Disks) != 1 || iu.Disks[0] != "lab1/vm1" || len(iu.Labs) != 0 {
		t.Fatalf("InUseError bekleniyordu: %v", err)
	}
	if want, _, _ := l.Resolve(img.ID); gotPath != want {
		t.Errorf("DiskInUse yolu %q, beklenen %q", gotPath, want)
	}
	l.DiskInUse = func(string) []string { return nil }
	if err := l.Delete(img.ID, nil); err != nil {
		t.Fatal(err)
	}
}
