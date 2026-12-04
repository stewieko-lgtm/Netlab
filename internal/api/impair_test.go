package api

import (
	"encoding/json"
	"testing"

	"github.com/stewieko-lgtm/netlab/internal/lab"
	"github.com/stewieko-lgtm/netlab/internal/model"
)

func TestPutImpair(t *testing.T) {
	e := newEnv(t)
	e.login()
	e.expect("POST", "/api/labs", pcRouterPC("lab-i"), 201)

	put := func(body any, want int) impairResponse {
		t.Helper()
		var r impairResponse
		_ = json.Unmarshal(e.expect("PUT", "/api/labs/lab-i/links/l1/impair", body, want), &r)
		return r
	}
	// çalışmıyorken: kaydedilir, uygulanmaz
	r := put(map[string]any{"delayMs": 50, "jitterMs": 5, "lossPct": 1, "rateMbit": 10}, 200)
	if r.Applied || r.Version != 2 {
		t.Errorf("durağan: %+v", r)
	}
	var topo model.Topology
	json.Unmarshal(e.expect("GET", "/api/labs/lab-i", nil, 200), &topo)
	if topo.Links[0].Impair == nil || topo.Links[0].Impair.DelayMs != 50 || topo.Links[1].Impair != nil {
		t.Errorf("kaydedilen impair: %+v", topo.Links)
	}

	// çalışırken canlı uygulanır
	e.expect("POST", "/api/labs/lab-i/deploy", nil, 202)
	e.waitStatus("lab-i", lab.StatusRunning)
	r = put(map[string]any{"delayMs": 20}, 200)
	if !r.Applied || r.Version != 3 || len(r.Warnings) != 0 {
		t.Errorf("çalışan: %+v", r)
	}
	// hepsi 0 → kaldır
	r = put(map[string]any{"delayMs": 0, "jitterMs": 0, "lossPct": 0, "rateMbit": 0}, 200)
	if !r.Applied || r.Version != 4 {
		t.Errorf("kaldır: %+v", r)
	}
	topo = model.Topology{}
	json.Unmarshal(e.expect("GET", "/api/labs/lab-i", nil, 200), &topo)
	if topo.Links[0].Impair != nil {
		t.Errorf("impair kaldırılmadı: %+v", topo.Links[0].Impair)
	}

	// doğrulama ve 404
	put(map[string]any{"delayMs": -1}, 400)
	put(map[string]any{"lossPct": 101}, 400)
	put(map[string]any{"bilinmeyen": 1}, 400)
	e.expect("PUT", "/api/labs/lab-i/links/yok/impair", map[string]any{"delayMs": 1}, 404)
	e.expect("PUT", "/api/labs/yok-lab/links/l1/impair", map[string]any{"delayMs": 1}, 404)
}
