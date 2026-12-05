package api

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/lab"
	"github.com/stewieko-lgtm/netlab/internal/lab/fakeplumb"
	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
	"github.com/stewieko-lgtm/netlab/internal/runtime/fake"
)

// snapRT rt.Snapshotter uygulayan sahte runtime'dır.
type snapRT struct {
	*fake.Persistent
	mu   sync.Mutex
	list []rt.Snapshot
	fail error
}

func (s *snapRT) Snapshots(ctx context.Context, l, n string) ([]rt.Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n == "nodisk" {
		return nil, fmt.Errorf("%w: disk yok", rt.ErrNotFound)
	}
	return append([]rt.Snapshot{}, s.list...), nil
}
func (s *snapRT) TakeSnapshot(ctx context.Context, l, n, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return s.fail
	}
	s.list = append(s.list, rt.Snapshot{Name: name, Created: time.Unix(1700000000, 0).UTC(), VMState: true, VMStateBytes: 99})
	return nil
}
func (s *snapRT) RevertSnapshot(ctx context.Context, l, n, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return s.fail
	}
	for _, x := range s.list {
		if x.Name == name {
			return nil
		}
	}
	return rt.ErrNotFound
}
func (s *snapRT) DeleteSnapshot(ctx context.Context, l, n, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, x := range s.list {
		if x.Name == name {
			s.list = append(s.list[:i], s.list[i+1:]...)
			return nil
		}
	}
	return rt.ErrNotFound
}

func TestSnapshotsAPI(t *testing.T) {
	e := newEnv(t)
	for _, r := range [][2]string{{"GET", "/api/labs/x/nodes/n/snapshots"}, {"POST", "/api/labs/x/nodes/n/snapshots"},
		{"POST", "/api/labs/x/nodes/n/snapshots/s/revert"}, {"DELETE", "/api/labs/x/nodes/n/snapshots/s"}} {
		if resp, _ := e.do(r[0], r[1], nil); resp.StatusCode != 401 {
			t.Errorf("%s %s girişsiz: %d", r[0], r[1], resp.StatusCode)
		}
	}
	srt := &snapRT{Persistent: fake.NewPersistent(fake.New())}
	e.srv.o.Manager = lab.New(srt, fakeplumb.New(), "eth0")
	e.login()
	if err := e.srv.o.Store.Save(&model.Topology{ID: "snl", Name: "s", Nodes: []model.Node{
		{ID: "vm1", Name: "vm1", Kind: model.KindPC, Interfaces: []model.Interface{{Name: "eth0"}}},
		{ID: "nodisk", Name: "nodisk", Kind: model.KindPC, Interfaces: []model.Interface{{Name: "eth0"}}}}}); err != nil {
		t.Fatal(err)
	}
	base := "/api/labs/snl/nodes/vm1/snapshots"
	e.expect("GET", "/api/labs/nolab/nodes/vm1/snapshots", nil, 404)
	e.expect("GET", "/api/labs/snl/nodes/..%2Fx/snapshots", nil, 400)
	// Diski henüz olmayan düğüm: listeleme 200 [] ; diğer işlemler 404 kalır; topolojide olmayan düğüm 404.
	var nd struct{ Snapshots []map[string]any }
	json.Unmarshal(e.expect("GET", "/api/labs/snl/nodes/nodisk/snapshots", nil, 200), &nd)
	if nd.Snapshots == nil || len(nd.Snapshots) != 0 {
		t.Fatalf("diski olmayan düğüm boş liste olmalı: %+v", nd)
	}
	e.expect("GET", "/api/labs/snl/nodes/ghost/snapshots", nil, 404)
	e.expect("POST", "/api/labs/snl/nodes/nodisk/snapshots/s1/revert", nil, 404)
	e.expect("DELETE", "/api/labs/snl/nodes/nodisk/snapshots/s1", nil, 404)

	var l struct{ Snapshots []map[string]any }
	json.Unmarshal(e.expect("GET", base, nil, 200), &l)
	if l.Snapshots == nil || len(l.Snapshots) != 0 {
		t.Fatalf("boş liste: %+v", l)
	}
	for _, bad := range []string{"", "-x", "a b", "a/b", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"} {
		e.expect("POST", base, map[string]string{"name": bad}, 400)
	}
	var sn map[string]any
	json.Unmarshal(e.expect("POST", base, map[string]string{"name": "s1"}, 201), &sn)
	if sn["name"] != "s1" || sn["vmState"] != true || sn["vmStateBytes"] != float64(99) || sn["created"] == nil {
		t.Fatalf("201 gövdesi: %+v", sn)
	}
	json.Unmarshal(e.expect("GET", base, nil, 200), &l)
	if len(l.Snapshots) != 1 {
		t.Fatalf("liste: %+v", l)
	}
	e.expect("POST", base+"/s1/revert", nil, 200)
	e.expect("POST", base+"/nope/revert", nil, 404)
	e.expect("POST", base+"/-bad/revert", nil, 400)
	e.expect("DELETE", base+"/-bad", nil, 400)

	srt.fail = rt.ErrBusy
	e.expect("POST", base, map[string]string{"name": "s2"}, 409)
	srt.fail = fmt.Errorf("%w: disk-only", rt.ErrSnapshotRule)
	e.expect("POST", base+"/s1/revert", nil, 409)
	srt.fail = nil

	e.expect("DELETE", base+"/s1", nil, 200)
	e.expect("DELETE", base+"/s1", nil, 404)
}

func TestSnapshotsAPIUnsupported(t *testing.T) {
	e := newEnv(t)
	e.login()
	if err := e.srv.o.Store.Save(&model.Topology{ID: "snl", Name: "s", Nodes: []model.Node{
		{ID: "pc1", Name: "pc1", Kind: model.KindPC, Interfaces: []model.Interface{{Name: "eth0"}}}}}); err != nil {
		t.Fatal(err)
	}
	e.expect("GET", "/api/labs/snl/nodes/pc1/snapshots", nil, 409)
	e.expect("POST", "/api/labs/snl/nodes/pc1/snapshots", map[string]string{"name": "a"}, 409)
}
