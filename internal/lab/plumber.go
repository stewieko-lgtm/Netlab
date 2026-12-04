package lab

import (
	"io"

	"github.com/stewieko-lgtm/netlab/internal/model"
	"github.com/stewieko-lgtm/netlab/internal/netplumb"
	"github.com/vishvananda/netns"
)

// Plumber Manager'ın ihtiyaç duyduğu ağ tesisatı işlemleridir. netns'ler yol
// (runtime.NetnsPath) ile verilir; böylece fake bir gerçekleştirimle birim
// test yapılabilir. Gerçek gerçekleştirim NewPlumber ile gelir.
type Plumber interface {
	CreateBridge(name string) error
	CreateVethPair(nsA, ifA, nsB, ifB, hostA, hostB string) error
	AttachToBridge(bridge, ns, ifInNs, hostSide string) error
	// ConnectBridges host netns'te iki bridge'i bir veth çiftiyle bağlar.
	ConnectBridges(bridgeA, nameA, bridgeB, nameB string) error
	SetAddr(ns, ifName, cidr string) error
	SetDefaultRoute(ns, gw string) error
	SetSysctl(ns, key, val string) error
	// SetImpairment ns içindeki ifname arayüzünün egress'ine gecikme/kayıp/hız uygular.
	SetImpairment(ns, ifname string, imp model.Impairment) error
	// SetLinkUp ns içindeki arayüzü açar/kapatır.
	SetLinkUp(ns, ifname string, up bool) error
	// DeleteLink ns içindeki arayüzü siler (veth ise karşı ucu da gider); yoksa hata vermez.
	DeleteLink(ns, ifname string) error
	// SetupInternet bridge'i, NAT'ı ve dnsmasq'ı kurar; Close hepsini geri alır.
	SetupInternet(bridge, cidr, uplinkIf string) (io.Closer, error)
	// SetupMgmt VM yönetim ağını kurar: SetupInternet gibi bridge+NAT+dnsmasq,
	// ek olarak o.Hosts DHCP rezervasyonları ve dinamik havuzsuz (yalnızca
	// rezervasyonlar) DHCP. Close hepsini geri alır.
	SetupMgmt(o netplumb.InternetOpts) (io.Closer, error)
	UplinkInterface() (string, error)
	Teardown(prefix string) error
	// FirewallWarning köprülenen trafiğin güvenlik duvarında düşme riski varsa
	// (ör. FORWARD DROP ama DOCKER-USER yok) Türkçe uyarı, yoksa "" döner.
	FirewallWarning() string
	// KnownPrefixes host'ta görülen netlab lab öneklerini döner (Cleanup için).
	KnownPrefixes() ([]string, error)
}

type realPlumber struct{}

// NewPlumber netplumb'u kullanan gerçek Plumber'ı döner.
func NewPlumber() Plumber { return realPlumber{} }

func withNS(path string, f func(ns netns.NsHandle) error) error {
	ns, err := netns.GetFromPath(path)
	if err != nil {
		return err
	}
	defer ns.Close()
	return f(ns)
}

func (realPlumber) CreateBridge(name string) error { return netplumb.CreateBridge(name) }

func (realPlumber) CreateVethPair(nsA, ifA, nsB, ifB, hostA, hostB string) error {
	return withNS(nsA, func(a netns.NsHandle) error {
		return withNS(nsB, func(b netns.NsHandle) error {
			return netplumb.CreateVethPair(a, ifA, b, ifB, hostA, hostB)
		})
	})
}

func (realPlumber) AttachToBridge(bridge, ns, ifInNs, hostSide string) error {
	return withNS(ns, func(n netns.NsHandle) error {
		return netplumb.AttachToBridge(bridge, n, ifInNs, hostSide)
	})
}

func (realPlumber) ConnectBridges(bridgeA, nameA, bridgeB, nameB string) error {
	return netplumb.ConnectBridges(bridgeA, nameA, bridgeB, nameB)
}

func (realPlumber) SetAddr(ns, ifName, cidr string) error {
	return withNS(ns, func(n netns.NsHandle) error { return netplumb.SetAddr(n, ifName, cidr) })
}

func (realPlumber) SetDefaultRoute(ns, gw string) error {
	return withNS(ns, func(n netns.NsHandle) error { return netplumb.SetDefaultRoute(n, gw) })
}

func (realPlumber) SetSysctl(ns, key, val string) error {
	return withNS(ns, func(n netns.NsHandle) error { return netplumb.SetSysctl(n, key, val) })
}

func (realPlumber) SetImpairment(ns, ifname string, imp model.Impairment) error {
	return withNS(ns, func(n netns.NsHandle) error { return netplumb.SetImpairment(n, ifname, imp) })
}

func (realPlumber) SetLinkUp(ns, ifname string, up bool) error {
	return withNS(ns, func(n netns.NsHandle) error { return netplumb.SetLinkUp(n, ifname, up) })
}

func (realPlumber) DeleteLink(ns, ifname string) error {
	return withNS(ns, func(n netns.NsHandle) error { return netplumb.DeleteLink(n, ifname) })
}

func (realPlumber) SetupInternet(bridge, cidr, uplinkIf string) (io.Closer, error) {
	h, err := netplumb.SetupInternet(bridge, cidr, uplinkIf)
	if err != nil {
		return nil, err
	}
	return h, nil
}

func (realPlumber) SetupMgmt(o netplumb.InternetOpts) (io.Closer, error) {
	o.NoDHCPRange = true
	h, err := netplumb.SetupInternetOpts(o)
	if err != nil {
		return nil, err
	}
	return h, nil
}

func (realPlumber) UplinkInterface() (string, error) { return netplumb.UplinkInterface() }
func (realPlumber) Teardown(prefix string) error     { return netplumb.Teardown(prefix) }
func (realPlumber) KnownPrefixes() ([]string, error) { return netplumb.KnownPrefixes() }

func (realPlumber) FirewallWarning() string { return netplumb.FirewallWarning() }
