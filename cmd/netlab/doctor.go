package main

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/config"
	"github.com/stewieko-lgtm/netlab/internal/model"
	"github.com/stewieko-lgtm/netlab/internal/netplumb"
	"github.com/stewieko-lgtm/netlab/internal/runtime/docker"
)

// Denetim sonuç düzeyleri.
const (
	levelOK   = iota // ✓
	levelWarn        // ⚠ yalnızca bilgi/uyarı; çıkış kodunu etkilemez
	levelFail        // ✗ zorunlu denetim başarısız
)

type check struct {
	level int
	msg   string
	fix   string // ✗/⚠ için ne yapılacağı
}

// env doctor'un dış dünya erişimidir; testlerde sahtesi kullanılır.
type env struct {
	Geteuid     func() int
	ReadFile    func(string) ([]byte, error)
	Stat        func(string) (os.FileInfo, error)
	LookPath    func(string) (string, error)
	Run         func(name string, args ...string) (string, error)
	DockerPing  func(ctx context.Context) error
	HasImage    func(ctx context.Context, img string) (bool, error)
	Uplink      func() (string, error)
	FWWarning   func() string
	DialTimeout func(network, addr string, d time.Duration) (net.Conn, error)
	Listen      func(addr string) error // addr'in dinlenebilir (boş) olup olmadığını söyler
	OpenRW      func(path string) error // aygıtın okunup yazılabildiğini denetler
	FreeBytes   func(path string) (uint64, error)
	ReadGzip    func(path string) ([]byte, error)      // gzip dosyasının açılmış içeriği (/proc/config.gz)
	Glob        func(pattern string) ([]string, error) // filepath.Glob
	KernelRel   func() string                          // uname -r
}

func readGzipFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	return io.ReadAll(zr)
}

func kernelRelease() string {
	var u syscall.Utsname
	if syscall.Uname(&u) != nil {
		return ""
	}
	b := make([]byte, 0, len(u.Release))
	for _, c := range u.Release {
		if c == 0 {
			break
		}
		b = append(b, byte(c))
	}
	return string(b)
}

func realEnv() env {
	d := docker.New("")
	return env{
		Geteuid:  os.Geteuid,
		ReadFile: os.ReadFile,
		Stat:     os.Stat,
		LookPath: exec.LookPath,
		Run: func(name string, args ...string) (string, error) {
			out, err := exec.Command(name, args...).CombinedOutput()
			return string(out), err
		},
		ReadGzip:    readGzipFile,
		Glob:        filepath.Glob,
		KernelRel:   kernelRelease,
		DockerPing:  d.Ping,
		HasImage:    d.HasImage,
		Uplink:      netplumb.UplinkInterface,
		FWWarning:   netplumb.FirewallWarning,
		DialTimeout: net.DialTimeout,
		OpenRW: func(path string) error {
			f, err := os.OpenFile(path, os.O_RDWR, 0)
			if err == nil {
				f.Close()
			}
			return err
		},
		FreeBytes: func(path string) (uint64, error) {
			var st syscall.Statfs_t
			if err := syscall.Statfs(path, &st); err != nil {
				return 0, err
			}
			return st.Bavail * uint64(st.Bsize), nil
		},
		Listen: func(addr string) error {
			ln, err := net.Listen("tcp", addr)
			if err == nil {
				ln.Close()
			}
			return err
		},
	}
}

func cmdDoctor(args []string, stdout, stderr io.Writer) int {
	fs, path := commonFlags("doctor", stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	return runDoctor(realEnv(), *path, stdout)
}

// runDoctor denetimleri çalıştırır ve yazdırır; zorunlu bir denetim başarısızsa 1 döner.
func runDoctor(e env, path string, stdout io.Writer) int {
	checks := doctorChecks(e, path)
	failed := 0
	for _, c := range checks {
		mark := map[int]string{levelOK: "✓", levelWarn: "⚠", levelFail: "✗"}[c.level]
		if c.level == levelFail {
			failed++
		}
		fmt.Fprintf(stdout, "%s %s\n", mark, c.msg)
		if c.level != levelOK && c.fix != "" {
			fmt.Fprintf(stdout, "    → %s\n", c.fix)
		}
	}
	if failed > 0 {
		fmt.Fprintf(stdout, "\n%d zorunlu denetim başarısız. Yukarıdaki → satırlarındaki adımları uygulayın (docs/sorun-giderme.md).\n", failed)
		return 1
	}
	fmt.Fprintln(stdout, "\nHer şey yolunda.")
	return 0
}

func doctorChecks(e env, path string) []check {
	var cs []check
	add := func(level int, msg, fix string) { cs = append(cs, check{level, msg, fix}) }
	have := func(bin string) (string, bool) {
		p, err := e.LookPath(bin)
		return p, err == nil
	}

	// systemd yoksa (konteyner/WSL) systemctl önerileri yerine elle başlatma komutları verilir.
	_, serr := e.Stat("/run/systemd/system")
	hasSystemd := serr == nil
	svc := func(withSystemd, manual string) string {
		if hasSystemd {
			return withSystemd
		}
		return manual
	}

	// root
	if e.Geteuid() == 0 {
		add(levelOK, "root olarak çalışıyor", "")
	} else {
		add(levelFail, "root değil", "ağ ad alanları ve konteynerler için root gerekir: `sudo netlab doctor`")
	}

	// yapılandırma, izinler, parola
	cfg, cerr := config.Load(path)
	switch {
	case errors.Is(cerr, os.ErrNotExist):
		add(levelFail, "Yapılandırma dosyası yok ("+path+")", "`sudo netlab passwd` ile parola ayarlayın (dosyayı oluşturur)")
	case cerr != nil:
		add(levelFail, "Yapılandırma okunamadı: "+cerr.Error(), path+" dosyasını düzeltin ya da silip `sudo netlab passwd` çalıştırın")
	default:
		add(levelOK, "Yapılandırma okundu ("+path+")", "")
		if fi, err := e.Stat(path); err == nil {
			if fi.Mode().Perm() != 0o600 {
				add(levelFail, fmt.Sprintf("Yapılandırma izinleri %04o (parola karması içerir)", fi.Mode().Perm()), "`sudo chmod 600 "+path+"`")
			} else {
				add(levelOK, "Yapılandırma izinleri 0600", "")
			}
		}
		if cfg.PasswordHash == "" {
			add(levelFail, "Web arayüzü parolası ayarlanmamış", "`sudo netlab passwd`")
		} else {
			add(levelOK, "Parola tanımlı", "")
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// runtime
	switch cfg.Runtime {
	case config.RuntimeDocker:
		if _, ok := have("docker"); !ok {
			add(levelFail, "docker komutu bulunamadı", "`sudo apt-get install -y docker.io`")
		}
		if out, err := e.Run("systemctl", "is-active", "docker"); err == nil {
			add(levelOK, "Docker servisi çalışıyor", "")
		} else if o := strings.TrimSpace(out); o != "" && !strings.Contains(o, "not been booted") {
			add(levelWarn, "Docker servisi etkin değil ("+o+")", svc("`sudo systemctl enable --now docker`", "Docker'ı elle başlatın: `sudo dockerd &`"))
		}
		if err := e.DockerPing(ctx); err != nil {
			add(levelFail, "Docker API'sine ulaşılamıyor ("+docker.DefaultSocket+"): "+err.Error(), svc("`sudo systemctl enable --now docker`; sürüyorsa `journalctl -u docker -n 50`", "Docker'ı elle başlatın: `sudo dockerd &`"))
		} else {
			add(levelOK, "Docker API erişilebilir", "")
			imgs := make([]string, 0, 2)
			for _, k := range []model.NodeKind{model.KindPC, model.KindRouter} {
				imgs = append(imgs, docker.DefaultImages[k])
			}
			sort.Strings(imgs)
			for _, img := range imgs {
				ok, err := e.HasImage(ctx, img)
				switch {
				case err != nil:
					add(levelFail, img+" denetlenemedi: "+err.Error(), svc("Docker'ı yeniden başlatın: `sudo systemctl restart docker`", "Docker'ı elle yeniden başlatın"))
				case !ok:
					add(levelFail, img+" imajı yok", "depo dizininde `sudo ./images/build.sh` çalıştırın")
				default:
					add(levelOK, img+" imajı var", "")
				}
			}
		}
	case config.RuntimeNetns:
		if p, ok := have("nsenter"); !ok {
			add(levelFail, "netns runtime için nsenter bulunamadı", "`sudo apt-get install -y util-linux`")
		} else {
			add(levelOK, "netns runtime hazır (nsenter: "+p+")", "")
		}
	}

	// ağ araçları
	for _, t := range []struct{ bin, pkg string }{{"nft", "nftables"}, {"iptables", "iptables"}, {"dnsmasq", "dnsmasq-base"}} {
		if p, ok := have(t.bin); !ok {
			add(levelFail, t.bin+" bulunamadı", "`sudo apt-get install -y "+t.pkg+"`")
		} else {
			add(levelOK, t.bin+" var ("+p+")", "")
		}
	}

	// ip_forward (bilgi)
	if b, err := e.ReadFile("/proc/sys/net/ipv4/ip_forward"); err != nil {
		add(levelWarn, "ip_forward okunamadı: "+err.Error(), "")
	} else if strings.TrimSpace(string(b)) == "1" {
		add(levelOK, "net.ipv4.ip_forward açık", "")
	} else {
		add(levelOK, "net.ipv4.ip_forward şu an kapalı (İnternet bulutu deploy edilince NetLab açar, durdurunca geri alır) — bilgi", "")
	}

	// güvenlik duvarı
	if w := e.FWWarning(); w != "" {
		add(levelFail, w, svc("`sudo systemctl restart docker && sudo systemctl restart netlab`; ardından lab'ı yeniden başlatın", "Docker'ı yeniden başlatıp NetLab'ı elle yeniden başlatın (`sudo netlab serve`); ardından lab'ı yeniden başlatın"))
	} else {
		add(levelOK, "Güvenlik duvarı: switch trafiği için engel yok (FORWARD/DOCKER-USER)", "")
	}

	// uplink
	if cfg.Uplink != "" {
		add(levelOK, "Uplink arayüzü yapılandırmada: "+cfg.Uplink, "")
	} else if ifc, err := e.Uplink(); err != nil {
		add(levelWarn, "Uplink (internet çıkış) arayüzü bulunamadı: "+err.Error(), "VM'in ağ bağdaştırıcısının açık olduğunu ve varsayılan rotanın bulunduğunu doğrulayın (`ip route`); İnternet bulutu çalışmaz, diğerleri çalışır")
	} else {
		if _, err := e.Stat("/sys/class/net/" + ifc + "/wireless"); err == nil {
			add(levelOK, "Uplink arayüzü "+ifc+" (kablosuz): WiFi köprülenemez, NAT kullanılıyor — bilgi", "")
		} else {
			add(levelOK, "Uplink arayüzü "+ifc+" (NAT ile çıkış)", "")
		}
	}

	// internet
	if c, err := e.DialTimeout("tcp", "1.1.1.1:443", 3*time.Second); err != nil {
		add(levelWarn, "İnternete çıkış yok (1.1.1.1:443 bağlantısı kurulamadı)", "VM ağını kontrol edin (VMware'de NAT). Lab'ların internet bulutu çalışmaz; docs/sorun-giderme.md")
	} else {
		c.Close()
		add(levelOK, "İnternete çıkış var (1.1.1.1:443)", "")
	}

	// QEMU / VM desteği (hepsi uyarı: yalnızca VM cihazlarını etkiler)
	for _, bin := range []string{"qemu-system-x86_64", "qemu-img"} {
		if p, ok := have(bin); ok {
			add(levelOK, bin+" var ("+p+")", "")
		} else {
			add(levelWarn, bin+" bulunamadı: VM cihazları çalışmaz", "`sudo apt install qemu-system-x86 qemu-utils`")
		}
	}
	// VM day-0 medya araçları (uyarı: yalnızca VM day-0 yapılandırmasını etkiler)
	isoFound := ""
	for _, bin := range []string{"genisoimage", "mkisofs", "xorriso"} {
		if p, ok := have(bin); ok && isoFound == "" {
			isoFound = p
		}
	}
	if isoFound != "" {
		add(levelOK, "ISO aracı var ("+isoFound+")", "")
	} else {
		add(levelWarn, "genisoimage (mkisofs/xorriso) bulunamadı: ISO tabanlı VM day-0 çalışmaz", "`sudo apt install genisoimage`")
	}
	_, vfat := have("mkfs.vfat")
	if !vfat {
		_, vfat = have("/usr/sbin/mkfs.vfat")
	}
	_, mcopy := have("mcopy")
	if vfat && mcopy {
		add(levelOK, "FAT araçları var (mkfs.vfat, mcopy)", "")
	} else {
		add(levelWarn, "mkfs.vfat/mcopy bulunamadı: FAT tabanlı VM day-0 (junos-usb, iosv-disk) çalışmaz", "`sudo apt install dosfstools mtools`")
	}
	// UEFI firmware (OVMF): yalnızca UEFI isteyen cihazları etkiler
	ovmfFound := ""
	for _, d := range []string{"/usr/share/OVMF", "/usr/share/ovmf", "/usr/share/edk2/ovmf"} {
		for _, pair := range [][2]string{{"OVMF_CODE_4M.fd", "OVMF_VARS_4M.fd"}, {"OVMF_CODE.fd", "OVMF_VARS.fd"}} {
			if ovmfFound == "" {
				_, errC := e.Stat(d + "/" + pair[0])
				_, errV := e.Stat(d + "/" + pair[1])
				if errC == nil && errV == nil {
					ovmfFound = d + "/" + pair[0]
				}
			}
		}
	}
	if ovmfFound != "" {
		add(levelOK, "OVMF (UEFI firmware) var ("+ovmfFound+")", "")
	} else {
		add(levelWarn, "OVMF (UEFI firmware) bulunamadı: UEFI isteyen cihazlar (Nexus 9000v vb.) çalışmaz", "`sudo apt install ovmf`")
	}
	kvmMsg := "KVM yok — sanal sunucuda iç içe sanallaştırma (nested virtualization) açılmalı; VM'ler çok yavaş çalışır, Juniper vJunos/vSRX çalışmaz"
	kvmFix := "VMware'de VT-x/EPT'yi açın (docs/vmware-hazirlik.md); bulutta nested virtualization destekleyen örnek türü seçin"
	if _, err := e.Stat("/dev/kvm"); err != nil {
		add(levelWarn, "/dev/kvm yok: "+kvmMsg, kvmFix)
	} else if err := e.OpenRW("/dev/kvm"); err != nil {
		add(levelWarn, "/dev/kvm okunamıyor/yazılamıyor ("+err.Error()+"): "+kvmMsg, "root olarak çalıştırın ya da kullanıcıyı kvm grubuna ekleyin: `sudo usermod -aG kvm $USER`")
	} else {
		add(levelOK, "/dev/kvm var ve erişilebilir (VM'ler donanım hızlandırmalı çalışır)", "")
		nested, found := "", false
		for _, f := range []string{"/sys/module/kvm_intel/parameters/nested", "/sys/module/kvm_amd/parameters/nested"} {
			if b, err := e.ReadFile(f); err == nil {
				nested, found = strings.TrimSpace(string(b)), true
				break
			}
		}
		switch {
		case !found:
		case nested == "Y" || nested == "1":
			add(levelOK, "KVM nested etkin ("+nested+") — bilgi", "")
		default:
			add(levelWarn, "KVM nested kapalı ("+nested+"): vJunos iç içe VM çalıştırır; nested=Y gerekir", "`echo 'options kvm_intel nested=1' | sudo tee /etc/modprobe.d/kvm-nested.conf` (AMD için kvm_amd) ve modülü yeniden yükleyin/yeniden başlatın")
		}
	}

	// /dev/net/tun
	if _, err := e.Stat("/dev/net/tun"); err != nil {
		add(levelWarn, "/dev/net/tun yok: VM'lerin ağ arayüzleri (tap) oluşturulamaz", "`sudo modprobe tun`; konteynerde çalışıyorsanız /dev/net/tun aygıtını ekleyin")
	} else {
		add(levelOK, "/dev/net/tun var", "")
	}

	// netem (link bozma: gecikme/kayıp); uyarı düzeyi
	checkNetem(e, add)

	// bellek ayarı (KSM/zram), cgroup v2 ve Delegate; uyarı düzeyi
	checkMemtune(e, add, hasSystemd)

	// imaj dizini boş alanı
	dir := cfg.ImagesDir()
	for dir != "/" && dir != "." {
		if _, err := e.Stat(dir); err == nil {
			break
		}
		dir = filepath.Dir(dir)
	}
	if free, err := e.FreeBytes(dir); err != nil {
		add(levelWarn, "İmaj dizini boş alanı okunamadı ("+dir+"): "+err.Error(), "")
	} else {
		gib := float64(free) / (1 << 30)
		switch {
		case free < 5<<30:
			add(levelWarn, fmt.Sprintf("İmaj dizininde (%s) çok az boş alan var: %.1f GiB (<5 GiB)", dir, gib), "VM imajları ve diskleri için yer açın ya da dataDir'i daha büyük bir diske taşıyın")
		case free < 20<<30:
			add(levelWarn, fmt.Sprintf("İmaj dizininde (%s) boş alan az: %.1f GiB (<20 GiB)", dir, gib), "VM imajları büyüktür (vJunos ~5 GiB+); gerekirse yer açın")
		default:
			add(levelOK, fmt.Sprintf("İmaj dizininde (%s) %.1f GiB boş alan var", dir, gib), "")
		}
	}

	// bellek (bilgi)
	if b, err := e.ReadFile("/proc/meminfo"); err == nil {
		for _, ln := range strings.Split(string(b), "\n") {
			if f := strings.Fields(ln); len(f) >= 2 && f[0] == "MemTotal:" {
				if kb, err := strconv.ParseUint(f[1], 10, 64); err == nil {
					add(levelOK, fmt.Sprintf("Toplam bellek: %.1f GiB — bilgi", float64(kb)/(1<<20)), "")
				}
				break
			}
		}
	}

	// dinleme portu
	if _, port, err := net.SplitHostPort(cfg.Listen); err == nil {
		if _, perr := strconv.Atoi(port); perr == nil {
			if e.Listen(cfg.Listen) != nil {
				// Port dolu: NetLab zaten çalışıyor olabilir.
				if c, err := e.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", port), time.Second); err == nil {
					c.Close()
					add(levelOK, "NetLab "+cfg.Listen+" adresini dinliyor", "")
				} else {
					add(levelFail, cfg.Listen+" adresi kullanılamıyor", "başka bir program bu portu tutuyor olabilir: `sudo ss -ltnp | grep :"+port+"`; ya da config.json'da \"listen\" değerini değiştirin")
				}
			} else {
				add(levelWarn, "NetLab şu an "+cfg.Listen+" adresini dinlemiyor", svc("`sudo systemctl status netlab` ve `journalctl -u netlab -n 50` ile bakın", "systemd yok; NetLab'ı elle başlatın: `sudo netlab serve`"))
			}
		}
	}
	return cs
}

// checkMemtune KSM, zram swap, cgroup v2 ve netlab.service Delegate ayarını denetler (yalnızca uyarı verir).
func checkMemtune(e env, add func(level int, msg, fix string), hasSystemd bool) {
	const installFix = "`sudo ./deploy/install.sh` (bellek ayarını yapar)"
	readStr := func(p string) (string, bool) {
		b, err := e.ReadFile(p)
		if err != nil {
			return "", false
		}
		return strings.TrimSpace(string(b)), true
	}

	// KSM
	if run, ok := readStr("/sys/kernel/mm/ksm/run"); ok {
		if run != "1" {
			add(levelWarn, "KSM kapalı: aynı içerikli VM sayfaları birleştirilmez (RAM tasarrufu yok)", installFix)
		} else if s, ok := readStr("/sys/kernel/mm/ksm/pages_sharing"); ok {
			if n, err := strconv.ParseUint(s, 10, 64); err == nil {
				gib := float64(n*uint64(os.Getpagesize())) / (1 << 30)
				add(levelOK, fmt.Sprintf("KSM açık, tasarruf %.1f GiB — bilgi", gib), "")
			}
		} else {
			add(levelOK, "KSM açık — bilgi", "")
		}
	}

	// swap / zram
	if b, err := e.ReadFile("/proc/swaps"); err == nil {
		swaps, zram := 0, false
		for i, ln := range strings.Split(string(b), "\n") {
			f := strings.Fields(ln)
			if i == 0 || len(f) == 0 { // başlık satırı
				continue
			}
			swaps++
			if strings.HasPrefix(f[0], "/dev/zram") {
				zram = true
			}
		}
		switch {
		case swaps == 0:
			add(levelWarn, "Swap yok: RAM aşırı tahsisinde OOM riski", installFix)
		case !zram:
			add(levelWarn, "zram swap yok: RAM aşırı tahsisinde sıkıştırılmış swap yardımcı olur", installFix)
		default:
			add(levelOK, "zram swap etkin", "")
		}
	}

	// cgroup v2 + Delegate
	if _, err := e.Stat("/sys/fs/cgroup/cgroup.controllers"); err != nil {
		add(levelWarn, "cgroup v2 yok: CPU tavanı çalışmaz", "çekirdeği cgroup v2 (unified hierarchy) ile başlatın; Ubuntu 24.04 varsayılanı v2'dir")
	} else {
		add(levelOK, "cgroup v2 var", "")
	}
	if hasSystemd {
		if out, err := e.Run("systemctl", "show", "netlab", "-p", "Delegate", "--value"); err == nil && strings.TrimSpace(out) == "no" {
			add(levelWarn, "netlab.service Delegate=yes değil: CPU tavanı çalışmaz", "install.sh/update.sh ile birimi yenileyin (`sudo ./deploy/install.sh`)")
		}
	}
}

// checkNetem çekirdekte sch_netem desteğini denetler (yalnızca uyarı verir).
func checkNetem(e env, add func(level int, msg, fix string)) {
	const loadHint = "`sudo modprobe sch_netem` (kalıcı: `echo sch_netem | sudo tee /etc/modules-load.d/netlab.conf`)"
	if _, err := e.Stat("/sys/module/sch_netem"); err == nil {
		add(levelOK, "sch_netem (netem) çekirdek modülü yüklü", "")
		return
	}
	if e.ReadGzip != nil {
		if b, err := e.ReadGzip("/proc/config.gz"); err == nil {
			for _, ln := range strings.Split(string(b), "\n") {
				switch strings.TrimSpace(ln) {
				case "CONFIG_NET_SCH_NETEM=y":
					add(levelOK, "netem çekirdeğe gömülü (CONFIG_NET_SCH_NETEM=y)", "")
					return
				case "CONFIG_NET_SCH_NETEM=m":
					add(levelWarn, "sch_netem modülü şu an yüklü değil (CONFIG_NET_SCH_NETEM=m): link bozma (gecikme/kayıp) için gerekir", "modprobe sch_netem ile yüklenebilir: "+loadHint)
					return
				}
			}
		}
	}
	if e.Glob != nil && e.KernelRel != nil {
		if rel := e.KernelRel(); rel != "" {
			if m, err := e.Glob("/lib/modules/" + rel + "/kernel/net/sched/sch_netem.ko*"); err == nil && len(m) > 0 {
				add(levelWarn, "sch_netem modülü kurulu ama yüklü değil ("+m[0]+"): link bozma (gecikme/kayıp) için gerekir", "modprobe sch_netem ile yüklenebilir: "+loadHint)
				return
			}
		}
	}
	add(levelWarn, "link bozma (gecikme/kayıp) çalışmaz: çekirdekte sch_netem yok", "Ubuntu'da linux-modules-extra-$(uname -r) paketini kurun: `sudo apt install linux-modules-extra-$(uname -r)`; ardından `sudo modprobe sch_netem`")
}
