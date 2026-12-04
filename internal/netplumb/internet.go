package netplumb

import (
	"bytes"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/vishvananda/netlink"
)

var (
	handleRe  = regexp.MustCompile(`# handle (\d+)\s*$`)
	commentRe = regexp.MustCompile(`comment "([^"]*)"`)
)

const (
	nftTable      = "netlab"
	nftChain      = "postrouting"
	nftFwdChain   = "forward"
	ipForwardPath = "/proc/sys/net/ipv4/ip_forward"
	dockerUser    = "DOCKER-USER"
)

// ip_forward paket düzeyinde referans sayılır: ilk SetupInternet eski değeri
// saklar, son Close geri yükler.
var fwd struct {
	mu    sync.Mutex
	count int
	prev  string
}

func acquireForward() error {
	fwd.mu.Lock()
	defer fwd.mu.Unlock()
	if fwd.count == 0 {
		prev, err := os.ReadFile(ipForwardPath)
		if err != nil {
			return fmt.Errorf("ip_forward okunamadı: %w", err)
		}
		fwd.prev = strings.TrimSpace(string(prev))
		if err := os.WriteFile(ipForwardPath, []byte("1"), 0o644); err != nil {
			return fmt.Errorf("ip_forward açılamadı: %w", err)
		}
	}
	fwd.count++
	return nil
}

func releaseForward() error {
	fwd.mu.Lock()
	defer fwd.mu.Unlock()
	if fwd.count == 0 {
		return nil
	}
	fwd.count--
	if fwd.count == 0 && fwd.prev != "" && fwd.prev != "1" {
		if err := os.WriteFile(ipForwardPath, []byte(fwd.prev), 0o644); err != nil {
			return fmt.Errorf("ip_forward geri alınamadı: %w", err)
		}
	}
	return nil
}

// Docker iptables FORWARD politikasını DROP yapar ve nft'teki farklı bir
// tablodaki aynı hook zincirinde "accept" paketi kurtarmaz: herhangi bir
// zincir drop ederse paket düşer. Bu yüzden nft forward kurallarına ek olarak,
// iptables varsa ve DOCKER-USER zinciri mevcutsa (Docker kullanıcı kuralları
// için ayırır, her zaman FORWARD'dan önce işlenir) aynı iki kabul kuralı oraya
// da eklenir. Kurallar comment olarak bridge adını taşır.

func dockerUserRules(bridge string) [][]string {
	return [][]string{
		{"-i", bridge, "-m", "comment", "--comment", bridge, "-j", "ACCEPT"},
		{"-o", bridge, "-m", "conntrack", "--ctstate", "ESTABLISHED,RELATED", "-m", "comment", "--comment", bridge, "-j", "ACCEPT"},
	}
}

// dockerUserPresent iptables ve DOCKER-USER zinciri varsa true döner.
func dockerUserPresent() bool {
	if _, err := exec.LookPath("iptables"); err != nil {
		return false
	}
	return exec.Command("iptables", "-n", "-L", dockerUser).Run() == nil
}

func dockerUserAdd(bridge string) error {
	if !dockerUserPresent() {
		return nil
	}
	for _, r := range dockerUserRules(bridge) {
		if exec.Command("iptables", append([]string{"-C", dockerUser}, r...)...).Run() == nil {
			continue // zaten var
		}
		if out, err := exec.Command("iptables", append([]string{"-I", dockerUser}, r...)...).CombinedOutput(); err != nil {
			return fmt.Errorf("iptables %s kuralı eklenemedi: %w: %s", dockerUser, err, strings.TrimSpace(string(out)))
		}
	}
	return nil
}

// dockerUserRemove DOCKER-USER'daki, comment'i match'e uyan kuralları siler.
func dockerUserRemove(match func(comment string) bool) error {
	if !dockerUserPresent() {
		return nil
	}
	out, err := exec.Command("iptables", "-S", dockerUser).Output()
	if err != nil {
		return fmt.Errorf("iptables -S %s: %w", dockerUser, err)
	}
	var errs []error
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) < 3 || f[0] != "-A" {
			continue
		}
		comment := ""
		for i, a := range f {
			if a == "--comment" && i+1 < len(f) {
				comment = strings.Trim(f[i+1], `"`)
			}
		}
		if comment == "" || !match(comment) {
			continue
		}
		for i := range f {
			f[i] = strings.Trim(f[i], `"`)
		}
		f[0] = "-D"
		if o, err := exec.Command("iptables", f...).CombinedOutput(); err != nil {
			errs = append(errs, fmt.Errorf("iptables kuralı silinemedi: %w: %s", err, strings.TrimSpace(string(o))))
		}
	}
	return errors.Join(errs...)
}

// nftDeleteRules netlab tablosunda comment'i match'e uyan kuralları siler;
// tabloda hiç kural kalmazsa tabloyu da siler. Tablo yoksa sessizce döner.
func nftDeleteRules(match func(comment string) bool) error {
	out, err := exec.Command("nft", "-a", "list", "table", "ip", nftTable).CombinedOutput()
	if err != nil {
		if strings.Contains(string(out), "No such file or directory") {
			return nil
		}
		return fmt.Errorf("nft liste: %w: %s", err, strings.TrimSpace(string(out)))
	}
	chain := ""
	remaining := 0
	var del strings.Builder
	for _, line := range strings.Split(string(out), "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "chain ") {
			chain = strings.Fields(t)[1]
			continue
		}
		m := handleRe.FindStringSubmatch(t)
		if m == nil || strings.HasPrefix(t, "table ") || chain == "" || strings.HasPrefix(t, "type ") {
			continue
		}
		c := commentRe.FindStringSubmatch(t)
		if c != nil && match(c[1]) {
			fmt.Fprintf(&del, "delete rule ip %s %s handle %s\n", nftTable, chain, m[1])
		} else {
			remaining++
		}
	}
	if remaining == 0 {
		return nftDeleteTable()
	}
	if del.Len() == 0 {
		return nil
	}
	return runNft(del.String())
}

// InternetHandle SetupInternet ile kurulan kaynakları geri almak için tutar.
type InternetHandle struct {
	Bridge string
	CIDR   string
	Uplink string

	forwardHeld bool
	nftAdded    bool
	dockerAdded bool
	dnsmasq     *exec.Cmd
	dnsDone     chan struct{}
	dir         string

	once sync.Once
	err  error
}

func runNft(script string) error {
	cmd := exec.Command("nft", "-f", "-")
	cmd.Stdin = strings.NewReader(script)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("nft: %w: %s", err, strings.TrimSpace(out.String()))
	}
	return nil
}

func nftDeleteTable() error {
	cmd := exec.Command("nft", "delete", "table", "ip", nftTable)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		if strings.Contains(out.String(), "No such file or directory") {
			return nil
		}
		return fmt.Errorf("nft tablo silinemedi: %w: %s", err, strings.TrimSpace(out.String()))
	}
	return nil
}

// dhcpRange ağ için dnsmasq aralığını ve ağ maskesini üretir.
func dhcpRange(p netip.Prefix) (start, end netip.Addr, mask string, err error) {
	if !p.Addr().Is4() || p.Bits() > 28 || p.Bits() < 8 {
		return start, end, "", fmt.Errorf("ağ %s DHCP için uygun değil (/8../28 IPv4 olmalı)", p)
	}
	base := p.Masked().Addr().As4()
	n := uint32(base[0])<<24 | uint32(base[1])<<16 | uint32(base[2])<<8 | uint32(base[3])
	size := uint32(1) << (32 - p.Bits())
	first, last := n+2, n+size-2 // .1 gateway; son adres yayın
	switch {
	case size >= 256: // .100-.199: düşük adresler statik atamalara (ör. .10) kalır
		first, last = n+100, n+199
	case size > 32:
		first = n + 10
	}
	toAddr := func(v uint32) netip.Addr {
		return netip.AddrFrom4([4]byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)})
	}
	m := ^uint32(0) << (32 - p.Bits())
	return toAddr(first), toAddr(last), toAddr(m).String(), nil
}

// DHCPHost bir MAC için sabit DHCP rezervasyonudur (dnsmasq --dhcp-host).
type DHCPHost struct{ MAC, IP, Name string }

// InternetOpts SetupInternetOpts seçenekleri.
type InternetOpts struct {
	Bridge string
	CIDR   string // gateway/önek, ör. 10.255.0.1/24
	Uplink string
	Hosts  []DHCPHost // dnsmasq --dhcp-host=MAC,IP[,name]
	// NoDHCPRange true ise dinamik havuz açılmaz; yalnızca Hosts rezervasyonları
	// yanıtlanır (--dhcp-range=<ağ>,static).
	NoDHCPRange bool
}

var macRe = regexp.MustCompile(`^([0-9A-Fa-f]{2}:){5}[0-9A-Fa-f]{2}$`)
var hostNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]{0,62}$`)

// dnsmasqArgs dnsmasq komut satırı argümanlarını üretir (saf fonksiyon).
// Rezervasyon IP'leri dinamik aralığın dışında olabilir; dnsmasq bunları ağ
// aynı olduğu sürece kabul eder. NoDHCPRange=false iken aralık .100-.199 gibi
// dhcpRange sonucudur; true iken <ağ>,static kullanılır.
func dnsmasqArgs(o InternetOpts, dir string) ([]string, error) {
	gw, err := netip.ParsePrefix(o.CIDR)
	if err != nil || !gw.Addr().Is4() {
		return nil, fmt.Errorf("cidr %q geçersiz (gateway/önek biçiminde IPv4 olmalı)", o.CIDR)
	}
	start, end, mask, err := dhcpRange(gw)
	if err != nil {
		return nil, err
	}
	args := []string{
		"--keep-in-foreground",
		"--conf-file=/dev/null",
		"--interface=" + o.Bridge,
		"--bind-interfaces",
		"--except-interface=lo",
	}
	if o.NoDHCPRange {
		args = append(args, fmt.Sprintf("--dhcp-range=%s,static,%s,12h", gw.Masked().Addr(), mask))
	} else {
		args = append(args, fmt.Sprintf("--dhcp-range=%s,%s,%s,12h", start, end, mask))
	}
	for _, hst := range o.Hosts {
		if !macRe.MatchString(hst.MAC) {
			return nil, fmt.Errorf("dhcp-host MAC %q geçersiz", hst.MAC)
		}
		ip, err := netip.ParseAddr(hst.IP)
		if err != nil || !gw.Masked().Contains(ip) {
			return nil, fmt.Errorf("dhcp-host IP %q %s ağında değil", hst.IP, gw.Masked())
		}
		v := hst.MAC + "," + hst.IP
		if hst.Name != "" {
			if !hostNameRe.MatchString(hst.Name) {
				return nil, fmt.Errorf("dhcp-host adı %q geçersiz", hst.Name)
			}
			v += "," + hst.Name
		}
		args = append(args, "--dhcp-host="+v)
	}
	return append(args,
		"--dhcp-option=option:router,"+gw.Addr().String(),
		"--dhcp-option=option:dns-server,"+gw.Addr().String(),
		"--dhcp-leasefile="+filepath.Join(dir, "dnsmasq.leases"),
		"--no-resolv",
		"--no-hosts",
		"--server=1.1.1.1",
		"--pid-file="+filepath.Join(dir, "dnsmasq.pid"),
	), nil
}

// SetupInternet bridge'i kurar, cidr'deki gateway adresini atar, IP iletimini ve
// uplinkIf üzerinden NAT'ı açar, dnsmasq (DHCP+DNS) başlatır.
func SetupInternet(bridge string, cidr string, uplinkIf string) (h *InternetHandle, err error) {
	return SetupInternetOpts(InternetOpts{Bridge: bridge, CIDR: cidr, Uplink: uplinkIf})
}

// SetupInternetOpts SetupInternet'in seçenekli sürümüdür (DHCP rezervasyonları vb.).
func SetupInternetOpts(o InternetOpts) (h *InternetHandle, err error) {
	bridge, cidr, uplinkIf := o.Bridge, o.CIDR, o.Uplink
	gw, err := netip.ParsePrefix(cidr)
	if err != nil || !gw.Addr().Is4() {
		return nil, fmt.Errorf("cidr %q geçersiz (gateway/önek biçiminde IPv4 olmalı)", cidr)
	}
	// nft script'ine giren her değer burada doğrulanır.
	if err := checkName(bridge); err != nil {
		return nil, err
	}
	if err := checkName(uplinkIf); err != nil {
		return nil, err
	}
	if _, err := dnsmasqArgs(o, ""); err != nil { // erken doğrulama
		return nil, err
	}
	dnsmasq, err := exec.LookPath("dnsmasq")
	if err != nil {
		return nil, errors.New("dnsmasq bulunamadı: kurun (ör. apt-get install dnsmasq-base)")
	}

	h = &InternetHandle{Bridge: bridge, CIDR: cidr, Uplink: uplinkIf}
	defer func() {
		if err != nil {
			_ = h.Close()
			h = nil
		}
	}()

	if err = CreateBridge(bridge); err != nil {
		h.Bridge = "" // oluşmadıysa silmeye çalışma
		return
	}
	l, err := netlink.LinkByName(bridge)
	if err != nil {
		return
	}
	addr, err := netlink.ParseAddr(cidr)
	if err != nil {
		return
	}
	if err = netlink.AddrReplace(l, addr); err != nil {
		err = fmt.Errorf("bridge adresi atanamadı: %w", err)
		return
	}

	if err = acquireForward(); err != nil {
		return
	}
	h.forwardHeld = true

	script := fmt.Sprintf(`add table ip %[1]s
add chain ip %[1]s %[2]s { type nat hook postrouting priority srcnat; policy accept; }
add chain ip %[1]s %[6]s { type filter hook forward priority filter - 1; policy accept; }
add rule ip %[1]s %[2]s ip saddr %[3]s oifname "%[4]s" counter masquerade comment "%[5]s"
add rule ip %[1]s %[6]s iifname "%[5]s" accept comment "%[5]s"
add rule ip %[1]s %[6]s oifname "%[5]s" ct state established,related accept comment "%[5]s"
`, nftTable, nftChain, gw.Masked(), uplinkIf, bridge, nftFwdChain)
	fwMu.Lock()
	err = runNft(script)
	fwMu.Unlock()
	if err != nil {
		return
	}
	h.nftAdded = true
	h.dockerAdded = true // kısmi eklemede de Close temizlesin
	if err = dockerUserAdd(bridge); err != nil {
		return
	}

	h.dir, err = os.MkdirTemp("", "netlab-dnsmasq-")
	if err != nil {
		return
	}
	pidFile := filepath.Join(h.dir, "dnsmasq.pid")
	args, err := dnsmasqArgs(o, h.dir)
	if err != nil {
		return
	}
	cmd := exec.Command(dnsmasq, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err = cmd.Start(); err != nil {
		err = fmt.Errorf("dnsmasq başlatılamadı: %w", err)
		return
	}
	h.dnsmasq = cmd
	h.dnsDone = make(chan struct{})
	go func() { _ = cmd.Wait(); close(h.dnsDone) }()

	// pid dosyası yazılana (hazır) ya da süreç ölene kadar bekle.
	deadline := time.Now().Add(3 * time.Second)
	for {
		select {
		case <-h.dnsDone: // Wait bitti; stderr artık güvenle okunur
			err = fmt.Errorf("dnsmasq beklenmedik şekilde çıktı: %s", strings.TrimSpace(stderr.String()))
			return
		default:
		}
		if _, e := os.Stat(pidFile); e == nil {
			return
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			<-h.dnsDone
			err = fmt.Errorf("dnsmasq zamanında hazır olmadı: %s", strings.TrimSpace(stderr.String()))
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Close SetupInternet'in kurduğu her şeyi geri alır; birden çok çağrı güvenlidir.
func (h *InternetHandle) Close() error {
	h.once.Do(func() { h.err = h.close() })
	return h.err
}

func (h *InternetHandle) close() error {
	var errs []error
	if h.dnsmasq != nil {
		_ = h.dnsmasq.Process.Signal(syscall.SIGTERM)
		select {
		case <-h.dnsDone:
		case <-time.After(3 * time.Second):
			_ = h.dnsmasq.Process.Kill()
			<-h.dnsDone
		}
	}
	if h.dir != "" {
		_ = os.RemoveAll(h.dir)
	}
	own := func(c string) bool { return c == h.Bridge }
	fwMu.Lock()
	defer fwMu.Unlock()
	if h.dockerAdded || h.Bridge != "" {
		if err := dockerUserRemove(own); err != nil {
			errs = append(errs, err)
		}
	}
	if h.nftAdded || h.Bridge != "" { // CreateBridge'in kuralları da silinir
		if err := nftDeleteRules(own); err != nil {
			errs = append(errs, err)
		}
	}
	if h.forwardHeld {
		if err := releaseForward(); err != nil {
			errs = append(errs, err)
		}
	}
	if h.Bridge != "" {
		if l, err := netlink.LinkByName(h.Bridge); err == nil {
			if err := netlink.LinkDel(l); err != nil {
				errs = append(errs, fmt.Errorf("bridge %s silinemedi: %w", h.Bridge, err))
			}
		}
	}
	return errors.Join(errs...)
}
