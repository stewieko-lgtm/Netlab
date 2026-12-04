package fake

import (
	"context"
	"sort"
	"sync"
	"time"

	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

// Persistent kalıcı veriyi (rt.Persister) taklit eden Runtime sarmalayıcısıdır.
// Release düğümü Remove gibi kaldırır ama (lab, düğüm) için kalıcı kayıt bırakır;
// ResetNode/PurgeLab/Persisted bu kayıtlar üzerinde çalışır. Düğüm çalışırken
// (Running durumunda) ResetNode/PurgeLab rt.ErrBusy döner.
//
// Runtime'ı doğrudan Persister yapmak, Release'e düşmeyen mevcut testleri
// bozacağından ayrı bir tür olarak sunulur.
type Persistent struct {
	*Runtime

	pmu       sync.Mutex
	persisted map[string]rt.PersistInfo // "lab/node"
}

// NewPersistent r'yi Persister olarak saran bir sarmalayıcı döner.
func NewPersistent(r *Runtime) *Persistent {
	return &Persistent{Runtime: r, persisted: map[string]rt.PersistInfo{}}
}

var _ rt.Persister = (*Persistent)(nil)

// Seed (lab, düğüm) için kalıcı kayıt ekler (testler için).
func (p *Persistent) Seed(labID string, info rt.PersistInfo) {
	p.pmu.Lock()
	defer p.pmu.Unlock()
	p.persisted[labID+"/"+info.NodeID] = info
}

// Release düğümü durdurup kaldırır, kalıcı kaydı bırakır.
func (p *Persistent) Release(ctx context.Context, h rt.Handle) error {
	err := p.begin(Call{Method: "Release", Handle: h})
	if err == nil {
		delete(p.nodes, h.ID)
	}
	p.mu.Unlock()
	if err != nil {
		return err
	}
	p.Seed(h.LabID, rt.PersistInfo{NodeID: h.NodeID, Runtime: p.Name(), SizeBytes: 4096, UpdatedAt: time.Now()})
	return nil
}

func (p *Persistent) busy(labID, nodeID string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, n := range p.nodes {
		if n.h.LabID == labID && (nodeID == "" || n.h.NodeID == nodeID) {
			return true
		}
	}
	return false
}

func (p *Persistent) ResetNode(ctx context.Context, labID, nodeID string) error {
	if p.busy(labID, nodeID) {
		return rt.ErrBusy
	}
	p.pmu.Lock()
	defer p.pmu.Unlock()
	delete(p.persisted, labID+"/"+nodeID)
	return nil
}

func (p *Persistent) PurgeLab(ctx context.Context, labID string) error {
	if p.busy(labID, "") {
		return rt.ErrBusy
	}
	p.pmu.Lock()
	defer p.pmu.Unlock()
	for k, v := range p.persisted {
		if k == labID+"/"+v.NodeID {
			delete(p.persisted, k)
		}
	}
	return nil
}

func (p *Persistent) Persisted(ctx context.Context, labID string) ([]rt.PersistInfo, error) {
	p.pmu.Lock()
	defer p.pmu.Unlock()
	var out []rt.PersistInfo
	for k, v := range p.persisted {
		if k == labID+"/"+v.NodeID {
			out = append(out, v)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].NodeID < out[j].NodeID })
	return out, nil
}
