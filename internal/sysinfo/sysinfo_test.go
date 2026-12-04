package sysinfo

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReader(t *testing.T) {
	p := t.TempDir()
	write(t, p, "stat", "cpu  100 0 100 800 0 0 0 0 0 0\ncpu0 50 0 50 400 0 0 0 0 0 0\ncpu1 50 0 50 400 0 0 0 0 0 0\nintr 1\n")
	write(t, p, "meminfo", "MemTotal:       1000 kB\nMemFree: 10 kB\nMemAvailable:    400 kB\n")
	write(t, p, "loadavg", "0.50 1.25 2.00 1/100 999\n")
	r := New(p, t.TempDir())

	s, err := r.Read()
	if err != nil {
		t.Fatal(err)
	}
	if s.CPUPct != 0 || s.Cores != 2 {
		t.Fatalf("ilk çağrı: pct=%v cores=%d", s.CPUPct, s.Cores)
	}
	if s.MemTotal != 1000*1024 || s.MemAvail != 400*1024 || s.MemUsed != 600*1024 {
		t.Fatalf("mem: %+v", s)
	}
	if s.Load != [3]float64{0.5, 1.25, 2} {
		t.Fatalf("load: %v", s.Load)
	}
	if s.DiskTot == 0 || s.DiskFree > s.DiskTot {
		t.Fatalf("disk: %+v", s)
	}

	// +100 toplam: 25 meşgul, 75 boşta -> %25
	write(t, p, "stat", "cpu  110 0 115 875 0 0 0 0 0 0\ncpu0 1 0 0 0\ncpu1 1 0 0 0\n")
	s, _ = r.Read()
	if math.Abs(s.CPUPct-25) > 1e-9 {
		t.Fatalf("pct=%v, want 25", s.CPUPct)
	}
}

func TestReaderMissingProc(t *testing.T) {
	if _, err := New(filepath.Join(t.TempDir(), "yok"), "/nonexistent-dir-xyz").Read(); err == nil {
		t.Fatal("hata bekleniyordu")
	}
}
