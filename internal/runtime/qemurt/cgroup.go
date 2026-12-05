package qemurt

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"syscall"
)

// CgroupPlacer VM süreçlerini cgroup v2 gruplarına yerleştirir (CPU tavanı).
// *cgroups.Manager bu arayüzü doğrudan sağlar. Options.Cgroups nil ise cgroup kullanılmaz.
type CgroupPlacer interface {
	// Available cgroup yerleştirmenin kullanılabilir olup olmadığını döner.
	Available() bool
	// Create name grubunu oluşturur, cpu.max'i cpuPct'ye göre ayarlar (0 = sınırsız)
	// ve grup dizinini (SysProcAttr.CgroupFD için) açık döner.
	Create(name string, cpuPct int) (*os.File, error)
	// AddProc pid'i name grubuna taşır (CgroupFD ile başlatma başarısızsa geri düşüş).
	AddProc(name string, pid int) error
	// Remove name grubunu siler.
	Remove(name string) error
}

// cgName düğümün cgroup adıdır: "vm-" + hex(sha256(lab+"/"+node))[:12].
func cgName(lab, node string) string {
	sum := sha256.Sum256([]byte(lab + "/" + node))
	return "vm-" + hex.EncodeToString(sum[:])[:12]
}

// cgBefore qemu başlatılmadan önce çağrılır; düğümün cgroup'unu hazırlar ve
// dizin dosyasını döner (nil = cgroup yok). CPU tavanı istenip cgroup kullanılamıyorsa
// düğüm için uyarı kuyruğuna ekler.
func (r *Runtime) cgBefore(v *vm) *os.File {
	pct := 0
	if v.spec.VM != nil {
		pct = v.spec.VM.CPULimitPct
	}
	if r.opt.Cgroups == nil || !r.opt.Cgroups.Available() {
		if pct > 0 {
			r.addWarning(v.spec.LabID, v.spec.NodeID,
				"CPU tavanı uygulanamadı: cgroup kullanılamıyor (netlab.service Delegate=yes gerekir)")
		}
		return nil
	}
	f, err := r.opt.Cgroups.Create(cgName(v.spec.LabID, v.spec.NodeID), pct)
	if err != nil {
		if pct > 0 {
			r.addWarning(v.spec.LabID, v.spec.NodeID, fmt.Sprintf("CPU tavanı uygulanamadı: cgroup oluşturulamadı: %v", err))
		}
		r.opt.Log("qemurt: %s cgroup oluşturulamadı: %v", v.name, err)
		return nil
	}
	return f
}

// cgAfter CgroupFD olmadan başlatılan qemu'nun pid'ini gruba yerleştirir (geri düşüş);
// hata uyarı olarak kaydedilir.
func (r *Runtime) cgAfter(v *vm, pid int) {
	if r.opt.Cgroups == nil {
		return
	}
	if err := r.opt.Cgroups.AddProc(cgName(v.spec.LabID, v.spec.NodeID), pid); err != nil {
		r.opt.Log("qemurt: %s cgroup'a eklenemedi: %v", v.name, err)
		if v.spec.VM != nil && v.spec.VM.CPULimitPct > 0 {
			r.addWarning(v.spec.LabID, v.spec.NodeID, fmt.Sprintf("CPU tavanı uygulanamadı: süreç cgroup'a eklenemedi: %v", err))
		}
	}
}

// cgRemove düğümün cgroup'unu kaldırır (Release/Remove); hata yalnızca günlüğe yazılır.
func (r *Runtime) cgRemove(labID, nodeID string) {
	if r.opt.Cgroups == nil {
		return
	}
	if err := r.opt.Cgroups.Remove(cgName(labID, nodeID)); err != nil {
		r.opt.Log("qemurt: cgroup silinemedi: %v", err)
	}
}

// cgFallbackErr CgroupFD ile başlatmanın çekirdek/izin nedeniyle başarısız olduğunu
// (fd'siz yeniden denenebileceğini) söyler. EBADF: fd cgroup dizini değilse clone3 verir.
func cgFallbackErr(err error) bool {
	for _, e := range []syscall.Errno{syscall.ENOSYS, syscall.EINVAL, syscall.EPERM, syscall.EBUSY, syscall.EBADF} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

func warnKey(labID, nodeID string) string { return labID + "/" + nodeID }

func (r *Runtime) addWarning(labID, nodeID, msg string) {
	r.warnMu.Lock()
	defer r.warnMu.Unlock()
	if r.warnings == nil {
		r.warnings = map[string][]string{}
	}
	k := warnKey(labID, nodeID)
	r.warnings[k] = append(r.warnings[k], msg)
}

// TakeWarnings düğüm için biriken uyarıları (ör. CPU tavanı uygulanamadı) döner ve temizler.
func (r *Runtime) TakeWarnings(labID, nodeID string) []string {
	r.warnMu.Lock()
	defer r.warnMu.Unlock()
	k := warnKey(labID, nodeID)
	w := r.warnings[k]
	delete(r.warnings, k)
	return w
}
