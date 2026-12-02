package netplumb

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netns"
)

var sysctlKeyRe = regexp.MustCompile(`^[a-z0-9_]+(\.[a-z0-9_]+)+$`)

// SetSysctl ns içinde /proc/sys altındaki bir ayarı yazar (ör. "net.ipv4.ip_forward", "1").
// /proc/sys/net yazan sürecin ağ ad alanına bağlı olduğundan iş parçacığı kilitlenip
// setns yapılır; iş bittiğinde asıl ns'e dönülür (dönülemezse iş parçacığı atılır).
func SetSysctl(ns netns.NsHandle, key, val string) error {
	if !sysctlKeyRe.MatchString(key) {
		return fmt.Errorf("sysctl anahtarı %q geçersiz", key)
	}
	path := "/proc/sys/" + strings.ReplaceAll(key, ".", "/")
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
		if e := netns.Set(ns); e != nil {
			err = fmt.Errorf("netns'e geçilemedi: %w", e)
			runtime.UnlockOSThread()
			return
		}
		err = os.WriteFile(path, []byte(val), 0o644)
		if netns.Set(orig) == nil {
			runtime.UnlockOSThread()
		}
	}()
	<-done
	if err != nil {
		return fmt.Errorf("sysctl %s=%s yazılamadı: %w", key, val, err)
	}
	return nil
}

// ConnectBridges host netns'te iki bridge'i bir veth çiftiyle bağlar (uçlar
// nameA/nameB, ilgili bridge'e bağlı ve up).
func ConnectBridges(bridgeA, nameA, bridgeB, nameB string) (err error) {
	for _, n := range []string{bridgeA, bridgeB, nameA, nameB} {
		if err := checkName(n); err != nil {
			return err
		}
	}
	if nameA == nameB {
		return errors.New("veth uç adları farklı olmalı")
	}
	brA, err := netlink.LinkByName(bridgeA)
	if err != nil {
		return fmt.Errorf("bridge %s bulunamadı: %w", bridgeA, err)
	}
	brB, err := netlink.LinkByName(bridgeB)
	if err != nil {
		return fmt.Errorf("bridge %s bulunamadı: %w", bridgeB, err)
	}
	if err := netlink.LinkAdd(&netlink.Veth{LinkAttrs: netlink.LinkAttrs{Name: nameA}, PeerName: nameB}); err != nil {
		return fmt.Errorf("veth %s/%s oluşturulamadı: %w", nameA, nameB, err)
	}
	defer func() {
		if err != nil {
			if l, e := netlink.LinkByName(nameA); e == nil {
				_ = netlink.LinkDel(l)
			}
		}
	}()
	for _, p := range []struct {
		name string
		br   netlink.Link
	}{{nameA, brA}, {nameB, brB}} {
		l, e := netlink.LinkByName(p.name)
		if e != nil {
			return e
		}
		if err = netlink.LinkSetMaster(l, p.br); err != nil {
			return fmt.Errorf("%s bridge'e bağlanamadı: %w", p.name, err)
		}
		if err = netlink.LinkSetUp(l); err != nil {
			return fmt.Errorf("%s up yapılamadı: %w", p.name, err)
		}
	}
	return nil
}

var prefixRe = regexp.MustCompile(`^nl[0-9a-f]{8}`)

// KnownPrefixes host'ta görülen netlab lab öneklerini ("nl"+8 hex) döner:
// önekli linkler ile nft/DOCKER-USER kural yorumlarından toplanır. Süreç
// yeniden başladıktan sonra artık temizliği için kullanılır.
func KnownPrefixes() ([]string, error) {
	set := map[string]bool{}
	links, err := netlink.LinkList()
	if err != nil {
		return nil, err
	}
	for _, l := range links {
		if p := prefixRe.FindString(l.Attrs().Name); p != "" {
			set[p] = true
		}
	}
	collect := func(c string) bool {
		if p := prefixRe.FindString(c); p != "" {
			set[p] = true
		}
		return false
	}
	_ = nftDeleteRules(collect) // eşleşme hiç silmez; yalnızca tarar
	if dockerUserPresent() {
		_ = dockerUserRemove(collect)
	}
	out := make([]string, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	sort.Strings(out)
	return out, nil
}

// killDnsmasq komut satırı "--interface=<prefix...>" olan dnsmasq süreçlerini
// (ör. önceki netlab sürecinden artakalan) sonlandırır ve geçici dizinlerini siler.
func killDnsmasq(prefix string) {
	ents, err := os.ReadDir("/proc")
	if err != nil {
		return
	}
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, err := os.ReadFile("/proc/" + e.Name() + "/cmdline")
		if err != nil {
			continue
		}
		args := strings.Split(strings.TrimRight(string(b), "\x00"), "\x00")
		if len(args) == 0 || filepath.Base(args[0]) != "dnsmasq" {
			continue
		}
		match := false
		dir := ""
		for _, a := range args[1:] {
			if v, ok := strings.CutPrefix(a, "--interface="); ok && strings.HasPrefix(v, prefix) {
				match = true
			}
			if v, ok := strings.CutPrefix(a, "--pid-file="); ok {
				dir = filepath.Dir(v)
			}
		}
		if !match {
			continue
		}
		_ = syscall.Kill(pid, syscall.SIGTERM)
		for i := 0; i < 50; i++ {
			if syscall.Kill(pid, 0) != nil {
				break
			}
			time.Sleep(60 * time.Millisecond)
		}
		if syscall.Kill(pid, 0) == nil { // hâlâ yaşıyorsa (PID yeniden kullanımına karşı)
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
		if strings.Contains(dir, "netlab-dnsmasq-") {
			_ = os.RemoveAll(dir)
		}
	}
}
