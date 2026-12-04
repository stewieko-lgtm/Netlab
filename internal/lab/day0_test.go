package lab

import (
	"context"
	"encoding/base64"
	"strings"
	"sync"
	"testing"

	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

// day0Topo pcRouterPC üzerine day0 metinleri ekler.
func day0Topo(id string) *model.Topology {
	topo := pcRouterPC(id)
	for i := range topo.Nodes {
		switch topo.Nodes[i].ID {
		case "r1":
			topo.Nodes[i].Day0 = "hostname {{.Hostname}}-x\n! {{(index .Interfaces 1).Peer}}\n"
		case "pc1":
			topo.Nodes[i].Day0 = "echo {{.NodeID}} > /tmp/x\n"
		}
	}
	return topo
}

// day0Fake komutları kaydeder.
type day0Fake struct {
	mu   sync.Mutex
	cmds map[string][][]string
	fail string // alt dize içeren komut exit 1 döner
}

func (f *day0Fake) exec(h rt.Handle, cmd []string) ([]byte, []byte, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cmds == nil {
		f.cmds = map[string][][]string{}
	}
	f.cmds[h.NodeID] = append(f.cmds[h.NodeID], cmd)
	joined := strings.Join(cmd, " ")
	if f.fail != "" && strings.Contains(joined, f.fail) {
		return nil, []byte("boom"), 1, nil
	}
	return nil, nil, 0, nil
}

func (f *day0Fake) day0Cmds(node string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.cmds[node] {
		if len(c) == 3 && strings.Contains(c[2], "base64 -d") {
			out = append(out, c[2])
		}
	}
	return out
}

func decodeScriptText(t *testing.T, script string) string {
	t.Helper()
	f := strings.Fields(script)
	for i, w := range f {
		if w == "echo" && i+1 < len(f) {
			b, err := base64.StdEncoding.DecodeString(f[i+1])
			if err != nil {
				t.Fatal(err)
			}
			return string(b)
		}
	}
	t.Fatalf("echo yok: %q", script)
	return ""
}

func TestApplyDay0(t *testing.T) {
	m, r, _ := newMgr("eth0")
	f := &day0Fake{}
	r.SetExecFunc(f.exec)
	topo := day0Topo("lab1")
	if err := m.Deploy(context.Background(), topo); err != nil {
		t.Fatal(err)
	}
	rc := f.day0Cmds("r1")
	if len(rc) != 1 || !strings.Contains(rc[0], `vtysh -f "$f"`) || !strings.Contains(rc[0], "mktemp") || !strings.Contains(rc[0], `rm -f "$f"`) {
		t.Fatalf("r1 komutları: %q", rc)
	}
	if got := decodeScriptText(t, rc[0]); got != "hostname r1-x\n! pc2:eth0\n" {
		t.Errorf("render: %q", got)
	}
	pc := f.day0Cmds("pc1")
	if len(pc) != 1 || !strings.Contains(pc[0], "| /bin/sh") || decodeScriptText(t, pc[0]) != "echo pc1 > /tmp/x\n" {
		t.Errorf("pc1 komutları: %q", pc)
	}
	if n := len(f.day0Cmds("pc2")); n != 0 {
		t.Errorf("day0'sız pc2'ye komut gitti: %d", n)
	}
	if st, _ := m.State("lab1"); len(st.Warnings) != 0 {
		t.Errorf("uyarı: %v", st.Warnings)
	}

	// İşaret yok: aynı metin her başlatmada yeniden uygulanır.
	m.mu.Lock()
	e := m.labs["lab1"]
	m.mu.Unlock()
	m.applyDay0Node(context.Background(), e, topo, "r1")
	if n := len(f.day0Cmds("r1")); n != 2 {
		t.Errorf("aynı metin yeniden uygulanmadı: %d", n)
	}
	// Day0 değişince yeniden uygulanır.
	for i := range topo.Nodes {
		if topo.Nodes[i].ID == "r1" {
			topo.Nodes[i].Day0 = "hostname yeni\n"
		}
	}
	m.applyDay0Node(context.Background(), e, topo, "r1")
	if n := len(f.day0Cmds("r1")); n != 3 {
		t.Errorf("değişen day0 uygulanmadı: %d", n)
	}
}

func TestApplyDay0Warnings(t *testing.T) {
	m, r, _ := newMgr("eth0")
	f := &day0Fake{fail: "vtysh"}
	r.SetExecFunc(f.exec)
	topo := day0Topo("lab1")
	for i := range topo.Nodes {
		if topo.Nodes[i].ID == "pc1" {
			topo.Nodes[i].Day0 = "{{.Yok}}" // şablon hatası
		}
	}
	if err := m.Deploy(context.Background(), topo); err != nil {
		t.Fatalf("day0 hatası deploy'u bozmamalı: %v", err)
	}
	st, _ := m.State("lab1")
	joined := strings.Join(st.Warnings, "\n")
	if !strings.Contains(joined, "r1: day0 (frr) uygulanamadı") || !strings.Contains(joined, "pc1: day0 uygulanmadı") {
		t.Errorf("uyarılar: %v", st.Warnings)
	}
	if n := len(f.day0Cmds("pc1")); n != 0 {
		t.Errorf("hatalı şablonda ham metin uygulandı")
	}
}
