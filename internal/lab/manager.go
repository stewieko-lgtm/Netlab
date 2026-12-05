// Package lab topolojileri çalışan laboratuvarlara dönüştürür: düğümleri
// runtime ile başlatır, linkleri netplumb ile kurar, IP/yönlendirmeyi
// ayarlar, durumu tutar ve olay yayınlar.
package lab

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/events"
	"github.com/stewieko-lgtm/netlab/internal/model"
	"github.com/stewieko-lgtm/netlab/internal/netplumb"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

// DefaultInternetSubnet internet düğümünün varsayılan alt ağıdır (gateway .1).
const DefaultInternetSubnet = "10.255.0.1/24"

// ErrAlreadyDeployed lab zaten deploying/running iken Deploy çağrılırsa döner.
// (Deploy idempotent DEĞİLDİR; önce Destroy çağrılmalıdır. error/stopped
// durumundaki lab yeniden deploy edilebilir.)
var ErrAlreadyDeployed = errors.New("lab: lab zaten deploy edilmiş")

const (
	dhcpTimeout    = 40 * time.Second
	cleanupTimeout = 90 * time.Second
)

// Manager birden çok lab'ı yönetir. Lab başına işlemler (Deploy/Destroy)
// sıralanır; farklı lab'lar paralel çalışır.
type Manager struct {
	rt     rt.Runtime
	pl     Plumber
	uplink string
	hub    *events.Hub[Event]
	// Log deploy adımlarının süre günlüğüdür (nil ise yazılmaz); New'den sonra atanabilir.
	Log *slog.Logger
	// VM vm düğümleri için destektir; nil ise vm içeren lab deploy edilemez.
	// New'den sonra, Deploy'dan önce atanmalıdır.
	VM *VMSupport

	// BootConcurrency aynı anda açılabilecek VM sayısıdır (tüm lab'lar için ortak);
	// 0 = sınırsız (kuyruk yok). New'den sonra, Deploy'dan önce atanmalıdır.
	BootConcurrency int

	readyTimeout time.Duration // vm hazır olma beklemesi (0 ise vmReadyTimeout)

	bootOnce    sync.Once
	bootQ       *bootQueue
	bootHold    time.Duration // ReadyRegex'siz şablonlarda kuyruk yerinin tutulma süresi (0 ise varsayılan)
	bootSlotMax time.Duration // bir kuyruk yerinin en uzun tutulma süresi (0 ise varsayılan)

	mu   sync.Mutex // labs haritası ve entry.state
	labs map[string]*entry
}

type entry struct {
	op    sync.Mutex // Deploy/Destroy sıralaması
	state LabState   // Manager.mu ile korunur
	inets []io.Closer
	mgmt  io.Closer // vm yönetim ağı (yoksa nil)
	// topo ve namer son deploy'dan kalır (Manager.mu ile korunur); deploy öncesi nil.
	// topo salt okunur yayımlanır: yerinde değiştirilmez, güncelleme yeni kopyayla
	// işaretçiyi değiştirir (bkz. SetLinkImpairLive); okuyucu işaretçiyi m.mu altında alır.
	topo  *model.Topology
	namer *netplumb.Namer
	// plan son deploy'daki vm planıdır (düğüm başlatma için; Manager.mu ile korunur).
	plan *vmPlan
	// busy üzerinde düğüm işlemi (start/stop/restart) sürmekte olan düğümlerdir (Manager.mu ile korunur).
	busy map[string]bool
	// nodeWatch düğüm başına vm hazır olma izleyicileridir (Manager.mu ile korunur; bkz. nodeops.go).
	nodeWatch map[string]*nodeWatcher
	// nodeWG kabul edilmiş düğüm işlemi goroutine'lerini sayar.
	nodeWG sync.WaitGroup
	// cancel sürmekte olan Deploy'un bağlamını iptal eder (Manager.mu ile korunur);
	// Deploy yokken nil'dir.
	cancel context.CancelFunc
}

// New Manager döner. pl nil ise gerçek netplumb kullanılır; uplink boşsa
// internet düğümü olan bir lab deploy edilirken UplinkInterface() ile bulunur.
func New(r rt.Runtime, pl Plumber, uplink string) *Manager {
	if pl == nil {
		pl = NewPlumber()
	}
	return &Manager{rt: r, pl: pl, uplink: uplink, hub: events.NewHub[Event](0), labs: map[string]*entry{}}
}

// logStep deploy adımını süresiyle günlüğe yazar (slog zaman damgası ekler).
func (m *Manager) logStep(lab, step string, start time.Time, args ...any) {
	if m.Log == nil {
		return
	}
	m.Log.Info("deploy: "+step, append([]any{"lab", lab, "sure", time.Since(start).Round(time.Millisecond)}, args...)...)
}

// Subscribe olay akışına abone olur; cancel kanalı kapatır. Yavaş abone
// bloklamaz: tamponu dolunca olaylar atılır (bkz. DroppedEvents).
func (m *Manager) Subscribe() (<-chan Event, func()) { return m.hub.Subscribe() }

// DroppedEvents yavaş aboneler yüzünden atılan toplam olay sayısıdır.
func (m *Manager) DroppedEvents() uint64 { return m.hub.Dropped() }

// State lab'ın durumunun kopyasını döner.
func (m *Manager) State(labID string) (LabState, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.labs[labID]
	if !ok || e.state.Status == "" {
		return LabState{}, false
	}
	return e.state.clone(), true
}

// List bilinen tüm lab'ların durumunu kimliğe göre sıralı döner.
func (m *Manager) List() []LabState {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []LabState{}
	for _, e := range m.labs {
		if e.state.Status != "" {
			out = append(out, e.state.clone())
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (m *Manager) entry(labID string) *entry {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.labs[labID]
	if !ok {
		e = &entry{}
		e.state.ID = labID
		m.labs[labID] = e
	}
	return e
}

func (m *Manager) emit(typ, labID, nodeID string, status Status, msg string) {
	m.hub.Publish(Event{Type: typ, LabID: labID, NodeID: nodeID, Status: string(status), Message: msg, Time: time.Now()})
}

// emitNode düğüm durum olayını yayınlar; queued durumunda sıra konumunu da taşır.
func (m *Manager) emitNode(labID, nodeID string, ns NodeState, msg string) {
	m.hub.Publish(Event{Type: EventNodeStatus, LabID: labID, NodeID: nodeID, Status: string(ns.Status), Message: msg, QueuePos: ns.QueuePos, Time: time.Now()})
}

func (m *Manager) setLab(e *entry, st Status, errMsg string) {
	m.mu.Lock()
	e.state.Status = st
	e.state.Error = errMsg
	id := e.state.ID
	m.mu.Unlock()
	m.emit(EventLabStatus, id, "", st, errMsg)
}

func (m *Manager) setNode(e *entry, nodeID string, f func(*NodeState)) {
	m.mu.Lock()
	ns := e.state.Nodes[nodeID]
	f(&ns)
	if ns.Status != StatusQueued {
		ns.QueuePos = 0 // sıra konumu yalnızca queued durumunda anlamlı
	}
	e.state.Nodes[nodeID] = ns
	id := e.state.ID
	m.mu.Unlock()
	msg := ns.Error
	if msg == "" {
		msg = ns.Warning
	}
	m.emitNode(id, nodeID, ns, msg)
}

// setNodeIfHandle setNode gibidir; ancak düğümün handle'ı hâlâ hid ise uygular
// (durdurulup yeniden başlatılmış düğümü eski izleyiciler bozamaz). Uygulandıysa true.
func (m *Manager) setNodeIfHandle(e *entry, nodeID, hid string, f func(*NodeState)) bool {
	m.mu.Lock()
	ns, ok := e.state.Nodes[nodeID]
	if !ok || ns.Handle.ID == "" || ns.Handle.ID != hid {
		m.mu.Unlock()
		return false
	}
	f(&ns)
	if ns.Status != StatusQueued {
		ns.QueuePos = 0 // sıra konumu yalnızca queued durumunda anlamlı
	}
	e.state.Nodes[nodeID] = ns
	id := e.state.ID
	m.mu.Unlock()
	msg := ns.Error
	if msg == "" {
		msg = ns.Warning
	}
	m.emitNode(id, nodeID, ns, msg)
	return true
}

func (m *Manager) warn(e *entry, format string, a ...any) {
	m.mu.Lock()
	e.state.Warnings = append(e.state.Warnings, fmt.Sprintf(format, a...))
	m.mu.Unlock()
}

func isBridgeKind(k model.NodeKind) bool { return k == model.KindSwitch || k == model.KindInternet }

// Deploy topolojiyi kurar. Hata olursa o ana kadar kurulanlar geri alınır,
// durum "error" olur ve hata döner.
func (m *Manager) Deploy(ctx context.Context, topo *model.Topology) error {
	if topo == nil {
		return errors.New("lab: topoloji nil")
	}
	if err := topo.Validate(); err != nil {
		return fmt.Errorf("lab: topoloji geçersiz: %w", err)
	}
	// Çağıranın topolojisi paylaşılmasın: entry.topo üzerinde canlı güncellemeler
	// (SetLinkImpairLive) ve arka plan okuyucuları kendi kopyasıyla çalışır.
	topo = cloneTopology(topo)
	e := m.entry(topo.ID)
	e.op.Lock()
	defer e.op.Unlock()

	m.mu.Lock()
	if st := e.state.Status; st == StatusDeploying || st == StatusRunning {
		m.mu.Unlock()
		return fmt.Errorf("%w: %s (%s)", ErrAlreadyDeployed, topo.ID, st)
	}
	e.state = LabState{ID: topo.ID, Nodes: map[string]NodeState{}, Links: map[string]LinkState{}, Warnings: []string{}}
	for _, n := range topo.Nodes {
		e.state.Nodes[n.ID] = NodeState{Kind: n.Kind, Status: StatusPending}
	}
	// Destroy sürmekte olan Deploy'u iptal edebilsin diye bağlamı saklanır.
	dctx, dcancel := context.WithCancel(ctx)
	e.cancel = dcancel
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		e.cancel = nil
		m.mu.Unlock()
		dcancel()
	}()
	m.setLab(e, StatusDeploying, "")

	if err := m.deploy(dctx, e, topo); err != nil {
		bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
		defer cancel()
		rbErr := m.destroyLocked(bg, e, topo.ID, true)
		msg := err.Error()
		if rbErr != nil {
			msg += "; geri alma hatası: " + rbErr.Error()
		}
		m.mu.Lock()
		for id, ns := range e.state.Nodes {
			if ns.Status != StatusError {
				ns.Status = StatusStopped
				e.state.Nodes[id] = ns
			}
		}
		m.mu.Unlock()
		m.setLab(e, StatusError, msg)
		if rbErr != nil {
			return errors.Join(err, fmt.Errorf("geri alma: %w", rbErr))
		}
		return err
	}
	m.mu.Lock()
	e.state.StartedAt = time.Now()
	m.mu.Unlock()
	m.setLab(e, StatusRunning, "")
	m.watchVMs(e, topo)
	return nil
}

type endpointInfo struct {
	node  *model.Node
	iface string
}

func (m *Manager) deploy(ctx context.Context, e *entry, topo *model.Topology) error {
	namer := netplumb.NewNamer(topo.ID)
	m.mu.Lock()
	e.topo, e.namer = topo, namer
	m.mu.Unlock()
	nodes := map[string]*model.Node{}
	for i := range topo.Nodes {
		nodes[topo.Nodes[i].ID] = &topo.Nodes[i]
	}

	// 1. vm düğümleri: şablon çözümü, RAM denetimi, yönetim ağı ayrımı.
	plan, err := m.prepareVMs(e, topo)
	if err != nil {
		return err
	}
	m.mu.Lock()
	e.plan = plan
	m.mu.Unlock()

	// 2. Adlar: tür başına sıralı toplu kayıt (deterministik çakışma çözümü).
	var bridgeKeys, vethKeys, tempKeys []string
	for _, n := range topo.Nodes {
		if isBridgeKind(n.Kind) {
			bridgeKeys = append(bridgeKeys, n.ID)
		}
	}
	for _, l := range topo.Links {
		a, b := nodes[l.A.NodeID], nodes[l.B.NodeID]
		for _, ep := range []model.Endpoint{l.A, l.B} {
			if isBridgeKind(nodes[ep.NodeID].Kind) {
				vethKeys = append(vethKeys, ep.NodeID+"/"+ep.Interface)
			}
		}
		if !isBridgeKind(a.Kind) && !isBridgeKind(b.Kind) {
			tempKeys = append(tempKeys, l.ID+"/a", l.ID+"/b")
		}
	}
	if plan.mgmt != nil {
		for _, id := range plan.mgmtNodes {
			vethKeys = append(vethKeys, id+"/"+rt.MgmtIfName)
		}
		namer.RegisterAll(kindMgmt, []string{mgmtKey})
	}
	namer.RegisterAll(netplumb.KindBridge, bridgeKeys)
	namer.RegisterAll(netplumb.KindVeth, vethKeys)
	namer.RegisterAll(netplumb.KindTemp, tempKeys)

	// 3. pc/router düğümleri (paralel).
	t0 := time.Now()
	if err := m.startDevices(ctx, e, topo, plan); err != nil {
		return err
	}
	m.logStep(topo.ID, "düğümler hazır", t0)

	// 4. switch ve internet köprüleri.
	t0 = time.Now()
	for _, n := range topo.Nodes {
		if !isBridgeKind(n.Kind) {
			continue
		}
		br := namer.Bridge(n.ID)
		var err error
		if n.Kind == model.KindSwitch {
			err = m.pl.CreateBridge(br)
		} else {
			err = m.setupInternet(e, n, br)
		}
		if err != nil {
			m.setNode(e, n.ID, func(s *NodeState) { s.Status = StatusError; s.Error = err.Error() })
			return fmt.Errorf("düğüm %s: %w", n.ID, err)
		}
		m.setNode(e, n.ID, func(s *NodeState) { s.Status = StatusRunning; s.Bridge = br })
	}

	m.logStep(topo.ID, "köprüler hazır", t0, "adet", len(bridgeKeys))
	if len(bridgeKeys) > 0 {
		if w := m.pl.FirewallWarning(); w != "" {
			m.warn(e, "%s", w)
		}
	}

	// 4b. vm yönetim ağı.
	if plan.mgmt != nil {
		t0 = time.Now()
		if err := m.setupMgmt(ctx, e, namer, nodes, plan); err != nil {
			return fmt.Errorf("yönetim ağı: %w", err)
		}
		m.logStep(topo.ID, "yönetim ağı hazır", t0, "vm", len(plan.mgmtNodes))
	}

	// 5. Linkler.
	t0 = time.Now()
	linked := map[model.Endpoint]bool{}
	for _, l := range topo.Links {
		if err := m.plugLink(ctx, e, namer, nodes, l); err != nil {
			return err
		}
		linked[l.A], linked[l.B] = true, true
	}

	m.logStep(topo.ID, "linkler hazır", t0, "adet", len(topo.Links))
	m.applyImpairs(e, topo)

	// 6. IP, yönlendirme, DHCP (düğümler paralel).
	t0 = time.Now()
	err = m.configureDevices(ctx, e, topo, linked)
	m.logStep(topo.ID, "IP/DHCP ayarları bitti", t0)
	if err != nil {
		return err
	}
	m.applyDay0(ctx, e, topo)
	return nil
}

func (m *Manager) startDevices(ctx context.Context, e *entry, topo *model.Topology, plan *vmPlan) error {
	var wg sync.WaitGroup
	var mu sync.Mutex
	var errs []error
	for _, n := range topo.Nodes {
		if isBridgeKind(n.Kind) {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := m.startNode(ctx, e, topo, n, plan.specs[n.ID]); err != nil {
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return errors.Join(errs...)
}

// startNode tek bir pc/router/vm düğümünü oluşturur, başlatır ve netns yolunu
// durumuna yazar (vm için durum booting, duraklatılmışsa queued olur). Hata durumunda düğüm "error"
// olur ve "düğüm <id>: ..." biçiminde sarılmış hata döner. Handle, geri alma
// için Create'ten hemen sonra durumda saklanır.
func (m *Manager) startNode(ctx context.Context, e *entry, topo *model.Topology, n model.Node, spec *rt.VMSpec) error {
	fail := func(err error) error {
		m.setNode(e, n.ID, func(s *NodeState) { s.Status = StatusError; s.Error = err.Error() })
		return fmt.Errorf("düğüm %s: %w", n.ID, err)
	}
	m.setNode(e, n.ID, func(s *NodeState) { s.Status = StatusDeploying })
	tn := time.Now()
	h, err := m.rt.Create(ctx, rt.NodeSpec{LabID: topo.ID, NodeID: n.ID, Kind: n.Kind, Image: n.Image, Hostname: n.Name, VM: spec})
	if err != nil {
		return fail(fmt.Errorf("oluşturulamadı: %w", err))
	}
	m.logStep(topo.ID, "düğüm oluşturuldu", tn, "dugum", n.ID)
	m.setNode(e, n.ID, func(s *NodeState) { s.Handle = h }) // geri alma için hemen kaydet
	if n.Kind == model.KindVM {
		m.attachDay0Media(ctx, e, topo, n, h, spec) // medya düğüm dizininde; Create'ten sonra
	}
	startErr := m.rt.Start(ctx, h)
	// Uyarılar başarısız başlatmada da alınır (birikmesinler).
	if ws, ok := m.rt.(rt.WarningSource); ok {
		for _, w := range ws.TakeWarnings(topo.ID, n.ID) {
			m.warn(e, "düğüm %s: %s", n.ID, w)
		}
	}
	if startErr != nil {
		return fail(fmt.Errorf("başlatılamadı: %w", startErr))
	}
	p, err := m.rt.NetnsPath(ctx, h)
	if err != nil {
		return fail(fmt.Errorf("netns yolu alınamadı: %w", err))
	}
	st := StatusRunning
	if n.Kind == model.KindVM {
		st = StatusBooting // hazır olana kadar (bkz. watchVMs)
		if spec != nil && spec.StartPaused {
			st = StatusQueued // duraklatılmış başlatıldı; açılış sırası bekleniyor
		}
	}
	m.setNode(e, n.ID, func(s *NodeState) { s.Status = st; s.NetnsPath = p })
	m.logStep(topo.ID, "düğüm başlatıldı", tn, "dugum", n.ID)
	return nil
}

// internetCIDR düğüm Config["subnet"] değerinden "gateway/önek" üretir.
// Ağ adresi verilirse gateway ilk kullanılabilir adres (.1) olur.
func internetCIDR(n model.Node) (string, error) {
	s := n.Config["subnet"]
	if s == "" {
		return DefaultInternetSubnet, nil
	}
	p, err := netip.ParsePrefix(s)
	if err != nil || !p.Addr().Is4() {
		return "", fmt.Errorf("subnet %q geçersiz (IPv4 CIDR olmalı)", s)
	}
	if p.Addr() == p.Masked().Addr() {
		return netip.PrefixFrom(p.Addr().Next(), p.Bits()).String(), nil
	}
	return p.String(), nil
}

func (m *Manager) setupInternet(e *entry, n model.Node, bridge string) error {
	cidr, err := internetCIDR(n)
	if err != nil {
		return err
	}
	uplink, err := m.uplinkIf()
	if err != nil {
		return err
	}
	c, err := m.pl.SetupInternet(bridge, cidr, uplink)
	if err != nil {
		return fmt.Errorf("internet kurulamadı: %w", err)
	}
	e.inets = append(e.inets, c)
	return nil
}

// uplinkIf yapılandırılmış ya da otomatik bulunan uplink arayüzünü döner.
func (m *Manager) uplinkIf() (string, error) {
	if m.uplink != "" {
		return m.uplink, nil
	}
	u, err := m.pl.UplinkInterface()
	if err != nil {
		return "", fmt.Errorf("uplink bulunamadı: %w", err)
	}
	return u, nil
}

func (m *Manager) netns(e *entry, nodeID string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return e.state.Nodes[nodeID].NetnsPath
}

// plugLink linki kurar, vm uçlarını runtime'a bağlar ve durumuna (e.state.Links) yazar.
func (m *Manager) plugLink(ctx context.Context, e *entry, namer *netplumb.Namer, nodes map[string]*model.Node, l model.Link) error {
	ls, err := m.setupLink(e, namer, nodes, l)
	if err != nil {
		return fmt.Errorf("link %s: %w", l.ID, err)
	}
	if err := m.bindLinkVMs(ctx, e, nodes, l); err != nil {
		return fmt.Errorf("link %s: %w", l.ID, err)
	}
	m.mu.Lock()
	e.state.Links[l.ID] = ls
	m.mu.Unlock()
	return nil
}

func (m *Manager) setupLink(e *entry, namer *netplumb.Namer, nodes map[string]*model.Node, l model.Link) (LinkState, error) {
	a, b := nodes[l.A.NodeID], nodes[l.B.NodeID]
	ls := LinkState{HostIfs: []string{}}
	ls.Endpoints[0] = LinkEndpoint{NodeID: a.ID, Interface: l.A.Interface, Ifname: l.A.Interface}
	ls.Endpoints[1] = LinkEndpoint{NodeID: b.ID, Interface: l.B.Interface, Ifname: l.B.Interface}
	ba, bb := isBridgeKind(a.Kind), isBridgeKind(b.Kind)
	switch {
	case !ba && !bb: // cihaz-cihaz: doğrudan veth
		nsA, nsB := m.netns(e, a.ID), m.netns(e, b.ID)
		ls.Endpoints[0].NetnsPath, ls.Endpoints[1].NetnsPath = nsA, nsB
		if err := m.pl.CreateVethPair(nsA, l.A.Interface, nsB, l.B.Interface, namer.Temp(l.ID+"/a"), namer.Temp(l.ID+"/b")); err != nil {
			return ls, err
		}
		ls.Capture = Capture{Netns: nsA, Ifname: l.A.Interface}
	case ba && bb: // bridge-bridge: host'ta veth çifti
		vA, vB := namer.Veth(a.ID, l.A.Interface), namer.Veth(b.ID, l.B.Interface)
		ls.Endpoints[0].NetnsPath, ls.Endpoints[1].NetnsPath = HostNetns, HostNetns
		ls.Endpoints[0].Ifname, ls.Endpoints[1].Ifname = vA, vB
		if err := m.pl.ConnectBridges(namer.Bridge(a.ID), vA, namer.Bridge(b.ID), vB); err != nil {
			return ls, err
		}
		ls.HostIfs = []string{vA, vB}
		ls.Capture = Capture{Netns: HostNetns, Ifname: vA}
	default: // cihaz-bridge
		devIdx, brIdx := 0, 1
		dev, br, devIf, brIf := a, b, l.A.Interface, l.B.Interface
		if ba {
			devIdx, brIdx = 1, 0
			dev, br, devIf, brIf = b, a, l.B.Interface, l.A.Interface
		}
		ns := m.netns(e, dev.ID)
		host := namer.Veth(br.ID, brIf)
		ls.Endpoints[devIdx].NetnsPath = ns
		ls.Endpoints[brIdx].NetnsPath, ls.Endpoints[brIdx].Ifname = HostNetns, host
		if err := m.pl.AttachToBridge(namer.Bridge(br.ID), ns, devIf, host); err != nil {
			return ls, err
		}
		ls.HostIfs = []string{host}
		ls.Capture = Capture{Netns: ns, Ifname: devIf}
	}
	return ls, nil
}

func (m *Manager) configureDevices(ctx context.Context, e *entry, topo *model.Topology, linked map[model.Endpoint]bool) error {
	var wg sync.WaitGroup
	var mu sync.Mutex
	var errs []error
	for _, n := range topo.Nodes {
		if isBridgeKind(n.Kind) {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			tn := time.Now()
			defer func() { m.logStep(topo.ID, "düğüm yapılandırıldı", tn, "dugum", n.ID) }()
			if err := m.configureDevice(ctx, e, n, linked); err != nil {
				mu.Lock()
				errs = append(errs, fmt.Errorf("düğüm %s: %w", n.ID, err))
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return errors.Join(errs...)
}

func (m *Manager) configureDevice(ctx context.Context, e *entry, n model.Node, linked map[model.Endpoint]bool) error {
	return m.configureDeviceOpts(ctx, e, n, linked, false)
}

// configureDeviceOpts configureDevice'tır; lenient ise (düğüm işlemleri) bağlı
// olmayan arayüzler için uyarı verilmez ve varsayılan rota hatası uyarıya düşer
// (karşı uç durdurulmuş olabilir).
func (m *Manager) configureDeviceOpts(ctx context.Context, e *entry, n model.Node, linked map[model.Endpoint]bool, lenient bool) error {
	if n.Kind == model.KindVM {
		return nil // vm'ye IP/route/DHCP/ip_forward uygulanmaz; konuk kendi yapılandırır
	}
	m.mu.Lock()
	ns := e.state.Nodes[n.ID]
	m.mu.Unlock()
	var dhcp []string
	for _, ifc := range n.Interfaces {
		if ifc.IPv4 == "" {
			continue
		}
		if !linked[model.Endpoint{NodeID: n.ID, Interface: ifc.Name}] {
			if lenient {
				continue
			}
			m.warn(e, "%s/%s: arayüz bir linke bağlı değil; IP (%s) atanmadı", n.ID, ifc.Name, ifc.IPv4)
			continue
		}
		if ifc.IPv4 == "dhcp" {
			dhcp = append(dhcp, ifc.Name)
			continue
		}
		if err := m.pl.SetAddr(ns.NetnsPath, ifc.Name, ifc.IPv4); err != nil {
			return err
		}
	}
	if n.Kind == model.KindRouter {
		if err := m.pl.SetSysctl(ns.NetnsPath, "net.ipv4.ip_forward", "1"); err != nil {
			return err
		}
	}
	for _, name := range dhcp {
		if msg := m.runDHCP(ctx, ns.Handle, name); msg != "" {
			m.warn(e, "%s/%s: DHCP ile adres alınamadı: %s", n.ID, name, msg)
		}
	}
	if gw := n.Config["gateway"]; gw != "" {
		if err := m.pl.SetDefaultRoute(ns.NetnsPath, gw); err != nil {
			if lenient {
				m.warn(e, "%s: varsayılan rota kurulamadı: %v", n.ID, err)
				return nil
			}
			return err
		}
	}
	return nil
}

// runDHCP düğümde udhcpc (busybox) ya da dhclient dener; başarısızlıkta
// nedenini (boş değilse) döner. Başarısızlık hata değil uyarıdır.
func (m *Manager) runDHCP(ctx context.Context, h rt.Handle, ifName string) string {
	ctx, cancel := context.WithTimeout(ctx, dhcpTimeout)
	defer cancel()
	var reasons []string
	for _, cmd := range [][]string{
		{"udhcpc", "-i", ifName, "-q", "-n"},
		{"dhclient", "-1", ifName},
	} {
		_, stderr, code, err := m.rt.Exec(ctx, h, cmd)
		if err == nil && code == 0 {
			return ""
		}
		switch {
		case err != nil:
			reasons = append(reasons, fmt.Sprintf("%s: %v", cmd[0], err))
		case code == 127:
			reasons = append(reasons, cmd[0]+": bulunamadı")
		default:
			reasons = append(reasons, fmt.Sprintf("%s: çıkış %d %s", cmd[0], code, strings.TrimSpace(string(stderr))))
		}
	}
	return strings.Join(reasons, "; ")
}

var (
	labPrefixRe = regexp.MustCompile(`^nl[0-9a-f]{8}$`)
)

// Destroy lab'ı yıkar; idempotenttir (bilinmeyen/yıkılmış lab için de
// artık kaynakları temizler). Kısmi hatalarda devam edip hataları birleştirir.
// Lab için sürmekte olan bir Deploy varsa önce onun bağlamı iptal edilir
// (Deploy hata ile döner ve kendi geri almasını yapar), sonra sıra beklenir.
func (m *Manager) Destroy(ctx context.Context, labID string) error {
	if !model.ValidID(labID) {
		return fmt.Errorf("lab: kimlik %q geçersiz", labID)
	}
	e := m.entry(labID)
	m.mu.Lock()
	if e.cancel != nil {
		e.cancel()
	}
	m.mu.Unlock()
	e.op.Lock()
	defer e.op.Unlock()
	return m.destroyLocked(ctx, e, labID, false)
}

// destroyLocked e.op tutulurken çalışır. quiet ise lab düzeyi durum/olay
// güncellenmez (Deploy geri almada çağıran 'error' durumunu kendisi yazar).
func (m *Manager) destroyLocked(ctx context.Context, e *entry, labID string, quiet bool) error {
	var errs []error
	m.stopNodeWatchers(e) // vm hazır olma izleyicileri durdurulur (durum yazmasınlar)
	m.mu.Lock()
	prevStatus := e.state.Status
	handles := map[string]rt.Handle{}
	for _, ns := range e.state.Nodes {
		if ns.Handle.ID != "" {
			handles[ns.Handle.ID] = ns.Handle
		}
	}
	m.mu.Unlock()
	if hs, err := m.rt.List(ctx, labID); err != nil {
		errs = append(errs, fmt.Errorf("düğümler listelenemedi: %w", err))
	} else {
		for _, h := range hs {
			if _, ok := handles[h.ID]; !ok {
				handles[h.ID] = h
			}
		}
	}
	var wg sync.WaitGroup
	var emu sync.Mutex
	for _, h := range handles {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := m.releaseNode(ctx, h); err != nil {
				emu.Lock()
				errs = append(errs, fmt.Errorf("düğüm %s kaldırılamadı: %w", h.NodeID, err))
				emu.Unlock()
			}
		}()
	}
	wg.Wait()
	for _, c := range e.inets {
		if err := c.Close(); err != nil {
			errs = append(errs, fmt.Errorf("internet kapatılamadı: %w", err))
		}
	}
	e.inets = nil
	if e.mgmt != nil {
		if err := e.mgmt.Close(); err != nil {
			errs = append(errs, fmt.Errorf("yönetim ağı kapatılamadı: %w", err))
		}
		e.mgmt = nil
	}
	if err := m.pl.Teardown(netplumb.NewNamer(labID).Prefix()); err != nil {
		errs = append(errs, fmt.Errorf("ağ kaynakları silinemedi: %w", err))
	}

	err := errors.Join(errs...)
	m.mu.Lock()
	e.topo, e.namer, e.plan = nil, nil, nil
	m.mu.Unlock()
	if prevStatus == "" && err == nil {
		return nil // hiç deploy edilmemiş lab: görünür duruma sokma
	}
	m.mu.Lock()
	if e.state.Nodes == nil {
		e.state.Nodes = map[string]NodeState{}
	}
	ids := make([]string, 0, len(e.state.Nodes))
	for id, ns := range e.state.Nodes {
		if !quiet || ns.Status != StatusError { // geri almada hatalı düğümün durumu korunur
			ns.Status = StatusStopped
		}
		if err == nil {
			ns.Handle, ns.NetnsPath, ns.Bridge = rt.Handle{}, "", ""
		}
		e.state.Nodes[id] = ns
		ids = append(ids, id)
	}
	if err == nil {
		e.state.Links = map[string]LinkState{}
		e.state.Mgmt = nil
	}
	m.mu.Unlock()
	sort.Strings(ids)
	for _, id := range ids {
		m.emit(EventNodeStatus, labID, id, StatusStopped, "")
	}
	switch {
	case quiet:
	case err != nil:
		m.setLab(e, StatusError, err.Error())
	default:
		m.setLab(e, StatusStopped, "")
	}
	return err
}

// Cleanup bellekte durum yokken (ör. süreç yeniden başlayınca) kalan tüm netlab
// kaynaklarını temizler: runtime.ListAll ile bulunan düğümler, önekli
// link/bridge/nft kuralları ve artakalan dnsmasq süreçleri. Şu anda bu
// Manager'da deploying/running olan lab'lar atlanır. ip_forward'ın önceki
// değeri süreç ölünce kaybolduğundan geri yüklenemez.
//
// Başlangıçta, herhangi bir Deploy başlamadan ÖNCE çağrılmalıdır: eşzamanlı
// bir Deploy ile arasında yarış penceresi vardır (Deploy henüz deploying
// durumuna geçmeden kurduğu kaynaklar "artık" sayılıp silinebilir).
func (m *Manager) Cleanup(ctx context.Context) error {
	var errs []error
	active := map[string]bool{}
	m.mu.Lock()
	for id, e := range m.labs {
		if st := e.state.Status; st == StatusDeploying || st == StatusRunning {
			active[netplumb.NewNamer(id).Prefix()] = true
		}
	}
	m.mu.Unlock()

	prefixes := map[string]bool{}
	hs, err := m.rt.ListAll(ctx)
	if err != nil {
		errs = append(errs, fmt.Errorf("düğümler listelenemedi: %w", err))
	}
	for _, h := range hs {
		p := ""
		if h.LabID != "" {
			p = netplumb.NewNamer(h.LabID).Prefix()
		} else if len(h.ID) >= 10 && labPrefixRe.MatchString(h.ID[:10]) {
			p = h.ID[:10]
		}
		if active[p] {
			continue
		}
		if p != "" {
			prefixes[p] = true
		}
		if err := m.releaseNode(ctx, h); err != nil {
			errs = append(errs, fmt.Errorf("düğüm %s kaldırılamadı: %w", h.ID, err))
		}
	}
	known, err := m.pl.KnownPrefixes()
	if err != nil {
		errs = append(errs, fmt.Errorf("önekler taranamadı: %w", err))
	}
	for _, p := range known {
		if labPrefixRe.MatchString(p) && !active[p] {
			prefixes[p] = true
		}
	}
	sorted := make([]string, 0, len(prefixes))
	for p := range prefixes {
		sorted = append(sorted, p)
	}
	sort.Strings(sorted)
	for _, p := range sorted {
		if err := m.pl.Teardown(p); err != nil {
			errs = append(errs, fmt.Errorf("önek %s temizlenemedi: %w", p, err))
		}
	}
	return errors.Join(errs...)
}
