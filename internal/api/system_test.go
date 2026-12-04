package api

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/lab"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

func TestSystemUsage(t *testing.T) {
	e := newEnv(t)
	e.login()
	e.expect("POST", "/api/labs", pcRouterPC("sys1"), 201)
	e.expect("POST", "/api/labs/sys1/deploy", nil, 202)
	e.waitStatus("sys1", lab.StatusRunning)

	var sr systemResponse
	get := func(path string) systemResponse {
		var r systemResponse
		if err := json.Unmarshal(e.expect("GET", path, nil, 200), &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	sr = get("/api/system")
	if sr.Labs == nil || len(sr.Labs) != 0 || sr.CPU.Cores <= 0 || sr.Mem.Total == 0 || sr.Disk.Path == "" {
		t.Fatalf("lab parametresiz: %+v", sr)
	}

	st, _ := e.mgr.State("sys1")
	var h rt.Handle
	for _, n := range st.Nodes {
		if n.Handle.ID != "" {
			h = n.Handle
			break
		}
	}
	fk := e.rt.Runtime
	fk.SetUsage(h, rt.Usage{CPUNanos: 1_000_000_000, RSSBytes: 1 << 20})
	sr = get("/api/system?lab=sys1")
	if len(sr.Labs) != 1 || len(sr.Labs[0].Nodes) == 0 {
		t.Fatalf("labs: %+v", sr.Labs)
	}
	find := func(r systemResponse) systemNode {
		for _, n := range r.Labs[0].Nodes {
			if n.NodeID == h.NodeID {
				return n
			}
		}
		t.Fatalf("düğüm yok: %+v", r.Labs)
		return systemNode{}
	}
	if n := find(sr); n.CPUPct != 0 || n.RSSBytes != 1<<20 {
		t.Fatalf("ilk örnek: %+v", n)
	}
	e.advance(2 * time.Second)
	fk.SetUsage(h, rt.Usage{CPUNanos: 2_000_000_000, RSSBytes: 2 << 20})
	sr = get("/api/system?lab=sys1")
	if n := find(sr); n.CPUPct < 49.9 || n.CPUPct > 50.1 || n.RSSBytes != 2<<20 {
		t.Fatalf("ikinci örnek: %+v", n)
	}
	if sr = get("/api/system?lab=yok"); len(sr.Labs) != 0 {
		t.Fatalf("olmayan lab: %+v", sr.Labs)
	}
}
