//go:build integration

package integration

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

// TestSnapshotVM Alpine VM'de önce durmuş (qemu-img), sonra çalışırken (HMP savevm) snapshot dener.
func TestSnapshotVM(t *testing.T) {
	r := qemurtNew(t)
	img := qemurtImage(t)
	ctx := context.Background()
	const lab = "qrtsnap1"
	h, err := r.Create(ctx, qemurtSpec(lab, "vm1", img))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Remove(ctx, h); _ = r.PurgeLab(ctx, lab) })

	// Durmuş: disk-only.
	if err := r.TakeSnapshot(ctx, lab, "vm1", "off1"); err != nil {
		t.Fatalf("durmuş take: %v", err)
	}
	l, err := r.Snapshots(ctx, lab, "vm1")
	if err != nil || len(l) != 1 || l[0].Name != "off1" || l[0].VMState {
		t.Fatalf("durmuş liste: %+v %v", l, err)
	}
	if err := r.RevertSnapshot(ctx, lab, "vm1", "off1"); err != nil {
		t.Fatalf("durmuş revert: %v", err)
	}

	// Çalışan.
	if err := r.Start(ctx, h); err != nil {
		t.Fatal(err)
	}
	wctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if err := r.WaitReady(wctx, h); err != nil {
		t.Fatalf("login: görülmedi: %v", err)
	}
	if err := r.RevertSnapshot(ctx, lab, "vm1", "off1"); !errors.Is(err, rt.ErrSnapshotRule) {
		t.Errorf("çalışan VM'de disk-only revert: ErrSnapshotRule bekleniyordu: %v", err)
	}
	start := time.Now()
	var wg sync.WaitGroup
	var busyErr error
	wg.Add(1)
	go func() { // savevm sürerken ikinci işlem ErrBusy olmalı
		defer wg.Done()
		time.Sleep(300 * time.Millisecond)
		busyErr = r.TakeSnapshot(ctx, lab, "vm1", "live2")
	}()
	if err := r.TakeSnapshot(ctx, lab, "vm1", "live1"); err != nil {
		t.Fatalf("canlı take: %v", err)
	}
	wg.Wait()
	t.Logf("savevm süresi: %s; eşzamanlı ikinci işlem: %v", time.Since(start).Round(time.Millisecond), busyErr)
	// ErrBusy davranışı zamanlamaya bağlı olduğundan burada doğrulanmaz
	// (bkz. qemurt.TestSnapshotBusyWhileLocked); yalnızca bilgi amaçlı loglanır.
	l, err = r.Snapshots(ctx, lab, "vm1")
	var live *rt.Snapshot
	for i := range l {
		if l[i].Name == "live1" {
			live = &l[i]
		}
	}
	if err != nil || live == nil || !live.VMState || live.VMStateBytes <= 0 {
		t.Fatalf("canlı liste: %+v %v", l, err)
	}
	if err := r.TakeSnapshot(ctx, lab, "vm1", "live1"); !errors.Is(err, rt.ErrSnapshotRule) {
		t.Errorf("yinelenen ad: %v", err)
	}
	if err := r.RevertSnapshot(ctx, lab, "vm1", "live1"); err != nil {
		t.Fatalf("canlı revert: %v", err)
	}
	if err := r.DeleteSnapshot(ctx, lab, "vm1", "live1"); err != nil {
		t.Fatalf("canlı delete: %v", err)
	}
	if err := r.DeleteSnapshot(ctx, lab, "vm1", "live1"); !errors.Is(err, rt.ErrNotFound) {
		t.Errorf("ikinci silme: %v", err)
	}
	// Release sonrası (durmuş) disk snapshot'ları kalıcıdır.
	if err := r.Release(ctx, h); err != nil {
		t.Fatal(err)
	}
	if err := r.DeleteSnapshot(ctx, lab, "vm1", "off1"); err != nil {
		t.Fatalf("Release sonrası delete: %v", err)
	}
	if pi, _ := r.Persisted(ctx, lab); len(pi) != 1 || pi[0].Snapshots != 0 {
		t.Errorf("Persisted tutarsız: %+v", pi)
	}
}

// TestSnapshotUEFI UEFI VM'de canlı snapshot davranışını gözlemler; durmuş disk snapshot'ı çalışmalıdır.
func TestSnapshotUEFI(t *testing.T) {
	r := qemurtNew(t)
	iso := filepath.Join(alpineDir, "alpine-virt.iso")
	if _, err := os.Stat(iso); err != nil {
		t.Skipf("alpine-virt.iso yok: %v", err)
	}
	if _, err := os.Stat("/usr/share/OVMF/OVMF_CODE_4M.fd"); err != nil {
		if _, err := os.Stat("/usr/share/OVMF/OVMF_CODE.fd"); err != nil {
			t.Skip("OVMF kurulu değil")
		}
	}
	ctx := context.Background()
	const lab = "qrtsnapu1"
	spec := rt.NodeSpec{LabID: lab, NodeID: "vm1", Kind: model.KindVM, VM: &rt.VMSpec{
		ImagePath: iso, ImageFormat: "iso", ISO: true, CPUs: 1, RAMMB: 512, DiskGB: 1,
		Machine: "q35", DiskBus: "sata", NICModel: "e1000", Firmware: "uefi", ReadyRegex: `login:\s*$`}}
	h, err := r.Create(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Remove(ctx, h); _ = r.PurgeLab(ctx, lab) })
	if err := r.TakeSnapshot(ctx, lab, "vm1", "off"); err != nil {
		t.Fatalf("UEFI durmuş take: %v", err)
	}
	if err := r.Start(ctx, h); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Second)
	err = r.TakeSnapshot(ctx, lab, "vm1", "live")
	t.Logf("UEFI canlı savevm sonucu: %v (ErrSnapshotRule=%v)", err, errors.Is(err, rt.ErrSnapshotRule))
	l, _ := r.Snapshots(ctx, lab, "vm1")
	t.Logf("snapshot'lar: %+v", l)
}
