package docker

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

func TestUsageCgroup(t *testing.T) {
	old := cgroupRoot
	cgroupRoot = t.TempDir()
	defer func() { cgroupRoot = old }()
	r := &Runtime{}
	h := rt.Handle{ID: "abc123"}
	if _, err := r.Usage(context.Background(), h); !errors.Is(err, rt.ErrUnsupported) {
		t.Fatalf("err=%v", err)
	}
	d := filepath.Join(cgroupRoot, "system.slice", "docker-abc123.scope")
	os.MkdirAll(d, 0o755)
	os.WriteFile(filepath.Join(d, "cpu.stat"), []byte("usage_usec 1500\nuser_usec 1\n"), 0o644)
	os.WriteFile(filepath.Join(d, "memory.current"), []byte("4096\n"), 0o644)
	u, err := r.Usage(context.Background(), h)
	if err != nil || u.CPUNanos != 1_500_000 || u.RSSBytes != 4096 {
		t.Fatalf("%+v %v", u, err)
	}
}
