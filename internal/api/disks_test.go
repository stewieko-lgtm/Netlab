package api

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/lab"
	"github.com/stewieko-lgtm/netlab/internal/lab/fakeplumb"
	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
	"github.com/stewieko-lgtm/netlab/internal/runtime/fake"
)

func newDiskEnv(t *testing.T) (*env, *fake.Persistent) {
	t.Helper()
	e := newEnv(t)
	for _, r := range [][2]string{{"GET", "/api/labs/x/disks"}, {"POST", "/api/labs/x/reset"}, {"POST", "/api/labs/x/nodes/n/reset"}} {
		if resp, _ := e.do(r[0], r[1], nil); resp.StatusCode != 401 {
			t.Errorf("%s %s girişsiz: %d", r[0], r[1], resp.StatusCode)
		}
	}
	p := fake.NewPersistent(fake.New())
	e.srv.o.Manager = lab.New(p, fakeplumb.New(), "eth0")
	e.login()
	return e, p
}

func TestDisksFlow(t *testing.T) {
	e, p := newDiskEnv(t)
	topo := &model.Topology{ID: "dsklab", Name: "d", Nodes: []model.Node{
		{ID: "pc1", Name: "pc1", Kind: model.KindPC, Interfaces: []model.Interface{{Name: "eth0"}}},
	}}
	if err := e.srv.o.Store.Save(topo); err != nil {
		t.Fatal(err)
	}
	e.expect("GET", "/api/labs/nolab/disks", nil, 404)
	var out struct{ Nodes []map[string]any }
	json.Unmarshal(e.expect("GET", "/api/labs/dsklab/disks", nil, 200), &out)
	if out.Nodes == nil || len(out.Nodes) != 0 {
		t.Fatalf("boş liste bekleniyordu: %+v", out)
	}
	now := time.Now()
	p.Seed("dsklab", rt.PersistInfo{NodeID: "pc1", Runtime: "fake", SizeBytes: 123, Snapshots: 2, UpdatedAt: now})
	json.Unmarshal(e.expect("GET", "/api/labs/dsklab/disks", nil, 200), &out)
	if len(out.Nodes) != 1 || out.Nodes[0]["nodeId"] != "pc1" || out.Nodes[0]["sizeBytes"] != float64(123) ||
		out.Nodes[0]["snapshots"] != float64(2) || out.Nodes[0]["runtime"] != "fake" || out.Nodes[0]["updatedAt"] == nil {
		t.Fatalf("yanıt: %+v", out)
	}

	// Çalışan lab: 409.
	e.expect("POST", "/api/labs/dsklab/deploy", nil, 202)
	e.waitStatus("dsklab", lab.StatusRunning)
	e.expect("POST", "/api/labs/dsklab/nodes/pc1/reset", nil, 409)
	e.expect("POST", "/api/labs/dsklab/reset", nil, 409)
	e.expect("POST", "/api/labs/dsklab/destroy", nil, 200)

	// Lab durunca düğüm sıfırlanır (Destroy Release kullanır, kayıt kalır).
	e.expect("POST", "/api/labs/dsklab/nodes/pc1/reset", nil, 200)
	json.Unmarshal(e.expect("GET", "/api/labs/dsklab/disks", nil, 200), &out)
	if len(out.Nodes) != 0 {
		t.Fatalf("reset sonrası: %+v", out)
	}
	p.Seed("dsklab", rt.PersistInfo{NodeID: "pc1", Runtime: "fake"})
	e.expect("POST", "/api/labs/dsklab/reset", nil, 200)
	json.Unmarshal(e.expect("GET", "/api/labs/dsklab/disks", nil, 200), &out)
	if len(out.Nodes) != 0 {
		t.Fatalf("lab reset sonrası: %+v", out)
	}

	// Lab silinince kalıcı veri de silinir.
	p.Seed("dsklab", rt.PersistInfo{NodeID: "pc1", Runtime: "fake"})
	e.expect("DELETE", "/api/labs/dsklab", nil, 200)
	if pi, _ := p.Persisted(context.Background(), "dsklab"); len(pi) != 0 {
		t.Fatalf("lab silinince kalıcı veri kaldı: %+v", pi)
	}
}
