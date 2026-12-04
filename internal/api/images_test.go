package api

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stewieko-lgtm/netlab/internal/images"
	"github.com/stewieko-lgtm/netlab/internal/model"
	"github.com/stewieko-lgtm/netlab/internal/templates"
)

func newImgEnv(t *testing.T, max int64) (*env, *images.Library) {
	t.Helper()
	if _, err := os.Stat("/usr/bin/qemu-img"); err != nil {
		t.Skip("qemu-img yok")
	}
	lib := &images.Library{Dir: filepath.Join(t.TempDir(), "images"), QemuImg: "/usr/bin/qemu-img"}
	if err := lib.Init(); err != nil {
		t.Fatal(err)
	}
	e := newEnv(t)
	e.srv.o.Images = lib
	e.srv.o.Templates = templates.Catalog()
	e.srv.o.MaxUploadBytes = max
	e.login()
	return e, lib
}

func qcow2Bytes(t *testing.T) []byte {
	t.Helper()
	p := filepath.Join(t.TempDir(), "a.qcow2")
	if out, err := exec.Command("/usr/bin/qemu-img", "create", "-f", "qcow2", p, "8M").CombinedOutput(); err != nil {
		t.Fatalf("qemu-img: %v %s", err, out)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func newUpload(t *testing.T, e *env, name string, size int) string {
	t.Helper()
	var u struct {
		ID        string   `json:"id"`
		ChunkSize int      `json:"chunkSize"`
		Suggest   []string `json:"suggest"`
	}
	if err := json.Unmarshal(e.expect("POST", "/api/uploads", map[string]any{"name": name, "size": size}, 201), &u); err != nil {
		t.Fatal(err)
	}
	if u.ChunkSize != 16777216 || u.Suggest == nil {
		t.Fatalf("yanıt: %+v", u)
	}
	return u.ID
}

func TestImagesUnauthorized(t *testing.T) {
	e := newEnv(t)
	for _, p := range []string{"/api/images", "/api/uploads/0123456789abcdef"} {
		if resp, _ := e.do("GET", p, nil); resp.StatusCode != 401 {
			t.Fatalf("%s: %d", p, resp.StatusCode)
		}
	}
	if resp, _ := e.do("POST", "/api/uploads", map[string]any{"name": "a.qcow2", "size": 1}); resp.StatusCode != 401 {
		t.Fatalf("POST: %d", resp.StatusCode)
	}
}

func TestImagesNotConfigured(t *testing.T) {
	e := newEnv(t)
	e.login()
	e.expect("GET", "/api/images", nil, 503)
}

func TestImagesFlow(t *testing.T) {
	e, lib := newImgEnv(t, 0)
	data := qcow2Bytes(t)
	id := newUpload(t, e, "alpine.qcow2", len(data))
	half := len(data) / 2
	var r struct{ Offset int }
	json.Unmarshal(e.expect("PUT", "/api/uploads/"+id+"?offset=0", data[:half], 200), &r)
	if r.Offset != half {
		t.Fatalf("offset %d", r.Offset)
	}
	var g struct{ Offset int }
	json.Unmarshal(e.expect("GET", "/api/uploads/"+id, nil, 200), &g)
	if g.Offset != half {
		t.Fatalf("get offset %d", g.Offset)
	}
	e.expect("PUT", "/api/uploads/"+id+"?offset="+strconv.Itoa(half), data[half:], 200)
	var im map[string]any
	json.Unmarshal(e.expect("POST", "/api/uploads/"+id+"/complete", map[string]string{"template": "", "version": "3.19"}, 202), &im)
	if im["status"] != "processing" || im["version"] != "3.19" || im["createdAt"] == nil {
		t.Fatalf("image: %v", im)
	}
	lib.Wait()
	var list struct{ Images []map[string]any }
	json.Unmarshal(e.expect("GET", "/api/images", nil, 200), &list)
	if len(list.Images) != 1 || list.Images[0]["status"] != "ready" || list.Images[0]["format"] != "qcow2" {
		t.Fatalf("liste: %v", list.Images)
	}
	e.expect("GET", "/api/uploads/"+id, nil, 404)

	// Patch
	iid := im["id"].(string)
	json.Unmarshal(e.expect("PATCH", "/api/images/"+iid, map[string]string{"version": "9"}, 200), &im)
	if im["version"] != "9" {
		t.Fatalf("patch: %v", im)
	}
	e.expect("PATCH", "/api/images/"+iid, map[string]string{"template": "yok-boyle-sablon"}, 400)
	e.expect("PATCH", "/api/images/"+iid, map[string]string{"name": "yeni.qcow2"}, 200)
	e.expect("DELETE", "/api/images/"+iid, nil, 204)
	e.expect("DELETE", "/api/images/"+iid, nil, 404)
}

func TestUploadBadOffset(t *testing.T) {
	e, _ := newImgEnv(t, 0)
	id := newUpload(t, e, "a.raw", 100)
	e.expect("PUT", "/api/uploads/"+id+"?offset=0", make([]byte, 10), 200)
	resp, body := e.do("PUT", "/api/uploads/"+id+"?offset=5", make([]byte, 10))
	if resp.StatusCode != 409 {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	var m map[string]any
	json.Unmarshal(body, &m)
	if m["offset"] != float64(10) || m["error"] == nil {
		t.Fatalf("gövde: %s", body)
	}
	e.expect("POST", "/api/uploads/"+id+"/complete", map[string]string{}, 409)
	e.expect("DELETE", "/api/uploads/"+id, nil, 204)
}

func TestUploadLimitsAndValidation(t *testing.T) {
	e, _ := newImgEnv(t, 1000)
	e.expect("POST", "/api/uploads", map[string]any{"name": "a.qcow2", "size": 1001}, 413)
	e.expect("POST", "/api/uploads", map[string]any{"name": "a.exe", "size": 10}, 400)
	e.expect("POST", "/api/uploads", map[string]any{"name": "///", "size": 10}, 400)
	id := newUpload(t, e, "a.qcow2", 10)
	e.expect("POST", "/api/uploads/"+id+"/complete", map[string]string{"template": "yok-boyle-sablon"}, 400)
}

func TestCSRFUploads(t *testing.T) {
	e, _ := newImgEnv(t, 0)
	resp, _ := e.do("POST", "/api/uploads", map[string]any{"name": "a.raw", "size": 10}, "Origin", "http://evil.example")
	if resp.StatusCode != 403 {
		t.Fatalf("%d", resp.StatusCode)
	}
}

func TestBodyLimits(t *testing.T) {
	e, _ := newImgEnv(t, 0)
	id := newUpload(t, e, "a.raw", 4<<20)
	e.expect("PUT", "/api/uploads/"+id+"?offset=0", make([]byte, 2<<20), 200)
	big := []byte(`{"id":"x","name":"` + strings.Repeat("a", 2<<20) + `"}`)
	e.expect("POST", "/api/labs", big, 413)
}

func TestImageDeleteInUse(t *testing.T) {
	e, lib := newImgEnv(t, 0)
	data := qcow2Bytes(t)
	id := newUpload(t, e, "alpine.qcow2", len(data))
	e.expect("PUT", "/api/uploads/"+id+"?offset=0", data, 200)
	var im map[string]any
	json.Unmarshal(e.expect("POST", "/api/uploads/"+id+"/complete", map[string]string{"template": "vsrx"}, 202), &im)
	iid := im["id"].(string)
	lib.Wait()

	topo := &model.Topology{ID: "vmlab", Name: "vm lab", Nodes: []model.Node{
		{ID: "v1", Name: "v1", Kind: model.KindVM, Image: iid, Template: "vsrx", Interfaces: []model.Interface{{Name: "eth0"}}},
	}}
	if err := e.srv.o.Store.Save(topo); err != nil {
		t.Fatal(err)
	}
	var m struct {
		Error string
		Labs  []string
	}
	json.Unmarshal(e.expect("DELETE", "/api/images/"+iid, nil, 409), &m)
	if m.Error != "imaj kullanımda" || len(m.Labs) != 1 || m.Labs[0] != "vm lab" {
		t.Fatalf("yanıt: %+v", m)
	}
	e.expect("DELETE", "/api/labs/vmlab", nil, 200)
	e.expect("DELETE", "/api/images/"+iid, nil, 204)
}
