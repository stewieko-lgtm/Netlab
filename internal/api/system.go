package api

import (
	"context"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/lab"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
	"github.com/stewieko-lgtm/netlab/internal/sysinfo"
)

type usageSample struct {
	cpuNanos uint64
	at       time.Time
}

// sysState Server'ın /api/system için tuttuğu durumdur.
type sysState struct {
	once sync.Once
	rd   *sysinfo.Reader

	// Kök dizinler; boşsa /proc ve /sys (testte sahte dizin; ilk istekten önce ayarlanmalı).
	procRoot, sysRoot string

	mu   sync.Mutex
	prev map[string]usageSample // labID/nodeID -> son örnek
}

type systemNode struct {
	NodeID   string  `json:"nodeId"`
	CPUPct   float64 `json:"cpuPct"`
	RSSBytes uint64  `json:"rssBytes"`
	// Unsupported runtime ölçemiyorsa true (cpuPct/rssBytes 0); alan yoksa false.
	Unsupported bool `json:"unsupported,omitempty"`
}

type systemLab struct {
	LabID string       `json:"labId"`
	Nodes []systemNode `json:"nodes"`
}

type systemKSM struct {
	Enabled     bool   `json:"enabled"`
	SharedBytes uint64 `json:"sharedBytes"`
	SavedBytes  uint64 `json:"savedBytes"`
}

type systemSwap struct {
	Total uint64 `json:"total"`
	Free  uint64 `json:"free"`
	Zram  bool   `json:"zram"`
}

type systemBoot struct {
	Limit  int `json:"limit"`
	Active int `json:"active"`
	Queued int `json:"queued"`
}

type systemResponse struct {
	CPU struct {
		Pct   float64 `json:"pct"`
		Cores int     `json:"cores"`
	} `json:"cpu"`
	Mem struct {
		Total uint64 `json:"total"`
		Used  uint64 `json:"used"`
		Avail uint64 `json:"avail"`
	} `json:"mem"`
	Disk struct {
		Path  string `json:"path"`
		Total uint64 `json:"total"`
		Free  uint64 `json:"free"`
	} `json:"disk"`
	KSM  *systemKSM  `json:"ksm,omitempty"`
	Swap *systemSwap `json:"swap,omitempty"`
	Boot systemBoot  `json:"boot"`
	Load [3]float64  `json:"load"`
	Labs []systemLab `json:"labs"`
	Time time.Time   `json:"time"`
}

func (s *Server) sysState() *sysState { return &s.sys }

// registerSystemRoutes sistem kaynak göstergesi uçlarını kaydeder.
func (s *Server) registerSystemRoutes(mux *http.ServeMux, a func(http.HandlerFunc) http.Handler) {
	mux.Handle("GET /api/system", a(s.handleSystem))
}

// handleSystem GET /api/system[?lab=]. Host CPU yüzdesi önceki istekle arasındaki
// farktır (ilk istekte 0). Düğüm cpuPct'si son iki örnek arası CPU süresi/geçen
// süre*100'dür; çok çekirdekli düğümlerde 100'ü aşabilir (100 = 1 çekirdek dolu).
// Ölçülemeyen düğümler listede kalır: cpuPct/rssBytes 0, "unsupported":true.
func (s *Server) handleSystem(w http.ResponseWriter, r *http.Request) {
	st0 := s.sysState()
	st0.once.Do(func() {
		disk := "/"
		if s.o.Store != nil && s.o.Store.Dir != "" {
			disk = s.o.Store.Dir // <DataDir>/labs; DataDir ile aynı dosya sistemi
		}
		if st0.procRoot == "" {
			st0.procRoot = "/proc"
		}
		if st0.sysRoot == "" {
			st0.sysRoot = "/sys"
		}
		st0.rd = sysinfo.New(st0.procRoot, disk)
		st0.prev = map[string]usageSample{}
	})
	var resp systemResponse
	snap, _ := st0.rd.Read()
	resp.CPU.Pct, resp.CPU.Cores = snap.CPUPct, snap.Cores
	resp.Mem.Total, resp.Mem.Used, resp.Mem.Avail = snap.MemTotal, snap.MemUsed, snap.MemAvail
	resp.Disk.Path, resp.Disk.Total, resp.Disk.Free = snap.DiskPath, snap.DiskTot, snap.DiskFree
	resp.Load = snap.Load
	if k, err := sysinfo.ReadKSM(st0.sysRoot); err == nil {
		resp.KSM = &systemKSM{Enabled: k.Enabled, SharedBytes: k.SharedBytes, SavedBytes: k.SavedBytes}
	}
	if sw, err := sysinfo.ReadSwap(st0.procRoot); err == nil {
		resp.Swap = &systemSwap{Total: sw.Total, Free: sw.Free, Zram: sw.Zram}
	}
	if s.o.Manager != nil {
		resp.Boot.Limit, resp.Boot.Active, resp.Boot.Queued = s.o.Manager.BootStats()
	}
	resp.Labs = []systemLab{}
	resp.Time = s.now()
	if id := r.URL.Query().Get("lab"); id != "" && s.o.Manager != nil {
		if st, ok := s.o.Manager.State(id); ok {
			resp.Labs = append(resp.Labs, s.labUsage(r.Context(), st, resp.Time))
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) labUsage(ctx context.Context, st lab.LabState, now time.Time) systemLab {
	st0 := s.sysState()
	out := systemLab{LabID: st.ID, Nodes: []systemNode{}}
	ids := make([]string, 0, len(st.Nodes))
	for id, n := range st.Nodes {
		if n.Handle.ID != "" && (n.Status == lab.StatusRunning || n.Status == lab.StatusBooting || n.Status == lab.StatusQueued) {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	live := map[string]bool{}
	for _, id := range ids {
		n := systemNode{NodeID: id}
		key := st.ID + "/" + id
		live[key] = true
		p, ok := s.o.Runtime.(rt.UsageProber)
		if !ok || s.o.Runtime == nil {
			n.Unsupported = true
			out.Nodes = append(out.Nodes, n)
			continue
		}
		u, err := p.Usage(ctx, st.Nodes[id].Handle)
		if err != nil {
			n.Unsupported = true
			out.Nodes = append(out.Nodes, n)
			continue
		}
		n.RSSBytes = u.RSSBytes
		st0.mu.Lock()
		prev, had := st0.prev[key]
		st0.prev[key] = usageSample{u.CPUNanos, now}
		st0.mu.Unlock()
		if dt := now.Sub(prev.at); had && dt > 0 && u.CPUNanos >= prev.cpuNanos {
			n.CPUPct = float64(u.CPUNanos-prev.cpuNanos) / float64(dt.Nanoseconds()) * 100
		}
		out.Nodes = append(out.Nodes, n)
	}
	// Bu lab'ın artık çalışmayan düğümlerinin örneklerini temizle.
	st0.mu.Lock()
	for k := range st0.prev {
		if len(k) > len(st.ID) && k[:len(st.ID)+1] == st.ID+"/" && !live[k] {
			delete(st0.prev, k)
		}
	}
	st0.mu.Unlock()
	return out
}
