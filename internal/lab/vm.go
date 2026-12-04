package lab

import (
	"bufio"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash/fnv"
	"net/netip"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/model"
	"github.com/stewieko-lgtm/netlab/internal/netplumb"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

const (
	// vmReadyTimeout vm'in WaitReady ile hazır olması için en uzun bekleme.
	vmReadyTimeout = 15 * time.Minute
	// DefaultMgmtPool yalnızca VMSupport.MgmtPool boşsa (ör. testlerde) kullanılan yedek havuzdur;
	// serve, config.VM.MgmtPool (varsayılan 172.30.0.0/16) değerini verir.
	DefaultMgmtPool = "10.250.0.0/16"

	kindMgmt      netplumb.Kind = 'm' // yönetim köprüsü (switch/internet için 'b')
	mgmtKey                     = "mgmt"
	mgmtFirstHost               = 10 // ilk vm IP'si: <alt ağ>.10
	mib                         = 1 << 20
	gib                         = 1 << 30
)

// VMSupport Manager'a vm düğümü desteği sağlar.
type VMSupport struct {
	// Resolve düğümün şablon+imajından VMSpec üretir. MgmtMAC'i Manager doldurur.
	Resolve func(lab string, n model.Node) (rt.VMSpec, error)
	// MemAvailable kullanılabilir RAM'i bayt olarak döner (nil ise MemAvailableFromProc).
	MemAvailable func() (uint64, error)
	// RAMCheck true ise toplam vm RAM'i boş RAM'in %90'ını aşan deploy reddedilir.
	RAMCheck bool
	// MgmtPool yönetim ağlarının ayrıldığı havuzdur (en fazla /24 önekli IPv4;
	// geçersiz/boşsa DefaultMgmtPool). Her lab havuzdan bir /24 alır.
	MgmtPool netip.Prefix
}

// MemAvailableFromProc /proc/meminfo'daki MemAvailable değerini bayt olarak döner.
func MemAvailableFromProc() (uint64, error) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, err
	}
	defer f.Close()
	return parseMemAvailable(bufio.NewScanner(f))
}

func parseMemAvailable(sc *bufio.Scanner) (uint64, error) {
	for sc.Scan() {
		rest, ok := strings.CutPrefix(sc.Text(), "MemAvailable:")
		if !ok {
			continue
		}
		f := strings.Fields(rest)
		if len(f) == 0 {
			break
		}
		v, err := strconv.ParseUint(f[0], 10, 64)
		if err != nil {
			return 0, fmt.Errorf("MemAvailable ayrıştırılamadı: %w", err)
		}
		if len(f) > 1 && strings.EqualFold(f[1], "kB") {
			v *= 1024
		}
		return v, nil
	}
	if err := sc.Err(); err != nil {
		return 0, err
	}
	return 0, errors.New("MemAvailable bulunamadı")
}

// vmPlan deploy öncesi hesaplanan vm bilgisidir.
type vmPlan struct {
	specs     map[string]*rt.VMSpec // düğüm kimliği -> spec (MgmtMAC dolu)
	vmIDs     []string              // sıralı tüm vm düğümleri
	mgmt      *MgmtState            // nil ise yönetim ağı yok
	mgmtNodes []string              // sıralı, MgmtNIC'li vm düğümleri
}

var hostNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]{0,62}$`)

// mgmtMAC lab+düğüm için deterministik yerel yönetilen MAC üretir. 4. bayt
// sabit 0xfe: qemurt veri NIC'lerinin MAC'leriyle çakışmaz. salt çakışmada artar.
func mgmtMAC(labID, nodeID string, salt int) string {
	in := labID + "/" + nodeID
	if salt > 0 {
		in += "/" + strconv.Itoa(salt)
	}
	s := sha256.Sum256([]byte(in))
	return fmt.Sprintf("52:54:00:fe:%02x:%02x", s[0], s[1])
}

// prepareVMs vm düğümlerini çözer, RAM'i denetler ve yönetim ağını ayırır.
// vm yoksa boş plan döner.
func (m *Manager) prepareVMs(e *entry, topo *model.Topology) (*vmPlan, error) {
	plan := &vmPlan{specs: map[string]*rt.VMSpec{}}
	var vms []model.Node
	for _, n := range topo.Nodes {
		if n.Kind == model.KindVM {
			vms = append(vms, n)
		}
	}
	if len(vms) == 0 {
		return plan, nil
	}
	sort.Slice(vms, func(i, j int) bool { return vms[i].ID < vms[j].ID })
	if m.VM == nil || m.VM.Resolve == nil {
		return nil, errors.New("lab vm düğümü içeriyor ama VM desteği yapılandırılmamış")
	}
	macs := map[string]bool{}
	totalMB := 0
	for _, n := range vms {
		spec, err := m.VM.Resolve(topo.ID, n)
		if err != nil {
			err = fmt.Errorf("vm şablonu çözülemedi: %w", err)
			m.setNode(e, n.ID, func(s *NodeState) { s.Status = StatusError; s.Error = err.Error() })
			return nil, fmt.Errorf("düğüm %s: %w", n.ID, err)
		}
		if spec.MgmtNIC {
			for salt := 0; ; salt++ {
				spec.MgmtMAC = mgmtMAC(topo.ID, n.ID, salt)
				if !macs[spec.MgmtMAC] {
					macs[spec.MgmtMAC] = true
					break
				}
			}
			plan.mgmtNodes = append(plan.mgmtNodes, n.ID)
		}
		sp := spec
		plan.specs[n.ID] = &sp
		plan.vmIDs = append(plan.vmIDs, n.ID)
		totalMB += spec.RAMMB
	}

	if m.VM.RAMCheck {
		avail := m.VM.MemAvailable
		if avail == nil {
			avail = MemAvailableFromProc
		}
		free, err := avail()
		if err != nil {
			m.warn(e, "boş RAM okunamadı, RAM denetimi atlandı: %v", err)
		} else if need := uint64(totalMB) * mib; float64(need) > float64(free)*0.9 {
			return nil, fmt.Errorf("Yetersiz RAM: %.1f GB gerekli, %.1f GB boş", float64(need)/gib, float64(free)/gib)
		}
	}

	if len(plan.mgmtNodes) > 0 {
		nodes := map[string]model.Node{}
		for _, n := range vms {
			nodes[n.ID] = n
		}
		mg, err := m.allocMgmt(e, topo.ID, plan.mgmtNodes, nodes)
		if err != nil {
			return nil, err
		}
		plan.mgmt = mg
	}
	return plan, nil
}

// allocMgmt lab'a havuzdan çakışmayan bir /24 ayırır (e.state.Mgmt'e yazılır)
// ve vm'lere IP dağıtır: Config["mgmtIp"] varsa o, yoksa .10'dan sıralı.
func (m *Manager) allocMgmt(e *entry, labID string, ids []string, nodes map[string]model.Node) (*MgmtState, error) {
	pool := netip.Prefix{}
	if m.VM != nil {
		pool = m.VM.MgmtPool
	}
	if !pool.IsValid() {
		pool = netip.MustParsePrefix(DefaultMgmtPool)
	}
	if !pool.Addr().Is4() || pool.Bits() > 24 {
		return nil, fmt.Errorf("yönetim ağı havuzu %s geçersiz (en fazla /24 önekli IPv4 olmalı)", pool)
	}
	pool = pool.Masked()
	count := 1 << (24 - pool.Bits())
	h := fnv.New32a()
	h.Write([]byte(labID))
	start := int(h.Sum32() % uint32(count))
	base := pool.Addr().As4()
	baseN := uint32(base[0])<<24 | uint32(base[1])<<16 | uint32(base[2])<<8 | uint32(base[3])
	subnetAt := func(i int) netip.Prefix {
		v := baseN + uint32(i)<<8
		return netip.PrefixFrom(netip.AddrFrom4([4]byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}), 24)
	}

	m.mu.Lock()
	used := map[string]bool{}
	for id, o := range m.labs {
		if o == e || id == labID || o.state.Mgmt == nil {
			continue
		}
		// Durduruldu dışındaki her durum (error, durdurma sürüyor dahil) alt ağı tutar.
		if o.state.Status != StatusStopped {
			used[o.state.Mgmt.Subnet] = true
		}
	}
	var sub netip.Prefix
	for i := 0; i < count; i++ {
		c := subnetAt((start + i) % count)
		if !used[c.String()] {
			sub = c
			break
		}
	}
	if !sub.IsValid() {
		m.mu.Unlock()
		return nil, fmt.Errorf("yönetim ağı havuzu %s dolu", pool)
	}
	gw := sub.Addr().Next()
	mg := &MgmtState{Subnet: sub.String(), Gateway: gw.String(), Hosts: map[string]string{}}
	e.state.Mgmt = mg // başka lab'lar bu alt ağı hemen görsün
	m.mu.Unlock()

	fail := func(err error) (*MgmtState, error) {
		m.mu.Lock()
		e.state.Mgmt = nil
		m.mu.Unlock()
		return nil, err
	}
	taken := map[netip.Addr]string{gw: "gateway"}
	hosts := map[string]string{}
	for _, id := range ids {
		v := nodes[id].Config["mgmtIp"]
		if v == "" {
			continue
		}
		ip, err := netip.ParseAddr(v)
		if err != nil || !ip.Is4() {
			return fail(fmt.Errorf("düğüm %s: mgmtIp %q geçersiz (IPv4 adresi olmalı)", id, v))
		}
		last := ip.As4()[3]
		if !sub.Contains(ip) || last == 0 || last == 255 || ip == gw {
			return fail(fmt.Errorf("düğüm %s: mgmtIp %s yönetim alt ağında (%s) kullanılamaz", id, ip, sub))
		}
		if other, ok := taken[ip]; ok {
			return fail(fmt.Errorf("düğüm %s: mgmtIp %s zaten %s tarafından kullanılıyor", id, ip, other))
		}
		taken[ip] = id
		hosts[id] = ip.String()
	}
	next := sub.Addr().As4()
	next[3] = mgmtFirstHost
	cur := netip.AddrFrom4(next)
	for _, id := range ids {
		if _, ok := hosts[id]; ok {
			continue
		}
		for {
			if cur.As4()[3] == 255 {
				return fail(fmt.Errorf("yönetim alt ağı %s vm'ler için yetersiz", sub))
			}
			if _, ok := taken[cur]; !ok {
				break
			}
			cur = cur.Next()
		}
		taken[cur] = id
		hosts[id] = cur.String()
		cur = cur.Next()
	}
	m.mu.Lock()
	mg.Hosts = hosts
	m.mu.Unlock()
	return mg, nil
}

// setupMgmt yönetim köprüsünü (NAT + DHCP rezervasyonları) kurar, her
// MgmtNIC'li vm'nin netns'ine "mgmt0" olarak bağlar ve runtime'a bildirir.
func (m *Manager) setupMgmt(ctx context.Context, e *entry, namer *netplumb.Namer, nodes map[string]*model.Node, plan *vmPlan) error {
	br := namer.Name(kindMgmt, mgmtKey)
	uplink, err := m.uplinkIf()
	if err != nil {
		return err
	}
	m.mu.Lock()
	mg := *plan.mgmt
	m.mu.Unlock()
	var hosts []netplumb.DHCPHost
	for _, id := range plan.mgmtNodes {
		name := nodes[id].Name
		if !hostNameRe.MatchString(name) {
			name = id
		}
		hosts = append(hosts, netplumb.DHCPHost{MAC: plan.specs[id].MgmtMAC, IP: mg.Hosts[id], Name: name})
	}
	pfx := netip.MustParsePrefix(mg.Subnet)
	c, err := m.pl.SetupMgmt(netplumb.InternetOpts{
		Bridge: br,
		CIDR:   netip.PrefixFrom(netip.MustParseAddr(mg.Gateway), pfx.Bits()).String(),
		Uplink: uplink,
		Hosts:  hosts,
	})
	if err != nil {
		return fmt.Errorf("kurulamadı: %w", err)
	}
	e.mgmt = c
	for _, id := range plan.mgmtNodes {
		ns := m.netns(e, id)
		if err := m.pl.AttachToBridge(br, ns, rt.MgmtIfName, namer.Veth(id, rt.MgmtIfName)); err != nil {
			return fmt.Errorf("düğüm %s: %s köprüye bağlanamadı: %w", id, rt.MgmtIfName, err)
		}
		if err := m.bindVM(ctx, e, id, rt.MgmtIfName); err != nil {
			return fmt.Errorf("düğüm %s: %w", id, err)
		}
	}
	return nil
}

// bindVM runtime InterfaceBinder uyguluyorsa arayüzü vm NIC'ine bağlar.
func (m *Manager) bindVM(ctx context.Context, e *entry, nodeID, ifName string) error {
	b, ok := m.rt.(rt.InterfaceBinder)
	if !ok {
		return nil
	}
	m.mu.Lock()
	h := e.state.Nodes[nodeID].Handle
	m.mu.Unlock()
	if err := b.BindInterface(ctx, h, ifName); err != nil {
		return fmt.Errorf("arayüz %s vm'ye bağlanamadı: %w", ifName, err)
	}
	return nil
}

// bindLinkVMs link uçlarından vm olanları runtime'a bağlar.
func (m *Manager) bindLinkVMs(ctx context.Context, e *entry, nodes map[string]*model.Node, l model.Link) error {
	for _, ep := range []model.Endpoint{l.A, l.B} {
		if nodes[ep.NodeID].Kind != model.KindVM {
			continue
		}
		if err := m.bindVM(ctx, e, ep.NodeID, ep.Interface); err != nil {
			return fmt.Errorf("düğüm %s: %w", ep.NodeID, err)
		}
	}
	return nil
}

// watchVMs deploy bitince booting durumdaki vm'ler için arka planda hazır
// olmayı bekler. Runtime ReadyWaiter değilse vm'ler hemen running olur.
func (m *Manager) watchVMs(e *entry, topo *model.Topology) {
	var ids []string
	for _, n := range topo.Nodes {
		if n.Kind == model.KindVM {
			ids = append(ids, n.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	sort.Strings(ids)
	w, ok := m.rt.(rt.ReadyWaiter)
	if !ok {
		for _, id := range ids {
			m.setNode(e, id, func(s *NodeState) { s.Status = StatusRunning })
		}
		return
	}
	timeout := m.readyTimeout
	if timeout <= 0 {
		timeout = vmReadyTimeout
	}
	wctx, cancel := context.WithCancel(context.Background())
	m.mu.Lock()
	e.watchCancel = cancel
	handles := map[string]rt.Handle{}
	for _, id := range ids {
		handles[id] = e.state.Nodes[id].Handle
	}
	m.mu.Unlock()
	for _, id := range ids {
		e.watchWG.Add(1)
		go func() {
			defer e.watchWG.Done()
			tctx, tcancel := context.WithTimeout(wctx, timeout)
			defer tcancel()
			err := w.WaitReady(tctx, handles[id])
			if wctx.Err() != nil {
				return // lab yıkılıyor; durum yazılmaz
			}
			switch {
			case err == nil || errors.Is(err, rt.ErrUnsupported):
				m.setNode(e, id, func(s *NodeState) { s.Status = StatusRunning })
			case tctx.Err() != nil: // zaman aşımı: çalışıyor sayılır, uyarı verilir
				msg := fmt.Sprintf("vm %s %s içinde hazır olmadı; çalışıyor kabul edildi", id, timeout)
				m.warn(e, "%s", msg)
				m.setNode(e, id, func(s *NodeState) { s.Status = StatusRunning; s.Warning = msg })
			default:
				m.warn(e, "vm %s hazır olma beklemesi başarısız: %v", id, err)
				m.setNode(e, id, func(s *NodeState) { s.Status = StatusError; s.Error = err.Error() })
			}
		}()
	}
}

// stopWatchers vm izleyicilerini iptal eder ve bitmelerini bekler.
func (m *Manager) stopWatchers(e *entry) {
	m.mu.Lock()
	c := e.watchCancel
	e.watchCancel = nil
	m.mu.Unlock()
	if c != nil {
		c()
	}
	e.watchWG.Wait()
}
