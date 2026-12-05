package lab

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/model"
	"github.com/stewieko-lgtm/netlab/internal/netplumb"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

// Düğüm işlemleri (NodeAction) için eylemler.
const (
	ActionStart   = "start"
	ActionStop    = "stop"
	ActionRestart = "restart"
)

var (
	// ErrNotRunning lab çalışmıyorken (ya da bilinmiyorken) NodeAction çağrılırsa döner.
	ErrNotRunning = errors.New("lab: lab çalışmıyor")
	// ErrInvalidAction bilinmeyen eylem için döner.
	ErrInvalidAction = errors.New("lab: geçersiz düğüm eylemi")
)

const nodeOpTimeout = 10 * time.Minute

// nodeWatcher bir vm düğümünün hazır olma izleyicisidir.
type nodeWatcher struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// NodeAction çalışan lab'ın düğümleri üzerinde start/stop/restart uygular.
// Kabul edilen düğümler için iş arka planda sürer; ilerleme düğüm durum
// olaylarıyla (ve link değişince EventLinksChanged ile) bildirilir. Meşgul,
// bilinmeyen, köprü türü (switch/internet) ya da durumu uygun olmayan düğümler
// rejected'a girer. Lab running değilse ErrNotRunning döner.
func (m *Manager) NodeAction(ctx context.Context, labID, action string, nodes []string) ([]string, map[string]string, error) {
	switch action {
	case ActionStart, ActionStop, ActionRestart:
	default:
		return nil, nil, fmt.Errorf("%w: %q", ErrInvalidAction, action)
	}
	m.mu.Lock()
	e, ok := m.labs[labID]
	if !ok || e.state.Status != StatusRunning || e.topo == nil {
		m.mu.Unlock()
		return nil, nil, fmt.Errorf("%w: %s", ErrNotRunning, labID)
	}
	rejected := map[string]string{}
	accepted := []string{}
	seen := map[string]bool{}
	byID := map[string]model.Node{}
	for _, n := range e.topo.Nodes {
		byID[n.ID] = n
	}
	for _, id := range nodes {
		if seen[id] {
			continue
		}
		seen[id] = true
		n, known := byID[id]
		ns := e.state.Nodes[id]
		switch {
		case !known:
			rejected[id] = "bilinmeyen düğüm"
		case isBridgeKind(n.Kind):
			rejected[id] = "switch/internet düğümü başlatılıp durdurulamaz"
		case e.busy[id]:
			rejected[id] = "meşgul"
		case action == ActionStart && ns.Status != StatusStopped:
			rejected[id] = "düğüm zaten çalışıyor"
		case action == ActionStop && ns.Status == StatusStopped:
			rejected[id] = "düğüm zaten durdurulmuş"
		case ns.Status == StatusPending || ns.Status == StatusDeploying:
			rejected[id] = "düğüm henüz hazır değil"
		default:
			if e.busy == nil {
				e.busy = map[string]bool{}
			}
			e.busy[id] = true
			accepted = append(accepted, id)
		}
	}
	if len(accepted) > 0 {
		e.nodeWG.Add(1)
	}
	m.mu.Unlock()
	if len(accepted) > 0 {
		go m.runNodeOps(e, action, accepted)
	}
	return accepted, rejected, nil
}

// waitNodeOps lab'daki kabul edilmiş düğüm işlemlerinin bitmesini bekler (testler için).
func (m *Manager) waitNodeOps(labID string) {
	m.mu.Lock()
	e := m.labs[labID]
	m.mu.Unlock()
	if e != nil {
		e.nodeWG.Wait()
	}
}

func (m *Manager) runNodeOps(e *entry, action string, ids []string) {
	defer e.nodeWG.Done()
	e.op.Lock()
	defer e.op.Unlock()
	defer func() {
		m.mu.Lock()
		for _, id := range ids {
			delete(e.busy, id)
		}
		m.mu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(context.Background(), nodeOpTimeout)
	defer cancel()
	m.mu.Lock()
	topo, namer := e.topo, e.namer
	if e.state.Status != StatusRunning || topo == nil || namer == nil {
		m.mu.Unlock()
		return // bu arada lab yıkıldı
	}
	e.cancel = cancel // Destroy sürmekte olan başlatmayı iptal edebilsin
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		e.cancel = nil
		m.mu.Unlock()
	}()
	nodes := map[string]model.Node{}
	for _, n := range topo.Nodes {
		nodes[n.ID] = n
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		n := nodes[id]
		m.mu.Lock()
		cur := e.state.Nodes[id].Status
		m.mu.Unlock()
		if action != ActionStart && cur != StatusStopped {
			// Durdurma iptal edilen bağlamdan etkilenmesin (yarım kalmasın).
			if err := m.stopNode(context.WithoutCancel(ctx), e, topo, n); err != nil {
				m.warn(e, "düğüm %s durdurulamadı: %v", id, err)
				continue
			}
		}
		if action != ActionStop {
			if err := m.startNodeOp(ctx, e, topo, namer, n); err != nil {
				m.warn(e, "düğüm %s başlatılamadı: %v", id, err)
			}
		}
	}
}

func (m *Manager) emitLinks(e *entry) {
	m.mu.Lock()
	id, st := e.state.ID, e.state.Status
	m.mu.Unlock()
	m.emit(EventLinksChanged, id, "", st, "")
}

// linkLive bağlantı ucundaki düğümün şu an ağda olup olmadığını söyler.
func linkLive(e *entry, nodes map[string]model.Node, id string) bool {
	if isBridgeKind(nodes[id].Kind) {
		return true
	}
	st := e.state.Nodes[id].Status
	return st == StatusRunning || st == StatusBooting || st == StatusQueued
}

func nodeMap(topo *model.Topology) map[string]model.Node {
	nodes := map[string]model.Node{}
	for _, n := range topo.Nodes {
		nodes[n.ID] = n
	}
	return nodes
}

// stopNode çalışan düğümü durdurur: linklerinin karşı ucunu (canlıysa) down
// yapar, düğümü releaseNode ile bırakır (kalıcı veri korunur), link kayıtlarını
// siler ve durumu stopped yapar. Çift çağrı zararsızdır (handle yoksa atlanır).
func (m *Manager) stopNode(ctx context.Context, e *entry, topo *model.Topology, n model.Node) error {
	m.cancelNodeWatch(e, n.ID)
	nodes := nodeMap(topo)
	type peerEnd struct{ ns, ifname string }
	var peers []peerEnd
	var linkIDs []string
	m.mu.Lock()
	h := e.state.Nodes[n.ID].Handle
	for _, l := range topo.Links {
		if l.A.NodeID != n.ID && l.B.NodeID != n.ID {
			continue
		}
		ls, ok := e.state.Links[l.ID]
		if !ok {
			continue
		}
		linkIDs = append(linkIDs, l.ID)
		idx := 1
		other := l.B.NodeID
		if l.B.NodeID == n.ID {
			idx, other = 0, l.A.NodeID
		}
		if linkLive(e, nodes, other) {
			peers = append(peers, peerEnd{ls.Endpoints[idx].NetnsPath, ls.Endpoints[idx].Ifname})
		}
	}
	m.mu.Unlock()
	// Karşı uçlar önce down yapılır; arayüz zaten yok olduysa hata yok sayılır.
	for _, p := range peers {
		_ = m.pl.SetLinkUp(p.ns, p.ifname, false)
	}
	if h.ID != "" {
		if err := m.releaseNode(ctx, h); err != nil {
			m.setNode(e, n.ID, func(s *NodeState) { s.Status = StatusError; s.Error = err.Error() })
			return err
		}
	}
	m.mu.Lock()
	for _, id := range linkIDs {
		delete(e.state.Links, id)
	}
	m.mu.Unlock()
	m.setNode(e, n.ID, func(s *NodeState) {
		s.Status, s.Handle, s.NetnsPath, s.Error, s.Warning = StatusStopped, rt.Handle{}, "", "", ""
	})
	m.emitLinks(e)
	return nil
}

// startNodeOp durmuş düğümü yeniden başlatır: oluşturur, vm yönetim NIC'ini
// bağlar, canlı uçlarla linklerini kurar, karşı uçları up yapar, bozulmaları ve
// IP/day0 yapılandırmasını yeniden uygular.
func (m *Manager) startNodeOp(ctx context.Context, e *entry, topo *model.Topology, namer *netplumb.Namer, n model.Node) error {
	m.mu.Lock()
	plan := e.plan
	m.mu.Unlock()
	var spec *rt.VMSpec
	if plan != nil {
		spec = plan.specs[n.ID]
	}
	if n.Kind == model.KindVM && spec == nil {
		err := errors.New("vm planı bulunamadı")
		m.setNode(e, n.ID, func(s *NodeState) { s.Status = StatusStopped; s.Error = err.Error() })
		return err
	}
	var plugged []model.Link
	// abort yarım kalan başlatmayı geri alır; düğüm hata mesajıyla stopped olur.
	abort := func(err error) error {
		bg := context.WithoutCancel(ctx)
		m.mu.Lock()
		h := e.state.Nodes[n.ID].Handle
		for _, l := range plugged {
			delete(e.state.Links, l.ID)
		}
		m.mu.Unlock()
		if h.ID != "" {
			if rerr := m.releaseNode(bg, h); rerr != nil {
				err = errors.Join(err, fmt.Errorf("geri alma: %w", rerr))
			}
		}
		m.setNode(e, n.ID, func(s *NodeState) {
			s.Status, s.Handle, s.NetnsPath, s.Error = StatusStopped, rt.Handle{}, "", err.Error()
		})
		m.emitLinks(e)
		return err
	}
	if err := m.startNode(ctx, e, topo, n, spec); err != nil {
		return abort(err)
	}
	m.mu.Lock()
	mgmtOK := e.mgmt != nil && plan != nil && plan.mgmt != nil
	m.mu.Unlock()
	if mgmtOK && plan.specs[n.ID] != nil && plan.specs[n.ID].MgmtNIC {
		ns := m.netns(e, n.ID)
		br := namer.Name(kindMgmt, mgmtKey)
		if err := m.pl.AttachToBridge(br, ns, rt.MgmtIfName, namer.Veth(n.ID, rt.MgmtIfName)); err != nil {
			return abort(fmt.Errorf("%s köprüye bağlanamadı: %w", rt.MgmtIfName, err))
		}
		if err := m.bindVM(ctx, e, n.ID, rt.MgmtIfName); err != nil {
			return abort(err)
		}
	}

	nodes := map[string]model.Node{}
	nodePtrs := map[string]*model.Node{}
	for i := range topo.Nodes {
		nodes[topo.Nodes[i].ID] = topo.Nodes[i]
		nodePtrs[topo.Nodes[i].ID] = &topo.Nodes[i]
	}
	linked := map[model.Endpoint]bool{}
	peerLinked := map[string]map[model.Endpoint]bool{}
	for _, l := range topo.Links {
		var other string
		switch n.ID {
		case l.A.NodeID:
			other = l.B.NodeID
		case l.B.NodeID:
			other = l.A.NodeID
		default:
			continue
		}
		m.mu.Lock()
		live := linkLive(e, nodes, other)
		m.mu.Unlock()
		if !live {
			continue // karşı uç durdurulmuş; o başlayınca link kurulur
		}
		if !isBridgeKind(nodes[other].Kind) {
			// Savunma: durdurulan düğümün netns'i çekirdekte asenkron yıkılır; karşı
			// uçtaki eski veth henüz silinmemişse aynı adlı yeni arayüz "file exists" verir.
			peerIf := l.B.Interface
			if l.B.NodeID == n.ID {
				peerIf = l.A.Interface
			}
			if err := m.pl.DeleteLink(m.netns(e, other), peerIf); err != nil {
				m.warn(e, "düğüm %s: eski %s arayüzü silinemedi: %v", other, peerIf, err)
			}
		}
		if err := m.plugLink(ctx, e, namer, nodePtrs, l); err != nil {
			return abort(err)
		}
		plugged = append(plugged, l)
		linked[l.A], linked[l.B] = true, true
		if !isBridgeKind(nodes[other].Kind) {
			if peerLinked[other] == nil {
				peerLinked[other] = map[model.Endpoint]bool{}
			}
			ep := l.A
			if l.A.NodeID == n.ID {
				ep = l.B
			}
			peerLinked[other][ep] = true
		}
	}

	// Karşı uçları (ve kendi uçlarını) up yap.
	m.mu.Lock()
	var ups []LinkEndpoint
	for _, l := range plugged {
		for _, ep := range e.state.Links[l.ID].Endpoints {
			ups = append(ups, ep)
		}
	}
	m.mu.Unlock()
	for _, ep := range ups {
		if err := m.pl.SetLinkUp(ep.NetnsPath, ep.Ifname, true); err != nil {
			m.warn(e, "%s/%s açılamadı: %v", ep.NodeID, ep.Interface, err)
		}
	}

	// Bozulmalar güncel topolojiden okunur: bu işlem sürerken SetLinkImpairLive
	// bir linki değiştirmiş olabilir (topo, işlem başındaki anlık görüntüdür).
	m.mu.Lock()
	curTopo := e.topo
	m.mu.Unlock()
	if curTopo == nil {
		curTopo = topo
	}
	curLinks := map[string]model.Link{}
	for _, l := range curTopo.Links {
		curLinks[l.ID] = l
	}
	sub := *topo
	sub.Links = nil
	for _, l := range plugged {
		if cl, ok := curLinks[l.ID]; ok {
			l = cl
		}
		sub.Links = append(sub.Links, l)
	}
	m.applyImpairs(e, &sub)

	if err := m.configureDeviceOpts(ctx, e, n, linked, true); err != nil {
		return abort(err)
	}
	peerIDs := make([]string, 0, len(peerLinked))
	for id := range peerLinked {
		peerIDs = append(peerIDs, id)
	}
	sort.Strings(peerIDs)
	for _, id := range peerIDs {
		// Karşı uç arayüzü düğümle birlikte yok olmuştu; adres/rota yeniden kurulur.
		if err := m.configureDeviceOpts(ctx, e, nodes[id], peerLinked[id], true); err != nil {
			m.warn(e, "düğüm %s yeniden yapılandırılamadı: %v", id, err)
		}
	}
	sub2 := *topo
	sub2.Nodes = []model.Node{n}
	m.applyDay0(ctx, e, &sub2)

	m.setNode(e, n.ID, func(s *NodeState) { s.Error, s.Warning = "", "" })
	m.watchNodeVM(e, n)
	m.emitLinks(e)
	return nil
}

// watchNodeVM vm düğümü için hazır olma beklemesini başlatır (booting -> running).
// Runtime ReadyWaiter değilse ya da düğüm vm değilse hemen running olur. Açılış
// kuyruğu etkinse (bkz. bootqueue.go) düğüm önce sıradan yer alır (queued), sonra
// ResumeBoot ile açılır.
func (m *Manager) watchNodeVM(e *entry, n model.Node) {
	if n.Kind != model.KindVM {
		return
	}
	w, hasWaiter := m.rt.(rt.ReadyWaiter)
	bg, isGate := m.rt.(rt.BootGate)
	var spec *rt.VMSpec
	m.mu.Lock()
	if e.plan != nil {
		spec = e.plan.specs[n.ID]
	}
	m.mu.Unlock()
	q := m.bootQueue()
	gated := isGate && spec != nil && spec.StartPaused && q != nil
	if !gated && !hasWaiter {
		m.setNode(e, n.ID, func(s *NodeState) { s.Status = StatusRunning })
		return
	}
	timeout := m.readyTimeout
	if timeout <= 0 {
		timeout = vmReadyTimeout
	}
	wctx, cancel := context.WithCancel(context.Background())
	nw := &nodeWatcher{cancel: cancel, done: make(chan struct{})}
	m.mu.Lock()
	if e.nodeWatch == nil {
		e.nodeWatch = map[string]*nodeWatcher{}
	}
	if old := e.nodeWatch[n.ID]; old != nil {
		old.cancel() // aynı düğüm için eski izleyici kalmasın
	}
	e.nodeWatch[n.ID] = nw
	h := e.state.Nodes[n.ID].Handle
	m.mu.Unlock()
	id := n.ID
	var ticket *bootWaiter
	if gated {
		// Sıraya senkron girilir: çağrı sırası (deploy'da düğüm kimliği sırası) FIFO sırasıdır.
		ticket = q.enter(func(p int) {
			m.setNodeIfHandle(e, id, h.ID, func(s *NodeState) {
				if s.Status == StatusQueued {
					s.QueuePos = p
				}
			})
		})
	}
	go func() {
		defer close(nw.done)
		holdAfter := false
		if gated {
			release, err := q.wait(wctx, ticket)
			if err != nil {
				return
			}
			defer release()
			slot := time.AfterFunc(m.bootSlotMax, release)
			defer slot.Stop()
			if wctx.Err() != nil {
				return
			}
			if !m.setNodeIfHandle(e, id, h.ID, func(s *NodeState) { s.Status, s.QueuePos = StatusBooting, 0 }) {
				return
			}
			if err := bg.ResumeBoot(wctx, h); err != nil && !errors.Is(err, rt.ErrUnsupported) {
				if wctx.Err() == nil && m.setNodeIfHandle(e, id, h.ID, func(s *NodeState) { s.Status = StatusError; s.Error = err.Error() }) {
					m.warn(e, "vm %s açılışı sürdürülemedi: %v", id, err)
				}
				return
			}
			holdAfter = spec.ReadyRegex == ""
		}
		if !hasWaiter {
			m.setNodeIfHandle(e, id, h.ID, func(s *NodeState) { s.Status = StatusRunning })
		} else {
			tctx, tcancel := context.WithTimeout(wctx, timeout)
			defer tcancel()
			err := w.WaitReady(tctx, h)
			if wctx.Err() != nil {
				return
			}
			// Düğümün handle'ı değiştiyse (durdu/yeniden başladı) bu izleyici eskidir.
			switch {
			case err == nil || errors.Is(err, rt.ErrUnsupported):
				m.setNodeIfHandle(e, id, h.ID, func(s *NodeState) { s.Status = StatusRunning })
			case tctx.Err() != nil:
				msg := fmt.Sprintf("vm %s %s içinde hazır olmadı; çalışıyor kabul edildi", id, timeout)
				if m.setNodeIfHandle(e, id, h.ID, func(s *NodeState) { s.Status = StatusRunning; s.Warning = msg }) {
					m.warn(e, "%s", msg)
				}
			default:
				if m.setNodeIfHandle(e, id, h.ID, func(s *NodeState) { s.Status = StatusError; s.Error = err.Error() }) {
					m.warn(e, "vm %s hazır olma beklemesi başarısız: %v", id, err)
				}
				return
			}
		}
		if holdAfter {
			// ReadyRegex'siz şablonda hazır olma sinyali yok; yer bir süre tutulur.
			t := time.NewTimer(m.bootHold)
			defer t.Stop()
			select {
			case <-t.C:
			case <-wctx.Done():
			}
		}
	}()
}

// cancelNodeWatch düğümün hazır olma izleyicisini iptal eder ve bitmesini bekler.
func (m *Manager) cancelNodeWatch(e *entry, id string) {
	m.mu.Lock()
	nw := e.nodeWatch[id]
	delete(e.nodeWatch, id)
	m.mu.Unlock()
	if nw != nil {
		nw.cancel()
		<-nw.done
	}
}

// stopNodeWatchers tüm düğüm izleyicilerini iptal eder ve bekler.
func (m *Manager) stopNodeWatchers(e *entry) {
	m.mu.Lock()
	ids := make([]string, 0, len(e.nodeWatch))
	for id := range e.nodeWatch {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	for _, id := range ids {
		m.cancelNodeWatch(e, id)
	}
}
