// Package qemurt QEMU/KVM tabanlı VM runtime'ıdır. Her VM isimli bir ağ ad
// alanında (/run/netns/nl<8hex lab>v<4hex düğüm>) çalışır; NIC'ler ns içindeki
// kalıcı tap arayüzleridir (veri: t0,t1..; yönetim: tm). Lab arayüzleri
// BindInterface ile tap'lere netplumb.MirrorPair ile bağlanır. Root gerekir.
//
// Çalışma dizini: <VMsDir>/<labID>/<nodeID>/ (spec.json, disk, soketler, log).
// Seri konsol tek kalıcı bağlantıyla dağıtılır (serial.go); VNC unix sokettedir.
package qemurt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/model"
	"github.com/stewieko-lgtm/netlab/internal/netplumb"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
	"github.com/stewieko-lgtm/netlab/internal/runtime/internal/proc"
	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netns"
)

const nsDir = "/run/netns"

// Options Runtime ayarlarıdır.
type Options struct {
	VMsDir      string // çalışma dizinlerinin kökü (zorunlu)
	QemuBinary  string // varsayılan qemu-system-x86_64
	QemuImg     string // varsayılan qemu-img
	AllowTCG    bool   // KVM yoksa TCG'ye düşmeye izin ver
	Log         func(string, ...any)
	KVMPath     string        // varsayılan /dev/kvm
	StopTimeout time.Duration // system_powerdown sonrası bekleme; varsayılan 20 sn
	Cgroups     CgroupPlacer  // nil = cgroup yok (CPU tavanı uygulanmaz)
}

// Runtime QEMU runtime'ıdır.
type Runtime struct {
	opt Options
	mu  sync.Mutex
	vms map[string]*vm // netns adı -> durum

	warnMu   sync.Mutex
	warnings map[string][]string // "lab/düğüm" -> TakeWarnings kuyruğu (cgroup.go)

	// stopFn test için enjekte edilebilir; nil ise stopLocked kullanılır.
	stopFn func(ctx context.Context, v *vm, force bool) error
}

type vm struct {
	mu     sync.Mutex
	name   string
	spec   rt.NodeSpec
	paths  Paths
	cmd    *exec.Cmd
	exited chan struct{} // Start'ın başlattığı süreç bitince kapanır
	hub    *hub
	paused bool // qemu duraklatılmış (-S) başlatıldı, ResumeBoot henüz çağrılmadı (bellekte)
}

type stored struct {
	NS   string
	Spec rt.NodeSpec
}

var (
	_ rt.Runtime         = (*Runtime)(nil)
	_ rt.InterfaceBinder = (*Runtime)(nil)
	_ rt.ReadyWaiter     = (*Runtime)(nil)
	_ rt.VNCDialer       = (*Runtime)(nil)

	_ rt.ConfigMediaSetter = (*Runtime)(nil)

	nsNameRe = regexp.MustCompile(`^nl[0-9a-f]{8}v[0-9a-f]{4}$`)
	safeRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,62}$`)
)

// New Runtime döner.
func New(opts Options) *Runtime {
	if opts.QemuBinary == "" {
		opts.QemuBinary = "qemu-system-x86_64"
	}
	if opts.QemuImg == "" {
		opts.QemuImg = "qemu-img"
	}
	if opts.KVMPath == "" {
		opts.KVMPath = "/dev/kvm"
	}
	if opts.StopTimeout <= 0 {
		opts.StopTimeout = 20 * time.Second
	}
	if opts.Log == nil {
		opts.Log = func(string, ...any) {}
	}
	return &Runtime{opt: opts, vms: map[string]*vm{}}
}

func (r *Runtime) Name() string { return "qemu" }

func nsPath(name string) string { return nsDir + "/" + name }

func (r *Runtime) dirFor(labID, nodeID string) string {
	return filepath.Join(r.opt.VMsDir, labID, nodeID)
}

func (r *Runtime) pathsFor(labID, nodeID string, spec *rt.VMSpec) Paths {
	dir := r.dirFor(labID, nodeID)
	p := Paths{Node: nodeID, Dir: dir, Hash: nodeHash(labID, nodeID), SockDir: sockDirFor(dir)}
	if spec != nil && spec.Firmware == "uefi" {
		p.OVMFCode, _, _ = findOVMF() // yoksa Create/Start açık hata verir
	}
	if spec != nil && spec.ISO {
		p.Disk = filepath.Join(dir, "disk.qcow2")
		p.ISO = spec.ImagePath
	} else {
		p.Disk = filepath.Join(dir, "overlay.qcow2")
	}
	return p
}

func (r *Runtime) Create(ctx context.Context, spec rt.NodeSpec) (rt.Handle, error) {
	if err := rt.ValidateSpecVM(spec); err != nil {
		return rt.Handle{}, err
	}
	if spec.Kind != model.KindVM || spec.VM == nil {
		return rt.Handle{}, fmt.Errorf("%w: %s", rt.ErrUnsupportedKind, spec.Kind)
	}
	if r.opt.VMsDir == "" {
		return rt.Handle{}, errors.New("qemurt: VMsDir ayarlanmamış")
	}
	// Çağıranın VMSpec'iyle bellek paylaşılmaz (SetConfigMedia kendi kopyasını günceller).
	vmCopy := *spec.VM
	spec.VM = &vmCopy
	r.mu.Lock()
	defer r.mu.Unlock()
	dir := r.dirFor(spec.LabID, spec.NodeID)
	// spec.json yoksa dizin yalnızca kalıcı veri (overlay, VARS, disk.json) tutuyor olabilir.
	if fileExists(filepath.Join(dir, "spec.json")) {
		return rt.Handle{}, fmt.Errorf("qemurt: düğüm %s/%s zaten var", spec.LabID, spec.NodeID)
	}
	p := r.pathsFor(spec.LabID, spec.NodeID, spec.VM)
	reuse, err := checkDisk(p, spec.VM)
	if err != nil {
		return rt.Handle{}, fmt.Errorf("qemurt: %s/%s: %w", spec.LabID, spec.NodeID, err)
	}
	if !reuse {
		_ = os.RemoveAll(dir) // eski/yarım kalıcı veri
	}
	var name string
	for salt := 0; ; salt++ {
		name = nsName(spec.LabID, spec.NodeID, salt)
		if _, used := r.vms[name]; used {
			continue
		}
		if _, err := os.Stat(nsPath(name)); err == nil {
			continue
		}
		break
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return rt.Handle{}, err
	}
	fail := func(err error) (rt.Handle, error) {
		_ = netns.DeleteNamed(name)
		if reuse {
			_ = os.Remove(filepath.Join(dir, "spec.json")) // kalıcı veri korunur
		} else {
			_ = os.RemoveAll(dir)
		}
		return rt.Handle{}, err
	}
	if err := newNamedNS(name); err != nil {
		if !reuse {
			_ = os.RemoveAll(dir)
		}
		return rt.Handle{}, err
	}
	if spec.VM.Firmware == "uefi" && !fileExists(p.OVMFVars()) {
		_, vars, err := findOVMF()
		if err != nil {
			return fail(err)
		}
		if err := copyFile(vars, p.OVMFVars()); err != nil {
			return fail(fmt.Errorf("qemurt: OVMF VARS kopyalanamadı: %w", err))
		}
	}
	if !reuse {
		var args []string
		if spec.VM.ISO {
			args = []string{"create", "-f", "qcow2", p.Disk, strconv.Itoa(spec.VM.DiskGB) + "G"}
		} else {
			bf := "qcow2"
			if spec.VM.ImageFormat == "raw" {
				bf = "raw"
			}
			args = []string{"create", "-f", "qcow2", "-F", bf, "-b", spec.VM.ImagePath, p.Disk}
		}
		if out, err := exec.CommandContext(ctx, r.opt.QemuImg, args...).CombinedOutput(); err != nil {
			return fail(fmt.Errorf("qemurt: qemu-img: %w: %s", err, strings.TrimSpace(string(out))))
		}
		if err := writeDiskMeta(dir, newDiskMeta(spec)); err != nil {
			return fail(err)
		}
	}
	b, _ := json.MarshalIndent(stored{NS: name, Spec: spec}, "", " ")
	if err := os.WriteFile(filepath.Join(dir, "spec.json"), b, 0o644); err != nil {
		return fail(err)
	}
	r.vms[name] = &vm{name: name, spec: spec, paths: p}
	return rt.Handle{LabID: spec.LabID, NodeID: spec.NodeID, ID: name, Runtime: "qemu"}, nil
}

// SetConfigMedia oluşturulmuş (henüz çalışmayan) düğümün day-0 medyasını
// doğrulayıp bellekteki spec'e ve spec.json'a birlikte yazar (nil: medyayı kaldırır).
// Medya düğüm dizini altında olmalıdır. VM çalışıyorsa rt.ErrBusy döner.
func (r *Runtime) SetConfigMedia(ctx context.Context, h rt.Handle, m *rt.ConfigMedia) error {
	v, err := r.get(h)
	if err != nil {
		return err
	}
	var cp *rt.ConfigMedia
	if m != nil {
		if err := rt.ValidateConfigMedia(m); err != nil {
			return err
		}
		dir := filepath.Clean(r.dirFor(h.LabID, h.NodeID)) + string(filepath.Separator)
		if !strings.HasPrefix(filepath.Clean(m.Path), dir) {
			return fmt.Errorf("qemurt: day0 medyası düğüm dizini dışında: %q", m.Path)
		}
		c := *m
		cp = &c
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.running() != 0 {
		return rt.ErrBusy
	}
	old := v.spec.VM.ConfigMedia
	v.spec.VM.ConfigMedia = cp
	b, _ := json.MarshalIndent(stored{NS: v.name, Spec: v.spec}, "", " ")
	if err := os.WriteFile(filepath.Join(r.dirFor(h.LabID, h.NodeID), "spec.json"), b, 0o644); err != nil {
		v.spec.VM.ConfigMedia = old
		return err
	}
	return nil
}

// newNamedNS isimli netns oluşturur ve lo'yu up yapar (netnsrt deseni).
func newNamedNS(name string) error {
	var err error
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread()
		orig, e := netns.Get()
		if e != nil {
			err = e
			runtime.UnlockOSThread()
			return
		}
		defer orig.Close()
		h, e := netns.NewNamed(name)
		if e != nil {
			err = fmt.Errorf("qemurt: netns %s oluşturulamadı: %w", name, e)
		} else {
			h.Close()
		}
		if netns.Set(orig) == nil {
			runtime.UnlockOSThread()
		}
	}()
	<-done
	if err != nil {
		return err
	}
	return inNS(name, func(h *netlink.Handle) error {
		lo, err := h.LinkByName("lo")
		if err != nil {
			return err
		}
		return h.LinkSetUp(lo)
	})
}

func inNS(name string, f func(*netlink.Handle) error) error {
	ns, err := netns.GetFromName(name)
	if err != nil {
		return err
	}
	defer ns.Close()
	h, err := netlink.NewHandleAt(ns)
	if err != nil {
		return err
	}
	defer h.Close()
	return f(h)
}

// get handle'a ait durumu döner; bellekte yoksa (süreç yeniden başladı) diskten yükler.
func (r *Runtime) get(h rt.Handle) (*vm, error) {
	if !nsNameRe.MatchString(h.ID) {
		return nil, fmt.Errorf("qemurt: geçersiz ID %q", h.ID)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if v, ok := r.vms[h.ID]; ok {
		return v, nil
	}
	if !safeRe.MatchString(h.LabID) || !safeRe.MatchString(h.NodeID) {
		return nil, rt.ErrNotFound
	}
	b, err := os.ReadFile(filepath.Join(r.dirFor(h.LabID, h.NodeID), "spec.json"))
	if err != nil {
		return nil, rt.ErrNotFound
	}
	var s stored
	if json.Unmarshal(b, &s) != nil || s.NS != h.ID || s.Spec.VM == nil {
		return nil, rt.ErrNotFound
	}
	v := &vm{name: s.NS, spec: s.Spec, paths: r.pathsFor(s.Spec.LabID, s.Spec.NodeID, s.Spec.VM)}
	r.vms[h.ID] = v
	return v, nil
}

// accel hızlandırıcıyı seçer.
func (r *Runtime) accel(spec *rt.VMSpec) (string, error) {
	if f, err := os.OpenFile(r.opt.KVMPath, os.O_RDWR, 0); err == nil {
		f.Close()
		return "kvm", nil
	}
	if !r.opt.AllowTCG {
		return "", errors.New("qemurt: KVM yok")
	}
	r.opt.Log("qemurt: KVM yok, TCG (yazılım emülasyonu) kullanılıyor; VM çok yavaş olacak")
	if spec.RequiresKVM {
		r.opt.Log("qemurt: UYARI: bu VM KVM gerektiriyor (%s); TCG ile büyük olasılıkla açılmayacak", spec.Template)
	}
	return "tcg", nil
}

func (r *Runtime) ensureTaps(v *vm) error {
	spec := v.spec.VM
	var names []string
	if spec.MgmtNIC {
		names = append(names, mgmtTap)
	}
	for i := range spec.IfNames {
		names = append(names, tapName(i))
	}
	if len(names) == 0 {
		return nil
	}
	// TUNSETIFF çağıran iş parçacığının netns'inde çalışır; bu yüzden iş
	// parçacığı hedef ns'e geçirilir. Geri alınamazsa iş parçacığı kilitli kalır.
	var err error
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread()
		orig, e := netns.Get()
		if e != nil {
			err = e
			runtime.UnlockOSThread()
			return
		}
		defer orig.Close()
		target, e := netns.GetFromName(v.name)
		if e != nil {
			err = e
			runtime.UnlockOSThread()
			return
		}
		defer target.Close()
		if e := netns.Set(target); e != nil {
			err = e
			runtime.UnlockOSThread()
			return
		}
		err = func() error {
			h, e := netlink.NewHandle()
			if e != nil {
				return e
			}
			defer h.Close()
			for _, n := range names {
				l, e := h.LinkByName(n)
				if e != nil {
					la := netlink.NewLinkAttrs()
					la.Name = n
					tap := &netlink.Tuntap{LinkAttrs: la, Mode: netlink.TUNTAP_MODE_TAP,
						Flags: netlink.TUNTAP_NO_PI | netlink.TUNTAP_VNET_HDR}
					if e := h.LinkAdd(tap); e != nil {
						return fmt.Errorf("qemurt: tap %s oluşturulamadı: %w", n, e)
					}
					l = tap
				}
				if e := h.LinkSetUp(l); e != nil {
					return fmt.Errorf("qemurt: tap %s up yapılamadı: %w", n, e)
				}
			}
			return nil
		}()
		if netns.Set(orig) == nil {
			runtime.UnlockOSThread()
		}
	}()
	<-done
	return err
}

// ownedPid pidfile'daki süreci döner; yaşıyor ve bu VM'e aitse (cmdline'da
// çalışma dizini geçiyorsa) pid, değilse 0.
func ownedPid(p Paths) int {
	b, err := os.ReadFile(p.PidFile())
	if err != nil {
		return 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 1 {
		return 0
	}
	cl, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	if err != nil || !cmdlineHasPath(cl, p.PidFile()) {
		return 0
	}
	if st, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat"); err == nil {
		if i := strings.LastIndexByte(string(st), ')'); i >= 0 && i+2 < len(st) && st[i+2] == 'Z' {
			return 0
		}
	}
	return pid
}

// cmdlineHasPath NUL ayrılmış cmdline argümanlarından birinin path'i tam
// olarak içerip içermediğine bakar (ör. "-pidfile" değeri ya da nsenter yolu).
func cmdlineHasPath(cl []byte, path string) bool {
	for _, a := range strings.Split(string(cl), "\x00") {
		if a == path {
			return true
		}
	}
	return false
}

// running VM sürecinin pid'ini döner (0: çalışmıyor). v.mu tutulmalı.
func (v *vm) running() int {
	if v.cmd != nil && v.cmd.Process != nil {
		select {
		case <-v.exited:
		default:
			return v.cmd.Process.Pid
		}
	}
	return ownedPid(v.paths)
}

func (r *Runtime) Start(ctx context.Context, h rt.Handle) error {
	v, err := r.get(h)
	if err != nil {
		return err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if _, err := os.Stat(nsPath(v.name)); err != nil {
		return rt.ErrNotFound
	}
	if v.running() != 0 {
		r.ensureHub(v)
		return nil
	}
	accel, err := r.accel(v.spec.VM)
	if err != nil {
		return err
	}
	if err := r.ensureTaps(v); err != nil {
		return err
	}
	p := v.paths
	if err := ensureSockDir(p); err != nil {
		return err
	}
	for _, f := range []string{p.SerialSock(), p.MonSock(), p.VNCSock(), p.PidFile()} {
		_ = os.Remove(f)
	}
	logf, err := os.OpenFile(p.LogFile(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer logf.Close()
	if v.spec.VM.Firmware == "uefi" && p.OVMFCode == "" {
		code, _, err := findOVMF()
		if err != nil {
			return err
		}
		p.OVMFCode, v.paths.OVMFCode = code, code
	}
	nsenter, err := exec.LookPath("nsenter")
	if err != nil {
		return fmt.Errorf("qemurt: nsenter bulunamadı: %w", err)
	}
	args := append([]string{"--net=" + nsPath(v.name), "--", r.opt.QemuBinary}, BuildArgs(v.spec.VM, p, accel)...)
	// newCmd her çağrıda yeni bir komut kurar (cgroup fd ile başlatma başarısız olursa
	// fd'siz yeniden denemek için).
	newCmd := func() *exec.Cmd {
		c := exec.Command(nsenter, args...)
		c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		c.Stdout, c.Stderr = logf, logf
		return c
	}
	cgf := r.cgBefore(v)
	cmd := newCmd()
	if cgf != nil {
		cmd.SysProcAttr.UseCgroupFD = true
		cmd.SysProcAttr.CgroupFD = int(cgf.Fd())
	}
	err = cmd.Start()
	if cgf != nil {
		_ = cgf.Close()
		if err != nil && cgFallbackErr(err) {
			// Çekirdek CgroupFD'yi desteklemiyor/izin vermiyor: fd'siz başlat, pid'i taşı.
			r.opt.Log("qemurt: %s CgroupFD ile başlatılamadı (%v); pid taşıma ile yeniden deneniyor", v.name, err)
			cmd = newCmd()
			if err = cmd.Start(); err == nil {
				r.cgAfter(v, cmd.Process.Pid)
			}
		}
	}
	if err != nil {
		return fmt.Errorf("qemurt: qemu başlatılamadı: %w", err)
	}
	v.paused = v.spec.VM.StartPaused
	exited := make(chan struct{})
	v.cmd, v.exited = cmd, exited
	go func() {
		err := cmd.Wait()
		r.opt.Log("qemurt: %s çıktı: %v", v.name, err)
		close(exited)
	}()
	// Eski (ölü olabilecek) hub kapatılıp yeni qemu için yenisi açılır.
	if v.hub != nil {
		v.hub.close()
		v.hub = nil
	}
	r.ensureHub(v)
	return nil
}

// ensureHub seri dağıtıcıyı (yoksa) oluşturur. v.mu tutulmalı.
func (r *Runtime) ensureHub(v *vm) {
	if v.hub == nil || v.hub.isClosed() {
		v.hub = newHub(v.paths.SerialSock(), r.opt.Log)
	}
}

func (r *Runtime) Stop(ctx context.Context, h rt.Handle) error {
	v, err := r.get(h)
	if err != nil {
		if errors.Is(err, rt.ErrNotFound) {
			return nil
		}
		return err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	return r.stopLocked(ctx, v, false)
}

func (r *Runtime) stopLocked(ctx context.Context, v *vm, force bool) error {
	pid := v.running()
	if pid != 0 {
		// Duraklatılmış (-S) qemu system_powerdown'a yanıt vermez; doğrudan öldürülür.
		if !force && !v.paused {
			if c, err := net.DialTimeout("unix", v.paths.MonSock(), 2*time.Second); err == nil {
				_ = c.SetWriteDeadline(time.Now().Add(2 * time.Second))
				_, _ = c.Write([]byte("system_powerdown\n"))
				defer c.Close()
				if v.waitDead(ctx, r.opt.StopTimeout) {
					pid = 0
				}
			}
		}
		if pid != 0 && v.running() != 0 {
			if err := proc.KillTree(pid); err != nil {
				return err
			}
			if !v.waitDead(ctx, 10*time.Second) {
				return fmt.Errorf("qemurt: süreç %d sonlanmadı", pid)
			}
		}
	}
	if v.hub != nil {
		v.hub.close()
		v.hub = nil
	}
	return nil
}

// waitDead süreç bitene, süre dolana ya da ctx bitene dek bekler.
func (v *vm) waitDead(ctx context.Context, d time.Duration) bool {
	deadline := time.After(d)
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		if v.cmd != nil && v.exited != nil {
			select {
			case <-v.exited:
				return true
			default:
			}
		} else if ownedPid(v.paths) == 0 {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-deadline:
			return false
		case <-tick.C:
		}
	}
}

func (r *Runtime) Remove(ctx context.Context, h rt.Handle) error {
	if !nsNameRe.MatchString(h.ID) {
		return fmt.Errorf("qemurt: geçersiz ID %q", h.ID)
	}
	v, err := r.get(h)
	if err != nil && !errors.Is(err, rt.ErrNotFound) {
		return err
	}
	var rerr error
	if v != nil {
		v.mu.Lock()
		stop := r.stopLocked
		if r.stopFn != nil {
			stop = r.stopFn
		}
		rerr = stop(ctx, v, true)
		v.mu.Unlock()
		if rerr != nil {
			// Süreç sonlanmadı: netns ve dizini silme, durumu koru.
			return fmt.Errorf("qemurt: süreç durdurulamadı, kaynaklar korunuyor: %w", rerr)
		}
	}
	r.cgRemove(h.LabID, h.NodeID)
	if err := netns.DeleteNamed(h.ID); err != nil && !errors.Is(err, os.ErrNotExist) {
		rerr = errors.Join(rerr, fmt.Errorf("qemurt: %s silinemedi: %w", h.ID, err))
	}
	if v != nil {
		if err := os.RemoveAll(v.paths.Dir); err != nil {
			rerr = errors.Join(rerr, err)
		}
		removeSockDir(v.paths.Dir)
		_ = os.Remove(filepath.Dir(v.paths.Dir)) // boş lab dizini
		r.mu.Lock()
		delete(r.vms, h.ID)
		r.mu.Unlock()
	}
	return rerr
}

func (r *Runtime) NetnsPath(ctx context.Context, h rt.Handle) (string, error) {
	if !nsNameRe.MatchString(h.ID) {
		return "", fmt.Errorf("qemurt: geçersiz ID %q", h.ID)
	}
	if _, err := os.Stat(nsPath(h.ID)); err != nil {
		return "", rt.ErrNotFound
	}
	return nsPath(h.ID), nil
}

func (r *Runtime) Exec(ctx context.Context, h rt.Handle, cmd []string) ([]byte, []byte, int, error) {
	return nil, nil, -1, rt.ErrUnsupported
}

func (r *Runtime) AttachPTY(ctx context.Context, h rt.Handle, cmd []string) (rt.PTY, error) {
	hb, err := r.hubFor(h)
	if err != nil {
		return nil, err
	}
	return newSerialPTY(hb)
}

func (r *Runtime) hubFor(h rt.Handle) (*hub, error) {
	v, err := r.get(h)
	if err != nil {
		return nil, err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.running() == 0 {
		return nil, errors.New("qemurt: VM çalışmıyor")
	}
	r.ensureHub(v)
	return v.hub, nil
}

func (r *Runtime) WaitReady(ctx context.Context, h rt.Handle) error {
	v, err := r.get(h)
	if err != nil {
		return err
	}
	if v.spec.VM.ReadyRegex == "" {
		return nil
	}
	re, err := regexp.Compile(v.spec.VM.ReadyRegex)
	if err != nil {
		return fmt.Errorf("qemurt: ready_regex geçersiz: %w", err)
	}
	hb, err := r.hubFor(h)
	if err != nil {
		return err
	}
	back, s, err := hb.subscribe()
	if err != nil {
		return err
	}
	defer hb.unsubscribe(s)
	acc := back
	for {
		if re.Match(acc) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case d, ok := <-s.ch:
			if !ok {
				return errors.New("qemurt: seri konsol kapandı")
			}
			acc = append(acc, d...)
			if len(acc) > ringSize {
				acc = acc[len(acc)-ringSize:]
			}
		}
	}
}

func (r *Runtime) DialVNC(ctx context.Context, h rt.Handle) (net.Conn, error) {
	v, err := r.get(h)
	if err != nil {
		return nil, err
	}
	if !v.spec.VM.VNC {
		return nil, rt.ErrUnsupported
	}
	var d net.Dialer
	return d.DialContext(ctx, "unix", v.paths.VNCSock())
}

func (r *Runtime) BindInterface(ctx context.Context, h rt.Handle, ifName string) error {
	v, err := r.get(h)
	if err != nil {
		return err
	}
	var tap string
	if ifName == rt.MgmtIfName {
		if !v.spec.VM.MgmtNIC {
			return fmt.Errorf("qemurt: %s/%s yönetim NIC'i yok", h.LabID, h.NodeID)
		}
		tap = mgmtTap
	} else {
		idx := -1
		for i, n := range v.spec.VM.IfNames {
			if n == ifName {
				idx = i
			}
		}
		if idx < 0 {
			return fmt.Errorf("qemurt: bilinmeyen arayüz %q", ifName)
		}
		tap = tapName(idx)
	}
	path, err := r.NetnsPath(ctx, h)
	if err != nil {
		return err
	}
	if err := inNS(h.ID, func(nh *netlink.Handle) error {
		_, e := nh.LinkByName(ifName)
		return e
	}); err != nil {
		return fmt.Errorf("qemurt: arayüz %s netns'te yok: %w", ifName, err)
	}
	v.mu.Lock()
	err = r.ensureTaps(v)
	v.mu.Unlock()
	if err != nil {
		return err
	}
	return netplumb.MirrorPair(path, ifName, tap)
}

func (r *Runtime) List(ctx context.Context, labID string) ([]rt.Handle, error) {
	all, err := r.ListAll(ctx)
	if err != nil {
		return nil, err
	}
	pre := netplumb.NewNamer(labID).Prefix() + "v"
	var out []rt.Handle
	for _, h := range all {
		if h.LabID == labID || (h.LabID == "" && strings.HasPrefix(h.ID, pre)) {
			out = append(out, h)
		}
	}
	return out, nil
}

func (r *Runtime) ListAll(ctx context.Context) ([]rt.Handle, error) {
	seen := map[string]rt.Handle{}
	labs, _ := os.ReadDir(r.opt.VMsDir)
	for _, l := range labs {
		nodes, _ := os.ReadDir(filepath.Join(r.opt.VMsDir, l.Name()))
		for _, n := range nodes {
			b, err := os.ReadFile(filepath.Join(r.opt.VMsDir, l.Name(), n.Name(), "spec.json"))
			if err != nil {
				continue
			}
			var s stored
			if json.Unmarshal(b, &s) != nil || !nsNameRe.MatchString(s.NS) {
				continue
			}
			seen[s.NS] = rt.Handle{LabID: s.Spec.LabID, NodeID: s.Spec.NodeID, ID: s.NS, Runtime: "qemu"}
		}
	}
	ents, err := os.ReadDir(nsDir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	for _, e := range ents {
		if nsNameRe.MatchString(e.Name()) {
			if _, ok := seen[e.Name()]; !ok {
				seen[e.Name()] = rt.Handle{ID: e.Name(), Runtime: "qemu"}
			}
		}
	}
	out := make([]rt.Handle, 0, len(seen))
	for _, h := range seen {
		out = append(out, h)
	}
	return out, nil
}
