package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/config"
	"github.com/stewieko-lgtm/netlab/internal/netplumb"
	"github.com/stewieko-lgtm/netlab/internal/runtime/docker"
)

type check struct {
	ok       bool
	required bool // false: yalnızca bilgi
	msg      string
}

// cmdDoctor ortamı denetler (Adım 10'da genişletilecek).
func cmdDoctor(args []string, stdout, stderr io.Writer) int {
	fs, path := commonFlags("doctor", stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cfg, cerr := config.Load(*path)
	var checks []check
	add := func(ok, required bool, msg string) { checks = append(checks, check{ok, required, msg}) }

	// yapılandırma
	switch {
	case errors.Is(cerr, os.ErrNotExist):
		add(false, true, fmt.Sprintf("Yapılandırma dosyası yok (%s): `netlab passwd` ile parola ayarlayın", *path))
	case cerr != nil:
		add(false, true, "Yapılandırma okunamadı: "+cerr.Error())
	case cfg.PasswordHash == "":
		add(false, true, "Parola ayarlanmamış: `netlab passwd` çalıştırın")
	default:
		add(true, true, "Yapılandırma ve parola tamam ("+*path+")")
	}

	if os.Geteuid() == 0 {
		add(true, true, "root olarak çalışıyor")
	} else {
		add(false, true, "root değil: ağ ad alanları ve konteynerler için root gerekir (sudo ile çalıştırın)")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	switch cfg.Runtime {
	case config.RuntimeDocker:
		if err := docker.New("").Ping(ctx); err != nil {
			add(false, true, "Docker'a ulaşılamıyor ("+docker.DefaultSocket+"): "+err.Error())
		} else {
			add(true, true, "Docker erişilebilir")
		}
	case config.RuntimeNetns:
		if p, err := exec.LookPath("nsenter"); err != nil {
			add(false, true, "netns runtime için nsenter bulunamadı (util-linux kurun)")
		} else {
			add(true, true, "netns runtime hazır (nsenter: "+p+")")
		}
	}

	if _, err := os.Stat("/dev/kvm"); err == nil {
		add(true, false, "/dev/kvm var (ileride QEMU cihazları hızlanır) — bilgi")
	} else {
		add(false, false, "/dev/kvm yok (şimdilik gerekmez; QEMU cihazları yavaş çalışır) — bilgi")
	}

	if b, err := os.ReadFile("/proc/sys/net/ipv4/ip_forward"); err != nil {
		add(false, false, "ip_forward okunamadı: "+err.Error()+" — bilgi")
	} else if strings.TrimSpace(string(b)) == "1" {
		add(true, false, "net.ipv4.ip_forward açık — bilgi")
	} else {
		add(false, false, "net.ipv4.ip_forward kapalı (İnternet düğümü deploy edilince netlab açar, yıkınca geri alır) — bilgi")
	}

	for _, bin := range []string{"nft", "dnsmasq"} {
		if p, err := exec.LookPath(bin); err != nil {
			add(false, true, bin+" bulunamadı: İnternet düğümü için kurun (apt install "+bin+")")
		} else {
			add(true, true, bin+" var ("+p+")")
		}
	}

	if w := netplumb.FirewallWarning(); w != "" {
		add(false, true, w)
	} else {
		add(true, true, "Güvenlik duvarı: switch trafiği için engel yok (FORWARD/DOCKER-USER)")
	}

	failed := 0
	for _, c := range checks {
		mark := "✓"
		if !c.ok {
			mark = "✗"
			if c.required {
				failed++
			}
		}
		fmt.Fprintf(stdout, "%s %s\n", mark, c.msg)
	}
	if failed > 0 {
		fmt.Fprintf(stdout, "\n%d zorunlu denetim başarısız.\n", failed)
		return 1
	}
	fmt.Fprintln(stdout, "\nHer şey yolunda.")
	return 0
}
