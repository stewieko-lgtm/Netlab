package qemurt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"syscall"
	"time"

	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
	"github.com/vishvananda/netns"
)

// Kalıcı veri: düğüm dizinindeki overlay.qcow2 (ya da ISO kurulumunda
// disk.qcow2), OVMF_VARS.fd ve disk.json. Release bunları korur; Remove,
// ResetNode ve PurgeLab siler.

// ErrDiskImageMismatch kalıcı diskin başka bir imajdan oluşturulduğunu bildirir.
var ErrDiskImageMismatch = errors.New("disk farklı bir imajdan oluşturulmuş; 'Diski sıfırla' ile sıfırlayın")

const diskMetaFile = "disk.json"

// diskMeta kalıcı diskin kimliğidir (disk.json).
type diskMeta struct {
	Backing    string    `json:"backing"` // ISO kurulumunda kurulum ISO'su
	ImageSize  int64     `json:"imageSize"`
	ImageMTime int64     `json:"imageMtime"` // UnixNano
	ISO        bool      `json:"iso"`
	Template   string    `json:"template"`
	DiskGB     int       `json:"diskGB,omitempty"`
	Created    time.Time `json:"created"`
}

func newDiskMeta(spec rt.NodeSpec) diskMeta {
	m := diskMeta{Backing: spec.VM.ImagePath, ISO: spec.VM.ISO, Template: spec.VM.Template,
		DiskGB: spec.VM.DiskGB, Created: time.Now().UTC()}
	if st, err := os.Stat(spec.VM.ImagePath); err == nil {
		m.ImageSize, m.ImageMTime = st.Size(), st.ModTime().UnixNano()
	}
	return m
}

func writeDiskMeta(dir string, m diskMeta) error {
	b, err := json.MarshalIndent(m, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, diskMetaFile), b, 0o644)
}

func readDiskMeta(dir string) (diskMeta, bool) {
	var m diskMeta
	b, err := os.ReadFile(filepath.Join(dir, diskMetaFile))
	if err != nil || json.Unmarshal(b, &m) != nil {
		return m, false
	}
	return m, true
}

// checkDisk mevcut kalıcı diskin yeniden kullanılıp kullanılamayacağına bakar.
// reuse=false: yeni disk oluşturulmalı. İmaj değişmişse ErrDiskImageMismatch döner.
func checkDisk(p Paths, spec *rt.VMSpec) (reuse bool, err error) {
	m, ok := readDiskMeta(p.Dir)
	if !ok || !fileExists(p.Disk) {
		return false, nil
	}
	if m.ISO != spec.ISO {
		return false, ErrDiskImageMismatch
	}
	if spec.ISO {
		return true, nil // boş disk; kurulum ISO'su değişse de disk geçerli
	}
	st, err := os.Stat(spec.ImagePath)
	if err != nil {
		return false, fmt.Errorf("imaj okunamadı: %w", err)
	}
	if m.Backing != spec.ImagePath || m.ImageSize != st.Size() || m.ImageMTime != st.ModTime().UnixNano() {
		return false, ErrDiskImageMismatch
	}
	return true, nil
}

// Release VM'i durdurur, netns'i siler ve çalışma dosyalarını (spec.json,
// soketler, pid, log) temizler; overlay, OVMF VARS ve disk.json korunur.
func (r *Runtime) Release(ctx context.Context, h rt.Handle) error {
	if !nsNameRe.MatchString(h.ID) {
		return fmt.Errorf("qemurt: geçersiz ID %q", h.ID)
	}
	v, err := r.get(h)
	if err != nil && !errors.Is(err, rt.ErrNotFound) {
		return err
	}
	if v != nil {
		v.mu.Lock()
		stop := r.stopLocked
		if r.stopFn != nil {
			stop = r.stopFn
		}
		// Önce nazik kapatma (disk tutarlılığı); zaman aşımında öldürülür.
		serr := stop(ctx, v, false)
		v.mu.Unlock()
		if serr != nil {
			return fmt.Errorf("qemurt: süreç durdurulamadı, kaynaklar korunuyor: %w", serr)
		}
	}
	var rerr error
	r.cgRemove(h.LabID, h.NodeID)
	if err := netns.DeleteNamed(h.ID); err != nil && !errors.Is(err, os.ErrNotExist) {
		rerr = fmt.Errorf("qemurt: %s silinemedi: %w", h.ID, err)
	}
	if v != nil {
		p := v.paths
		for _, f := range []string{p.SerialSock(), p.MonSock(), p.VNCSock(), p.PidFile(), p.LogFile(),
			filepath.Join(p.Dir, "spec.json")} {
			if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
				rerr = errors.Join(rerr, err)
			}
		}
		removeSockDir(p.Dir)
		r.mu.Lock()
		delete(r.vms, h.ID)
		r.mu.Unlock()
	}
	return rerr
}

// nodeDeployed düğüm dizininde spec.json varsa (Create edilmiş, Release/Remove edilmemiş) true.
func (r *Runtime) nodeDeployed(labID, nodeID string) bool {
	return fileExists(filepath.Join(r.dirFor(labID, nodeID), "spec.json"))
}

// ResetNode düğümün kalıcı verisini (disk, VARS) siler. Düğüm kurulu (Create
// edilmiş, Release edilmemiş) ise rt.ErrBusy döner.
func (r *Runtime) ResetNode(ctx context.Context, labID, nodeID string) error {
	if !safeRe.MatchString(labID) || !safeRe.MatchString(nodeID) || r.opt.VMsDir == "" {
		return fmt.Errorf("qemurt: geçersiz lab/düğüm %q/%q", labID, nodeID)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.nodeDeployed(labID, nodeID) {
		return rt.ErrBusy
	}
	if err := os.RemoveAll(r.dirFor(labID, nodeID)); err != nil {
		return err
	}
	removeSockDir(r.dirFor(labID, nodeID))
	_ = os.Remove(filepath.Join(r.opt.VMsDir, labID)) // boşsa
	return nil
}

// PurgeLab lab'ın tüm VM dizinlerini siler; kurulu düğüm varsa rt.ErrBusy döner.
func (r *Runtime) PurgeLab(ctx context.Context, labID string) error {
	if !safeRe.MatchString(labID) || r.opt.VMsDir == "" {
		return fmt.Errorf("qemurt: geçersiz lab %q", labID)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	ldir := filepath.Join(r.opt.VMsDir, labID)
	ents, err := os.ReadDir(ldir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range ents {
		if r.nodeDeployed(labID, e.Name()) {
			return rt.ErrBusy
		}
	}
	for _, e := range ents {
		removeSockDir(filepath.Join(ldir, e.Name()))
	}
	return os.RemoveAll(ldir)
}

// PersistedLabs kalıcı verisi (VM dizini) olan lab kimliklerini döner.
func (r *Runtime) PersistedLabs(ctx context.Context) ([]string, error) {
	ents, err := os.ReadDir(r.opt.VMsDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range ents {
		if e.IsDir() && safeRe.MatchString(e.Name()) {
			out = append(out, e.Name())
		}
	}
	return out, nil
}

// Persisted lab'ın kalıcı diski olan düğümlerini döner.
func (r *Runtime) Persisted(ctx context.Context, labID string) ([]rt.PersistInfo, error) {
	if !safeRe.MatchString(labID) || r.opt.VMsDir == "" {
		return nil, nil
	}
	ents, err := os.ReadDir(filepath.Join(r.opt.VMsDir, labID))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []rt.PersistInfo
	for _, e := range ents {
		if !e.IsDir() || !safeRe.MatchString(e.Name()) {
			continue
		}
		dir := r.dirFor(labID, e.Name())
		m, ok := readDiskMeta(dir)
		if !ok {
			continue
		}
		disk := filepath.Join(dir, "overlay.qcow2")
		if m.ISO {
			disk = filepath.Join(dir, "disk.qcow2")
		}
		info := rt.PersistInfo{NodeID: e.Name(), Runtime: "qemu", UpdatedAt: m.Created}
		for _, f := range []string{disk, filepath.Join(dir, "OVMF_VARS.fd"), filepath.Join(dir, diskMetaFile)} {
			st, err := os.Stat(f)
			if err != nil {
				continue
			}
			if f != filepath.Join(dir, diskMetaFile) {
				info.SizeBytes += allocBytes(st)
			}
			if st.ModTime().After(info.UpdatedAt) {
				info.UpdatedAt = st.ModTime()
			}
		}
		info.Snapshots = r.snapshotCount(ctx, disk)
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].NodeID < out[j].NodeID })
	return out, nil
}

// allocBytes dosyanın diskte ayrılan gerçek boyutudur (Blocks*512).
func allocBytes(st os.FileInfo) int64 {
	if s, ok := st.Sys().(*syscall.Stat_t); ok {
		return s.Blocks * 512
	}
	return st.Size()
}

// snapshotCount qemu-img info ile iç snapshot sayısını döner (hata → 0).
func (r *Runtime) snapshotCount(ctx context.Context, disk string) int {
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	// -U: VM çalışırken (disk kilitli) de okunabilsin.
	out, err := exec.CommandContext(cctx, r.opt.QemuImg, "info", "-U", "--output=json", disk).Output()
	if err != nil {
		return 0
	}
	var info struct {
		Snapshots []json.RawMessage `json:"snapshots"`
	}
	if json.Unmarshal(out, &info) != nil {
		return 0
	}
	return len(info.Snapshots)
}

// DisksUsingImage verilen imaj dosyasını backing olarak kullanan kalıcı
// diskleri ("lab/düğüm") döner (imaj silinmeden önce kontrol için).
func (r *Runtime) DisksUsingImage(imagePath string) []string {
	var out []string
	labs, _ := os.ReadDir(r.opt.VMsDir)
	for _, l := range labs {
		nodes, _ := os.ReadDir(filepath.Join(r.opt.VMsDir, l.Name()))
		for _, n := range nodes {
			if m, ok := readDiskMeta(filepath.Join(r.opt.VMsDir, l.Name(), n.Name())); ok && !m.ISO && m.Backing == imagePath {
				out = append(out, l.Name()+"/"+n.Name())
			}
		}
	}
	sort.Strings(out)
	return out
}
