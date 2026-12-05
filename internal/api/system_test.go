package api

import (
	"encoding/json"
	"os"
	"path/filepath"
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

func TestSystemKSMSwapBoot(t *testing.T) {
	e := newEnv(t)
	e.login()
	proc, sys := t.TempDir(), t.TempDir()
	e.srv.sys.procRoot, e.srv.sys.sysRoot = proc, sys
	wr := func(dir, name, body string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	wr(proc, "meminfo", "MemTotal: 1000 kB\nMemAvailable: 400 kB\nSwapTotal: 200 kB\nSwapFree: 100 kB\n")
	wr(proc, "swaps", "Filename Type Size Used Priority\n/dev/zram0 partition 200 0 100\n")

	// KSM dizini yok: ksm alanı yok; swap var.
	body := string(e.expect("GET", "/api/system", nil, 200))
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &raw); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw["ksm"]; ok {
		t.Fatalf("ksm alanı olmamalı: %s", body)
	}
	if _, ok := raw["boot"]; !ok {
		t.Fatalf("boot alanı yok: %s", body)
	}
	var sr systemResponse
	if err := json.Unmarshal([]byte(body), &sr); err != nil {
		t.Fatal(err)
	}
	if sr.Swap == nil || sr.Swap.Total != 200*1024 || sr.Swap.Free != 100*1024 || !sr.Swap.Zram {
		t.Fatalf("swap: %+v", sr.Swap)
	}

	ksm := filepath.Join(sys, "kernel", "mm", "ksm")
	wr(ksm, "run", "1\n")
	wr(ksm, "pages_shared", "2\n")
	wr(ksm, "pages_sharing", "5\n")
	sr = systemResponse{}
	if err := json.Unmarshal(e.expect("GET", "/api/system", nil, 200), &sr); err != nil {
		t.Fatal(err)
	}
	ps := uint64(os.Getpagesize())
	if sr.KSM == nil || !sr.KSM.Enabled || sr.KSM.SharedBytes != 2*ps || sr.KSM.SavedBytes != 5*ps {
		t.Fatalf("ksm: %+v", sr.KSM)
	}

	// meminfo'da swap yok: swap alanı yok.
	wr(proc, "meminfo", "MemTotal: 1000 kB\nMemAvailable: 400 kB\n")
	body = string(e.expect("GET", "/api/system", nil, 200))
	raw = nil
	if err := json.Unmarshal([]byte(body), &raw); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw["swap"]; ok {
		t.Fatalf("swap alanı olmamalı: %s", body)
	}
}
