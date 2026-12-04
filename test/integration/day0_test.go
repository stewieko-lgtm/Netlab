//go:build integration && docker

package integration

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestDay0Docker router düğümünde day0 (frr) ile hostname değiştirir, pc
// düğümünde day0 (shell) ile dosya oluşturur.
func TestDay0Docker(t *testing.T) {
	m, r, img := newDockerLabManager(t)
	frrImg := os.Getenv("NETLAB_ROUTER_IMAGE")
	if frrImg == "" {
		frrImg = "netlab/frr-router:latest"
	}
	if exec.Command("docker", "image", "inspect", frrImg).Run() != nil {
		t.Skipf("router imajı %s yerelde yok", frrImg)
	}
	topo := withImage(pcRouterPCTopo("labd0-a"), img)
	for i := range topo.Nodes {
		switch topo.Nodes[i].ID {
		case "r1":
			topo.Nodes[i].Image = frrImg
			topo.Nodes[i].Day0 = "hostname day0-{{.NodeID}}\n"
		case "pc1":
			topo.Nodes[i].Day0 = "echo {{.Hostname}} > /tmp/day0.txt\n"
		}
	}
	deployCleanup(t, m, topo)
	ctx := context.Background()
	out, errb, code, err := r.Exec(ctx, labHandle(t, m, topo.ID, "r1"), []string{"vtysh", "-c", "show running-config"})
	if err != nil || code != 0 || !strings.Contains(string(out), "hostname day0-r1") {
		t.Fatalf("running-config (code=%d err=%v): %s%s", code, err, out, errb)
	}
	out, errb, code, err = r.Exec(ctx, labHandle(t, m, topo.ID, "pc1"), []string{"cat", "/tmp/day0.txt"})
	if err != nil || code != 0 || strings.TrimSpace(string(out)) != "pc1" {
		t.Fatalf("pc1 day0.txt (code=%d err=%v): %s%s", code, err, out, errb)
	}
	if st, _ := m.State(topo.ID); len(st.Warnings) != 0 {
		t.Errorf("uyarılar: %v", st.Warnings)
	}
}
