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
		Geteuid:  func() int { return 0 },
		ReadFile: func(string) ([]byte, error) { return []byte("1\n"), nil },
		Stat: func(p string) (os.FileInfo, error) {
			if p == path {
				return os.Stat(p)
			}
			if p == "/run/systemd/system" {
				return fakeFI{}, nil
			}
			return nil, os.ErrNotExist // /dev/kvm, wireless yok
		},
		LookPath:   func(b string) (string, error) { return "/usr/bin/" + b, nil },
		Run:        func(string, ...string) (string, error) { return "active\n", nil },
		DockerPing: func(context.Context) error { return nil },
		HasImage:   func(context.Context, string) (bool, error) { return true, nil },
		Uplink:     func() (string, error) { return "ens33", nil },
		FWWarning:  func() string { return "" },
		DialTimeout: func(_, addr string, _ time.Duration) (net.Conn, error) {
			c, _ := net.Pipe()
			return c, nil
		},
		Listen: func(string) error { return errors.New("kullanımda") },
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
		"netlab/alpine-pc:latest imajı var", "dnsmasq var", "ip_forward", "Uplink arayüzü ens33", "İnternete çıkış var", "/dev/kvm yok", "dinliyor", "Her şey yolunda"} {
		if !strings.Contains(out, s) {
			t.Errorf("çıktıda %q yok:\n%s", s, out)
		}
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
