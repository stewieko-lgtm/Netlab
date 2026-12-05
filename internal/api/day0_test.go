package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stewieko-lgtm/netlab/internal/day0"
)

func TestDay0Skeleton(t *testing.T) {
	e := newEnv(t)
	if resp, _ := e.do("GET", "/api/day0/skeleton?kind=router", nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("girişsiz: %d", resp.StatusCode)
	}
	e.login()
	get := func(path string, want int) map[string]string {
		var out map[string]string
		b := e.expect("GET", path, nil, want)
		_ = json.Unmarshal(b, &out)
		return out
	}
	r := get("/api/day0/skeleton?kind=router", 200)
	if r["method"] != "frr" || !strings.Contains(r["text"], "hostname {{.Hostname}}") {
		t.Errorf("router iskeleti: %v", r)
	}
	if p := get("/api/day0/skeleton?kind=pc", 200); p["method"] != "shell" {
		t.Errorf("pc iskeleti: %v", p)
	}
	get("/api/day0/skeleton?kind=vm&template=yok-api-test", 404)
	get("/api/day0/skeleton?kind=switch", 404)
	if v := get("/api/day0/skeleton?kind=vm&template=cisco-asav", 200); v["method"] != "asav-iso" || !strings.Contains(v["text"], "{{.Hostname}}") {
		t.Errorf("asav iskeleti: %v", v)
	}
	get("/api/day0/skeleton?kind=vm&template=cisco-n9kv", 404)
	day0.RegisterSkeleton("api-test-tpl", "cli", "conf t")
	if v := get("/api/day0/skeleton?kind=vm&template=api-test-tpl", 200); v["method"] != "cli" || v["text"] != "conf t" {
		t.Errorf("kayıtlı iskelet: %v", v)
	}
}
