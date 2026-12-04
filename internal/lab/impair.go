package lab

import "github.com/stewieko-lgtm/netlab/internal/model"

// applyImpairs topolojideki link bozulmalarını (Link.Impair) kurulu linklere
// uygular; hatalar uyarı olarak kaydedilir. Linkler kurulduktan sonra çağrılır.
// TODO(S2): Plumber.SetImpairment ile gerçekleştir. Şimdilik no-op.
func (m *Manager) applyImpairs(e *entry, topo *model.Topology) {}
