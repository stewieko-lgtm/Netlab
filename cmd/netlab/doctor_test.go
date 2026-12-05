package main

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/stewieko-lgtm/netlab/internal/config"
)

type fakeFI struct{ mode os.FileMode }

func (f fakeFI) Name() string       { return "x" }
func (f fakeFI) Size() int64        { return 0 }
func (f fakeFI) Mode() fs.FileMode  { return f.mode }
func (f fakeFI) ModTime() time.Time { return time.Time{} }
func (f fakeFI) IsDir() bool        { return false }
func (f fakeFI) Sys() any           { return nil }

// healthyEnv her şeyin yolunda olduğu sahte ortamdır.
func healthyEnv(t *testing.T) (env, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	h, _ := bcrypt.GenerateFromPassword([]byte("parola-123"), bcrypt.MinCost)
	cfg := config.Defaults()
	cfg.PasswordHash = string(h)
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	return env{
		Geteuid: func() int { return 0 },
		ReadFile: func(p string) ([]byte, error) {
			if p == "/proc/meminfo" {
				return []byte("MemTotal:       16384000 kB\nMemFree: 1 kB\n"), nil
			}
			switch p {
			case "/proc/swaps":
				return []byte("Filename\tType\tSize\tUsed\tPriority\n/dev/zram0\tpartition\t8192\t0\t100\n"), nil
			case "/sys/kernel/mm/ksm/pages_sharing":
				return []byte("262144\n"), nil
			}
			return []byte("1\n"), nil
		},
		Stat: func(p string) (os.FileInfo, error) {
			if p == path {
				return os.Stat(p)
			}
			if p == "/run/systemd/system" {
				return fakeFI{}, nil
			}
			switch p {
			case "/sys/fs/cgroup/cgroup.controllers", "/sys/module/sch_netem", "/dev/kvm", "/dev/net/tun", "/usr/share/OVMF/OVMF_CODE_4M.fd", "/usr/share/OVMF/OVMF_VARS_4M.fd":
				return fakeFI{}, nil
			}
			return nil, os.ErrNotExist // wireless, imaj dizini yok
		},
		LookPath: func(b string) (string, error) { return "/usr/bin/" + b, nil },
		Run: func(_ string, args ...string) (string, error) {
			if len(args) > 0 && args[0] == "show" {
				return "yes\n", nil
			}
			return "active\n", nil
		},
		DockerPing: func(context.Context) error { return nil },
		HasImage:   func(context.Context, string) (bool, error) { return true, nil },
		Uplink:     func() (string, error) { return "ens33", nil },
		FWWarning:  func() string { return "" },
		DialTimeout: func(_, addr string, _ time.Duration) (net.Conn, error) {
			c, _ := net.Pipe()
			return c, nil
		},
		Listen:    func(string) error { return errors.New("kullanımda") },
		OpenRW:    func(string) error { return nil },
		FreeBytes: func(string) (uint64, error) { return 100 << 30, nil },
		ReadGzip:  func(string) ([]byte, error) { return nil, os.ErrNotExist },
		Glob:      func(string) ([]string, error) { return nil, nil },
		KernelRel: func() string { return "6.8.0-test" },
	}, path
}

func doctorOut(t *testing.T, e env, path string) (string, int) {
	t.Helper()
	var b bytes.Buffer
	code := runDoctor(e, path, &b)
	return b.String(), code
}

func TestDoctorHealthy(t *testing.T) {
	e, path := healthyEnv(t)
	out, code := doctorOut(t, e, path)
	if code != 0 || strings.Contains(out, "✗") {
		t.Fatalf("beklenmedik: %d\n%s", code, out)
	}
	for _, s := range []string{"root olarak", "Parola tanımlı", "izinleri 0600", "Docker API erişilebilir",
		"netlab/alpine-pc:latest imajı var", "dnsmasq var", "ip_forward", "Uplink arayüzü ens33", "İnternete çıkış var", "qemu-img var", "OVMF (UEFI firmware) var", "/dev/kvm var ve erişilebilir", "KVM nested etkin", "/dev/net/tun var", "sch_netem (netem) çekirdek modülü yüklü", "boş alan var", "Toplam bellek: 15.6 GiB", "dinliyor", "Her şey yolunda"} {
		if !strings.Contains(out, s) {
			t.Errorf("çıktıda %q yok:\n%s", s, out)
		}
	}
}

func TestDoctorNoOVMF(t *testing.T) {
	e, path := healthyEnv(t)
	st := e.Stat
	e.Stat = func(p string) (os.FileInfo, error) {
		if strings.Contains(p, "OVMF") || strings.Contains(p, "ovmf") {
			return nil, os.ErrNotExist
		}
		return st(p)
	}
	out, code := doctorOut(t, e, path)
	if code != 0 || !strings.Contains(out, "⚠ OVMF (UEFI firmware) bulunamadı: UEFI isteyen cihazlar (Nexus 9000v vb.) çalışmaz") || !strings.Contains(out, "apt install ovmf") {
		t.Fatalf("uyarı yok: %d\n%s", code, out)
	}
}

func TestDoctorFailures(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(e *env, path string)
		want   []string
		code   int
	}{
		{"root değil", func(e *env, _ string) { e.Geteuid = func() int { return 1000 } }, []string{"✗ root değil", "sudo netlab doctor"}, 1},
		{"docker kapalı", func(e *env, _ string) {
			e.DockerPing = func(context.Context) error { return errors.New("bağlanamadı") }
		}, []string{"✗ Docker API'sine ulaşılamıyor", "systemctl enable --now docker"}, 1},
		{"imaj yok", func(e *env, _ string) { e.HasImage = func(context.Context, string) (bool, error) { return false, nil } },
			[]string{"✗ netlab/frr-router:latest imajı yok", "images/build.sh"}, 1},
		{"dnsmasq yok", func(e *env, _ string) {
			e.LookPath = func(b string) (string, error) {
				if b == "dnsmasq" {
					return "", errors.New("yok")
				}
				return "/usr/bin/" + b, nil
			}
		}, []string{"✗ dnsmasq bulunamadı", "dnsmasq-base"}, 1},
		{"güvenlik duvarı", func(e *env, _ string) { e.FWWarning = func() string { return "FORWARD DROP uyarısı" } },
			[]string{"✗ FORWARD DROP uyarısı", "restart docker"}, 1},
		{"izin", func(_ *env, p string) { _ = os.Chmod(p, 0o644) }, []string{"✗ Yapılandırma izinleri 0644", "chmod 600"}, 1},
		{"parola yok", func(_ *env, p string) {
			c, _ := config.Load(p)
			c.PasswordHash = ""
			_ = config.Save(p, c)
		}, []string{"✗ Web arayüzü parolası ayarlanmamış"}, 1},
		{"config yok", func(_ *env, p string) { _ = os.Remove(p) }, []string{"✗ Yapılandırma dosyası yok"}, 1},
		{"port dolu başkasında", func(e *env, _ string) {
			e.DialTimeout = func(_, addr string, _ time.Duration) (net.Conn, error) {
				if strings.HasPrefix(addr, "127.0.0.1:") {
					return nil, errors.New("reddedildi")
				}
				c, _ := net.Pipe()
				return c, nil
			}
		}, []string{"✗ 0.0.0.0:8080 adresi kullanılamıyor", "ss -ltnp"}, 1},
		{"systemd yok", func(e *env, _ string) {
			st := e.Stat
			e.Stat = func(p string) (os.FileInfo, error) {
				if p == "/run/systemd/system" {
					return nil, os.ErrNotExist
				}
				return st(p)
			}
			e.DockerPing = func(context.Context) error { return errors.New("kapalı") }
		}, []string{"✗ Docker API'sine ulaşılamıyor", "dockerd &"}, 1},
		// uyarılar çıkış kodunu etkilemez
		{"internet yok", func(e *env, _ string) {
			e.DialTimeout = func(_, addr string, _ time.Duration) (net.Conn, error) {
				if strings.HasPrefix(addr, "1.1.1.1") {
					return nil, errors.New("zaman aşımı")
				}
				c, _ := net.Pipe()
				return c, nil
			}
		}, []string{"⚠ İnternete çıkış yok"}, 0},
		{"uplink yok", func(e *env, _ string) { e.Uplink = func() (string, error) { return "", errors.New("rota yok") } },
			[]string{"⚠ Uplink"}, 0},
		{"servis dinlemiyor", func(e *env, _ string) { e.Listen = func(string) error { return nil } },
			[]string{"⚠ NetLab şu an", "journalctl -u netlab"}, 0},
		{"qemu yok", func(e *env, _ string) {
			e.LookPath = func(b string) (string, error) {
				if strings.HasPrefix(b, "qemu") {
					return "", errors.New("yok")
				}
				return "/usr/bin/" + b, nil
			}
		}, []string{"⚠ qemu-system-x86_64 bulunamadı", "⚠ qemu-img bulunamadı", "sudo apt install qemu-system-x86 qemu-utils"}, 0},
		{"day0 araçları yok", func(e *env, _ string) {
			e.LookPath = func(b string) (string, error) {
				switch b {
				case "genisoimage", "mkisofs", "xorriso", "mkfs.vfat", "/usr/sbin/mkfs.vfat", "mcopy":
					return "", errors.New("yok")
				}
				return "/usr/bin/" + b, nil
			}
		}, []string{"⚠ genisoimage (mkisofs/xorriso) bulunamadı", "⚠ mkfs.vfat/mcopy bulunamadı", "dosfstools mtools"}, 0},
		{"kvm yok", func(e *env, _ string) {
			st := e.Stat
			e.Stat = func(p string) (os.FileInfo, error) {
				if p == "/dev/kvm" {
					return nil, os.ErrNotExist
				}
				return st(p)
			}
		}, []string{"⚠ /dev/kvm yok: KVM yok — sanal sunucuda iç içe sanallaştırma", "vJunos/vSRX çalışmaz"}, 0},
		{"kvm erişilemez", func(e *env, _ string) { e.OpenRW = func(string) error { return errors.New("izin yok") } },
			[]string{"⚠ /dev/kvm okunamıyor/yazılamıyor", "kvm grubuna"}, 0},
		{"nested kapalı", func(e *env, _ string) {
			rf := e.ReadFile
			e.ReadFile = func(p string) ([]byte, error) {
				if strings.HasSuffix(p, "/nested") {
					return []byte("N\n"), nil
				}
				return rf(p)
			}
		}, []string{"⚠ KVM nested kapalı (N)", "nested=Y gerekir"}, 0},
		{"nested amd", func(e *env, _ string) {
			rf := e.ReadFile
			e.ReadFile = func(p string) ([]byte, error) {
				switch {
				case strings.Contains(p, "kvm_intel"):
					return nil, os.ErrNotExist
				case strings.Contains(p, "kvm_amd"):
					return []byte("0\n"), nil
				}
				return rf(p)
			}
		}, []string{"⚠ KVM nested kapalı (0)"}, 0},
		{"tun yok", func(e *env, _ string) {
			st := e.Stat
			e.Stat = func(p string) (os.FileInfo, error) {
				if p == "/dev/net/tun" {
					return nil, os.ErrNotExist
				}
				return st(p)
			}
		}, []string{"⚠ /dev/net/tun yok", "modprobe tun"}, 0},
		{"disk 10 GiB", func(e *env, _ string) { e.FreeBytes = func(string) (uint64, error) { return 10 << 30, nil } },
			[]string{"⚠ İmaj dizininde", "<20 GiB"}, 0},
		{"disk 2 GiB", func(e *env, _ string) { e.FreeBytes = func(string) (uint64, error) { return 2 << 30, nil } },
			[]string{"⚠ İmaj dizininde", "<5 GiB"}, 0},
		{"kablosuz", func(e *env, _ string) {
			st := e.Stat
			e.Stat = func(p string) (os.FileInfo, error) {
				if strings.HasSuffix(p, "/wireless") {
					return fakeFI{}, nil
				}
				return st(p)
			}
		}, []string{"(kablosuz): WiFi köprülenemez, NAT kullanılıyor"}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e, path := healthyEnv(t)
			tc.mutate(&e, path)
			out, code := doctorOut(t, e, path)
			if code != tc.code {
				t.Errorf("çıkış kodu %d, beklenen %d\n%s", code, tc.code, out)
			}
			for _, s := range tc.want {
				if !strings.Contains(out, s) {
					t.Errorf("çıktıda %q yok:\n%s", s, out)
				}
			}
		})
	}
}

func TestDoctorNetem(t *testing.T) {
	noMod := func(e *env) {
		st := e.Stat
		e.Stat = func(p string) (os.FileInfo, error) {
			if p == "/sys/module/sch_netem" {
				return nil, os.ErrNotExist
			}
			return st(p)
		}
	}
	cases := []struct {
		name   string
		mutate func(e *env)
		want   []string
		absent string
	}{
		{"modül yüklü", func(e *env) {}, []string{"✓ sch_netem (netem) çekirdek modülü yüklü"}, "⚠ sch_netem"},
		{"config=y", func(e *env) {
			noMod(e)
			e.ReadGzip = func(string) ([]byte, error) { return []byte("# x\nCONFIG_NET_SCH_NETEM=y\n"), nil }
		}, []string{"✓ netem çekirdeğe gömülü"}, "⚠"},
		{"config=m", func(e *env) {
			noMod(e)
			e.ReadGzip = func(string) ([]byte, error) { return []byte("CONFIG_NET_SCH_NETEM=m\n"), nil }
		}, []string{"⚠ sch_netem modülü şu an yüklü değil", "modprobe sch_netem"}, ""},
		{"ko bulundu", func(e *env) {
			noMod(e)
			e.Glob = func(p string) ([]string, error) {
				if !strings.Contains(p, "/lib/modules/6.8.0-test/") || !strings.HasSuffix(p, "sch_netem.ko*") {
					t.Errorf("beklenmeyen glob %q", p)
				}
				return []string{"/lib/modules/6.8.0-test/kernel/net/sched/sch_netem.ko.zst"}, nil
			}
		}, []string{"⚠ sch_netem modülü kurulu ama yüklü değil", "sch_netem.ko.zst", "modprobe sch_netem"}, ""},
		{"hiçbiri yok", func(e *env) { noMod(e) },
			[]string{"⚠ link bozma (gecikme/kayıp) çalışmaz: çekirdekte sch_netem yok", "linux-modules-extra-$(uname -r)"}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e, path := healthyEnv(t)
			c.mutate(&e)
			out, code := doctorOut(t, e, path)
			if code != 0 || strings.Contains(out, "✗") {
				t.Fatalf("netem uyarı düzeyinde olmalı (çıkış %d):\n%s", code, out)
			}
			for _, w := range c.want {
				if !strings.Contains(out, w) {
					t.Errorf("çıktıda %q yok:\n%s", w, out)
				}
			}
			if c.absent != "" && strings.Contains(out, c.absent) {
				t.Errorf("çıktıda %q olmamalı:\n%s", c.absent, out)
			}
		})
	}
}

func TestDoctorMemtune(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(e *env)
		want   []string
		absent string
	}{
		{"sağlıklı", func(e *env) {}, []string{"✓ KSM açık, tasarruf 1.0 GiB", "✓ zram swap etkin", "✓ cgroup v2 var"}, "⚠"},
		{"KSM kapalı", func(e *env) {
			rf := e.ReadFile
			e.ReadFile = func(p string) ([]byte, error) {
				if p == "/sys/kernel/mm/ksm/run" {
					return []byte("0\n"), nil
				}
				return rf(p)
			}
		}, []string{"⚠ KSM kapalı", "sudo ./deploy/install.sh"}, "KSM açık"},
		{"swap yok", func(e *env) {
			rf := e.ReadFile
			e.ReadFile = func(p string) ([]byte, error) {
				if p == "/proc/swaps" {
					return []byte("Filename\tType\tSize\tUsed\tPriority\n"), nil
				}
				return rf(p)
			}
		}, []string{"⚠ Swap yok"}, "zram swap etkin"},
		{"zram yok", func(e *env) {
			rf := e.ReadFile
			e.ReadFile = func(p string) ([]byte, error) {
				if p == "/proc/swaps" {
					return []byte("Filename\tType\tSize\tUsed\tPriority\n/swap.img\tfile\t8192\t0\t-2\n"), nil
				}
				return rf(p)
			}
		}, []string{"⚠ zram swap yok"}, "zram swap etkin"},
		{"cgroup v2 yok", func(e *env) {
			st := e.Stat
			e.Stat = func(p string) (os.FileInfo, error) {
				if p == "/sys/fs/cgroup/cgroup.controllers" {
					return nil, os.ErrNotExist
				}
				return st(p)
			}
		}, []string{"⚠ cgroup v2 yok: CPU tavanı çalışmaz"}, ""},
		{"Delegate=no", func(e *env) {
			run := e.Run
			e.Run = func(name string, args ...string) (string, error) {
				if len(args) > 0 && args[0] == "show" {
					return "no\n", nil
				}
				return run(name, args...)
			}
		}, []string{"⚠ netlab.service Delegate=yes değil", "install.sh/update.sh ile birimi yenileyin"}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e, path := healthyEnv(t)
			c.mutate(&e)
			out, code := doctorOut(t, e, path)
			if code != 0 || strings.Contains(out, "✗") {
				t.Fatalf("uyarı düzeyinde olmalı (çıkış %d):\n%s", code, out)
			}
			for _, w := range c.want {
				if !strings.Contains(out, w) {
					t.Errorf("çıktıda %q yok:\n%s", w, out)
				}
			}
			if c.absent != "" && strings.Contains(out, c.absent) {
				t.Errorf("çıktıda %q olmamalı:\n%s", c.absent, out)
			}
		})
	}
}
