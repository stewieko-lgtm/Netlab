package lab

import (
	"context"
	"fmt"

	"github.com/stewieko-lgtm/netlab/internal/model"
)

// applyImpairs topolojideki link bozulmalarını (Link.Impair) kurulu linklere
// uygular; hatalar uyarı olarak kaydedilir ve deploy'u bozmaz. Linkler
// kurulduktan sonra çağrılır.
func (m *Manager) applyImpairs(e *entry, topo *model.Topology) {
	for _, l := range topo.Links {
		if l.Impair == nil {
			continue
		}
		for _, w := range m.applyLinkImpair(e, l.ID, *l.Impair) {
			m.warn(e, "%s", w)
		}
	}
}

// applyLinkImpair imp'i linkin her iki ucunun egress'ine uygular (simetrik:
// gidiş-dönüş gecikmesi = 2×delay). Uç başına hata uyarı metni olarak döner.
func (m *Manager) applyLinkImpair(e *entry, linkID string, imp model.Impairment) []string {
	m.mu.Lock()
	ls, ok := e.state.Links[linkID]
	m.mu.Unlock()
	if !ok {
		return []string{fmt.Sprintf("link %s: kurulu değil; bozulma uygulanamadı", linkID)}
	}
	var warns []string
	for _, ep := range ls.Endpoints {
		if ep.NetnsPath == "" || ep.Ifname == "" {
			continue
		}
		if err := m.pl.SetImpairment(ep.NetnsPath, ep.Ifname, imp); err != nil {
			warns = append(warns, fmt.Sprintf("link %s: %s/%s bozulması uygulanamadı: %v", linkID, ep.NodeID, ep.Interface, err))
		}
	}
	return warns
}

// cloneTopology topolojinin derin kopyasını döner (Nodes/Links/Annotations
// dilimleri, Interfaces ve Config eşlemeleri, Impair/Opacity işaretçileri ayrılır).
func cloneTopology(t *model.Topology) *model.Topology {
	c := *t
	c.Nodes = make([]model.Node, len(t.Nodes))
	for i, n := range t.Nodes {
		n.Interfaces = append([]model.Interface(nil), n.Interfaces...)
		if n.Config != nil {
			cfg := make(map[string]string, len(n.Config))
			for k, v := range n.Config {
				cfg[k] = v
			}
			n.Config = cfg
		}
		c.Nodes[i] = n
	}
	c.Links = make([]model.Link, len(t.Links))
	for i, l := range t.Links {
		if l.Impair != nil {
			imp := *l.Impair
			l.Impair = &imp
		}
		c.Links[i] = l
	}
	c.Annotations = make([]model.Annotation, len(t.Annotations))
	for i, a := range t.Annotations {
		if a.Opacity != nil {
			op := *a.Opacity
			a.Opacity = &op
		}
		c.Annotations[i] = a
	}
	return &c
}

// SetLinkImpairLive çalışan lab'ın linkine bozulmayı canlı uygular ve bellekteki
// topolojiyi (entry.topo) günceller. imp nil ya da sıfırsa bozulma kaldırılır.
// Lab çalışmıyorsa (ya da link yoksa) hiçbir şey yapmaz: applied=false döner.
// Kalıcı depoyu (Store, version) çağıran (api) günceller; Manager'ın deposu yoktur.
//
// Eşzamanlılık: yayımlanmış bir *Topology asla yerinde değiştirilmez (copy-on-write).
// Güncelleme m.mu altında yeni bir Topology (yeni Links dilimi) yapıp entry.topo'yu
// ona çevirir; okuyucular (NodeAction/runNodeOps) m.mu altında işaretçiyi alıp
// kilitsiz okuyabilir. e.op alınmaz: uzun süren düğüm işlemlerine takılmaması için.
func (m *Manager) SetLinkImpairLive(_ context.Context, labID, linkID string, imp *model.Impairment) (applied bool, warnings []string, err error) {
	if imp != nil {
		if err := imp.Validate(); err != nil {
			return false, nil, err
		}
	}
	m.mu.Lock()
	e := m.labs[labID]
	if e == nil || e.state.Status != StatusRunning || e.topo == nil {
		m.mu.Unlock()
		return false, nil, nil
	}
	idx := -1
	for i := range e.topo.Links {
		if e.topo.Links[i].ID == linkID {
			idx = i
		}
	}
	if idx < 0 {
		m.mu.Unlock()
		return false, nil, fmt.Errorf("link %q lab topolojisinde yok", linkID)
	}
	var eff model.Impairment
	nt := *e.topo
	nt.Links = append([]model.Link(nil), e.topo.Links...)
	if imp != nil && *imp != (model.Impairment{}) {
		c := *imp
		eff = c
		nt.Links[idx].Impair = &c
	} else {
		nt.Links[idx].Impair = nil
	}
	e.topo = &nt
	m.mu.Unlock()
	warnings = m.applyLinkImpair(e, linkID, eff)
	return true, warnings, nil
}
