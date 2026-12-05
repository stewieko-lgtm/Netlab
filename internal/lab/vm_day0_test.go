package lab

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stewieko-lgtm/netlab/internal/day0"
	"github.com/stewieko-lgtm/netlab/internal/lab/fakeplumb"
	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
	"github.com/stewieko-lgtm/netlab/internal/runtime/fake"
)

// dirRT fake runtime'a NodeDirProvider ekler.
type dirRT struct {
	*fake.Runtime
	root string
}

func (d dirRT) NodeDir(lab, node string) string { return filepath.Join(d.root, lab, node) }

func TestVMDay0Media(t *testing.T) {
	tools := day0.LookupMediaTools()
	if tools.ISO == "" {
		t.Skip("ISO aracı (genisoimage/xorriso) yok")
	}
	day0.RegisterSkeleton("tpl-d0", string(day0.MediaNoCloud), "#cloud-config\n")
	root := t.TempDir()
	fr := fake.New(fake.WithKinds(model.KindPC, model.KindRouter, model.KindVM))
	m := New(dirRT{fr, root}, fakeplumb.New(), "eth0")
	m.VM = &VMSupport{Resolve: testResolve(256)}

	ok := vmNode("vm1", true, "eth0")
	ok.Template, ok.Day0 = "tpl-d0", "#cloud-config\nhostname: {{.Hostname}}\n"
	unsup := vmNode("vm2", true, "eth0")
	unsup.Day0 = "hostname x"
	bad := vmNode("vm3", true, "eth0")
	bad.Template, bad.Day0 = "tpl-d0", "{{.Yok}}"
	none := vmNode("vm4", true, "eth0")
	none.Template = "tpl-d0"
	topo := &model.Topology{ID: "lab1", Name: "lab1", Nodes: []model.Node{ok, unsup, bad, none}}
	if err := m.Deploy(context.Background(), topo); err != nil {
		t.Fatal(err)
	}
	media := map[string]*rt.ConfigMedia{}
	for _, c := range fr.CallsTo("SetConfigMedia") {
		media[c.Handle.NodeID] = c.Media
	}
	cm := media["vm1"]
	if cm == nil || cm.Format != "iso" || cm.Iface != "cdrom" || cm.Path != filepath.Join(root, "lab1", "vm1", "day0", "day0-nocloud.iso") {
		t.Fatalf("vm1 ConfigMedia: %+v", cm)
	}
	if st, err := os.Stat(cm.Path); err != nil || st.Size() == 0 {
		t.Fatalf("medya dosyası: %v", err)
	}
	for _, id := range []string{"vm2", "vm3", "vm4"} {
		if media[id] != nil {
			t.Errorf("%s medya almamalı: %+v", id, media[id])
		}
	}
	st, _ := m.State("lab1")
	joined := strings.Join(st.Warnings, "\n")
	if !strings.Contains(joined, "vm2: tpl şablonu day0'ı desteklemiyor") || !strings.Contains(joined, "vm3: day0 uygulanmadı") {
		t.Errorf("uyarılar: %q", joined)
	}
	if strings.Contains(joined, "vm4") || strings.Contains(joined, "vm1:") {
		t.Errorf("beklenmeyen uyarı: %q", joined)
	}
}
