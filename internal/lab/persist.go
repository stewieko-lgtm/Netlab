package lab

import (
	"context"

	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

// releaseNode düğümü yıkım sırasında bırakır. Runtime kalıcılığı destekliyorsa
// (rt.Persister) Release çağrılır: süreç/ns bırakılır, kalıcı veri korunur;
// yoksa Remove çağrılır. (Router Persister uygulamayan alt runtime için
// Release'i zaten Remove'a düşürür.)
// TODO(S1): kalıcı disk uygulamaları buraya bağlanır.
func (m *Manager) releaseNode(ctx context.Context, h rt.Handle) error {
	if p, ok := m.rt.(rt.Persister); ok {
		return p.Release(ctx, h)
	}
	return m.rt.Remove(ctx, h)
}
