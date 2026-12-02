package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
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
		DockerPing:  d.Ping,
		HasImage:    d.HasImage,
		Uplink:      netplumb.UplinkInterface,
		FWWarning:   netplumb.FirewallWarning,
		DialTimeout: net.DialTimeout,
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

	// /dev/kvm
	if _, err := e.Stat("/dev/kvm"); err == nil {
		add(levelOK, "/dev/kvm var (ileride VM imajları hızlı çalışır) — bilgi", "")
	} else {
		add(levelOK, "/dev/kvm yok: Aşama 1 için gerekmez; ileride VM imajları için VMware'de VT-x/EPT'yi açın (docs/vmware-hazirlik.md) — bilgi", "")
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
