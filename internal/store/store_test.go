package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/model"
)

func topo(id, name string) *model.Topology {
	return &model.Topology{
		ID:   id,
		Name: name,
		Nodes: []model.Node{
			{ID: "pc1", Name: "pc1", Kind: model.KindPC, Interfaces: model.DefaultInterfaces(model.KindPC)},
			{ID: "sw1", Name: "sw1", Kind: model.KindSwitch, Interfaces: model.DefaultInterfaces(model.KindSwitch)},
		},
		Links: []model.Link{{ID: "l1",
			A: model.Endpoint{NodeID: "pc1", Interface: "eth0"},
			B: model.Endpoint{NodeID: "sw1", Interface: "p1"}}},
	}
}

func TestRoundTrip(t *testing.T) {
	s := &Store{Dir: filepath.Join(t.TempDir(), "labs")}
	in := topo("lab1", "Birinci")
	if err := s.Save(in); err != nil {
		t.Fatal(err)
	}
	if in.Version != 1 || in.UpdatedAt.IsZero() || in.CreatedAt.IsZero() {
		t.Fatalf("Save sonrası alanlar güncellenmedi: %+v", in)
	}
	out, err := s.Load("lab1")
	if err != nil {
		t.Fatal(err)
	}
	if out.Name != "Birinci" || out.Version != 1 || len(out.Nodes) != 2 || len(out.Links) != 1 {
		t.Fatalf("beklenmeyen topoloji: %+v", out)
	}
	if err := s.Save(out); err != nil {
		t.Fatal(err)
	}
	if out.Version != 2 {
		t.Fatalf("Version artmadı: %d", out.Version)
	}
	if !out.CreatedAt.Equal(in.CreatedAt) {
		t.Fatal("CreatedAt değişmemeli")
	}
	entries, _ := os.ReadDir(s.Dir)
	if len(entries) != 1 || entries[0].Name() != "lab1.json" {
		t.Fatalf("beklenmeyen dosyalar: %v", entries)
	}
}

func TestSaveInvalid(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	bad := topo("lab1", "x")
	bad.Links[0].A.Interface = "eth9"
	if err := s.Save(bad); err == nil {
		t.Fatal("geçersiz topoloji kaydedilmemeli")
	}
	if bad.Version != 0 {
		t.Fatal("başarısız Save Version'ı değiştirmemeli")
	}
	if l, _ := s.List(); len(l) != 0 {
		t.Fatalf("dosya oluşmamalı: %v", l)
	}
}

func TestListOrder(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	if l, err := s.List(); err != nil || len(l) != 0 {
		t.Fatalf("boş liste bekleniyordu: %v %v", l, err)
	}
	for _, id := range []string{"a", "b", "c"} {
		if err := s.Save(topo(id, "lab "+id)); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	a, _ := s.Load("a")
	if err := s.Save(a); err != nil {
		t.Fatal(err)
	}
	l, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	got := ""
	for _, x := range l {
		got += x.ID
	}
	if got != "acb" {
		t.Fatalf("sıralama %q, beklenen acb", got)
	}
}

func TestDelete(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	if err := s.Save(topo("lab1", "x")); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete("lab1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load("lab1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ErrNotFound bekleniyordu: %v", err)
	}
	if err := s.Delete("lab1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ErrNotFound bekleniyordu: %v", err)
	}
}

func TestBadID(t *testing.T) {
	root := t.TempDir()
	s := &Store{Dir: filepath.Join(root, "labs")}
	for _, id := range []string{"../x", "a/b", "", "..", "A", "x.json"} {
		if _, err := s.Load(id); err == nil {
			t.Errorf("Load(%q) reddedilmeli", id)
		}
		if err := s.Delete(id); err == nil {
			t.Errorf("Delete(%q) reddedilmeli", id)
		}
		if err := s.Save(topo(id, "x")); err == nil {
			t.Errorf("Save(%q) reddedilmeli", id)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "x.json")); err == nil {
		t.Fatal("dizin dışına dosya yazıldı")
	}
}

func TestLoadIDMismatchAndNormalize(t *testing.T) {
	dir := t.TempDir()
	s := &Store{Dir: dir}
	if err := s.Save(topo("lab1", "A")); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "lab1.json"))
	if err := os.WriteFile(filepath.Join(dir, "lab2.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load("lab2"); err == nil {
		t.Fatal("kimlik uyuşmazlığında hata bekleniyordu")
	}
	l, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(l) != 1 || l[0].ID != "lab1" {
		t.Fatalf("List uyuşmayan dosyayı atlamalı: %+v", l)
	}

	empty := &model.Topology{ID: "bos", Name: "bos"}
	if err := s.Save(empty); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "bos.json"))
	if strings.Contains(string(raw), "null") {
		t.Fatalf("JSON null içermemeli: %s", raw)
	}
	if err := os.WriteFile(filepath.Join(dir, "eski.json"), []byte(`{"id":"eski","name":"x","nodes":null,"links":null}`), 0o644); err != nil {
		t.Fatal(err)
	}
	o, err := s.Load("eski")
	if err != nil || o.Nodes == nil || o.Links == nil {
		t.Fatalf("Load sonrası normalize edilmeli: %v %+v", err, o)
	}
}
