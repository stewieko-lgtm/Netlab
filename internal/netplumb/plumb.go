package netplumb

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"regexp"
	"strings"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netns"
)

// Tüm işlemler netlink.Handle ile hedef netns'te soket açar; bu yüzden
// iş parçacığının netns'ini değiştirmeye (setns) gerek yoktur.

func nsHandle(ns netns.NsHandle) (*netlink.Handle, error) {
	h, err := netlink.NewHandleAt(ns)
	if err != nil {
		return nil, fmt.Errorf("netns handle: %w", err)
	}
	return h, nil
}

var nameRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,15}$`)

func checkName(name string) error {
	if !nameRe.MatchString(name) {
		return fmt.Errorf("arayüz adı %q geçersiz (1-%d karakter; harf, rakam, '_', '.', '-')", name, maxIfName)
	}
	return nil
}

// CreateVethPair host netns'te hostNameA/hostNameB geçici adlarıyla veth çifti
// oluşturur, uçları nsA/nsB'ye taşır, içeride ifA/ifB adına çevirir ve up yapar.
func CreateVethPair(nsA netns.NsHandle, ifA string, nsB netns.NsHandle, ifB string, hostNameA, hostNameB string) (err error) {
	for _, n := range []string{ifA, ifB, hostNameA, hostNameB} {
		if err := checkName(n); err != nil {
			return err
		}
	}
	if hostNameA == hostNameB {
		return errors.New("geçici adlar farklı olmalı")
	}
	veth := &netlink.Veth{LinkAttrs: netlink.LinkAttrs{Name: hostNameA}, PeerName: hostNameB}
	if err := netlink.LinkAdd(veth); err != nil {
		return fmt.Errorf("veth %s/%s oluşturulamadı: %w", hostNameA, hostNameB, err)
	}
	defer func() {
		if err != nil {
			// Uç hâlâ host'ta ise sil (peer de gider).
			if l, e := netlink.LinkByName(hostNameA); e == nil {
				_ = netlink.LinkDel(l)
			} else if l, e := netlink.LinkByName(hostNameB); e == nil {
				_ = netlink.LinkDel(l)
			}
		}
	}()
	if err = moveRenameUp(hostNameA, nsA, ifA); err != nil {
		return err
	}
	if err = moveRenameUp(hostNameB, nsB, ifB); err != nil {
		// A ucu taşındı; silmek için içeride ara.
		if h, e := nsHandle(nsA); e == nil {
			if l, e := h.LinkByName(ifA); e == nil {
				_ = h.LinkDel(l)
			}
			h.Close()
		}
		return err
	}
	return nil
}

// moveRenameUp host'taki hostName arayüzünü ns'e taşır, ifName yapar ve up eder.
func moveRenameUp(hostName string, ns netns.NsHandle, ifName string) error {
	l, err := netlink.LinkByName(hostName)
	if err != nil {
		return fmt.Errorf("%s bulunamadı: %w", hostName, err)
	}
	if err := netlink.LinkSetNsFd(l, int(ns)); err != nil {
		return fmt.Errorf("%s netns'e taşınamadı: %w", hostName, err)
	}
	h, err := nsHandle(ns)
	if err != nil {
		return err
	}
	defer h.Close()
	l, err = h.LinkByName(hostName)
	if err != nil {
		return fmt.Errorf("%s taşıma sonrası bulunamadı: %w", hostName, err)
	}
	if hostName != ifName {
		if err := h.LinkSetName(l, ifName); err != nil {
			return fmt.Errorf("%s -> %s yeniden adlandırılamadı: %w", hostName, ifName, err)
		}
	}
	l, err = h.LinkByName(ifName)
	if err != nil {
		return err
	}
	if err := h.LinkSetUp(l); err != nil {
		return fmt.Errorf("%s up yapılamadı: %w", ifName, err)
	}
	return nil
}

// CreateBridge host netns'te bridge oluşturur (STP kapalı, up).
func CreateBridge(name string) error {
	if err := checkName(name); err != nil {
		return err
	}
	br := &netlink.Bridge{LinkAttrs: netlink.LinkAttrs{Name: name}}
	if err := netlink.LinkAdd(br); err != nil {
		return fmt.Errorf("bridge %s oluşturulamadı: %w", name, err)
	}
	fail := func(err error) error {
		if l, e := netlink.LinkByName(name); e == nil {
			_ = netlink.LinkDel(l)
		}
		return err
	}
	// STP çekirdekte varsayılan kapalıdır; yine de açıkça kapat.
	if err := os.WriteFile("/sys/class/net/"+name+"/bridge/stp_state", []byte("0"), 0o644); err != nil {
		return fail(fmt.Errorf("bridge %s STP kapatılamadı: %w", name, err))
	}
	l, err := netlink.LinkByName(name)
	if err != nil {
		return fail(err)
	}
	if err := netlink.LinkSetUp(l); err != nil {
		return fail(fmt.Errorf("bridge %s up yapılamadı: %w", name, err))
	}
	if err := bridgeAllowAdd(name); err != nil {
		_ = bridgeAllowRemove(name)
		return fail(fmt.Errorf("bridge %s güvenlik duvarı kuralları eklenemedi: %w", name, err))
	}
	return nil
}

// AttachToBridge ns içinde ifInNs adlı uç, host'ta hostSide adlı uç olacak şekilde
// veth oluşturur; host ucunu bridge'e bağlar ve up yapar.
func AttachToBridge(bridge string, ns netns.NsHandle, ifInNs string, hostSide string) (err error) {
	if err := checkName(ifInNs); err != nil {
		return err
	}
	if err := checkName(hostSide); err != nil {
		return err
	}
	br, err := netlink.LinkByName(bridge)
	if err != nil {
		return fmt.Errorf("bridge %s bulunamadı: %w", bridge, err)
	}
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return err
	}
	tmp := NamePrefix + "t" + hex.EncodeToString(b[:]) // <=15, önekli
	veth := &netlink.Veth{LinkAttrs: netlink.LinkAttrs{Name: hostSide}, PeerName: tmp}
	if err := netlink.LinkAdd(veth); err != nil {
		return fmt.Errorf("veth %s oluşturulamadı: %w", hostSide, err)
	}
	defer func() {
		if err != nil {
			if l, e := netlink.LinkByName(hostSide); e == nil {
				_ = netlink.LinkDel(l)
			}
		}
	}()
	if err = moveRenameUp(tmp, ns, ifInNs); err != nil {
		return err
	}
	l, err := netlink.LinkByName(hostSide)
	if err != nil {
		return err
	}
	if err = netlink.LinkSetMaster(l, br); err != nil {
		return fmt.Errorf("%s bridge %s'e bağlanamadı: %w", hostSide, bridge, err)
	}
	if err = netlink.LinkSetUp(l); err != nil {
		return fmt.Errorf("%s up yapılamadı: %w", hostSide, err)
	}
	return nil
}

// SetAddr ns içindeki ifName arayüzüne cidr adresini atar.
func SetAddr(ns netns.NsHandle, ifName, cidr string) error {
	addr, err := netlink.ParseAddr(cidr)
	if err != nil {
		return fmt.Errorf("cidr %q geçersiz: %w", cidr, err)
	}
	h, err := nsHandle(ns)
	if err != nil {
		return err
	}
	defer h.Close()
	l, err := h.LinkByName(ifName)
	if err != nil {
		return fmt.Errorf("%s bulunamadı: %w", ifName, err)
	}
	if err := h.AddrReplace(l, addr); err != nil {
		return fmt.Errorf("%s adresi %s atanamadı: %w", ifName, cidr, err)
	}
	return nil
}

// SetDefaultRoute ns içinde gw üzerinden varsayılan rotayı kurar.
func SetDefaultRoute(ns netns.NsHandle, gw string) error {
	ip := net.ParseIP(gw)
	if ip == nil {
		return fmt.Errorf("gateway %q geçersiz", gw)
	}
	h, err := nsHandle(ns)
	if err != nil {
		return err
	}
	defer h.Close()
	if err := h.RouteReplace(&netlink.Route{Gw: ip}); err != nil {
		return fmt.Errorf("varsayılan rota (%s) kurulamadı: %w", gw, err)
	}
	return nil
}

// UplinkInterface 1.1.1.1 için çıkış arayüzünün adını döner.
func UplinkInterface() (string, error) {
	routes, err := netlink.RouteGet(net.ParseIP("1.1.1.1"))
	if err != nil {
		return "", fmt.Errorf("uplink rotası bulunamadı: %w", err)
	}
	if len(routes) == 0 {
		return "", errors.New("uplink rotası bulunamadı")
	}
	l, err := netlink.LinkByIndex(routes[0].LinkIndex)
	if err != nil {
		return "", err
	}
	return l.Attrs().Name, nil
}

// Teardown host netns'te prefix ile başlayan tüm link/bridge'leri siler; comment'i
// prefix ile başlayan nft kurallarını ve DOCKER-USER kurallarını kaldırır
// (netlab tablosunda kural kalmazsa tablo da silinir). ip_forward'a dokunmaz:
// o, InternetHandle.Close ile geri alınır. Close çağrılmadan Teardown
// ip_forward'ı geri yüklemez; normal akış Close -> Teardown'dır. Bu lab'ın
// artakalan dnsmasq süreçleri (--interface=<önek...>) de sonlandırılır.
// prefix, güvenlik için NamePrefix ile başlamalı, geçerli ad karakterlerinden
// oluşmalı ve en az Namer.Prefix() uzunluğunda (minPrefixLen) olmalıdır; böylece
// "nl" gibi kısa bir önek başka lab'ların kaynaklarını silemez.
func Teardown(prefix string) error {
	if !strings.HasPrefix(prefix, NamePrefix) || !nameRe.MatchString(prefix) {
		return fmt.Errorf("önek %q %q ile başlamalı", prefix, NamePrefix)
	}
	if len(prefix) < minPrefixLen {
		return fmt.Errorf("önek %q çok kısa (en az %d karakter)", prefix, minPrefixLen)
	}
	var errs []error
	killDnsmasq(prefix)
	links, err := netlink.LinkList()
	if err != nil {
		return err
	}
	for _, l := range links {
		name := l.Attrs().Name
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		if err := netlink.LinkDel(l); err != nil && !errors.Is(err, os.ErrNotExist) {
			// Veth'in peer'i ile birlikte silinmiş olabilir.
			if _, e := netlink.LinkByName(name); e == nil {
				errs = append(errs, fmt.Errorf("%s silinemedi: %w", name, err))
			}
		}
	}
	byPrefix := func(c string) bool { return strings.HasPrefix(c, prefix) }
	fwMu.Lock()
	defer fwMu.Unlock()
	if err := dockerUserRemove(byPrefix); err != nil {
		errs = append(errs, err)
	}
	if err := nftDeleteRules(byPrefix); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}
