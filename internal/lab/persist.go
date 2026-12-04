package lab

import (
	"context"
	"fmt"

	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

// releaseNode düğümü yıkım sırasında bırakır. Runtime kalıcılığı destekliyorsa
// (rt.Persister) Release çağrılır: süreç/ns bırakılır, kalıcı veri korunur;
// yoksa Remove çağrılır. (Router Persister uygulamayan alt runtime için
// Release'i zaten Remove'a düşürür.)
func (m *Manager) releaseNode(ctx context.Context, h rt.Handle) error {
	if p, ok := m.rt.(rt.Persister); ok {
		return p.Release(ctx, h)
	}
	return m.rt.Remove(ctx, h)
}

// persister runtime kalıcılığı destekliyorsa onu döner.
func (m *Manager) persister() (rt.Persister, bool) {
	p, ok := m.rt.(rt.Persister)
	return p, ok
}

// idle lab'ın kurulu/kuruluyor olmadığını doğrular ve Deploy/Destroy ile
// çakışmayı önlemek için lab işlem kilidini tutar; bırakmak için dönen
// fonksiyon çağrılır. Meşgulse rt.ErrBusy döner.
func (m *Manager) idle(labID string) (func(), error) {
	if !model.ValidID(labID) {
		return nil, fmt.Errorf("lab: kimlik %q geçersiz", labID)
	}
	e := m.entry(labID)
	if !e.op.TryLock() {
		return nil, rt.ErrBusy
	}
	m.mu.Lock()
	st := e.state.Status
	m.mu.Unlock()
	if st == StatusDeploying || st == StatusRunning {
		e.op.Unlock()
		return nil, rt.ErrBusy
	}
	return e.op.Unlock, nil
}

// Disks lab'ın kalıcı verisi olan düğümlerini döner (runtime desteklemiyorsa boş).
func (m *Manager) Disks(ctx context.Context, labID string) ([]rt.PersistInfo, error) {
	p, ok := m.persister()
	if !ok {
		return []rt.PersistInfo{}, nil
	}
	out, err := p.Persisted(ctx, labID)
	if out == nil {
		out = []rt.PersistInfo{}
	}
	return out, err
}

// idleNode idle gibidir; ancak lab çalışıyorsa durmuş (StatusStopped) ve
// üzerinde işlem olmayan düğüme izin verir (e.op ile NodeAction'la serileşir).
// Lab kuruluyorsa ya da düğüm çalışıyor/meşgulse rt.ErrBusy döner.
func (m *Manager) idleNode(labID, nodeID string) (func(), error) {
	if !model.ValidID(labID) {
		return nil, fmt.Errorf("lab: kimlik %q geçersiz", labID)
	}
	e := m.entry(labID)
	if !e.op.TryLock() {
		return nil, rt.ErrBusy
	}
	m.mu.Lock()
	st := e.state.Status
	ns, known := e.state.Nodes[nodeID]
	busy := e.busy[nodeID]
	m.mu.Unlock()
	if st == StatusDeploying || (st == StatusRunning && (busy || !known || ns.Status != StatusStopped)) {
		e.op.Unlock()
		return nil, rt.ErrBusy
	}
	return e.op.Unlock, nil
}

// ResetNode düğümün kalıcı verisini siler; lab kuruluyorsa ya da düğüm
// çalışıyor/meşgulse rt.ErrBusy döner. Lab çalışırken NodeAction ile durdurulmuş
// düğüm sıfırlanabilir.
func (m *Manager) ResetNode(ctx context.Context, labID, nodeID string) error {
	unlock, err := m.idleNode(labID, nodeID)
	if err != nil {
		return err
	}
	defer unlock()
	if p, ok := m.persister(); ok {
		return p.ResetNode(ctx, labID, nodeID)
	}
	return nil
}

// ResetLab lab'ın tüm kalıcı verisini siler; lab çalışıyorsa rt.ErrBusy döner.
func (m *Manager) ResetLab(ctx context.Context, labID string) error {
	return m.PurgeLab(ctx, labID)
}

// PurgeLab lab'ın tüm kalıcı verisini siler (lab silinirken ya da sahipsiz veri
// temizlenirken); lab çalışıyorsa rt.ErrBusy döner.
func (m *Manager) PurgeLab(ctx context.Context, labID string) error {
	unlock, err := m.idle(labID)
	if err != nil {
		return err
	}
	defer unlock()
	if p, ok := m.persister(); ok {
		return p.PurgeLab(ctx, labID)
	}
	return nil
}
