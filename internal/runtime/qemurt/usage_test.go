package qemurt

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadPidUsage(t *testing.T) {
	root := t.TempDir()
	d := filepath.Join(root, "42")
	os.MkdirAll(d, 0o755)
	// comm içinde boşluk ve ')' var; utime=150, stime=50
	os.WriteFile(filepath.Join(d, "stat"), []byte("42 (qemu (x) y) S 1 2 3 4 5 6 7 8 9 10 150 50 0 0 20 0 1 0 1 2 3\n"), 0o644)
	os.WriteFile(filepath.Join(d, "status"), []byte("Name:\tqemu\nVmRSS:\t   2048 kB\n"), 0o644)
	u, err := readPidUsage(root, 42)
	if err != nil {
		t.Fatal(err)
	}
	if u.CPUNanos != 200*10_000_000 || u.RSSBytes != 2048*1024 {
		t.Fatalf("%+v", u)
	}
}
