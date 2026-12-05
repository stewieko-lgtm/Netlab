package lab

import (
	"context"
	"fmt"

	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

// snapshotter runtime anlık görüntüyü destekliyorsa onu döner.
func (m *Manager) snapshotter() (rt.Snapshotter, error) {
	if s, ok := m.rt.(rt.Snapshotter); ok {
		return s, nil
	}
	return nil, rt.ErrUnsupported
}

// checkNotQueued düğüm açılış sırasında bekliyorsa rt.ErrSnapshotRule döner.
func (m *Manager) checkNotQueued(labID, nodeID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e, ok := m.labs[labID]; ok && e.state.Nodes[nodeID].Status == StatusQueued {
		return fmt.Errorf("%w: düğüm açılış sırasında bekliyor", rt.ErrSnapshotRule)
	}
	return nil
}

// Snapshots düğümün anlık görüntülerini listeler (desteklenmiyorsa rt.ErrUnsupported).
func (m *Manager) Snapshots(ctx context.Context, labID, nodeID string) ([]rt.Snapshot, error) {
	s, err := m.snapshotter()
	if err != nil {
		return nil, err
	}
	return s.Snapshots(ctx, labID, nodeID)
}

// TakeSnapshot düğümün anlık görüntüsünü alır.
func (m *Manager) TakeSnapshot(ctx context.Context, labID, nodeID, name string) error {
	if err := m.checkNotQueued(labID, nodeID); err != nil {
		return err
	}
	s, err := m.snapshotter()
	if err != nil {
		return err
	}
	return s.TakeSnapshot(ctx, labID, nodeID, name)
}

// RevertSnapshot düğümü anlık görüntüye döndürür.
func (m *Manager) RevertSnapshot(ctx context.Context, labID, nodeID, name string) error {
	if err := m.checkNotQueued(labID, nodeID); err != nil {
		return err
	}
	s, err := m.snapshotter()
	if err != nil {
		return err
	}
	return s.RevertSnapshot(ctx, labID, nodeID, name)
}

// DeleteSnapshot anlık görüntüyü siler.
func (m *Manager) DeleteSnapshot(ctx context.Context, labID, nodeID, name string) error {
	if err := m.checkNotQueued(labID, nodeID); err != nil {
		return err
	}
	s, err := m.snapshotter()
	if err != nil {
		return err
	}
	return s.DeleteSnapshot(ctx, labID, nodeID, name)
}
