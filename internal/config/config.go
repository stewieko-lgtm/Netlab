// Package config NetLab sunucusunun yapılandırma dosyasını okur ve yazar.
package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// DefaultPath varsayılan yapılandırma dosyasının yoludur.
const DefaultPath = "/etc/netlab/config.json"

// Runtime değerleri.
const (
	RuntimeDocker = "docker"
	RuntimeNetns  = "netns"
)

// Config yapılandırma dosyasının içeriğidir.
type Config struct {
	// Listen dinlenecek adres (varsayılan 0.0.0.0:8080).
	Listen string `json:"listen"`
	// DataDir veri dizini (varsayılan /var/lib/netlab); topolojiler <DataDir>/labs altındadır.
	DataDir string `json:"dataDir"`
	// Runtime "docker" | "netns" (varsayılan docker).
	Runtime string `json:"runtime"`
	// Uplink internet çıkış arayüzü; boşsa otomatik bulunur.
	Uplink string `json:"uplink"`
	// PasswordHash bcrypt karmasıdır.
	PasswordHash string `json:"passwordHash"`
	// SessionSecret oturum çerezlerini imzalayan gizli anahtardır (hex).
	SessionSecret string `json:"sessionSecret"`
	// VM QEMU tabanlı sanal makine cihazlarının ayarları (alan yoksa varsayılanlar).
	VM VMConfig `json:"vm,omitempty"`
}

// VM varsayılanları.
const (
	DefaultQemuBinary  = "qemu-system-x86_64"
	DefaultQemuImg     = "qemu-img"
	DefaultMgmtPool    = "172.30.0.0/16"
	DefaultWebPorts    = "40000-40099"
	DefaultWebBind     = "0.0.0.0"
	DefaultMaxUploadGB = 64
	// internetBridgeNet İnternet bulutunun köprü ağıdır (internal/lab.DefaultInternetSubnet).
	internetBridgeNet = "10.255.0.0/24"
)

// VMConfig QEMU/VM desteğinin ayarlarıdır.
type VMConfig struct {
	// QemuBinary varsayılan "qemu-system-x86_64".
	QemuBinary string `json:"qemuBinary,omitempty"`
	// QemuImg varsayılan "qemu-img".
	QemuImg string `json:"qemuImg,omitempty"`
	// AllowTCG nil => true (KVM yoksa yavaş emülasyona izin ver).
	AllowTCG *bool `json:"allowTcg,omitempty"`
	// MgmtPool yönetim ağı havuzu; lab başına bir /24 ayrılır (varsayılan 172.30.0.0/16).
	MgmtPool string `json:"mgmtPool,omitempty"`
	// WebPorts VM web konsolu için "lo-hi" port aralığı (varsayılan 40000-40099).
	WebPorts string `json:"webPorts,omitempty"`
	// WebBind VM web konsolu proxy'sinin dinleme IP'si (varsayılan 0.0.0.0).
	WebBind string `json:"webBind,omitempty"`
	// RAMCheck nil => true (deploy öncesi RAM kontrolü).
	RAMCheck *bool `json:"ramCheck,omitempty"`
	// MaxUploadGB imaj yükleme üst sınırı (varsayılan 64).
	MaxUploadGB int `json:"maxUploadGB,omitempty"`
	// RAMOvercommit RAM denetiminin aşırı tahsis çarpanıdır: 0 => 1.0; geçerli 1.0–4.0.
	RAMOvercommit float64 `json:"ramOvercommit,omitempty"`
	// BootConcurrency aynı anda açılabilecek VM sayısıdır: 0 => 3; -1 => sınırsız; 1..64.
	BootConcurrency int `json:"bootConcurrency,omitempty"`
}

// OvercommitFactor RAM aşırı tahsis çarpanını döner (0 => 1.0).
func (v VMConfig) OvercommitFactor() float64 {
	if v.RAMOvercommit == 0 {
		return 1.0
	}
	return v.RAMOvercommit
}

// BootLimit eşzamanlı VM açılış sınırını döner: 0 => 3, -1 => 0 (sınırsız), n => n.
func (v VMConfig) BootLimit() int {
	switch {
	case v.BootConcurrency == 0:
		return 3
	case v.BootConcurrency < 0:
		return 0
	}
	return v.BootConcurrency
}

// TCGAllowed KVM yokken TCG emülasyonuna izin verilip verilmediğini döner.
func (v VMConfig) TCGAllowed() bool { return v.AllowTCG == nil || *v.AllowTCG }

// RAMCheckEnabled deploy öncesi RAM kontrolünün açık olup olmadığını döner.
func (v VMConfig) RAMCheckEnabled() bool { return v.RAMCheck == nil || *v.RAMCheck }

// WebPortRange WebPorts değerini çözümler ve doğrular.
func (v VMConfig) WebPortRange() (lo, hi int, err error) {
	s := v.WebPorts
	if s == "" {
		s = DefaultWebPorts
	}
	a, b, ok := strings.Cut(s, "-")
	if !ok {
		return 0, 0, fmt.Errorf("vm.webPorts %q geçersiz: \"lo-hi\" biçiminde olmalı", s)
	}
	lo, e1 := strconv.Atoi(strings.TrimSpace(a))
	hi, e2 := strconv.Atoi(strings.TrimSpace(b))
	if e1 != nil || e2 != nil {
		return 0, 0, fmt.Errorf("vm.webPorts %q geçersiz: sayılar bekleniyordu", s)
	}
	if lo < 1024 || hi > 65535 || lo > hi {
		return 0, 0, fmt.Errorf("vm.webPorts %q geçersiz: 1024 <= lo <= hi <= 65535 olmalı", s)
	}
	if hi-lo > 1000 {
		return 0, 0, fmt.Errorf("vm.webPorts %q geçersiz: aralık en fazla 1000 port olabilir", s)
	}
	return lo, hi, nil
}

// MgmtPrefix MgmtPool değerini çözümler ve doğrular (IPv4, /8../24).
func (v VMConfig) MgmtPrefix() (netip.Prefix, error) {
	s := v.MgmtPool
	if s == "" {
		s = DefaultMgmtPool
	}
	p, err := netip.ParsePrefix(s)
	if err != nil || !p.Addr().Is4() {
		return netip.Prefix{}, fmt.Errorf("vm.mgmtPool %q geçersiz: IPv4 CIDR olmalı (ör. %s)", s, DefaultMgmtPool)
	}
	if p.Bits() < 8 || p.Bits() > 24 {
		return netip.Prefix{}, fmt.Errorf("vm.mgmtPool %q geçersiz: önek /8 ile /24 arasında olmalı (lab başına /24 ayrılır)", s)
	}
	p = p.Masked()
	if p.Overlaps(netip.MustParsePrefix(internetBridgeNet)) {
		return netip.Prefix{}, fmt.Errorf("vm.mgmtPool %q İnternet bulutu ağı %s ile çakışıyor", s, internetBridgeNet)
	}
	return p, nil
}

// Defaults varsayılan değerleri döner.
func Defaults() Config {
	c := Config{Listen: "0.0.0.0:8080", DataDir: "/var/lib/netlab", Runtime: RuntimeDocker}
	c.VM.normalize()
	return c
}

// Load dosyayı okur; dosya yoksa varsayılanları ve os.ErrNotExist'i sarmalayan
// bir hata döner (çağıran varsayılanlarla devam edebilir). Eksik alanlar
// varsayılanla doldurulur.
func Load(path string) (Config, error) {
	c := Defaults()
	data, err := os.ReadFile(path)
	if err != nil {
		return c, fmt.Errorf("yapılandırma okunamadı: %w", err)
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return Defaults(), fmt.Errorf("yapılandırma %s çözümlenemedi: %w", path, err)
	}
	d := Defaults()
	if c.Listen == "" {
		c.Listen = d.Listen
	}
	if c.DataDir == "" {
		c.DataDir = d.DataDir
	}
	if c.Runtime == "" {
		c.Runtime = d.Runtime
	}
	c.VM.normalize()
	return c, c.Validate()
}

// normalize boş VM alanlarını varsayılanla doldurur.
func (v *VMConfig) normalize() {
	if v.QemuBinary == "" {
		v.QemuBinary = DefaultQemuBinary
	}
	if v.QemuImg == "" {
		v.QemuImg = DefaultQemuImg
	}
	if v.MgmtPool == "" {
		v.MgmtPool = DefaultMgmtPool
	}
	if v.WebPorts == "" {
		v.WebPorts = DefaultWebPorts
	}
	if v.WebBind == "" {
		v.WebBind = DefaultWebBind
	}
	if v.MaxUploadGB == 0 {
		v.MaxUploadGB = DefaultMaxUploadGB
	}
}

// Validate değerleri doğrular.
func (c Config) Validate() error {
	switch c.Runtime {
	case RuntimeDocker, RuntimeNetns:
	default:
		return fmt.Errorf("runtime %q geçersiz: \"docker\" veya \"netns\" olmalı", c.Runtime)
	}
	if _, err := c.VM.MgmtPrefix(); err != nil {
		return err
	}
	lo, hi, err := c.VM.WebPortRange()
	if err != nil {
		return err
	}
	if c.VM.WebBind != "" {
		if _, err := netip.ParseAddr(c.VM.WebBind); err != nil {
			return fmt.Errorf("vm.webBind %q geçersiz: IP adresi olmalı", c.VM.WebBind)
		}
	}
	if _, ps, err := net.SplitHostPort(c.Listen); err == nil {
		if lp, err := strconv.Atoi(ps); err == nil && lp >= lo && lp <= hi {
			return fmt.Errorf("vm.webPorts %d-%d dinleme portunu (%d) içeriyor", lo, hi, lp)
		}
	}
	if c.VM.MaxUploadGB < 0 {
		return fmt.Errorf("vm.maxUploadGB negatif olamaz")
	}
	if r := c.VM.RAMOvercommit; math.IsNaN(r) || (r != 0 && (r < 1.0 || r > 4.0)) {
		return fmt.Errorf("vm.ramOvercommit %v geçersiz: 0 (varsayılan) ya da 1.0–4.0 olmalı", r)
	}
	if b := c.VM.BootConcurrency; b < -1 || b > 64 {
		return fmt.Errorf("vm.bootConcurrency %d geçersiz: -1 (sınırsız), 0 (varsayılan) ya da 1..64 olmalı", b)
	}
	return nil
}

// ImagesDir VM disk imajlarının dizinidir.
func (c Config) ImagesDir() string { return filepath.Join(c.DataDir, "images") }

// VMsDir çalışan VM'lerin disk/durum dizinidir.
func (c Config) VMsDir() string { return filepath.Join(c.DataDir, "vms") }

// LabsDir topolojilerin saklandığı dizindir.
func (c Config) LabsDir() string { return filepath.Join(c.DataDir, "labs") }

// Save yapılandırmayı 0600 izinle atomik yazar (parola karması içerir).
func Save(path string, c Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(append(data, '\n')); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// NewSecret 32 baytlık rastgele hex gizli anahtar üretir.
func NewSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
