// Package cgroups VM süreçleri için cgroup v2 CPU tavanı yönetir. Yalnızca
// netlab bir systemd servisi olarak (Delegate=yes) çalışıyorsa etkindir;
// aksi halde Available() false döner ve tüm işlemler hata verir.
package cgroups

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Varsayılan kök dizinler.
const (
	DefaultCgroupRoot     = "/sys/fs/cgroup"
	DefaultProcSelfCgroup = "/proc/self/cgroup"
)

// ErrUnavailable cgroup yönetimi kullanılamıyorken döner.
var ErrUnavailable = errors.New("cgroups: kullanılamıyor")

// Options Setup ayarlarıdır; boş alanlar varsayılanı alır (testte sahte cgroupfs verilir).
type Options struct {
	CgroupRoot     string // varsayılan /sys/fs/cgroup
	ProcSelfCgroup string // varsayılan /proc/self/cgroup
}

var nameRe = regexp.MustCompile(`^vm-[0-9a-f]{12}$`)

// Manager netlab'ın devredilmiş cgroup alt ağacını yönetir. nil Manager güvenlidir
// ve kullanılamaz sayılır.
type Manager struct {
	reason    string // kullanılamıyorsa nedeni
	available bool
	self      string   // netlab'ın devredilmiş cgroup dizini
	warnings  []string // etkinken oluşan uyarılar (ör. memory denetleyicisi yok)
}

// Setup cgroup v2 desteğini yoklar ve (koşullar uygunsa) hazırlar. Alt süreç
// başlamadan önce çağrılmalıdır. Kullanılamama hata değildir: Available false olur.
func Setup(opts Options) (*Manager, error) {
	if opts.CgroupRoot == "" {
		opts.CgroupRoot = DefaultCgroupRoot
	}
	if opts.ProcSelfCgroup == "" {
		opts.ProcSelfCgroup = DefaultProcSelfCgroup
	}
	no := func(format string, a ...any) (*Manager, error) {
		return &Manager{reason: fmt.Sprintf(format, a...)}, nil
	}
	if _, err := os.Stat(filepath.Join(opts.CgroupRoot, "cgroup.controllers")); err != nil {
		return no("cgroup v2 yok")
	}
	data, err := os.ReadFile(opts.ProcSelfCgroup)
	if err != nil {
		return no("cgroup v2 yok: %v", err)
	}
	path := ""
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "0::") {
			path = strings.TrimPrefix(line, "0::")
			break
		}
	}
	if path == "" || !strings.HasSuffix(path, ".service") {
		return no("systemd servisi olarak çalışmıyor (Delegate gerekli)")
	}
	self := filepath.Join(opts.CgroupRoot, filepath.Clean("/"+path))
	stc := filepath.Join(self, "cgroup.subtree_control")
	f, err := os.OpenFile(stc, os.O_WRONLY, 0)
	if err != nil {
		return no("Delegate=yes yok (%v)", err)
	}
	_ = f.Close()

	m := &Manager{self: self}
	// Süreçler "no internal process" kuralı nedeniyle önce main alt grubuna taşınır.
	main := filepath.Join(self, "main")
	if err := os.Mkdir(main, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
		return no("main grubu oluşturulamadı: %v", err)
	}
	if procs, err := os.ReadFile(filepath.Join(self, "cgroup.procs")); err == nil {
		sc := bufio.NewScanner(strings.NewReader(string(procs)))
		for sc.Scan() {
			pid := strings.TrimSpace(sc.Text())
			if pid == "" {
				continue
			}
			if err := writeFile(filepath.Join(main, "cgroup.procs"), pid); err != nil &&
				!errors.Is(err, syscall.ESRCH) {
				return no("süreçler main grubuna taşınamadı: %v", err)
			}
		}
	}
	if err := writeFile(stc, "+cpu"); err != nil {
		return no("cpu denetleyicisi etkinleştirilemedi: %v", err)
	}
	if err := writeFile(stc, "+memory"); err != nil {
		m.warnings = append(m.warnings, fmt.Sprintf("memory denetleyicisi etkinleştirilemedi: %v", err))
		m.reason = "memory denetleyicisi etkin değil: " + err.Error()
	}
	m.available = true
	return m, nil
}

// writeFile tek bir write ile s'yi yazar (cgroupfs her yazımı ayrı komut sayar).
func writeFile(path, s string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(s); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// Available cgroup CPU tavanının kullanılabilir olup olmadığını döner.
func (m *Manager) Available() bool { return m != nil && m.available }

// Reason kullanılamama nedenini döner (kullanılabilirse genellikle boş; memory
// denetleyicisi etkinleştirilemediyse bir not içerir).
func (m *Manager) Reason() string {
	if m == nil {
		return "cgroup yöneticisi yok"
	}
	return m.reason
}

// Warnings Setup sırasında oluşan, ölümcül olmayan uyarıları döner.
func (m *Manager) Warnings() []string {
	if m == nil {
		return nil
	}
	return append([]string(nil), m.warnings...)
}

func (m *Manager) dir(name string) (string, error) {
	if !m.Available() {
		return "", ErrUnavailable
	}
	if !nameRe.MatchString(name) {
		return "", fmt.Errorf("cgroups: geçersiz grup adı %q", name)
	}
	return filepath.Join(m.self, name), nil
}

// Create name adlı grubu oluşturur, cpu.max'i cpuPct'ye göre ayarlar (0 = sınırsız,
// 100 = 1 çekirdek) ve grubun dizin dosyasını (UseCgroupFD için) açık döner.
func (m *Manager) Create(name string, cpuPct int) (*os.File, error) {
	dir, err := m.dir(name)
	if err != nil {
		return nil, err
	}
	if err := os.Mkdir(dir, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	max := "max 100000"
	if cpuPct > 0 {
		max = fmt.Sprintf("%d 100000", cpuPct*1000)
	}
	if err := writeFile(filepath.Join(dir, "cpu.max"), max); err != nil {
		return nil, err
	}
	return os.OpenFile(dir, os.O_RDONLY|syscall.O_DIRECTORY, 0)
}

// AddProc pid'i name grubuna taşır.
func (m *Manager) AddProc(name string, pid int) error {
	dir, err := m.dir(name)
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(dir, "cgroup.procs"), strconv.Itoa(pid))
}

// Remove name grubunu siler (boş olması gerekir; EBUSY'de kısa süre yeniden dener).
func (m *Manager) Remove(name string) error {
	dir, err := m.dir(name)
	if err != nil {
		return err
	}
	for i := 0; ; i++ {
		err = syscall.Rmdir(dir)
		if err == nil || errors.Is(err, syscall.ENOENT) {
			return nil
		}
		if !errors.Is(err, syscall.EBUSY) || i >= 9 {
			return err
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Sweep açılışta kalmış boş vm-* gruplarını süpürür.
func (m *Manager) Sweep() error {
	if !m.Available() {
		return ErrUnavailable
	}
	ents, err := os.ReadDir(m.self)
	if err != nil {
		return err
	}
	for _, e := range ents {
		if e.IsDir() && nameRe.MatchString(e.Name()) {
			_ = syscall.Rmdir(filepath.Join(m.self, e.Name())) // boş değilse EBUSY: yut
		}
	}
	return nil
}
