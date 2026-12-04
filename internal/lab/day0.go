package lab

import (
	"context"

	"github.com/stewieko-lgtm/netlab/internal/model"
)

// applyDay0 düğümlerin Node.Day0 ilk yapılandırmasını uygular; hatalar uyarı
// olarak kaydedilir. IP/DHCP yapılandırmasından sonra çağrılır.
// TODO(S6): konteyner day-0 gerçekleştirimi. Şimdilik no-op.
func (m *Manager) applyDay0(ctx context.Context, e *entry, topo *model.Topology) {}
