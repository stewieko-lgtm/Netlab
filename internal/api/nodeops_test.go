package api

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/lab"
)

func TestNodeActions(t *testing.T) {
	e := newEnv(t)
	e.login()
	e.expect("POST", "/api/labs", pcRouterPC("lab-n"), 201)
	acts := func(body any, want int) []byte { return e.expect("POST", "/api/labs/lab-n/nodes/actions", body, want) }

	acts(map[string]any{"action": "stop", "nodes": []string{"r1"}}, 409) // lab çalışmıyor
	e.expect("POST", "/api/labs/lab-n/deploy", nil, 202)
	e.waitStatus("lab-n", lab.StatusRunning)

	acts(map[string]any{"action": "dans", "nodes": []string{"r1"}}, 400)
	acts(map[string]any{"action": "stop", "nodes": []string{}}, 400)
	acts(map[string]any{"action": "stop", "bogus": 1}, 400)
	e.expect("POST", "/api/labs/Kötü/nodes/actions", map[string]any{"action": "stop", "nodes": []string{"r1"}}, 400)

	var resp struct {
		Accepted []string          `json:"accepted"`
		Rejected map[string]string `json:"rejected"`
	}
	if err := json.Unmarshal(acts(map[string]any{"action": "stop", "nodes": []string{"r1", "yok"}}, 202), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Accepted) != 1 || resp.Accepted[0] != "r1" || resp.Rejected["yok"] == "" {
		t.Errorf("yanıt: %+v", resp)
	}
	waitNode := func(id string, want lab.Status) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			var st stateResponse
			json.Unmarshal(e.expect("GET", "/api/labs/lab-n/state", nil, 200), &st)
			if st.Nodes[id].Status == want {
				if st.Status != lab.StatusRunning {
					t.Errorf("lab durumu %s", st.Status)
				}
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("düğüm %s durumu %q, beklenen %q", id, st.Nodes[id].Status, want)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	waitNode("r1", lab.StatusStopped)
	acts(map[string]any{"action": "start", "nodes": []string{"r1"}}, 202)
	waitNode("r1", lab.StatusRunning)
	e.expect("POST", "/api/labs/lab-n/destroy", nil, 200)
	acts(map[string]any{"action": "stop", "nodes": []string{"r1"}}, 409)
}
