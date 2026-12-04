package netnsrt

import (
	"context"

	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

var _ rt.UsageProber = (*Runtime)(nil)

// Usage netnsrt'de düğüm ayrı bir cgroup/süreç ağacı olmadığı için desteklenmez.
func (r *Runtime) Usage(ctx context.Context, h rt.Handle) (rt.Usage, error) {
	return rt.Usage{}, rt.ErrUnsupported
}
