//go:build integration

package integration

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/day0"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

// hmpInfoBlock monitör soketinden "info block" çıktısını okur.
func hmpInfoBlock(t *testing.T, sock string) string {
	t.Helper()
	var c net.Conn
	var err error
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if c, err = net.DialTimeout("unix", sock, 2*time.Second); err == nil {
			break
		}
	}
	if err != nil {
		if b, e := os.ReadFile(filepath.Join(filepath.Dir(sock), "qemu.log")); e == nil {
			t.Logf("qemu.log:\n%s", b)
		}
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	buf := make([]byte, 4096)
	_, _ = c.Read(buf) // karşılama
	if _, err := c.Write([]byte("info block\n")); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for !strings.Contains(out.String(), "day0") || !strings.HasSuffix(strings.TrimSpace(out.String()), "(qemu)") {
		n, err := c.Read(buf)
		out.Write(buf[:n])
		if err != nil {
			break
		}
	}
	return out.String()
}

// TestQemurtDay0Media nocloud ISO'sunu cdrom olarak takılı VM'in açıldığını ve
// monitörde day0 sürücüsünün salt okunur göründüğünü doğrular.
func TestQemurtDay0Media(t *testing.T) {
	r := qemurtNew(t)
	img := qemurtImage(t)
	tools := day0.LookupMediaTools()
	if tools.ISO == "" {
		t.Skip("ISO aracı yok")
	}
	ctx := context.Background()
	const lab = "qrtday0"
	spec := qemurtSpec(lab, "vm1", img)
	h, err := r.Create(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Remove(ctx, h) })
	dir := filepath.Join(r.NodeDir(lab, "vm1"), "day0")
	p, format, iface, err := day0.BuildMedia(ctx, day0.MediaNoCloud, "#cloud-config\nhostname: vm1\n", "vm1", dir, tools)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.SetConfigMedia(ctx, h, &rt.ConfigMedia{Path: p, Format: format, Iface: iface}); err != nil {
		t.Fatal(err)
	}
	if err := r.Start(ctx, h); err != nil {
		t.Fatal(err)
	}
	out := hmpInfoBlock(t, filepath.Join(r.NodeDir(lab, "vm1"), "mon.sock"))
	if !strings.Contains(out, "day0") || !strings.Contains(out, "day0-nocloud.iso") || !strings.Contains(out, "read-only") {
		t.Errorf("info block:\n%s", out)
	}
	wctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if err := r.WaitReady(wctx, h); err != nil {
		t.Fatalf("login: görülmedi: %v", err)
	}
	if err := r.Remove(ctx, h); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("Remove day0 dizinini silmeli: %v", err)
	}
}
