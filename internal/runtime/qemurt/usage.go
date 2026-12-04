package qemurt

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

var _ rt.UsageProber = (*Runtime)(nil)

// clockTick /proc/<pid>/stat sürelerinin saniyedeki tick sayısıdır. Linux'ta
// USER_HZ fiilen her zaman 100'dür; sysconf(_SC_CLK_TCK) çağrılmaz, sabit varsayılır.
const clockTick = 100

// procRoot testte değiştirilebilir.
var procRoot = "/proc"

// Usage qemu sürecinin birikimli CPU süresini (utime+stime) ve VmRSS'ini döner.
// VM çalışmıyorsa ErrNotFound.
func (r *Runtime) Usage(ctx context.Context, h rt.Handle) (rt.Usage, error) {
	v, err := r.get(h)
	if err != nil {
		return rt.Usage{}, err
	}
	v.mu.Lock()
	pid := v.running()
	v.mu.Unlock()
	if pid == 0 {
		return rt.Usage{}, fmt.Errorf("%w: vm çalışmıyor", rt.ErrNotFound)
	}
	return readPidUsage(procRoot, pid)
}

func readPidUsage(root string, pid int) (rt.Usage, error) {
	base := root + "/" + strconv.Itoa(pid)
	st, err := os.ReadFile(base + "/stat")
	if err != nil {
		return rt.Usage{}, err
	}
	// comm parantez içinde boşluk içerebilir; son ')' sonrasını ayrıştır.
	s := string(st)
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return rt.Usage{}, fmt.Errorf("qemurt: stat biçimi geçersiz")
	}
	f := strings.Fields(s[i+1:]) // f[0]=state(3. alan); utime=14. alan -> f[11], stime -> f[12]
	if len(f) < 13 {
		return rt.Usage{}, fmt.Errorf("qemurt: stat alanları eksik")
	}
	ut, err1 := strconv.ParseUint(f[11], 10, 64)
	stime, err2 := strconv.ParseUint(f[12], 10, 64)
	if err1 != nil || err2 != nil {
		return rt.Usage{}, fmt.Errorf("qemurt: stat süreleri okunamadı")
	}
	u := rt.Usage{CPUNanos: (ut + stime) * (1_000_000_000 / clockTick)}
	if b, err := os.ReadFile(base + "/status"); err == nil {
		for _, ln := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(ln, "VmRSS:") {
				if g := strings.Fields(ln); len(g) >= 2 {
					if kb, err := strconv.ParseUint(g[1], 10, 64); err == nil {
						u.RSSBytes = kb * 1024
					}
				}
			}
		}
	}
	return u, nil
}
