// Package runtime düğümlerin (konteyner, netns...) yaşam döngüsünü soyutlar.
//
// Gerçekleştirimler: docker (gerçek), netnsrt (Docker'sız geliştirme/test),
// fake (birim test). switch ve internet düğümleri runtime ile değil netplumb
// bridge'iyle gerçekleşir; orkestrasyon bunları runtime'a göndermez ve
// Create bu türler için ErrUnsupportedKind döner.
package runtime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/stewieko-lgtm/netlab/internal/model"
)

var (
	// ErrNotFound düğüm/konteyner bulunamadığında döner (Remove hariç: idempotent).
	ErrNotFound = errors.New("runtime: düğüm bulunamadı")
	// ErrImageNotFound düğüm imajı yerelde yoksa döner (docker).
	ErrImageNotFound = errors.New("runtime: imaj bulunamadı")
	// ErrUnsupportedKind tür runtime ile gerçekleştirilemiyorsa döner (switch, internet).
	ErrUnsupportedKind = errors.New("runtime: bu tür runtime ile oluşturulamaz")
	// ErrUnsupported runtime'ın desteklemediği işlemler için döner (ör. VM'de Exec).
	ErrUnsupported = errors.New("runtime: işlem bu runtime tarafından desteklenmiyor")
)

// NodeSpec bir düğümün oluşturulma isteğidir.
type NodeSpec struct {
	LabID, NodeID string
	Kind          model.NodeKind
	Image         string // boşsa runtime türe göre varsayılanı seçer (yalnızca docker)
	Hostname      string // boşsa NodeID; netnsrt yok sayar (UTS ns yok)
	Env           map[string]string
	VM            *VMSpec // yalnızca Kind == vm
}

// VMSpec bir VM düğümünün oluşturulma isteğidir.
type VMSpec struct {
	Template               string
	ImagePath, ImageFormat string // format: qcow2|raw|vmdk|iso
	ISO                    bool   // ImagePath bir kurulum ISO'su; boş disk oluşturulup cdrom olarak takılır
	CPUs, RAMMB, DiskGB    int
	Machine, CPU, DiskBus  string
	NICModel               string
	IfNames                []string // veri arayüzleri (lab arayüz adları), sırasıyla NIC'lere eşlenir
	MgmtNIC                bool     // true ise ilk NIC yönetim arayüzüdür (lab tarafında "mgmt0")
	MgmtMAC                string
	// ReservedNICs mgmt'ten sonra, veri NIC'lerinden önce gelen ve hiçbir yere
	// bağlanmayan (yalnızca "-netdev user,restrict=on") ayrılmış NIC sayısıdır.
	ReservedNICs int
	// Firmware "" (BIOS) ya da "uefi" (OVMF) olur.
	Firmware          string
	SMBIOS, ExtraArgs []string
	VNC               bool
	ReadyRegex        string
	RequiresKVM       bool
	// ConfigMedia day-0 yapılandırma medyasıdır (nil = yok); salt okunur takılır.
	ConfigMedia *ConfigMedia `json:"configMedia,omitempty"`
	// CPULimitPct CPU tavanıdır (cgroup v2 cpu.max): 0 = sınırsız, 10..6400 (100 = 1 çekirdek).
	CPULimitPct int
	// StartPaused true ise qemu duraklatılmış (-S) başlar; BootGate.ResumeBoot açılışı sürdürür.
	StartPaused bool
	// MinRAMMB şablonun önerdiği en az RAM'dir (bilgi amaçlı; 0 = yok).
	MinRAMMB int
}

// ConfigMedia VM'e ek olarak takılan day-0 medyasıdır.
type ConfigMedia struct {
	Path   string // mutlak yol
	Format string // "raw" | "iso"
	Iface  string // "cdrom" | "usb" | "disk"
}

// NodeDirProvider isteğe bağlıdır: runtime'ın düğüme ait çalışma dizinini verir
// (düğüm silinince birlikte silinir; day-0 medyası burada üretilir).
type NodeDirProvider interface {
	NodeDir(labID, nodeID string) string
}

// MgmtIfName VM yönetim arayüzünün lab tarafındaki adıdır.
const MgmtIfName = "mgmt0"

// Handle bir runtime düğümüne referanstır. ID runtime'a özgüdür
// (konteyner ID'si, netns adı...). Değer olarak kopyalanabilir.
type Handle struct {
	LabID, NodeID, ID string
	// Runtime handle'ı oluşturan runtime'ın Name() değeridir (çoklu runtime
	// yönlendirmesi için). Eski kayıtlarda boştur.
	Runtime string `json:"runtime,omitempty"`
}

// PTY etkileşimli bir oturumdur: Read çıktıyı, Write girdiyi verir.
// Close oturumu sonlandırır (süreci öldürür, kaynakları bırakır).
type PTY interface {
	io.ReadWriteCloser
	Resize(cols, rows uint16) error
}

// Runtime düğüm yaşam döngüsü arayüzüdür. Tüm gerçekleştirimler eşzamanlılık güvenlidir.
type Runtime interface {
	Name() string
	// Create düğümü oluşturur ama BAŞLATMAZ; ardından Start çağrılmalıdır.
	// Ağ arayüzü olmayan (yalnızca lo) bir düğüm hazırlanır; arayüzleri netplumb ekler.
	Create(ctx context.Context, spec NodeSpec) (Handle, error)
	// Start düğümü başlatır; zaten çalışıyorsa hata değildir.
	Start(ctx context.Context, h Handle) error
	// Stop düğümü durdurur; zaten durmuşsa hata değildir.
	Stop(ctx context.Context, h Handle) error
	// Remove düğümü kaldırır (çalışıyorsa zorla); olmayan düğüm için nil döner (idempotent).
	Remove(ctx context.Context, h Handle) error
	// NetnsPath netplumb'un netns.GetFromPath ile açacağı yolu döner
	// (/proc/<pid>/ns/net veya /run/netns/<ad>). Düğüm çalışır durumda olmalıdır.
	NetnsPath(ctx context.Context, h Handle) (string, error)
	// Exec komutu düğümde çalıştırır. Komutun sıfırdan farklı çıkışı hata değildir
	// (exit kodunda döner); err yalnızca altyapı hatalarını bildirir.
	Exec(ctx context.Context, h Handle, cmd []string) (stdout, stderr []byte, exit int, err error)
	// AttachPTY düğümde cmd'yi (boşsa /bin/sh) PTY ile başlatır.
	AttachPTY(ctx context.Context, h Handle, cmd []string) (PTY, error)
	// List bu runtime'ın labID'ye ait düğümlerini döner (artık temizliği için).
	List(ctx context.Context, labID string) ([]Handle, error)
	// ListAll bu runtime'ın netlab tarafından yönetilen TÜM düğümlerini (hangi
	// lab'a ait olursa olsun) döner; süreç yeniden başlayınca Cleanup için.
	// Handle.LabID bilinmiyorsa (netnsrt: yalnızca ad kalır) boş olabilir.
	ListAll(ctx context.Context) ([]Handle, error)
}

// InterfaceBinder isteğe bağlıdır: lab arayüzü netns'te oluştuktan sonra VM NIC'ine bağlar.
type InterfaceBinder interface {
	BindInterface(ctx context.Context, h Handle, ifName string) error
}

// ReadyWaiter isteğe bağlıdır: düğümün kullanıma hazır olmasını bekler.
type ReadyWaiter interface {
	WaitReady(ctx context.Context, h Handle) error
}

// VNCDialer isteğe bağlıdır: düğümün VNC konsoluna bağlantı açar.
type VNCDialer interface {
	DialVNC(ctx context.Context, h Handle) (net.Conn, error)
}

var (
	safeRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,62}$`)
	envKeyRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

	vmTokenRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)
	vmCPURe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+=,-]*$`)
)

// VM kaynak üst sınırları.
const (
	maxVMCPUs         = 64
	maxVMRAMMB        = 262144
	maxVMDiskGB       = 4096
	maxVMReservedNICs = 8
)

func hasControl(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

// ValidateSpec ortak doğrulamadır: güvenli ad karakterleri, geçerli Env
// anahtarları ve runtime ile gerçekleştirilebilir tür (pc, router).
// vm türü ErrUnsupportedKind ile reddedilir (docker/netnsrt); VM destekleyen
// runtime'lar ValidateSpecVM kullanır.
func ValidateSpec(s NodeSpec) error {
	if s.Kind == model.KindVM {
		if err := validateCommon(s); err != nil {
			return err
		}
		return fmt.Errorf("%w: %s", ErrUnsupportedKind, s.Kind)
	}
	return validateSpec(s)
}

// ValidateSpecVM ValidateSpec gibidir ama vm türünü de kabul eder:
// spec.VM zorunludur ve ValidateVMSpec ile doğrulanır.
func ValidateSpecVM(s NodeSpec) error { return validateSpec(s) }

func validateCommon(s NodeSpec) error {
	for k := range s.Env {
		if !envKeyRe.MatchString(k) {
			return fmt.Errorf("runtime: ortam değişkeni adı %q geçersiz", k)
		}
	}
	if !safeRe.MatchString(s.LabID) {
		return fmt.Errorf("runtime: labID %q geçersiz", s.LabID)
	}
	if !safeRe.MatchString(s.NodeID) {
		return fmt.Errorf("runtime: nodeID %q geçersiz", s.NodeID)
	}
	return nil
}

func validateSpec(s NodeSpec) error {
	if err := validateCommon(s); err != nil {
		return err
	}
	switch s.Kind {
	case model.KindPC, model.KindRouter:
		return nil
	case model.KindVM:
		if s.VM == nil {
			return errors.New("runtime: vm türü için VM spec gerekli")
		}
		return ValidateVMSpec(s.VM)
	case model.KindSwitch, model.KindInternet:
		return fmt.Errorf("%w: %s", ErrUnsupportedKind, s.Kind)
	}
	return fmt.Errorf("runtime: bilinmeyen tür %q", s.Kind)
}

// ValidateConfigMedia day-0 medyasının yol/biçim/arayüz kurallarını denetler.
func ValidateConfigMedia(cm *ConfigMedia) error {
	if cm == nil {
		return errors.New("runtime: vm day0 medyası nil")
	}
	if !filepath.IsAbs(cm.Path) {
		return fmt.Errorf("runtime: vm day0 medya yolu %q mutlak olmalı", cm.Path)
	}
	if strings.Contains(cm.Path, ",") || hasControl(cm.Path) {
		return errors.New("runtime: vm day0 medya yolu virgül ya da kontrol karakteri içeremez")
	}
	switch cm.Format {
	case "raw", "iso":
	default:
		return fmt.Errorf("runtime: vm day0 medya biçimi %q bilinmiyor", cm.Format)
	}
	switch cm.Iface {
	case "cdrom", "usb", "disk":
	default:
		return fmt.Errorf("runtime: vm day0 medya arayüzü %q bilinmiyor", cm.Iface)
	}
	return nil
}

// ValidateVMSpec VM'e özgü alanları doğrular.
func ValidateVMSpec(v *VMSpec) error {
	if v == nil {
		return errors.New("runtime: VM spec nil")
	}
	if v.CPUs <= 0 {
		return fmt.Errorf("runtime: vm cpu sayısı %d geçersiz", v.CPUs)
	}
	if v.CPUs > maxVMCPUs {
		return fmt.Errorf("runtime: vm cpu sayısı %d en çok %d olabilir", v.CPUs, maxVMCPUs)
	}
	if v.RAMMB < 64 {
		return fmt.Errorf("runtime: vm ram %d MB geçersiz (en az 64)", v.RAMMB)
	}
	if v.RAMMB > maxVMRAMMB {
		return fmt.Errorf("runtime: vm ram %d MB en çok %d olabilir", v.RAMMB, maxVMRAMMB)
	}
	if v.CPULimitPct != 0 && (v.CPULimitPct < 10 || v.CPULimitPct > 6400) {
		return fmt.Errorf("runtime: vm cpu tavanı %d%% geçersiz (0 ya da 10..6400)", v.CPULimitPct)
	}
	if v.DiskGB < 0 || v.DiskGB > maxVMDiskGB {
		return fmt.Errorf("runtime: vm disk %d GB geçersiz (0..%d)", v.DiskGB, maxVMDiskGB)
	}
	for _, f := range []struct {
		name, val string
		re        *regexp.Regexp
	}{{"machine", v.Machine, vmTokenRe}, {"cpu", v.CPU, vmCPURe}, {"nic modeli", v.NICModel, vmTokenRe}, {"disk veriyolu", v.DiskBus, vmTokenRe}} {
		if f.val == "" {
			continue
		}
		if hasControl(f.val) || !f.re.MatchString(f.val) {
			return fmt.Errorf("runtime: vm %s %q geçersiz", f.name, f.val)
		}
	}
	if v.Firmware != "" && v.Firmware != "uefi" {
		return fmt.Errorf("runtime: vm firmware %q geçersiz (\"\" ya da \"uefi\")", v.Firmware)
	}
	if v.ReservedNICs < 0 || v.ReservedNICs > maxVMReservedNICs {
		return fmt.Errorf("runtime: vm ayrılmış NIC sayısı %d geçersiz (0..%d)", v.ReservedNICs, maxVMReservedNICs)
	}
	for _, list := range [][]string{v.SMBIOS, v.ExtraArgs} {
		for _, a := range list {
			if hasControl(a) {
				return errors.New("runtime: vm SMBIOS/ek argümanlarında kontrol karakteri olamaz")
			}
		}
	}
	if v.MgmtMAC != "" {
		hw, err := net.ParseMAC(v.MgmtMAC)
		if err != nil || len(hw) != 6 {
			return fmt.Errorf("runtime: vm yönetim MAC'i %q geçersiz", v.MgmtMAC)
		}
		if hw[0]&1 != 0 {
			return fmt.Errorf("runtime: vm yönetim MAC'i %q unicast olmalı", v.MgmtMAC)
		}
	}
	if v.ReadyRegex != "" {
		if _, err := regexp.Compile(v.ReadyRegex); err != nil {
			return fmt.Errorf("runtime: vm ready_regex derlenemedi: %v", err)
		}
	}
	if !filepath.IsAbs(v.ImagePath) {
		return fmt.Errorf("runtime: vm imaj yolu %q mutlak olmalı", v.ImagePath)
	}
	if strings.Contains(v.ImagePath, ",") || hasControl(v.ImagePath) {
		return errors.New("runtime: vm imaj yolu virgül ya da kontrol karakteri içeremez")
	}
	if v.ConfigMedia != nil {
		if err := ValidateConfigMedia(v.ConfigMedia); err != nil {
			return err
		}
	}
	switch v.ImageFormat {
	case "qcow2", "raw", "vmdk", "iso":
	default:
		return fmt.Errorf("runtime: vm imaj biçimi %q bilinmiyor", v.ImageFormat)
	}
	if v.ISO && v.DiskGB <= 0 {
		return errors.New("runtime: ISO kurulumu için disk_gb > 0 olmalı")
	}
	seen := map[string]bool{}
	for _, n := range v.IfNames {
		if n == MgmtIfName {
			return fmt.Errorf("runtime: arayüz adı %q yönetim arayüzüne ayrılmış", n)
		}
		if seen[n] {
			return fmt.Errorf("runtime: arayüz adı %q tekrarlanıyor", n)
		}
		seen[n] = true
	}
	return nil
}
