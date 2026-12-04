// Package fakeplumb lab.Plumber'ın bellek içi sahte gerçekleştirimidir
// (orkestrasyon/API birim testleri için). Gerçek ağ kaynağı oluşturmaz.
package fakeplumb

import (
	"errors"
	"io"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/stewieko-lgtm/netlab/internal/model"
	"github.com/stewieko-lgtm/netlab/internal/netplumb"
)

// Call bir çağrının kaydıdır.
type Call struct {
	Method string
	Args   []string
}

// Plumber sahte Plumber'dır. Fail alanını kullanımdan önce atayın ya da SetFail kullanın.
type Plumber struct {
	// Fail "Method" veya "Method:arg" (herhangi bir argüman eşleşir) için hata enjekte eder.
	Fail map[string]error
	// Uplink UplinkInterface'in döndüğü ad (boşsa "eth0").
	Uplink string
	// Warning FirewallWarning'in döndüğü metin (varsayılan boş).
	Warning string

	mu        sync.Mutex
	calls     []Call
	res       map[string]bool
	closed    int
	teardowns []string
	prefixes  []string
	mgmt      []netplumb.InternetOpts
}

// New boş bir sahte Plumber döner.
func New() *Plumber { return &Plumber{res: map[string]bool{}} }

func (p *Plumber) rec(method string, args ...string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, Call{method, append([]string(nil), args...)})
	if e, ok := p.Fail[method]; ok {
		return e
	}
	for _, a := range args {
		if e, ok := p.Fail[method+":"+a]; ok {
			return e
		}
	}
	return nil
}

func (p *Plumber) add(names ...string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, n := range names {
		p.res[n] = true
	}
}

func (p *Plumber) CreateBridge(name string) error {
	if err := p.rec("CreateBridge", name); err != nil {
		return err
	}
	p.add(name)
	return nil
}

func (p *Plumber) CreateVethPair(nsA, ifA, nsB, ifB, hostA, hostB string) error {
	return p.rec("CreateVethPair", nsA, ifA, nsB, ifB, hostA, hostB)
}

func (p *Plumber) AttachToBridge(bridge, ns, ifInNs, hostSide string) error {
	if err := p.rec("AttachToBridge", bridge, ns, ifInNs, hostSide); err != nil {
		return err
	}
	p.add(hostSide)
	return nil
}

func (p *Plumber) ConnectBridges(bridgeA, nameA, bridgeB, nameB string) error {
	if err := p.rec("ConnectBridges", bridgeA, nameA, bridgeB, nameB); err != nil {
		return err
	}
	p.add(nameA, nameB)
	return nil
}

func (p *Plumber) SetAddr(ns, ifName, cidr string) error {
	return p.rec("SetAddr", ns, ifName, cidr)
}

func (p *Plumber) SetDefaultRoute(ns, gw string) error { return p.rec("SetDefaultRoute", ns, gw) }

func (p *Plumber) SetSysctl(ns, key, val string) error { return p.rec("SetSysctl", ns, key, val) }

// SetImpairment çağrıyı "SetImpairment" olarak kaydeder; argümanlar ns, ifname,
// "delay=<ms>", "jitter=<ms>", "loss=<pct>", "rate=<mbit>" şeklindedir.
func (p *Plumber) SetImpairment(ns, ifname string, imp model.Impairment) error {
	return p.rec("SetImpairment", ns, ifname,
		"delay="+strconv.Itoa(imp.DelayMs), "jitter="+strconv.Itoa(imp.JitterMs),
		"loss="+strconv.FormatFloat(imp.LossPct, 'g', -1, 64), "rate="+strconv.FormatFloat(imp.RateMbit, 'g', -1, 64))
}

// SetLinkUp çağrıyı "SetLinkUp" olarak kaydeder; argümanlar ns, ifname, "up"|"down".
func (p *Plumber) SetLinkUp(ns, ifname string, up bool) error {
	state := "down"
	if up {
		state = "up"
	}
	return p.rec("SetLinkUp", ns, ifname, state)
}

// DeleteLink çağrıyı "DeleteLink" olarak kaydeder; argümanlar ns, ifname.
func (p *Plumber) DeleteLink(ns, ifname string) error {
	return p.rec("DeleteLink", ns, ifname)
}

type closer struct {
	p      *Plumber
	bridge string
	once   sync.Once
}

func (c *closer) Close() error {
	c.once.Do(func() {
		c.p.mu.Lock()
		defer c.p.mu.Unlock()
		c.p.closed++
		delete(c.p.res, c.bridge)
	})
	return nil
}

func (p *Plumber) SetupInternet(bridge, cidr, uplinkIf string) (io.Closer, error) {
	if err := p.rec("SetupInternet", bridge, cidr, uplinkIf); err != nil {
		return nil, err
	}
	p.add(bridge)
	return &closer{p: p, bridge: bridge}, nil
}

// SetupMgmt yönetim ağını kaydeder (Call.Args: bridge, cidr, uplink, ardından
// her rezervasyon için "MAC,IP,Ad"); Close köprüyü siler.
func (p *Plumber) SetupMgmt(o netplumb.InternetOpts) (io.Closer, error) {
	args := []string{o.Bridge, o.CIDR, o.Uplink}
	for _, h := range o.Hosts {
		args = append(args, h.MAC+","+h.IP+","+h.Name)
	}
	if err := p.rec("SetupMgmt", args...); err != nil {
		return nil, err
	}
	p.mu.Lock()
	p.mgmt = append(p.mgmt, o)
	p.mu.Unlock()
	p.add(o.Bridge)
	return &closer{p: p, bridge: o.Bridge}, nil
}

// MgmtSetups SetupMgmt'e verilen seçeneklerin kaydını döner.
func (p *Plumber) MgmtSetups() []netplumb.InternetOpts {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]netplumb.InternetOpts(nil), p.mgmt...)
}

func (p *Plumber) UplinkInterface() (string, error) {
	if err := p.rec("UplinkInterface"); err != nil {
		return "", err
	}
	if p.Uplink == "" {
		return "eth0", nil
	}
	return p.Uplink, nil
}

// Teardown önekle başlayan sahte kaynakları siler.
func (p *Plumber) Teardown(prefix string) error {
	if err := p.rec("Teardown", prefix); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.teardowns = append(p.teardowns, prefix)
	for n := range p.res {
		if strings.HasPrefix(n, prefix) {
			delete(p.res, n)
		}
	}
	return nil
}

func (p *Plumber) KnownPrefixes() ([]string, error) {
	if err := p.rec("KnownPrefixes"); err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.prefixes...), nil
}

// SetPrefixes KnownPrefixes'in döneceği önekleri ayarlar.
func (p *Plumber) SetPrefixes(prefixes ...string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.prefixes = prefixes
}

// SetFail key için hata enjekte eder; err nil ise kaldırır.
func (p *Plumber) SetFail(key string, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err == nil {
		delete(p.Fail, key)
		return
	}
	if p.Fail == nil {
		p.Fail = map[string]error{}
	}
	p.Fail[key] = err
}

// Calls çağrı kaydının kopyasını sırayla döner.
func (p *Plumber) Calls() []Call {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]Call(nil), p.calls...)
}

// CallsTo yalnızca verilen yöntemin çağrılarını döner.
func (p *Plumber) CallsTo(method string) []Call {
	var out []Call
	for _, c := range p.Calls() {
		if c.Method == method {
			out = append(out, c)
		}
	}
	return out
}

// Resources hâlâ "var" olan sahte kaynak adlarını (sıralı) döner.
func (p *Plumber) Resources() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]string, 0, len(p.res))
	for n := range p.res {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// InternetClosed Close edilen internet kurulumlarının sayısıdır.
func (p *Plumber) InternetClosed() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.closed
}

// Teardowns Teardown çağrılarının öneklerini döner.
func (p *Plumber) Teardowns() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.teardowns...)
}

// ErrInjected testlerde kullanılabilecek hazır bir hata değeridir.
var ErrInjected = errors.New("fakeplumb: enjekte edilen hata")

// FirewallWarning sahte gerçekleştirimde Warning alanını döner.
func (p *Plumber) FirewallWarning() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.Warning
}
