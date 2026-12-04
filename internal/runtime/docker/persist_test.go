package docker

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

func TestSpecLabelStable(t *testing.T) {
	a := specHash("img", "h", model.KindPC, []string{"A=1"})
	if a != specHash("img", "h", model.KindPC, []string{"A=1"}) {
		t.Error("özet kararsız")
	}
	for _, b := range []string{specHash("img2", "h", model.KindPC, []string{"A=1"}),
		specHash("img", "h", model.KindRouter, []string{"A=1"}),
		specHash("img", "h", model.KindPC, []string{"A=2"})} {
		if a == b {
			t.Error("farklı spec aynı özet")
		}
	}
}

// persistFake 409 + inspect + silme akışını simüle eder.
func persistFake(t *testing.T, existingSpec string, running bool) (*Runtime, *fakeAPI) {
	t.Helper()
	deleted := false
	return newFake(t, func(w http.ResponseWriter, req *http.Request, b []byte) {
		path := req.URL.Path
		if i := strings.Index(path, "/containers"); i > 0 {
			path = path[i:] // /v1.xx öneki
		}
		switch {
		case req.Method == "POST" && path == "/containers/create":
			if !deleted {
				jsonOK(w, 409, map[string]string{"message": "Conflict"})
				return
			}
			jsonOK(w, 201, map[string]string{"Id": "new1"})
		case req.Method == "GET" && strings.HasSuffix(path, "/json") && strings.HasPrefix(path, "/containers/netlab-"):
			jsonOK(w, 200, map[string]any{"Id": "old1",
				"Config": map[string]any{"Labels": map[string]string{LabelLab: "l", LabelNode: "p", LabelSpec: existingSpec}},
				"State":  map[string]any{"Running": running}})
		case req.Method == "DELETE":
			deleted = true
			w.WriteHeader(204)
		default:
			jsonOK(w, 200, map[string]string{})
		}
	})
}

func TestCreateReusesMatchingContainer(t *testing.T) {
	spec := rt.NodeSpec{LabID: "l", NodeID: "p", Kind: model.KindPC}
	want := specHash(DefaultImages[model.KindPC], "p", model.KindPC, nil)
	r, f := persistFake(t, want, false)
	h, err := r.Create(context.Background(), spec)
	if err != nil || h.ID != "old1" {
		t.Fatalf("yeniden kullanım: %+v %v", h, err)
	}
	for _, q := range f.reqs {
		if q.Method == "DELETE" {
			t.Error("eşleşen konteyner silinmemeli")
		}
	}
	if w := r.TakeWarnings("l", "p"); len(w) != 0 {
		t.Errorf("uyarı: %v", w)
	}
}

func TestCreateRecreatesOnSpecChange(t *testing.T) {
	spec := rt.NodeSpec{LabID: "l", NodeID: "p", Kind: model.KindPC}
	r, _ := persistFake(t, "eski", false)
	var logged []string
	r.Log = func(f string, a ...any) { logged = append(logged, f) }
	h, err := r.Create(context.Background(), spec)
	if err != nil || h.ID != "new1" {
		t.Fatalf("yeniden oluşturma: %+v %v", h, err)
	}
	w := r.TakeWarnings("l", "p")
	if len(w) != 1 || len(logged) != 1 {
		t.Errorf("uyarı/log: %v %v", w, logged)
	}
	if len(r.TakeWarnings("l", "p")) != 0 {
		t.Error("TakeWarnings temizlemeli")
	}
}

func TestCreateConflictRunningStillErrors(t *testing.T) {
	r, _ := persistFake(t, "x", true)
	if _, err := r.Create(context.Background(), rt.NodeSpec{LabID: "l", NodeID: "p", Kind: model.KindPC}); err == nil {
		t.Fatal("çalışan konteynerde hata bekleniyordu")
	}
}

func TestReleaseStopsWithoutRemove(t *testing.T) {
	r, f := newFake(t, func(w http.ResponseWriter, req *http.Request, b []byte) { w.WriteHeader(204) })
	if err := r.Release(context.Background(), rt.Handle{ID: "abc"}); err != nil {
		t.Fatal(err)
	}
	for _, q := range f.reqs {
		if q.Method == "DELETE" {
			t.Error("Release silmemeli")
		}
	}
	if f.last(t, "/stop").Method != "POST" {
		t.Error("stop çağrılmadı")
	}
}

func TestResetNodeAndPurge(t *testing.T) {
	running := true
	r, f := newFake(t, func(w http.ResponseWriter, req *http.Request, b []byte) {
		path := req.URL.Path
		if i := strings.Index(path, "/containers"); i > 0 {
			path = path[i:]
		}
		switch {
		case path == "/containers/json":
			st := "exited"
			if running {
				st = "running"
			}
			jsonOK(w, 200, []map[string]any{{"Id": "c1", "State": st, "Created": 100, "SizeRw": 4096,
				"Labels": map[string]string{LabelLab: "l", LabelNode: "p"}}})
		case req.Method == "GET":
			jsonOK(w, 200, map[string]any{"Id": "c1",
				"Config": map[string]any{"Labels": map[string]string{LabelLab: "l"}},
				"State":  map[string]any{"Running": running}})
		default:
			w.WriteHeader(204)
		}
	})
	ctx := context.Background()
	if err := r.ResetNode(ctx, "l", "p"); !errors.Is(err, rt.ErrBusy) {
		t.Errorf("ErrBusy bekleniyordu: %v", err)
	}
	if err := r.PurgeLab(ctx, "l"); !errors.Is(err, rt.ErrBusy) {
		t.Errorf("ErrBusy bekleniyordu: %v", err)
	}
	running = false
	pi, err := r.Persisted(ctx, "l")
	if err != nil || len(pi) != 1 || pi[0].SizeBytes != 4096 || pi[0].Runtime != "docker" || pi[0].NodeID != "p" {
		t.Fatalf("Persisted: %+v %v", pi, err)
	}
	if err := r.ResetNode(ctx, "l", "p"); err != nil {
		t.Fatal(err)
	}
	if err := r.PurgeLab(ctx, "l"); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, q := range f.reqs {
		if q.Method == "DELETE" {
			n++
		}
	}
	if n != 2 {
		t.Errorf("DELETE sayısı %d", n)
	}
}
