//go:build integration && docker

package integration

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
	"github.com/stewieko-lgtm/netlab/internal/runtime/docker"
)

// TestDockerRuntime gerçek daemon ister; yoksa veya imaj bulunamazsa Skip eder.
// İmaj: NETLAB_TEST_IMAGE (varsayılan alpine:3.20, yerelde bulunmalı; çekilmez).
func TestDockerRuntime(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	r := docker.New(os.Getenv("NETLAB_SOCK"))
	if err := r.Ping(ctx); err != nil {
		t.Skipf("docker daemon yok: %v", err)
	}
	img := os.Getenv("NETLAB_TEST_IMAGE")
	if img == "" {
		img = "alpine:3.20"
	}
	if exec.Command("docker", "image", "inspect", img).Run() != nil {
		t.Skipf("test imajı %s yerelde yok: 'docker pull %s' ile çekin veya NETLAB_TEST_IMAGE ile başka bir yerel imaj verin", img, img)
	}
	const lab = "rtdocker1"
	t.Cleanup(func() {
		hs, _ := r.List(context.Background(), lab)
		for _, h := range hs {
			_ = r.Remove(context.Background(), h)
		}
	})
	h, err := r.Create(ctx, rt.NodeSpec{LabID: lab, NodeID: "pc1", Kind: model.KindPC, Image: img})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Start(ctx, h); err != nil {
		t.Fatal(err)
	}
	p, err := r.NetnsPath(ctx, h)
	if err != nil || !strings.HasPrefix(p, "/proc/") {
		t.Fatalf("NetnsPath %q %v", p, err)
	}
	out, _, code, err := r.Exec(ctx, h, []string{"echo", "merhaba"})
	if err != nil || code != 0 || strings.TrimSpace(string(out)) != "merhaba" {
		t.Fatalf("Exec: %q %d %v", out, code, err)
	}
	o, e, code, err := r.Exec(ctx, h, []string{"sh", "-c", "echo out; echo err >&2; exit 7"})
	if err != nil || code != 7 || string(o) != "out\n" || string(e) != "err\n" {
		t.Fatalf("stderr/exit ayrımı: %q %q %d %v", o, e, code, err)
	}
	t.Run("exec-timeout-oldurur", func(t *testing.T) {
		execTimeoutKills(t, r, h, "3012", "3013")
	})
	t.Run("pty-close-oldurur", func(t *testing.T) {
		ptyCloseKills(t, r, h, "3021")
	})
	t.Run("pty-close-kabuk-olur", func(t *testing.T) {
		killLeftovers(t, "3031")
		p, err := r.AttachPTY(ctx, h, []string{"sleep", "3031"})
		if err != nil {
			t.Fatal(err)
		}
		if err := p.Resize(100, 30); err != nil {
			t.Errorf("Resize: %v", err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for len(procsWith("3031")) == 0 && time.Now().Before(deadline) {
			time.Sleep(50 * time.Millisecond)
		}
		if len(procsWith("3031")) == 0 {
			t.Fatal("PTY süreci başlamadı")
		}
		_ = p.Close()
		waitGone(t, 3*time.Second, "3031")
		top, _ := exec.Command("docker", "top", h.ID).CombinedOutput()
		if strings.Contains(string(top), "3031") {
			t.Fatalf("docker top'ta süreç kaldı:\n%s", top)
		}
	})
	if hs, _ := r.List(ctx, lab); len(hs) != 1 {
		t.Fatalf("List: %+v", hs)
	}
	if err := r.Stop(ctx, h); err != nil {
		t.Fatal(err)
	}
	if err := r.Remove(ctx, h); err != nil {
		t.Fatal(err)
	}
	if err := r.Remove(ctx, h); err != nil {
		t.Fatalf("Remove idempotent: %v", err)
	}
}
