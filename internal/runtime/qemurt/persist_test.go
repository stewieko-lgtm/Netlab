package qemurt

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

func TestReleaseKeepsDiskAndRecreateReuses(t *testing.T) {
	r, spec, vms := fakeEnv(t)
	ctx := context.Background()
	h, err := r.Create(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(vms, spec.LabID, spec.NodeID)
	ov := filepath.Join(dir, "overlay.qcow2")
	if !fileExists(filepath.Join(dir, diskMetaFile)) {
		t.Fatal("disk.json yazılmadı")
	}
	// overlay'e iz bırak.
	marker := time.Unix(1_600_000_000, 0)
	if err := os.Chtimes(ov, marker, marker); err != nil {
		t.Fatal(err)
	}
	if err := r.Release(ctx, h); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(nsPath(h.ID)); err == nil {
		t.Error("netns kaldı")
	}
	if fileExists(filepath.Join(dir, "spec.json")) || !fileExists(ov) || !fileExists(filepath.Join(dir, diskMetaFile)) {
		t.Error("Release yanlış dosyaları sildi")
	}
	if hs, _ := r.ListAll(ctx); len(hs) != 0 {
		t.Errorf("Release sonrası listede: %+v", hs)
	}
	if err := r.Release(ctx, h); err != nil { // idempotent
		t.Errorf("ikinci Release: %v", err)
	}
	h2, err := r.Create(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(ov)
	if err != nil || !st.ModTime().Equal(marker) {
		t.Errorf("overlay yeniden kullanılmadı: %v %v", st, err)
	}
	// Remove her şeyi siler.
	if err := r.Remove(ctx, h2); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("Remove dizini silmedi")
	}
}

func TestCreateImageMismatch(t *testing.T) {
	r, spec, vms := fakeEnv(t)
	ctx := context.Background()
	h, err := r.Create(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Release(ctx, h); err != nil {
		t.Fatal(err)
	}
	// İmaj değişti (mtime).
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(spec.VM.ImagePath, later, later); err != nil {
		t.Fatal(err)
	}
	_, err = r.Create(ctx, spec)
	if !errors.Is(err, ErrDiskImageMismatch) {
		t.Fatalf("ErrDiskImageMismatch bekleniyordu: %v", err)
	}
	ov := filepath.Join(vms, spec.LabID, spec.NodeID, "overlay.qcow2")
	if !fileExists(ov) {
		t.Error("uyuşmazlıkta disk silinmemeli")
	}
	// Sıfırlayınca yeniden oluşturulabilir.
	if err := r.ResetNode(ctx, spec.LabID, spec.NodeID); err != nil {
		t.Fatal(err)
	}
	h, err = r.Create(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	_ = r.Remove(ctx, h)
}

func TestResetPurgePersisted(t *testing.T) {
	r, spec, vms := fakeEnv(t)
	ctx := context.Background()
	h, err := r.Create(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.ResetNode(ctx, spec.LabID, spec.NodeID); !errors.Is(err, rt.ErrBusy) {
		t.Errorf("kurulu düğüm: ErrBusy bekleniyordu: %v", err)
	}
	if err := r.PurgeLab(ctx, spec.LabID); !errors.Is(err, rt.ErrBusy) {
		t.Errorf("PurgeLab ErrBusy bekleniyordu: %v", err)
	}
	if err := r.Release(ctx, h); err != nil {
		t.Fatal(err)
	}
	pi, err := r.Persisted(ctx, spec.LabID)
	if err != nil || len(pi) != 1 || pi[0].NodeID != spec.NodeID || pi[0].Runtime != "qemu" ||
		pi[0].SizeBytes <= 0 || pi[0].UpdatedAt.IsZero() {
		t.Fatalf("Persisted: %+v %v", pi, err)
	}
	if labs, _ := r.PersistedLabs(ctx); len(labs) != 1 || labs[0] != spec.LabID {
		t.Errorf("PersistedLabs: %v", labs)
	}
	if err := r.ResetNode(ctx, spec.LabID, spec.NodeID); err != nil {
		t.Fatal(err)
	}
	if pi, _ := r.Persisted(ctx, spec.LabID); len(pi) != 0 {
		t.Errorf("reset sonrası: %+v", pi)
	}
	// PurgeLab: iki düğüm bırak, tümünü sil.
	for _, n := range []string{"vm1", "vm2"} {
		s := spec
		s.NodeID = n
		h, err := r.Create(ctx, s)
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Release(ctx, h); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.PurgeLab(ctx, spec.LabID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(vms, spec.LabID)); err == nil {
		t.Error("lab dizini kaldı")
	}
	if err := r.PurgeLab(ctx, spec.LabID); err != nil {
		t.Errorf("olmayan lab: %v", err)
	}
}

func TestCheckDiskValidation(t *testing.T) {
	if _, err := New(Options{VMsDir: t.TempDir()}).Persisted(context.Background(), "../x"); err != nil {
		t.Errorf("geçersiz lab hata vermemeli: %v", err)
	}
	r := New(Options{VMsDir: t.TempDir()})
	if err := r.ResetNode(context.Background(), "../x", "n"); err == nil {
		t.Error("geçersiz kimlik reddedilmeliydi")
	}
}

func TestSetConfigMediaPersistsToSpecJSON(t *testing.T) {
	r, spec, vms := fakeEnv(t)
	ctx := context.Background()
	h, err := r.Create(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Remove(ctx, h) })
	if spec.VM.ConfigMedia != nil {
		t.Fatal("çağıranın spec'i değişmemeli")
	}
	dir := filepath.Join(vms, spec.LabID, spec.NodeID)
	good := &rt.ConfigMedia{Path: filepath.Join(dir, "day0", "d.iso"), Format: "iso", Iface: "cdrom"}
	for _, bad := range []*rt.ConfigMedia{
		{Path: "/etc/passwd", Format: "iso", Iface: "cdrom"},                 // düğüm dizini dışında
		{Path: filepath.Join(dir, "a,b.iso"), Format: "iso", Iface: "cdrom"}, // virgül
		{Path: "d.iso", Format: "iso", Iface: "cdrom"},                       // göreli
		{Path: filepath.Join(dir, "d.iso"), Format: "iso", Iface: "floppy"},
	} {
		if err := r.SetConfigMedia(ctx, h, bad); err == nil {
			t.Errorf("reddedilmeliydi: %+v", bad)
		}
	}
	if err := r.SetConfigMedia(ctx, h, good); err != nil {
		t.Fatal(err)
	}
	// Yeni Runtime örneği (süreç yeniden başlamış gibi) medyayı spec.json'dan okur.
	r2 := New(r.opt)
	v, err := r2.get(h)
	if err != nil {
		t.Fatal(err)
	}
	if cm := v.spec.VM.ConfigMedia; cm == nil || *cm != *good {
		t.Fatalf("spec.json'dan okunan medya: %+v", cm)
	}
	if err := r.SetConfigMedia(ctx, h, nil); err != nil {
		t.Fatal(err)
	}
	r3 := New(r.opt)
	if v, err := r3.get(h); err != nil || v.spec.VM.ConfigMedia != nil {
		t.Fatalf("medya kaldırılmadı: %v %+v", err, v)
	}
}
