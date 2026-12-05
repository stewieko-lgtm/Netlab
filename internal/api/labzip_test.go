package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stewieko-lgtm/netlab/internal/lab"
	"github.com/stewieko-lgtm/netlab/internal/lab/fakeplumb"
	"github.com/stewieko-lgtm/netlab/internal/labzip"
	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
	"github.com/stewieko-lgtm/netlab/internal/runtime/fake"
)

// portRT fake runtime'a DiskPorter ekler (ISO tarzı: backing yok).
type portRT struct {
	*fake.Persistent
	dir      string
	disks    map[string][]byte // "lab/node"
	imported map[string][]byte // "lab/node"
	failImp  bool
	free     int64 // ExportFreeBytes (-1 = bilinmiyor)
}

func (p *portRT) PlanExport(ctx context.Context, lab, node string) (rt.DiskExportPlan, error) {
	d, ok := p.disks[lab+"/"+node]
	if !ok {
		return rt.DiskExportPlan{}, rt.ErrNotFound
	}
	return rt.DiskExportPlan{MaxBytes: int64(len(d))}, nil
}

func (p *portRT) ExportFreeBytes() int64 { return p.free }

func (p *portRT) ExportDisk(ctx context.Context, lab, node string) (string, string, func(), error) {
	d, ok := p.disks[lab+"/"+node]
	if !ok {
		return "", "", nil, rt.ErrNotFound
	}
	f := filepath.Join(p.dir, lab+"-"+node+".qcow2")
	os.WriteFile(f, d, 0o644)
	return f, "", func() { os.Remove(f) }, nil
}

func (p *portRT) ImportDisk(ctx context.Context, lab, node, src, backing string) error {
	if p.failImp {
		p.Seed(lab, rt.PersistInfo{NodeID: node, Runtime: "fake"}) // yarım iz
		p.imported[lab+"/"+node] = nil
		return errors.New("boom")
	}
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	p.imported[lab+"/"+node] = b
	p.Seed(lab, rt.PersistInfo{NodeID: node, Runtime: "fake", SizeBytes: int64(len(b))})
	return nil
}

func newZipEnv(t *testing.T) (*env, *portRT) {
	t.Helper()
	e := newEnv(t)
	p := &portRT{Persistent: fake.NewPersistent(fake.New()), dir: t.TempDir(),
		disks: map[string][]byte{}, imported: map[string][]byte{}, free: -1}
	e.srv.o.Manager = lab.New(p, fakeplumb.New(), "eth0")
	e.srv.o.TempDir = t.TempDir()
	e.login()
	topo := &model.Topology{ID: "zlab", Name: "Benim Lab/1", Nodes: []model.Node{
		{ID: "vm1", Name: "vm1", Kind: model.KindVM, Template: "alpine", Day0: "x", Interfaces: []model.Interface{{Name: "eth0"}}},
		{ID: "pc1", Name: "pc1", Kind: model.KindPC, Interfaces: []model.Interface{{Name: "eth0"}}},
	}}
	if err := e.srv.o.Store.Save(topo); err != nil {
		t.Fatal(err)
	}
	return e, p
}

func zipNames(t *testing.T, b []byte) map[string]bool {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]bool{}
	for _, f := range zr.File {
		m[f.Name] = true
	}
	return m
}

func TestLabZipExportAndAuth(t *testing.T) {
	e, p := newZipEnv(t)
	e.expect("GET", "/api/labs/nolab/export", nil, 404)
	e.expect("GET", "/api/labs/zlab/export?disks=2", nil, 400)
	resp, body := e.do("GET", "/api/labs/zlab/export", nil)
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/zip" {
		t.Fatalf("%d %v", resp.StatusCode, resp.Header)
	}
	cd := resp.Header.Get("Content-Disposition")
	if !strings.HasPrefix(cd, `attachment; filename="Benim-Lab-1-`) || !strings.HasSuffix(cd, `.zip"`) {
		t.Errorf("Content-Disposition: %q", cd)
	}
	if n := zipNames(t, body); !n["manifest.json"] || !n["lab.json"] || len(n) != 2 {
		t.Errorf("girişler: %v", n)
	}
	p.disks["zlab/vm1"] = []byte("DISK")
	_, body = e.do("GET", "/api/labs/zlab/export?disks=1", nil)
	if n := zipNames(t, body); !n["disks/vm1.qcow2"] {
		t.Errorf("disk yok: %v", n)
	}
	// Çalışan lab + disks=1: 409; disks=0: serbest.
	if err := e.srv.o.Store.Save(&model.Topology{ID: "plab", Name: "p", Nodes: []model.Node{
		{ID: "pc1", Name: "pc1", Kind: model.KindPC, Interfaces: []model.Interface{{Name: "eth0"}}}}}); err != nil {
		t.Fatal(err)
	}
	e.expect("POST", "/api/labs/plab/deploy", nil, 202)
	e.waitStatus("plab", lab.StatusRunning)
	e.expect("GET", "/api/labs/plab/export?disks=1", nil, 409)
	e.expect("GET", "/api/labs/plab/export?disks=0", nil, 200)
	e.expect("POST", "/api/labs/plab/destroy", nil, 200)
}

type importResp struct {
	Lab           model.Topology
	Warnings      []string
	MissingImages []labzip.Missing
}

func TestLabZipRoundTrip(t *testing.T) {
	e, p := newZipEnv(t)
	p.disks["zlab/vm1"] = []byte("DISKDATA")
	_, zb := e.do("GET", "/api/labs/zlab/export?disks=1", nil)

	var out importResp
	json.Unmarshal(e.expect("POST", "/api/labs/import", zb, 201), &out)
	if out.Lab.ID == "zlab" || !model.ValidID(out.Lab.ID) || out.Lab.Name != "Benim Lab/1 (içe aktarıldı)" {
		t.Fatalf("lab: %+v", out.Lab)
	}
	if out.Lab.Nodes[0].Day0 != "x" || out.Warnings == nil {
		t.Errorf("içerik: %+v", out)
	}
	if got := string(p.imported[out.Lab.ID+"/vm1"]); got != "DISKDATA" {
		t.Errorf("disk içe aktarılmadı: %q", got)
	}
	e.expect("GET", "/api/labs/"+out.Lab.ID, nil, 200)
	// Aynı zip iki kez: farklı kimlikler.
	var out2 importResp
	json.Unmarshal(e.expect("POST", "/api/labs/import", zb, 201), &out2)
	if out2.Lab.ID == out.Lab.ID {
		t.Error("kimlik çakıştı")
	}
	// Imaj kütüphanesi yok: ISO olmayan düğümler için imaj eksik değil (imaj adı boş).
	_ = out.MissingImages
}

func TestLabZipImportErrors(t *testing.T) {
	e, p := newZipEnv(t)
	e.expect("POST", "/api/labs/import", []byte("zip değil"), 400)
	// Disk hatası: geri alınır.
	p.disks["zlab/vm1"] = []byte("D")
	_, zb := e.do("GET", "/api/labs/zlab/export?disks=1", nil)
	p.failImp = true
	e.expect("POST", "/api/labs/import", zb, 500)
	var list []map[string]any
	json.Unmarshal(e.expect("GET", "/api/labs", nil, 200), &list)
	if len(list) != 1 {
		t.Errorf("yarım import kaydı kaldı: %v", list)
	}
	for k := range p.imported {
		if pi, _ := p.Persisted(context.Background(), strings.Split(k, "/")[0]); len(pi) != 0 {
			t.Errorf("kalıcı veri kaldı: %v", k)
		}
	}
	p.failImp = false

	// Zip-slip girişi yok sayılır ve uyarı verilir.
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(n, c string) { w, _ := zw.Create(n); w.Write([]byte(c)) }
	add("manifest.json", `{"format":"netlab-lab","version":1,"nodes":[]}`)
	add("lab.json", `{"id":"x","name":"s","nodes":[],"links":[]}`)
	add("../../evil", "x")
	zw.Close()
	var out importResp
	json.Unmarshal(e.expect("POST", "/api/labs/import", buf.Bytes(), 201), &out)
	if len(out.Warnings) != 1 || !strings.Contains(out.Warnings[0], "evil") {
		t.Errorf("uyarılar: %v", out.Warnings)
	}
	// Boyut sınırı.
	e.srv.o.MaxUploadBytes = 10
	e.expect("POST", "/api/labs/import", zb, 413)
}

func TestLabZipExportNoSpace507(t *testing.T) {
	e, p := newZipEnv(t)
	p.disks["zlab/vm1"] = []byte("DISKDATA")
	p.free = 2
	e.expect("GET", "/api/labs/zlab/export?disks=1", nil, 507)
	p.free = 1 << 30
	e.expect("GET", "/api/labs/zlab/export?disks=1", nil, 200)
}

func TestLabZipImportNoSpace507(t *testing.T) {
	e, p := newZipEnv(t)
	p.disks["zlab/vm1"] = bytes.Repeat([]byte("x"), 4096)
	_, zb := e.do("GET", "/api/labs/zlab/export?disks=1", nil)
	oldEvery, oldMin, oldFn := uploadCheckEvery, uploadMinFree, freeBytesFn
	defer func() { uploadCheckEvery, uploadMinFree, freeBytesFn = oldEvery, oldMin, oldFn }()
	uploadCheckEvery, uploadMinFree = 1024, 1<<20
	freeBytesFn = func(string) int64 { return 100 }
	e.srv.o.MaxUploadBytes = 0 // sınırsız: boş alan denetimi yine de geçerli
	e.expect("POST", "/api/labs/import", zb, 507)
	freeBytesFn = oldFn
	uploadMinFree = 0
	e.expect("POST", "/api/labs/import", zb, 201)
}
