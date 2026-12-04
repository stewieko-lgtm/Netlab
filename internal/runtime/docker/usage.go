package docker

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

var _ rt.UsageProber = (*Runtime)(nil)

// cgroupRoot testte değiştirilebilir.
var cgroupRoot = "/sys/fs/cgroup"

// Usage konteynerin cgroup v2 sayaçlarından (cpu.stat usage_usec, memory.current)
// kullanımı okur. cgroup bulunamazsa (cgroup v1, farklı sürücü) ErrUnsupported döner.
func (r *Runtime) Usage(ctx context.Context, h rt.Handle) (rt.Usage, error) {
	if h.ID == "" || strings.ContainsAny(h.ID, "/.") {
		return rt.Usage{}, rt.ErrNotFound
	}
	for _, d := range []string{
		filepath.Join(cgroupRoot, "system.slice", "docker-"+h.ID+".scope"),
		filepath.Join(cgroupRoot, "docker", h.ID),
	} {
		if u, ok := readCgroup(d); ok {
			return u, nil
		}
	}
	return rt.Usage{}, fmt.Errorf("%w: konteyner cgroup'u bulunamadı", rt.ErrUnsupported)
}

func readCgroup(dir string) (rt.Usage, bool) {
	b, err := os.ReadFile(filepath.Join(dir, "cpu.stat"))
	if err != nil {
		return rt.Usage{}, false
	}
	var u rt.Usage
	found := false
	for _, ln := range strings.Split(string(b), "\n") {
		f := strings.Fields(ln)
		if len(f) == 2 && f[0] == "usage_usec" {
			if v, err := strconv.ParseUint(f[1], 10, 64); err == nil {
				u.CPUNanos, found = v*1000, true
			}
		}
	}
	if !found {
		return rt.Usage{}, false
	}
	if m, err := os.ReadFile(filepath.Join(dir, "memory.current")); err == nil {
		u.RSSBytes, _ = strconv.ParseUint(strings.TrimSpace(string(m)), 10, 64)
	}
	return u, true
}
