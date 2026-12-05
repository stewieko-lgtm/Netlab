package labzip

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

// fakePorter sahte DiskPorter'dır.
type fakePorter struct {
	dir      string
	disks    map[string][]byte // node -> içerik (dışa aktarma)
	vars     map[string][]byte
	backing  string
	imported map[string]imp
	failOn   string
}

type imp struct {
	data, vars []byte
	backing    string
}

func (p *fakePorter) ExportDisk(ctx context.Context, lab, node string) (string, string, func(), error) {
	d, ok := p.disks[node]
	if !ok {
		return "", "", nil, rt.ErrNotFound
	}
	path := filepath.Join(p.dir, node+".qcow2")
	os.WriteFile(path, d, 0o644)
	if v, ok := p.vars[node]; ok {
		os.WriteFile(VarsSibling(path), v, 0o644)
	}
	return path, p.backing, func() { os.Remove(path); os.Remove(VarsSibling(path)) }, nil
}

func (p *fakePorter) ImportDisk(ctx context.Context, lab, node, src, backingPath string) error {
	if node == p.failOn {
		return errors.New("boom")
	}
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	v, _ := os.ReadFile(VarsSibling(src))
	if p.imported == nil {
		p.imported = map[string]imp{}
	}
	p.imported[node] = imp{b, v, backingPath}
	return nil
}

type idx map[string]ImageRef // anahtar: "sha:<x>" veya "<file>:<size>"

func (i idx) Find(sha, file string, size int64) (ImageRef, bool) {
	if sha != "" {
		if r, ok := i["sha:"+sha]; ok {
			return r, true
		}
	}
	r, ok := i[fmt.Sprintf("%s:%d", file, size)]
	return r, ok
}

func topo() *model.Topology {
	return &model.Topology{ID: "lab1", Name: "L", Nodes: []model.Node{
		{ID: "vm1", Name: "vm1", Kind: model.KindVM, Template: "alpine", Image: "aaaaaaaaaaaaaaaa", Day0: "hello",
			Interfaces: []model.Interface{{Name: "eth0"}}},
		{ID: "vm2", Name: "vm2", Kind: model.KindVM, Template: "alpine", Image: "bbbbbbbbbbbbbbbb",
			Interfaces: []model.Interface{{Name: "eth0"}}},
		{ID: "pc1", Name: "pc1", Kind: model.KindPC, Interfaces: []model.Interface{{Name: "eth0"}}},
	}}
}

func imgMeta(n model.Node, base string) ImageMeta {
	switch n.ID {
	case "vm1":
		return ImageMeta{File: "alpine.qcow2", SHA256: "abc123", Size: 100}
	case "vm2":
		return ImageMeta{File: "other.qcow2", Size: 50}
	}
	return ImageMeta{}
}

func export(t *testing.T, p *fakePorter, disks bool) string {
	t.Helper()
	b, err := Prepare(context.Background(), ExportOpts{Topo: topo(), Disks: disks, Porter: p, Image: imgMeta,
		SnapshotCounts: map[string]int{"vm1": 2}})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	out := filepath.Join(t.TempDir(), "x.zip")
	f, _ := os.Create(out)
	if err := b.Write(f); err != nil {
		t.Fatal(err)
	}
	f.Close()
	return out
}

func TestRoundTrip(t *testing.T) {
	p := &fakePorter{dir: t.TempDir(), backing: "/lib/x/alpine.qcow2",
		disks: map[string][]byte{"vm1": []byte("DISK1"), "vm2": []byte("DISK2")},
		vars:  map[string][]byte{"vm1": []byte("VARS1")}}
	z := export(t, p, true)

	zr, err := zip.OpenReader(z)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range zr.File {
		want := zip.Deflate
		if strings.HasPrefix(f.Name, "disks/") {
			want = zip.Store
		}
		if f.Method != want {
			t.Errorf("%s yöntemi %d", f.Name, f.Method)
		}
	}
	zr.Close()

	a, err := Open(z, Limits{TmpDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	m := a.Manifest()
	if m.Format != FormatName || m.Version != 1 || m.NetlabVersion == "" || len(m.Nodes) != 2 {
		t.Fatalf("manifest: %+v", m)
	}
	if m.Nodes[0].Image != "alpine.qcow2" || m.Nodes[0].ImageSHA256 != "abc123" || m.Nodes[0].Disk == nil ||
		*m.Nodes[0].Disk != "disks/vm1.qcow2" || m.Nodes[0].Vars == nil || m.Nodes[0].Snapshots {
		t.Fatalf("vm1: %+v", m.Nodes[0])
	}
	if len(m.Warnings) != 1 || !strings.Contains(m.Warnings[0], "snapshot") {
		t.Fatalf("uyarılar: %v", m.Warnings)
	}
	if a.Topology().Nodes[0].Day0 != "hello" {
		t.Fatal("day0 kayboldu")
	}
	a.Resolve(idx{"sha:abc123": {ID: "local1", Path: "/img/local1/a.qcow2"}, "other.qcow2:50": {ID: "local2", Path: "/img/local2/o.qcow2"}})
	if len(a.Missing()) != 0 {
		t.Fatalf("eksik: %+v", a.Missing())
	}
	if a.Topology().Nodes[0].Image != "local1" || a.Topology().Nodes[1].Image != "local2" {
		t.Fatalf("imaj eşleme: %+v", a.Topology().Nodes)
	}
	q := &fakePorter{}
	if err := a.ImportDisks(context.Background(), "lab2", q); err != nil {
		t.Fatal(err)
	}
	if string(q.imported["vm1"].data) != "DISK1" || string(q.imported["vm1"].vars) != "VARS1" ||
		q.imported["vm1"].backing != "/img/local1/a.qcow2" {
		t.Fatalf("vm1: %+v", q.imported["vm1"])
	}
	if string(q.imported["vm2"].data) != "DISK2" || len(q.imported["vm2"].vars) != 0 {
		t.Fatalf("vm2: %+v", q.imported["vm2"])
	}
}

func TestExportWithoutDisks(t *testing.T) {
	z := export(t, &fakePorter{dir: t.TempDir(), disks: map[string][]byte{"vm1": []byte("D")}}, false)
	a, err := Open(z, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	for _, n := range a.Manifest().Nodes {
		if n.Disk != nil {
			t.Fatalf("disk olmamalı: %+v", n)
		}
	}
	a.Resolve(nil)
	if len(a.Missing()) != 2 {
		t.Fatalf("eksik: %+v", a.Missing())
	}
}

func TestMissingImageSkipsDisk(t *testing.T) {
	p := &fakePorter{dir: t.TempDir(), backing: "/x/y.qcow2", disks: map[string][]byte{"vm1": []byte("D1"), "vm2": []byte("D2")}}
	a, err := Open(export(t, p, true), Limits{TmpDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	// Yalnızca ad+boyut ile vm2 bulunur; vm1 (sha değişmiş ve ad farklı) bulunamaz.
	a.Resolve(idx{"other.qcow2:50": {ID: "l2", Path: "/p/o.qcow2"}, "alpine.qcow2:99": {ID: "zz", Path: "/p"}})
	ms := a.Missing()
	if len(ms) != 1 || ms[0].NodeID != "vm1" || ms[0].Template != "alpine" || ms[0].Image != "alpine.qcow2" || ms[0].Reason == "" {
		t.Fatalf("eksik: %+v", ms)
	}
	q := &fakePorter{}
	if err := a.ImportDisks(context.Background(), "lab2", q); err != nil {
		t.Fatal(err)
	}
	if _, ok := q.imported["vm1"]; ok || len(q.imported) != 1 {
		t.Fatalf("yalnızca vm2 içe aktarılmalı: %+v", q.imported)
	}
	if w := a.Warnings(); len(w) != 1 || !strings.Contains(w[0], "vm1") {
		t.Fatalf("uyarı: %v", w)
	}
}

func TestImportDiskError(t *testing.T) {
	p := &fakePorter{dir: t.TempDir(), backing: "/x/y.qcow2", disks: map[string][]byte{"vm1": []byte("D1")}}
	a, err := Open(export(t, p, true), Limits{TmpDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.Resolve(idx{"sha:abc123": {ID: "l1", Path: "/p"}})
	if err := a.ImportDisks(context.Background(), "lab2", &fakePorter{failOn: "vm1"}); err == nil {
		t.Fatal("hata bekleniyordu")
	}
}

type ent struct {
	name string
	data []byte
	mode os.FileMode
}

func mkzip(t *testing.T, ents ...ent) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "t.zip")
	f, _ := os.Create(path)
	zw := zip.NewWriter(f)
	for _, e := range ents {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		if e.mode != 0 {
			h.SetMode(e.mode)
		}
		w, _ := zw.CreateHeader(h)
		w.Write(e.data)
	}
	zw.Close()
	f.Close()
	return path
}

const goodManifest = `{"format":"netlab-lab","version":1,"lab":{"id":"lab1","name":"L"},"nodes":[]}`
const goodLab = `{"id":"lab1","name":"L","nodes":[{"id":"vm1","name":"vm1","kind":"vm","template":"alpine","interfaces":[{"name":"eth0"}]}],"links":[]}`

func TestOpenGood(t *testing.T) {
	a, err := Open(mkzip(t, ent{"manifest.json", []byte(goodManifest), 0}, ent{"lab.json", []byte(goodLab), 0}), Limits{})
	if err != nil {
		t.Fatal(err)
	}
	a.Close()
}

func TestZipSlipIgnored(t *testing.T) {
	z := mkzip(t,
		ent{"manifest.json", []byte(goodManifest), 0}, ent{"lab.json", []byte(goodLab), 0},
		ent{"../evil", []byte("x"), 0}, ent{"/etc/passwd", []byte("x"), 0},
		ent{"disks/../../x.qcow2", []byte("x"), 0}, ent{"disks/Bad ID.qcow2", []byte("x"), 0},
		ent{"disks/a/b.qcow2", []byte("x"), 0}, ent{`disks\x.qcow2`, []byte("x"), 0},
		ent{"disks/vm1.qcow2.bak", []byte("x"), 0})
	a, err := Open(z, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if len(a.files) != 2 {
		t.Fatalf("izinli girişler: %v", a.files)
	}
	if len(a.Warnings()) != 7 {
		t.Fatalf("uyarılar: %v", a.Warnings())
	}
}

func TestOpenRejects(t *testing.T) {
	big := bytes.Repeat([]byte(" "), MaxJSONBytes+10)
	bigLab := append([]byte(goodLab[:len(goodLab)-1]+`,"pad":"`), append(bytes.Repeat([]byte("a"), MaxJSONBytes), []byte(`"}`)...)...)
	many := []ent{{"manifest.json", []byte(goodManifest), 0}, {"lab.json", []byte(goodLab), 0}}
	for i := 0; i <= MaxEntries; i++ {
		many = append(many, ent{fmt.Sprintf("x%d", i), nil, 0})
	}
	cases := map[string][]ent{
		"manifest yok":        {{"lab.json", []byte(goodLab), 0}},
		"lab yok":             {{"manifest.json", []byte(goodManifest), 0}},
		"bozuk manifest":      {{"manifest.json", []byte("{nope"), 0}, {"lab.json", []byte(goodLab), 0}},
		"yanlış biçim":        {{"manifest.json", []byte(`{"format":"x","version":1}`), 0}, {"lab.json", []byte(goodLab), 0}},
		"yeni sürüm":          {{"manifest.json", []byte(`{"format":"netlab-lab","version":2}`), 0}, {"lab.json", []byte(goodLab), 0}},
		"bozuk lab":           {{"manifest.json", []byte(goodManifest), 0}, {"lab.json", []byte("[1"), 0}},
		"geçersiz topoloji":   {{"manifest.json", []byte(goodManifest), 0}, {"lab.json", []byte(`{"id":"BAD ID","name":"x"}`), 0}},
		"bomba manifest":      {{"manifest.json", big, 0}, {"lab.json", []byte(goodLab), 0}},
		"bomba lab":           {{"manifest.json", []byte(goodManifest), 0}, {"lab.json", bigLab, 0}},
		"symlink":             {{"manifest.json", []byte(goodManifest), 0}, {"lab.json", []byte("/etc/passwd"), os.ModeSymlink | 0o777}},
		"yinelenen":           {{"manifest.json", []byte(goodManifest), 0}, {"lab.json", []byte(goodLab), 0}, {"lab.json", []byte(goodLab), 0}},
		"çok giriş":           many,
		"disk yolu uyuşmuyor": {{"manifest.json", []byte(`{"format":"netlab-lab","version":1,"nodes":[{"nodeId":"vm1","disk":"disks/../x"}]}`), 0}, {"lab.json", []byte(goodLab), 0}},
		"disk girişi yok":     {{"manifest.json", []byte(`{"format":"netlab-lab","version":1,"nodes":[{"nodeId":"vm1","disk":"disks/vm1.qcow2"}]}`), 0}, {"lab.json", []byte(goodLab), 0}},
		"vm olmayan düğüm":    {{"manifest.json", []byte(`{"format":"netlab-lab","version":1,"nodes":[{"nodeId":"zz"}]}`), 0}, {"lab.json", []byte(goodLab), 0}},
	}
	for name, es := range cases {
		a, err := Open(mkzip(t, es...), Limits{})
		if err == nil {
			a.Close()
			t.Errorf("%s: hata bekleniyordu", name)
			continue
		}
		if !errors.Is(err, ErrBadArchive) {
			t.Errorf("%s: ErrBadArchive değil: %v", name, err)
		}
	}
	if _, err := Open(filepath.Join(t.TempDir(), "yok.zip"), Limits{}); !errors.Is(err, ErrBadArchive) {
		t.Errorf("yok: %v", err)
	}
	junk := filepath.Join(t.TempDir(), "j.zip")
	os.WriteFile(junk, []byte("not a zip"), 0o644)
	if _, err := Open(junk, Limits{}); !errors.Is(err, ErrBadArchive) {
		t.Errorf("çöp: %v", err)
	}
}

func TestDiskLimits(t *testing.T) {
	man := `{"format":"netlab-lab","version":1,"nodes":[{"nodeId":"vm1","disk":"disks/vm1.qcow2","image":"a","imageSize":1}]}`
	z := mkzip(t, ent{"manifest.json", []byte(man), 0}, ent{"lab.json", []byte(goodLab), 0},
		ent{"disks/vm1.qcow2", bytes.Repeat([]byte{0}, 1<<20), 0})
	if a, err := Open(z, Limits{MaxDisk: 1 << 10}); err == nil {
		a.Close()
		t.Error("MaxDisk aşımı kabul edildi")
	}
	// Toplam boş alanı aşan açılmış boyut.
	if a, err := Open(z, Limits{FreeBytes: freeSpaceSlack + 1<<10}); err == nil {
		a.Close()
		t.Error("boş alan aşımı kabul edildi")
	}
	a, err := Open(z, Limits{MaxDisk: 2 << 20, TmpDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	// Gerçek açma sırasında bütçe aşımı (başlık yalan söylese de sayaç yakalar).
	a.budget = 100
	a.Resolve(idx{"a:1": {ID: "x", Path: "/p"}})
	if err := a.ImportDisks(context.Background(), "l", &fakePorter{}); !errors.Is(err, ErrBadArchive) {
		t.Fatalf("bütçe: %v", err)
	}
}

func TestISONodeMissingImageStillImports(t *testing.T) {
	p := &fakePorter{dir: t.TempDir(), backing: "", disks: map[string][]byte{"vm1": []byte("FULL")}}
	a, err := Open(export(t, p, true), Limits{TmpDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if !a.Manifest().Nodes[0].ISO {
		t.Fatal("iso işaretlenmeli")
	}
	a.Resolve(nil)
	q := &fakePorter{}
	if err := a.ImportDisks(context.Background(), "lab2", q); err != nil {
		t.Fatal(err)
	}
	if string(q.imported["vm1"].data) != "FULL" || q.imported["vm1"].backing != "" {
		t.Fatalf("%+v", q.imported)
	}
}

func TestPrepareErrors(t *testing.T) {
	_, err := Prepare(context.Background(), ExportOpts{Topo: topo(), Disks: true, Porter: busyPorter{}})
	if !errors.Is(err, rt.ErrBusy) {
		t.Fatalf("ErrBusy bekleniyordu: %v", err)
	}
}

type busyPorter struct{}

func (busyPorter) ExportDisk(context.Context, string, string) (string, string, func(), error) {
	return "", "", nil, rt.ErrBusy
}
func (busyPorter) ImportDisk(context.Context, string, string, string, string) error { return nil }

func TestSweepStale(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	mk := func(name string, age time.Duration, isDir bool) string {
		p := filepath.Join(dir, name)
		if isDir {
			os.MkdirAll(filepath.Join(p, "sub"), 0o755)
			os.WriteFile(filepath.Join(p, "sub", "f"), []byte("x"), 0o644)
		} else {
			os.WriteFile(p, []byte("x"), 0o644)
		}
		old := now.Add(-age)
		os.Chtimes(p, old, old)
		return p
	}
	oldUp := mk("labzip-upload-1.zip", 2*time.Hour, false)
	oldImp := mk("labzip-import-2", 3*time.Hour, true)
	oldExp := mk("export-3", 5*time.Hour, true)
	newUp := mk("labzip-upload-4.zip", 5*time.Minute, false)
	other := mk("keep-me", 10*time.Hour, false)
	if n := SweepStale(dir, ImportTmpPrefixes, time.Hour, now); n != 2 {
		t.Errorf("silinen=%d", n)
	}
	for _, p := range []string{oldUp, oldImp} {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("silinmedi: %s", p)
		}
	}
	for _, p := range []string{oldExp, newUp, other} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("silinmemeliydi: %s", p)
		}
	}
	if n := SweepStale(dir, ExportTmpPrefixes, time.Hour, now); n != 1 {
		t.Errorf("export silinen=%d", n)
	}
	if n := SweepStale(filepath.Join(dir, "yok"), ExportTmpPrefixes, time.Hour, now); n != 0 {
		t.Errorf("olmayan dizin: %d", n)
	}
}

// planPorter fakePorter'a rt.DiskExportPlanner ekler; diskleri yalnızca ExportDisk
// çağrıldığında üretir ve canlı geçici dosya sayısını izler.
type planPorter struct {
	*fakePorter
	source   string
	free     int64
	exported []string
	liveMax  int
}

func (p *planPorter) PlanExport(ctx context.Context, lab, node string) (rt.DiskExportPlan, error) {
	d, ok := p.disks[node]
	if !ok {
		return rt.DiskExportPlan{}, rt.ErrNotFound
	}
	_, hasVars := p.vars[node]
	return rt.DiskExportPlan{Backing: p.backing, Source: p.source, MaxBytes: int64(len(d)), HasVars: hasVars}, nil
}

func (p *planPorter) ExportFreeBytes() int64 { return p.free }

func (p *planPorter) ExportDisk(ctx context.Context, lab, node string) (string, string, func(), error) {
	path, b, c, err := p.fakePorter.ExportDisk(ctx, lab, node)
	if err != nil {
		return path, b, c, err
	}
	p.exported = append(p.exported, node)
	ents, _ := os.ReadDir(p.dir)
	if len(ents) > p.liveMax {
		p.liveMax = len(ents)
	}
	return path, b, c, nil
}

func TestLazyExportManifestLast(t *testing.T) {
	dir := t.TempDir()
	p := &planPorter{free: 1 << 30, fakePorter: &fakePorter{dir: dir, backing: "/lib/x/alpine.qcow2",
		disks: map[string][]byte{"vm1": []byte("DISK1"), "vm2": []byte("DISK22")},
		vars:  map[string][]byte{"vm1": []byte("VARS1")}}}
	b, err := Prepare(context.Background(), ExportOpts{Topo: topo(), Disks: true, Porter: p, Image: imgMeta})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if len(p.exported) != 0 {
		t.Fatalf("Prepare disk dışa aktarmamalı: %v", p.exported)
	}
	var buf bytes.Buffer
	if err := b.Write(&buf); err != nil {
		t.Fatal(err)
	}
	if len(p.exported) != 2 || p.liveMax > 2 { // vm1: disk+vars (2 dosya) en çok
		t.Errorf("exported=%v liveMax=%d", p.exported, p.liveMax)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Errorf("geçici dosya kaldı: %d", len(ents))
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	if got := strings.Join(names, ","); got != "lab.json,disks/vm1.qcow2,disks/vm1.vars.fd,disks/vm2.qcow2,manifest.json" {
		t.Errorf("sıra: %s", got)
	}
	// Kesilmiş zip içe aktarmada "eksik/bozuk" olarak reddedilir.
	cut := filepath.Join(t.TempDir(), "cut.zip")
	os.WriteFile(cut, buf.Bytes()[:buf.Len()-40], 0o644)
	if _, err := Open(cut, Limits{}); !errors.Is(err, ErrBadArchive) || !strings.Contains(err.Error(), "eksik/bozuk") {
		t.Errorf("kesik zip: %v", err)
	}
	// Manifest'siz (ama geçerli) zip.
	var nb bytes.Buffer
	zw := zip.NewWriter(&nb)
	w, _ := zw.Create("lab.json")
	w.Write([]byte(`{"id":"x","name":"s","nodes":[],"links":[]}`))
	zw.Close()
	nm := filepath.Join(t.TempDir(), "nomani.zip")
	os.WriteFile(nm, nb.Bytes(), 0o644)
	if _, err := Open(nm, Limits{}); !errors.Is(err, ErrBadArchive) || !strings.Contains(err.Error(), "eksik/bozuk") {
		t.Errorf("manifestsiz zip: %v", err)
	}
}

func TestExportNoSpace(t *testing.T) {
	p := &planPorter{free: 3, fakePorter: &fakePorter{dir: t.TempDir(), disks: map[string][]byte{"vm1": []byte("DISK1")}}}
	if _, err := Prepare(context.Background(), ExportOpts{Topo: topo(), Disks: true, Porter: p}); !errors.Is(err, ErrNoSpace) {
		t.Fatalf("beklenen ErrNoSpace: %v", err)
	}
	p.free = -1 // bilinmiyor: engellemez
	b, err := Prepare(context.Background(), ExportOpts{Topo: topo(), Disks: true, Porter: p})
	if err != nil {
		t.Fatal(err)
	}
	b.Close()
}

// ISO kurulumlu düğümde (backing yok) düğüm imajı boş olsa bile ISO'nun dosya adı
// imaj aramasına ipucu olarak verilir; içe aktarmada "ISO kütüphanede yok" uyarısı çıkmaz.
func TestISOHintResolvesImage(t *testing.T) {
	tp := topo()
	tp.Nodes[0].Image = "" // "en yeni imaj" (otomatik)
	p := &planPorter{free: 1 << 30, source: "/lib/iso1/alpine.iso", fakePorter: &fakePorter{dir: t.TempDir(),
		disks: map[string][]byte{"vm1": []byte("D")}}}
	var hint string
	b, err := Prepare(context.Background(), ExportOpts{Topo: tp, Disks: true, Porter: p,
		Image: func(n model.Node, base string) ImageMeta {
			if n.ID == "vm1" {
				hint = base
				return ImageMeta{File: base, SHA256: "isosha", Size: 7}
			}
			return ImageMeta{}
		}})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if hint != "alpine.iso" {
		t.Fatalf("ipucu: %q", hint)
	}
	z := filepath.Join(t.TempDir(), "iso.zip")
	f, _ := os.Create(z)
	if err := b.Write(f); err != nil {
		t.Fatal(err)
	}
	f.Close()
	a, err := Open(z, Limits{TmpDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if !a.Manifest().Nodes[0].ISO {
		t.Fatal("ISO işaretli olmalı")
	}
	a.Resolve(idx{"sha:isosha": {ID: "isoLocal", Path: "/img/isoLocal/alpine.iso"}})
	q := &fakePorter{}
	if err := a.ImportDisks(context.Background(), "lab2", q); err != nil {
		t.Fatal(err)
	}
	for _, w := range a.Warnings() {
		if strings.Contains(w, "ISO") {
			t.Errorf("beklenmeyen uyarı: %s", w)
		}
	}
	if q.imported["vm1"].backing != "/img/isoLocal/alpine.iso" {
		t.Errorf("backing: %+v", q.imported["vm1"])
	}
}
