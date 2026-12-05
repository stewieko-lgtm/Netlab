package qemurt

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

var (
	_ rt.DiskPorter        = (*Runtime)(nil)
	_ rt.DiskExportPlanner = (*Runtime)(nil)
)

// Dışa/içe aktarma sözleşmesi (labzip ile): disk "<ad>.qcow2", UEFI VARS
// dosyası yanında "<ad>.vars.fd" olarak durur.

// tmpRoot dışa aktarma geçici dosyalarının kökü (<VMsDir>/.tmp); PersistedLabs
// ve DisksUsingImage bu dizini görmezden gelir (ad nokta ile başlar).
func (r *Runtime) tmpRoot() string { return filepath.Join(r.opt.VMsDir, ".tmp") }

func (r *Runtime) qemuImg(ctx context.Context, args ...string) ([]byte, error) {
	out, err := exec.CommandContext(ctx, r.opt.QemuImg, args...).CombinedOutput()
	if err != nil {
		return out, fmt.Errorf("qemurt: qemu-img %s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
	}
	return out, nil
}

// backingFormat yerel (güvenilir) imajın qemu-img biçimini döner; Create ile aynı
// kuralla "raw" ya da "qcow2".
func (r *Runtime) backingFormat(ctx context.Context, path string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, r.opt.QemuImg, "info", "-U", "--output=json", path).Output()
	if err != nil {
		return "", fmt.Errorf("qemurt: imaj okunamadı (%s): %w", filepath.Base(path), err)
	}
	var info struct {
		Format string `json:"format"`
	}
	if json.Unmarshal(out, &info) != nil {
		return "", fmt.Errorf("qemurt: imaj bilgisi ayrıştırılamadı (%s)", filepath.Base(path))
	}
	if info.Format == "raw" {
		return "raw", nil
	}
	return "qcow2", nil
}

// PlanExport ExportDisk'in döneceği bilgiyi dosya üretmeden verir: backing/ISO
// ayrımı ve geçici alanda tutulacak bayt üst sınırı (overlay ya da disk.qcow2 +
// OVMF_VARS.fd boyutları). Hata sözleşmesi ExportDisk ile aynıdır.
func (r *Runtime) PlanExport(ctx context.Context, lab, node string) (rt.DiskExportPlan, error) {
	if !safeRe.MatchString(lab) || !safeRe.MatchString(node) || r.opt.VMsDir == "" {
		return rt.DiskExportPlan{}, fmt.Errorf("qemurt: geçersiz lab/düğüm %q/%q", lab, node)
	}
	r.mu.Lock()
	busy := r.nodeDeployed(lab, node)
	r.mu.Unlock()
	if busy {
		return rt.DiskExportPlan{}, rt.ErrBusy
	}
	dir := r.dirFor(lab, node)
	m, ok := readDiskMeta(dir)
	if !ok {
		return rt.DiskExportPlan{}, rt.ErrNotFound
	}
	disk := filepath.Join(dir, "overlay.qcow2")
	if m.ISO {
		disk = filepath.Join(dir, "disk.qcow2")
	}
	st, err := os.Stat(disk)
	if err != nil || !st.Mode().IsRegular() {
		return rt.DiskExportPlan{}, rt.ErrNotFound
	}
	p := rt.DiskExportPlan{Source: m.Backing, MaxBytes: st.Size()}
	if !m.ISO {
		p.Backing = m.Backing
	}
	if vs, err := os.Stat(filepath.Join(dir, "OVMF_VARS.fd")); err == nil && vs.Mode().IsRegular() {
		p.MaxBytes += vs.Size()
		p.HasVars = true
	}
	return p, nil
}

// ExportFreeBytes dışa aktarma geçici kökünün (<VMsDir>/.tmp) bulunduğu dosya
// sistemindeki boş bayttır; ölçülemezse -1.
func (r *Runtime) ExportFreeBytes() int64 {
	if r.opt.VMsDir == "" {
		return -1
	}
	_ = os.MkdirAll(r.tmpRoot(), 0o700)
	var st syscall.Statfs_t
	if err := syscall.Statfs(r.tmpRoot(), &st); err != nil {
		return -1
	}
	return int64(st.Bavail) * int64(st.Bsize)
}

// ExportDisk düğümün kalıcı diskini bağımsız bir qcow2 olarak geçici dizine
// çıkarır. İmaj tabanlı overlay için yalnızca farkları içerir ve backing adı
// yalnızca dosya adıdır; ISO kurulumlu disk tam kopyalanır (backing == "").
// Düğüm kurulu (VM çalışabilir) ise rt.ErrBusy; kalıcı disk yoksa rt.ErrNotFound döner.
// İç snapshot'lar taşınmaz.
func (r *Runtime) ExportDisk(ctx context.Context, lab, node string) (path, backing string, cleanup func(), err error) {
	if !safeRe.MatchString(lab) || !safeRe.MatchString(node) || r.opt.VMsDir == "" {
		return "", "", nil, fmt.Errorf("qemurt: geçersiz lab/düğüm %q/%q", lab, node)
	}
	r.mu.Lock()
	busy := r.nodeDeployed(lab, node)
	r.mu.Unlock()
	if busy {
		return "", "", nil, rt.ErrBusy
	}
	dir := r.dirFor(lab, node)
	m, ok := readDiskMeta(dir)
	if !ok {
		return "", "", nil, rt.ErrNotFound
	}
	disk := filepath.Join(dir, "overlay.qcow2")
	if m.ISO {
		disk = filepath.Join(dir, "disk.qcow2")
	}
	if !fileExists(disk) {
		return "", "", nil, rt.ErrNotFound
	}
	if err := os.MkdirAll(r.tmpRoot(), 0o700); err != nil {
		return "", "", nil, err
	}
	tmp, err := os.MkdirTemp(r.tmpRoot(), "export-")
	if err != nil {
		return "", "", nil, err
	}
	cleanup = func() { _ = os.RemoveAll(tmp) }
	fail := func(err error) (string, string, func(), error) { cleanup(); return "", "", nil, err }

	out := filepath.Join(tmp, node+".qcow2")
	if m.ISO {
		if _, err := r.qemuImg(ctx, "convert", "-f", "qcow2", "-O", "qcow2", disk, out); err != nil {
			return fail(err)
		}
	} else {
		bf, err := r.backingFormat(ctx, m.Backing)
		if err != nil {
			return fail(err)
		}
		// Yalnızca farklar; ardından backing adı dosya adına indirilir.
		if _, err := r.qemuImg(ctx, "convert", "-f", "qcow2", "-O", "qcow2", "-B", m.Backing, "-F", bf, disk, out); err != nil {
			return fail(err)
		}
		if _, err := r.qemuImg(ctx, "rebase", "-u", "-f", "qcow2", "-b", filepath.Base(m.Backing), "-F", bf, out); err != nil {
			return fail(err)
		}
		backing = m.Backing
	}
	if vars := filepath.Join(dir, "OVMF_VARS.fd"); fileExists(vars) {
		if err := copyFile(vars, strings.TrimSuffix(out, ".qcow2")+".vars.fd"); err != nil {
			return fail(err)
		}
	}
	return out, backing, cleanup, nil
}

// qcow2Info güvensiz bir qcow2 dosyasının başlığını (qemu-img çalıştırmadan) okur.
func qcow2Info(path string) (hasBacking bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	h := make([]byte, 104)
	n, err := io.ReadFull(f, h)
	if err != nil && !(errors.Is(err, io.ErrUnexpectedEOF) && n >= 72) {
		return false, errors.New("qcow2 başlığı okunamadı")
	}
	if string(h[0:4]) != "QFI\xfb" {
		return false, errors.New("disk qcow2 biçiminde değil")
	}
	ver := binary.BigEndian.Uint32(h[4:8])
	if ver != 2 && ver != 3 {
		return false, fmt.Errorf("desteklenmeyen qcow2 sürümü %d", ver)
	}
	if ver == 3 {
		if n < 80 {
			return false, errors.New("qcow2 başlığı kısa")
		}
		if binary.BigEndian.Uint64(h[72:80])&(1<<2) != 0 {
			return false, errors.New("harici veri dosyalı (data-file) qcow2 kabul edilmez")
		}
	}
	return binary.BigEndian.Uint64(h[8:16]) != 0, nil
}

// moveFile dosyayı rename ile, olmazsa kopyalayıp silerek taşır.
func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	if err := copyFile(src, dst); err != nil {
		_ = os.Remove(dst)
		return err
	}
	return os.Remove(src)
}

// ImportDisk src qcow2'sini düğümün kalıcı dizinine yerleştirir. Backing'li
// diskin backing'i güvensiz biçimde (rebase -u) yerel backingPath imajına
// bağlanır; disk.json yazılır ki Create diski yeniden kullansın. Backing'siz
// disk ISO kurulumu sayılır (backingPath kurulum ISO'su ya da boş). src'nin
// yanındaki "<ad>.vars.fd" varsa OVMF_VARS.fd olur. Düğüm kurulu ise rt.ErrBusy.
func (r *Runtime) ImportDisk(ctx context.Context, lab, node, src, backingPath string) (err error) {
	if !safeRe.MatchString(lab) || !safeRe.MatchString(node) || r.opt.VMsDir == "" {
		return fmt.Errorf("qemurt: geçersiz lab/düğüm %q/%q", lab, node)
	}
	hasBacking, err := qcow2Info(src)
	if err != nil {
		return fmt.Errorf("qemurt: %w", err)
	}
	if hasBacking && backingPath == "" {
		return errors.New("qemurt: disk backing'li ancak yerel imaj verilmedi")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.nodeDeployed(lab, node) {
		return rt.ErrBusy
	}
	dir := r.dirFor(lab, node)
	if err := os.RemoveAll(dir); err != nil { // eski kalıcı veri
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(dir)
			_ = os.Remove(filepath.Dir(dir)) // boşsa
		}
	}()
	meta := diskMeta{Backing: backingPath, ISO: !hasBacking, Created: time.Now().UTC()}
	disk := filepath.Join(dir, "overlay.qcow2")
	if meta.ISO {
		disk = filepath.Join(dir, "disk.qcow2")
	}
	if err := moveFile(src, disk); err != nil {
		return err
	}
	if hasBacking {
		bf, err := r.backingFormat(ctx, backingPath)
		if err != nil {
			return err
		}
		if _, err := r.qemuImg(ctx, "rebase", "-u", "-f", "qcow2", "-b", backingPath, "-F", bf, disk); err != nil {
			return err
		}
		st, err := os.Stat(backingPath)
		if err != nil {
			return err
		}
		meta.ImageSize, meta.ImageMTime = st.Size(), st.ModTime().UnixNano()
	}
	if vars := strings.TrimSuffix(src, ".qcow2") + ".vars.fd"; fileExists(vars) {
		if err := moveFile(vars, filepath.Join(dir, "OVMF_VARS.fd")); err != nil {
			return err
		}
	}
	return writeDiskMeta(dir, meta)
}
