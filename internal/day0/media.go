package day0

// VM day-0 yapılandırma medyası oluşturucu. VM'e ikinci disk/CD olarak eklenecek
// ISO veya FAT imajını üretir. Entegrasyon (VMSpec.ConfigMedia, qemu argümanları)
// bu pakette değildir.
//
// Yöntemler (dosya adları/etiketler; doğrulama durumu):
//   - junos-usb: raw FAT (16 MiB), iface usb, kökte `juniper.conf`. vJunos/vSRX/vMX
//     belgelerindeki "vfat USB + juniper.conf" yaklaşımı. `juniper.conf.gz` KONMAZ
//     (bazı sürümlerde gerektiği bildirilir; doğrulanmadı, iki dosya çakışabilir).
//   - asav-iso: ISO, iface cdrom, kökte `day0-config` (Cisco ASAv day-0; etiket
//     önemsiz, "config" kullanılır). Biçim belgeye göre; gerçek imajla doğrulanmadı.
//   - iosxe-iso: ISO, iface cdrom, kökte `iosxe_config.txt` (CSR1000v/C8000v/C9800-CL
//     day-0; etiket "config"). Gerçek imajla doğrulanmadı.
//   - iosxr-iso: ISO, iface cdrom, kökte `iosxr_config.txt` (IOS XRv 9000 day-0;
//     etiket "config"). vrnetlab/EVE-NG uygulamalarına göre; gerçek imajla doğrulanmadı.
//   - iosv-disk: raw FAT (16 MiB), iface disk, kökte `ios_config.txt` (IOSv "config
//     disk"). Doğrulanmadı.
//   - nocloud: ISO, etiket `cidata`, `user-data` (cfg) + `meta-data` (instance-id,
//     local-hostname). cloud-init NoCloud belgesine uygun.
//   - configdrive: ISO, etiket `config-2`, `openstack/latest/meta_data.json`
//     (uuid, hostname, name) + `openstack/latest/user_data` (cfg). OpenStack
//     config-drive v2; FortiGate/MikroTik gibi cihazlarla doğrulanmadı.
//   - panos-iso: ISO, etiket `bootstrap`, dizinler config/ content/ license/
//     software/. Kural: cfg (boşluk kırpılmış) "<" ile başlıyorsa XML sayılır ve
//     config/bootstrap.xml olur, init-cfg.txt yalnızca hostname içerir; aksi halde
//     cfg init-cfg.txt içeriği sayılır (hostname= satırı yoksa eklenir) ve
//     bootstrap.xml yazılmaz. Gerçek PAN-OS ile doğrulanmadı.
//
// Araçlar: ISO için genisoimage|mkisofs|xorriso, FAT için mkfs.vfat + mcopy.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// MediaMethod, day-0 medya üretim yöntemidir.
type MediaMethod string

const (
	MediaJunosUSB   MediaMethod = "junos-usb"
	MediaASAvISO    MediaMethod = "asav-iso"
	MediaIOSXEISO   MediaMethod = "iosxe-iso"
	MediaIOSXRISO   MediaMethod = "iosxr-iso"
	MediaIOSvDisk   MediaMethod = "iosv-disk"
	MediaNoCloud    MediaMethod = "nocloud"
	MediaConfigDrv  MediaMethod = "configdrive"
	MediaPANOSISO   MediaMethod = "panos-iso"
	mediaFATSizeKiB             = 16 * 1024
	mediaMaxCfgSize             = 1 << 20
)

// MediaTools, harici araçların yollarıdır. Boş alan = bulunamadı.
type MediaTools struct {
	ISO      string // genisoimage | mkisofs | xorriso
	MkfsVfat string
	Mcopy    string
}

// LookupMediaTools araçları PATH'ten arar.
func LookupMediaTools() MediaTools {
	var t MediaTools
	for _, n := range []string{"genisoimage", "mkisofs", "xorriso"} {
		if p, err := exec.LookPath(n); err == nil {
			t.ISO = p
			break
		}
	}
	if p, err := exec.LookPath("mkfs.vfat"); err == nil {
		t.MkfsVfat = p
	} else if p, err := exec.LookPath("/usr/sbin/mkfs.vfat"); err == nil {
		t.MkfsVfat = p
	}
	if p, err := exec.LookPath("mcopy"); err == nil {
		t.Mcopy = p
	}
	return t
}

// MediaMethods, desteklenen yöntemleri döndürür.
func MediaMethods() []MediaMethod {
	return []MediaMethod{MediaJunosUSB, MediaASAvISO, MediaIOSXEISO, MediaIOSXRISO, MediaIOSvDisk, MediaNoCloud, MediaConfigDrv, MediaPANOSISO}
}

// MediaInfo yöntemin medya dosyası uzantısını (".iso"|".img"), biçimini
// ("iso"|"raw") ve qemu arayüz türünü ("cdrom"|"usb"|"disk") döndürür; yöntem
// bilinmiyorsa ok=false. BuildMedia'nın çıktı adı: day0-<yöntem><uzantı>.
func MediaInfo(m MediaMethod) (ext, format, iface string, ok bool) {
	spec, ok := mediaSpecFor(m)
	if !ok {
		return "", "", "", false
	}
	format = "iso"
	if spec.fat {
		format = "raw"
	}
	return spec.ext, format, spec.iface, true
}

type mediaSpec struct {
	fat    bool
	label  string
	iface  string
	ext    string
	files  func(cfg, host string) (map[string][]byte, error)
	extraD []string // boş dizinler (yalnız ISO)
}

func mediaSpecFor(m MediaMethod) (mediaSpec, bool) {
	single := func(name string) func(string, string) (map[string][]byte, error) {
		return func(cfg, _ string) (map[string][]byte, error) {
			return map[string][]byte{name: []byte(cfg)}, nil
		}
	}
	switch m {
	case MediaJunosUSB:
		return mediaSpec{fat: true, iface: "usb", ext: ".img", files: single("juniper.conf")}, true
	case MediaIOSvDisk:
		return mediaSpec{fat: true, iface: "disk", ext: ".img", files: single("ios_config.txt")}, true
	case MediaASAvISO:
		return mediaSpec{label: "config", iface: "cdrom", ext: ".iso", files: single("day0-config")}, true
	case MediaIOSXEISO:
		return mediaSpec{label: "config", iface: "cdrom", ext: ".iso", files: single("iosxe_config.txt")}, true
	case MediaIOSXRISO:
		return mediaSpec{label: "config", iface: "cdrom", ext: ".iso", files: single("iosxr_config.txt")}, true
	case MediaNoCloud:
		return mediaSpec{label: "cidata", iface: "cdrom", ext: ".iso", files: func(cfg, host string) (map[string][]byte, error) {
			id := host
			if id == "" {
				id = "netlab"
			}
			meta := "instance-id: " + id + "\n"
			if host != "" {
				meta += "local-hostname: " + host + "\n"
			}
			return map[string][]byte{"user-data": []byte(cfg), "meta-data": []byte(meta)}, nil
		}}, true
	case MediaConfigDrv:
		return mediaSpec{label: "config-2", iface: "cdrom", ext: ".iso", files: func(cfg, host string) (map[string][]byte, error) {
			id := host
			if id == "" {
				id = "netlab"
			}
			md := map[string]string{"uuid": id, "hostname": host, "name": host}
			b, err := json.Marshal(md)
			if err != nil {
				return nil, err
			}
			return map[string][]byte{
				"openstack/latest/meta_data.json": append(b, '\n'),
				"openstack/latest/user_data":      []byte(cfg),
			}, nil
		}}, true
	case MediaPANOSISO:
		return mediaSpec{label: "bootstrap", iface: "cdrom", ext: ".iso",
			extraD: []string{"config", "content", "license", "software"},
			files: func(cfg, host string) (map[string][]byte, error) {
				out := map[string][]byte{}
				initCfg := ""
				if strings.HasPrefix(strings.TrimSpace(cfg), "<") {
					out["config/bootstrap.xml"] = []byte(cfg)
				} else {
					initCfg = cfg
					if initCfg != "" && !strings.HasSuffix(initCfg, "\n") {
						initCfg += "\n"
					}
				}
				if host != "" && !strings.Contains("\n"+initCfg, "\nhostname=") {
					initCfg += "hostname=" + host + "\n"
				}
				out["config/init-cfg.txt"] = []byte(initCfg)
				return out, nil
			}}, true
	}
	return mediaSpec{}, false
}

var mediaHostRe = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,62})$`)

// BuildMedia, yönteme göre medya dosyasını outDir içinde üretir ve yolunu,
// biçimini ("raw"|"iso") ve qemu arayüz türünü ("cdrom"|"usb"|"disk") döndürür.
func BuildMedia(ctx context.Context, method MediaMethod, cfg string, hostname string, outDir string, tools MediaTools) (path string, format string, iface string, err error) {
	spec, ok := mediaSpecFor(method)
	if !ok {
		return "", "", "", fmt.Errorf("day0: bilinmeyen medya yöntemi %q", method)
	}
	if hostname != "" && !mediaHostRe.MatchString(hostname) {
		return "", "", "", fmt.Errorf("day0: geçersiz ana makine adı %q", hostname)
	}
	if len(cfg) > mediaMaxCfgSize {
		return "", "", "", errors.New("day0: yapılandırma çok büyük")
	}
	if spec.fat {
		if tools.MkfsVfat == "" || tools.Mcopy == "" {
			return "", "", "", errors.New("day0: FAT medya için mkfs.vfat ve mcopy gerekli; kurun: apt-get install dosfstools mtools")
		}
	} else if tools.ISO == "" {
		return "", "", "", errors.New("day0: ISO medya için genisoimage (veya xorriso/mkisofs) gerekli; kurun: apt-get install genisoimage")
	}
	files, err := spec.files(cfg, hostname)
	if err != nil {
		return "", "", "", err
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", "", "", err
	}
	stage, err := os.MkdirTemp(outDir, ".day0-stage-")
	if err != nil {
		return "", "", "", err
	}
	defer os.RemoveAll(stage)
	for _, d := range spec.extraD {
		if err := os.MkdirAll(filepath.Join(stage, d), 0o755); err != nil {
			return "", "", "", err
		}
	}
	for name, data := range files {
		p := filepath.Join(stage, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return "", "", "", err
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			return "", "", "", err
		}
	}
	final := filepath.Join(outDir, "day0-"+string(method)+spec.ext)
	tmp := final + ".tmp"
	os.Remove(tmp)
	defer os.Remove(tmp) // rename sonrası zaten yok
	if spec.fat {
		err = mediaBuildFAT(ctx, tools, tmp, stage, files)
		format = "raw"
	} else {
		err = mediaBuildISO(ctx, tools, tmp, stage, spec.label)
		format = "iso"
	}
	if err != nil {
		return "", "", "", err
	}
	if err := os.Rename(tmp, final); err != nil {
		return "", "", "", err
	}
	return final, format, spec.iface, nil
}

func mediaRun(ctx context.Context, bin string, args ...string) error {
	cmd := exec.CommandContext(ctx, bin, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if len(msg) > 400 {
			msg = msg[:400]
		}
		return fmt.Errorf("day0: %s başarısız: %w: %s", filepath.Base(bin), err, msg)
	}
	return nil
}

func mediaBuildISO(ctx context.Context, t MediaTools, out, stage, label string) error {
	var args []string
	if strings.Contains(filepath.Base(t.ISO), "xorriso") {
		args = append(args, "-as", "mkisofs")
	}
	args = append(args, "-quiet", "-J", "-R", "-V", label, "-o", out, stage)
	return mediaRun(ctx, t.ISO, args...)
}

func mediaBuildFAT(ctx context.Context, t MediaTools, out, stage string, files map[string][]byte) error {
	if err := mediaRun(ctx, t.MkfsVfat, "-C", out, fmt.Sprint(mediaFATSizeKiB)); err != nil {
		return err
	}
	for name := range files {
		src := filepath.Join(stage, filepath.FromSlash(name))
		if err := mediaRun(ctx, t.Mcopy, "-i", out, src, "::/"+name); err != nil {
			return err
		}
	}
	return nil
}
