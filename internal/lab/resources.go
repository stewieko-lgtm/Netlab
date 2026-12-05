package lab

import (
	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

// checkNodeResources düğüm başına kaynak denetimlerini yapar (ör. şablonun önerdiği
// en az RAM'in altında uyarı). Yalnızca uyarır; deploy reddedilmez.
func (m *Manager) checkNodeResources(e *entry, n model.Node, spec *rt.VMSpec) {
	if spec.MinRAMMB > 0 && spec.RAMMB < spec.MinRAMMB {
		tmpl := spec.Template
		if tmpl == "" {
			tmpl = n.Template
		}
		m.warn(e, "%s: RAM %d MB, %s şablonu için önerilen en az %d MB; cihaz açılmayabilir", n.ID, spec.RAMMB, tmpl, spec.MinRAMMB)
	}
}
