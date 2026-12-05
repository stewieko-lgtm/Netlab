package lab

import (
	"context"

	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

// snapshotter runtime anlık görüntüyü destekliyorsa onu döner.
func (m *Manager) snapshotter() (rt.Snapshotter, error) {
	if s, ok := m.rt.(rt.Snapshotter); ok {
		return s, nil
	}
	return nil, rt.ErrUnsupported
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
	s, err := m.snapshotter()
	if err != nil {
		return err
	}
	return s.TakeSnapshot(ctx, labID, nodeID, name)
}

// RevertSnapshot düğümü anlık görüntüye döndürür.
func (m *Manager) RevertSnapshot(ctx context.Context, labID, nodeID, name string) error {
	s, err := m.snapshotter()
	if err != nil {
		return err
	}
	return s.RevertSnapshot(ctx, labID, nodeID, name)
}

// DeleteSnapshot anlık görüntüyü siler.
func (m *Manager) DeleteSnapshot(ctx context.Context, labID, nodeID, name string) error {
	s, err := m.snapshotter()
	if err != nil {
		return err
	}
	return s.DeleteSnapshot(ctx, labID, nodeID, name)
}
