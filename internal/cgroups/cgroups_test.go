package cgroups

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const svc = "/system.slice/netlab.service"

// fakeFS sahte cgroupfs kurar; self dizinini ve proc dosyasının yolunu döner.
func fakeFS(t *testing.T, procLine string, delegate bool) (opts Options, self string) {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "cgroup.controllers"), []byte("cpu memory\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	self = filepath.Join(root, svc)
	if err := os.MkdirAll(self, 0o755); err != nil {
		t.Fatal(err)
	}
	if delegate {
		if err := os.WriteFile(filepath.Join(self, "cgroup.subtree_control"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(self, "cgroup.procs"), []byte("42\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	proc := filepath.Join(t.TempDir(), "cgroup")
	if err := os.WriteFile(proc, []byte(procLine), 0o644); err != nil {
		t.Fatal(err)
	}
	return Options{CgroupRoot: root, ProcSelfCgroup: proc}, self
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSetupUnavailable(t *testing.T) {
	// cgroup v2 yok
	m, err := Setup(Options{CgroupRoot: t.TempDir(), ProcSelfCgroup: "/yok"})
	if err != nil || m.Available() || m.Reason() != "cgroup v2 yok" {
		t.Fatalf("m=%v reason=%q err=%v", m.Available(), m.Reason(), err)
	}
	// servis değil
	o, _ := fakeFS(t, "0::/user.slice/session-1.scope\n", true)
	m, _ = Setup(o)
	if m.Available() || !strings.Contains(m.Reason(), "systemd servisi") {
		t.Errorf("reason=%q", m.Reason())
	}
	// Delegate yok
	o, _ = fakeFS(t, "0::"+svc+"\n", false)
	m, _ = Setup(o)
	if m.Available() || !strings.Contains(m.Reason(), "Delegate=yes yok") {
		t.Errorf("reason=%q", m.Reason())
	}
	var nilm *Manager
	if nilm.Available() || nilm.Reason() == "" {
		t.Error("nil Manager kullanılamaz sayılmalı")
	}
}

func TestSetupAndLifecycle(t *testing.T) {
	o, self := fakeFS(t, "12:cpu:/x\n0::"+svc+"\n", true)
	m, err := Setup(o)
	if err != nil || !m.Available() {
		t.Fatalf("Setup: avail=%v reason=%q err=%v", m.Available(), m.Reason(), err)
	}
	// süreç main'e taşındı (sahte fs'te dosya yazımı), denetleyiciler istendi
	if got := read(t, filepath.Join(self, "main", "cgroup.procs")); got != "42" {
		t.Errorf("main/cgroup.procs = %q", got)
	}
	if got := read(t, filepath.Join(self, "cgroup.subtree_control")); got != "+memory" {
		t.Errorf("subtree_control son yazım = %q", got)
	}
	// idempotent
	if m2, err := Setup(o); err != nil || !m2.Available() {
		t.Fatalf("ikinci Setup: %v %q", err, m2.Reason())
	}

	name := "vm-0123456789ab"
	f, err := m.Create(name, 150)
	if err != nil {
		t.Fatal(err)
	}
	fi, err := f.Stat()
	if err != nil || !fi.IsDir() {
		t.Errorf("fd dizin olmalı: %v", err)
	}
	f.Close()
	if got := read(t, filepath.Join(self, name, "cpu.max")); got != "150000 100000" {
		t.Errorf("cpu.max = %q", got)
	}
	if f, err = m.Create(name, 0); err != nil { // tekrar: varsa sorun değil
		t.Fatal(err)
	}
	f.Close()
	if got := read(t, filepath.Join(self, name, "cpu.max")); !strings.HasPrefix(got, "max 100000") {
		t.Errorf("cpu.max = %q", got)
	}
	if err := m.AddProc(name, 777); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(self, name, "cgroup.procs")); got != "777" {
		t.Errorf("procs = %q", got)
	}
	for _, bad := range []string{"vm-xyz", "../x", "vm-0123456789AB", "main"} {
		if _, err := m.Create(bad, 10); err == nil {
			t.Errorf("Create(%q) hata vermeli", bad)
		}
	}

	// Sahte fs'te kontrol dosyaları dizini dolu tutar; gerçek cgroupfs'te yoktur.
	for _, n := range []string{"cpu.max", "cgroup.procs"} {
		_ = os.Remove(filepath.Join(self, name, n))
	}
	if err := m.Remove(name); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(self, name)); !os.IsNotExist(err) {
		t.Error("grup silinmeli")
	}
	if err := m.Remove(name); err != nil {
		t.Errorf("olmayan grup nil dönmeli: %v", err)
	}
}

func TestSweep(t *testing.T) {
	o, self := fakeFS(t, "0::"+svc+"\n", true)
	m, _ := Setup(o)
	for _, d := range []string{"vm-aaaaaaaaaaaa", "vm-bbbbbbbbbbbb", "diger"} {
		if err := os.Mkdir(filepath.Join(self, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// dolu olan silinemez ve hata yutulur
	_ = os.WriteFile(filepath.Join(self, "vm-bbbbbbbbbbbb", "x"), nil, 0o644)
	if err := m.Sweep(); err != nil {
		t.Fatal(err)
	}
	for d, want := range map[string]bool{"vm-aaaaaaaaaaaa": false, "vm-bbbbbbbbbbbb": true, "diger": true, "main": true} {
		_, err := os.Stat(filepath.Join(self, d))
		if (err == nil) != want {
			t.Errorf("%s var=%v, beklenen %v", d, err == nil, want)
		}
	}
}
