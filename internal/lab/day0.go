package lab

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/day0"
	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

const (
	day0Timeout = 60 * time.Second
	// day0TmpTemplate FRR day0 metni için geçici dosya şablonudur. netnsrt'de
	// Exec host dosya sistemini paylaştığından her çağrı benzersiz bir dosya
	// kullanır ve işi bitince siler.
	day0TmpTemplate = "/tmp/netlab-day0.XXXXXX"
)

// applyDay0 düğümlerin Node.Day0 ilk yapılandırmasını uygular; hatalar uyarı
// olarak kaydedilir. IP/DHCP yapılandırmasından sonra çağrılır.
func (m *Manager) applyDay0(ctx context.Context, e *entry, topo *model.Topology) {
	var wg sync.WaitGroup
	for _, n := range topo.Nodes {
		if strings.TrimSpace(n.Day0) == "" {
			continue
		}
		if _, ok := day0.MethodFor(n.Kind); !ok {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			m.applyDay0Node(ctx, e, topo, n.ID)
		}()
	}
	wg.Wait()
}

// applyDay0Node tek bir düğümün day-0 yapılandırmasını uygular (konteyner
// türleri: router -> frr, pc -> shell). Hatalar düğüm uyarısı olarak kaydedilir.
// Her düğüm başlatmasında uygulanır (işaret yok): FRR day0 yalnızca çalışma
// belleğine yüklenir ve pc betiğinin ip ayarları netns ile kaybolur.
func (m *Manager) applyDay0Node(ctx context.Context, e *entry, topo *model.Topology, nodeID string) {
	var n *model.Node
	for i := range topo.Nodes {
		if topo.Nodes[i].ID == nodeID {
			n = &topo.Nodes[i]
			break
		}
	}
	if n == nil || strings.TrimSpace(n.Day0) == "" {
		return
	}
	method, ok := day0.MethodFor(n.Kind)
	if !ok {
		return
	}
	m.mu.Lock()
	ns, found := e.state.Nodes[nodeID]
	var mgmtIP string
	if e.state.Mgmt != nil {
		mgmtIP = e.state.Mgmt.Hosts[nodeID]
	}
	m.mu.Unlock()
	if !found || ns.Handle.ID == "" {
		m.warn(e, "%s: day0 uygulanamadı: düğüm çalışmıyor", nodeID)
		return
	}
	text, err := day0.Render(n.Day0, day0Data(topo, *n, mgmtIP))
	if err != nil {
		m.warn(e, "%s: day0 uygulanmadı: %v", nodeID, err)
		return
	}
	ctx, cancel := context.WithTimeout(ctx, day0Timeout)
	defer cancel()
	b64 := base64.StdEncoding.EncodeToString([]byte(text))
	var script string
	switch method {
	case day0.MethodFRR:
		script = fmt.Sprintf(`f=$(mktemp %s) && echo %s | base64 -d > "$f" && vtysh -f "$f"; rc=$?; rm -f "$f"; exit $rc`,
			day0TmpTemplate, b64)
	default:
		script = fmt.Sprintf("echo %s | base64 -d | /bin/sh", b64)
	}
	if msg := m.day0Exec(ctx, ns.Handle, script); msg != "" {
		m.warn(e, "%s: day0 (%s) uygulanamadı: %s", nodeID, method, msg)
		return
	}
}

// day0Exec /bin/sh -c ile betik çalıştırır; başarısızlıkta nedenini döner.
func (m *Manager) day0Exec(ctx context.Context, h rt.Handle, script string) string {
	stdout, stderr, code, err := m.rt.Exec(ctx, h, []string{"/bin/sh", "-c", script})
	switch {
	case err != nil:
		return err.Error()
	case code != 0:
		msg := strings.TrimSpace(string(stderr))
		if msg == "" {
			msg = strings.TrimSpace(string(stdout))
		}
		if len(msg) > 500 {
			msg = msg[:500] + "…"
		}
		return fmt.Sprintf("çıkış %d: %s", code, msg)
	}
	return ""
}

// day0Data şablon verisini topolojiden kurar.
func day0Data(topo *model.Topology, n model.Node, mgmtIP string) day0.RenderData {
	names := make(map[string]string, len(topo.Nodes))
	for _, x := range topo.Nodes {
		names[x.ID] = x.Name
	}
	peers := map[model.Endpoint]model.Endpoint{}
	for _, l := range topo.Links {
		peers[l.A] = l.B
		peers[l.B] = l.A
	}
	host := n.Name
	if host == "" {
		host = n.ID
	}
	d := day0.RenderData{Hostname: host, NodeID: n.ID, LabID: topo.ID, MgmtIP: mgmtIP}
	for _, ifc := range n.Interfaces {
		ri := day0.RenderIface{Name: ifc.Name, IPv4: ifc.IPv4}
		if p, ok := peers[model.Endpoint{NodeID: n.ID, Interface: ifc.Name}]; ok {
			ri.Label = names[p.NodeID]
			ri.Peer = p.NodeID + ":" + p.Interface
		}
		d.Interfaces = append(d.Interfaces, ri)
	}
	return d
}
