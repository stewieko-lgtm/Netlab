package qemurt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

// VM anlık görüntüleri (qcow2 iç snapshot'ları).
//   - VM çalışıyorsa HMP savevm/loadvm/delvm: VM durumu (RAM) dahil (VMState=true).
//   - VM çalışmıyorsa qemu-img snapshot -c/-a/-d: yalnızca disk (VMState=false).
//
// UEFI VM'lerde OVMF_VARS.fd ham (raw) pflash sürücüsüdür; QEMU yazılabilir ham
// sürücüler varken savevm'i reddeder. Bu durumda canlı snapshot desteklenmez:
// VM durdurulup disk snapshot'ı alınmalıdır (VARS snapshot'a dahil olmaz).

var snapNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,31}$`)

var _ rt.Snapshotter = (*Runtime)(nil)

// snapBusy aynı düğümde eşzamanlı snapshot işlemini engeller (anahtar: düğüm dizini).
var snapBusy sync.Map

func snapLock(dir string) (func(), error) {
	if _, loaded := snapBusy.LoadOrStore(dir, struct{}{}); loaded {
		return nil, rt.ErrBusy
	}
	return func() { snapBusy.Delete(dir) }, nil
}

// snapVarsPath snapshot'a ait VARS kopyasının yoludur.
func snapVarsPath(dir, snap string) string { return filepath.Join(dir, "OVMF_VARS."+snap+".fd") }

// copyFileReplace src'yi dst'ye (varsa üzerine) atomik olarak kopyalar.
func copyFileReplace(src, dst string) error {
	tmp := dst + ".tmp"
	_ = os.Remove(tmp)
	if err := copyFile(src, tmp); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func snapRule(format string, a ...any) error {
	return fmt.Errorf("%w: %s", rt.ErrSnapshotRule, fmt.Sprintf(format, a...))
}

// parseSnapshots `qemu-img info --output=json` çıktısındaki snapshots[] dizisini ayrıştırır.
func parseSnapshots(js []byte) ([]rt.Snapshot, error) {
	var info struct {
		Snapshots []struct {
			Name      string `json:"name"`
			DateSec   int64  `json:"date-sec"`
			DateNsec  int64  `json:"date-nsec"`
			VMStateSz int64  `json:"vm-state-size"`
		} `json:"snapshots"`
	}
	if err := json.Unmarshal(js, &info); err != nil {
		return nil, fmt.Errorf("qemu-img çıktısı çözülemedi: %w", err)
	}
	out := make([]rt.Snapshot, 0, len(info.Snapshots))
	for _, s := range info.Snapshots {
		out = append(out, rt.Snapshot{Name: s.Name, Created: time.Unix(s.DateSec, s.DateNsec).UTC(),
			VMState: s.VMStateSz > 0, VMStateBytes: s.VMStateSz})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Created.Before(out[j].Created) })
	return out, nil
}

// snapTarget düğümün diskini, çalışıp çalışmadığını ve mon.sock yolunu çözer.
func (r *Runtime) snapTarget(lab, node string) (dir, disk string, running bool, p Paths, err error) {
	if !safeRe.MatchString(lab) || !safeRe.MatchString(node) || r.opt.VMsDir == "" {
		return "", "", false, p, fmt.Errorf("qemurt: geçersiz lab/düğüm %q/%q", lab, node)
	}
	dir = r.dirFor(lab, node)
	p = Paths{Node: node, Dir: dir, SockDir: sockDirFor(dir)}
	disk = dir + "/overlay.qcow2"
	if m, ok := readDiskMeta(dir); ok && m.ISO {
		disk = dir + "/disk.qcow2"
	}
	if !fileExists(disk) {
		return "", "", false, p, fmt.Errorf("%w: düğümün diski yok (önce kurulum/dağıtım gerekir)", rt.ErrNotFound)
	}
	return dir, disk, ownedPid(p) != 0, p, nil
}

// diskSnapshots qemu-img info -U ile iç snapshot'ları okur (VM çalışırken de çalışır).
func (r *Runtime) diskSnapshots(ctx context.Context, disk string) ([]rt.Snapshot, error) {
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, r.opt.QemuImg, "info", "-U", "--output=json", disk).Output()
	if err != nil {
		return nil, imgErr("qemu-img info", err)
	}
	return parseSnapshots(out)
}

func imgErr(what string, err error) error {
	var ee *exec.ExitError
	if errors.As(err, &ee) && len(ee.Stderr) > 0 {
		return fmt.Errorf("%s: %w: %s", what, err, strings.TrimSpace(string(ee.Stderr)))
	}
	return fmt.Errorf("%s: %w", what, err)
}

func (r *Runtime) imgSnapshot(ctx context.Context, flag, name, disk string) error {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(cctx, r.opt.QemuImg, "snapshot", flag, name, disk).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if strings.Contains(msg, "lock") {
			return fmt.Errorf("%w: disk başka bir süreç tarafından kullanılıyor: %s", rt.ErrBusy, msg)
		}
		return fmt.Errorf("qemu-img snapshot %s: %w: %s", flag, err, msg)
	}
	return nil
}

func has(list []rt.Snapshot, name string) (rt.Snapshot, bool) {
	for _, s := range list {
		if s.Name == name {
			return s, true
		}
	}
	return rt.Snapshot{}, false
}

// hmpSnap savevm/loadvm/delvm çalıştırır; yanıttaki hataları anlaşılır hataya çevirir.
// İstemci iptali VM işlemini yarıda kesmesin diye ctx iptalden ayrılır.
func (r *Runtime) hmpSnap(ctx context.Context, p Paths, cmd string) error {
	hctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), hmpTimeout)
	defer cancel()
	out, err := hmpDo(hctx, p.MonSock(), cmd, hmpTimeout)
	if err != nil {
		return fmt.Errorf("qemurt: %s: %w", strings.Fields(cmd)[0], err)
	}
	if ferr := hmpFailure(out); ferr != nil {
		low := strings.ToLower(out)
		if strings.Contains(low, "does not support") || strings.Contains(low, "not support") || strings.Contains(low, "is writable") {
			return snapRule("bu VM'de canlı snapshot desteklenmiyor (UEFI VARS/ham sürücü): %s; "+
				"VM'i durdurup disk snapshot'ı alın", out)
		}
		return fmt.Errorf("qemurt: %s: %s", strings.Fields(cmd)[0], out)
	}
	return nil
}

// Snapshots düğüm diskinin snapshot'larını döner.
func (r *Runtime) Snapshots(ctx context.Context, lab, node string) ([]rt.Snapshot, error) {
	_, disk, _, _, err := r.snapTarget(lab, node)
	if err != nil {
		return nil, err
	}
	return r.diskSnapshots(ctx, disk)
}

// TakeSnapshot snapshot alır (çalışıyorsa VM durumu dahil).
func (r *Runtime) TakeSnapshot(ctx context.Context, lab, node, name string) error {
	if !snapNameRe.MatchString(name) {
		return rt.ErrInvalidSnapshotName
	}
	dir, disk, running, p, err := r.snapTarget(lab, node)
	if err != nil {
		return err
	}
	unlock, err := snapLock(dir)
	if err != nil {
		return err
	}
	defer unlock()
	list, err := r.diskSnapshots(ctx, disk)
	if err != nil {
		return err
	}
	if _, dup := has(list, name); dup {
		return snapRule("%q adlı snapshot zaten var", name)
	}
	if !running {
		if err := r.imgSnapshot(ctx, "-c", name, disk); err != nil {
			return err
		}
		if vars := filepath.Join(dir, "OVMF_VARS.fd"); fileExists(vars) {
			if err := copyFileReplace(vars, snapVarsPath(dir, name)); err != nil {
				_ = r.imgSnapshot(ctx, "-d", name, disk) // yarım snapshot bırakma
				return fmt.Errorf("qemurt: UEFI VARS kopyalanamadı: %w", err)
			}
		}
		return nil
	}
	if err := r.hmpSnap(ctx, p, "savevm "+name); err != nil {
		return err
	}
	if list, err = r.diskSnapshots(ctx, disk); err != nil {
		return err
	}
	if _, ok := has(list, name); !ok {
		return fmt.Errorf("qemurt: savevm hata vermedi ancak snapshot oluşmadı")
	}
	return nil
}

// RevertSnapshot snapshot'a döner. Çalışan VM'de yalnızca VM durumu içeren
// snapshot'a dönülebilir.
func (r *Runtime) RevertSnapshot(ctx context.Context, lab, node, name string) error {
	if !snapNameRe.MatchString(name) {
		return rt.ErrInvalidSnapshotName
	}
	dir, disk, running, p, err := r.snapTarget(lab, node)
	if err != nil {
		return err
	}
	unlock, err := snapLock(dir)
	if err != nil {
		return err
	}
	defer unlock()
	list, err := r.diskSnapshots(ctx, disk)
	if err != nil {
		return err
	}
	s, ok := has(list, name)
	if !ok {
		return fmt.Errorf("%w: snapshot %q yok", rt.ErrNotFound, name)
	}
	if !running {
		if err := r.imgSnapshot(ctx, "-a", name, disk); err != nil {
			return err
		}
		if sv := snapVarsPath(dir, name); fileExists(sv) {
			if err := copyFileReplace(sv, filepath.Join(dir, "OVMF_VARS.fd")); err != nil {
				return fmt.Errorf("qemurt: UEFI VARS geri yüklenemedi: %w", err)
			}
		}
		return nil
	}
	if !s.VMState {
		return snapRule("%q disk-only bir snapshot; VM'i durdurup geri dönün", name)
	}
	return r.hmpSnap(ctx, p, "loadvm "+name)
}

// DeleteSnapshot snapshot'ı siler.
func (r *Runtime) DeleteSnapshot(ctx context.Context, lab, node, name string) error {
	if !snapNameRe.MatchString(name) {
		return rt.ErrInvalidSnapshotName
	}
	dir, disk, running, p, err := r.snapTarget(lab, node)
	if err != nil {
		return err
	}
	unlock, err := snapLock(dir)
	if err != nil {
		return err
	}
	defer unlock()
	list, err := r.diskSnapshots(ctx, disk)
	if err != nil {
		return err
	}
	if _, ok := has(list, name); !ok {
		return fmt.Errorf("%w: snapshot %q yok", rt.ErrNotFound, name)
	}
	if !running {
		if err := r.imgSnapshot(ctx, "-d", name, disk); err != nil {
			return err
		}
		_ = os.Remove(snapVarsPath(dir, name))
		return nil
	}
	if err := r.hmpSnap(ctx, p, "delvm "+name); err != nil {
		return err
	}
	_ = os.Remove(snapVarsPath(dir, name))
	if list, err = r.diskSnapshots(ctx, disk); err == nil {
		if _, still := has(list, name); still {
			return fmt.Errorf("qemurt: delvm hata vermedi ancak snapshot silinmedi")
		}
	}
	return nil
}
