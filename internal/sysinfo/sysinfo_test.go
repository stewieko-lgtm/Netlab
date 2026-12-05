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

func TestReadKSM(t *testing.T) {
	old := pageSize
	pageSize = 4096
	defer func() { pageSize = old }()
	root := t.TempDir()
	if _, err := ReadKSM(root); err != ErrUnsupported {
		t.Fatalf("dizin yok: %v", err)
	}
	d := filepath.Join(root, "kernel", "mm", "ksm")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, d, "run", "1\n")
	write(t, d, "pages_shared", "10\n")
	write(t, d, "pages_sharing", "100\n")
	k, err := ReadKSM(root)
	if err != nil || !k.Enabled || k.SharedBytes != 10*4096 || k.SavedBytes != 100*4096 {
		t.Fatalf("ksm: %+v %v", k, err)
	}
	write(t, d, "run", "0\n")
	if k, _ := ReadKSM(root); k.Enabled {
		t.Fatalf("run=0 kapalı olmalı: %+v", k)
	}
	write(t, d, "pages_sharing", "abc\n")
	if _, err := ReadKSM(root); err == nil {
		t.Fatal("bozuk değerde hata bekleniyordu")
	}
}

func TestReadSwap(t *testing.T) {
	p := t.TempDir()
	if _, err := ReadSwap(p); err == nil {
		t.Fatal("meminfo yokken hata bekleniyordu")
	}
	write(t, p, "meminfo", "MemTotal: 1 kB\nSwapTotal:       2048 kB\nSwapFree:        1024 kB\n")
	s, err := ReadSwap(p)
	if err != nil || s.Total != 2048*1024 || s.Free != 1024*1024 || s.Zram {
		t.Fatalf("swap: %+v %v", s, err)
	}
	write(t, p, "swaps", "Filename Type Size Used Priority\n/dev/zram0 partition 2048 0 100\n")
	if s, _ := ReadSwap(p); !s.Zram {
		t.Fatalf("zram bekleniyordu: %+v", s)
	}
	write(t, p, "meminfo", "SwapTotal: 1 kB\n")
	if _, err := ReadSwap(p); err == nil {
		t.Fatal("SwapFree yokken hata bekleniyordu")
	}
}
