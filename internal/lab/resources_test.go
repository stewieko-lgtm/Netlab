package lab

import (
	"context"
	"strings"
	"testing"

	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

func TestMinRAMWarning(t *testing.T) {
	resolve := func(ram, min int) func(string, model.Node) (rt.VMSpec, error) {
		return func(lab string, n model.Node) (rt.VMSpec, error) {
			s, err := testResolve(ram)(lab, n)
			s.MinRAMMB = min
			return s, err
		}
	}
	count := func(m *Manager, id string) (n int, msg string) {
		st, _ := m.State(id)
		for _, w := range st.Warnings {
			if strings.Contains(w, "önerilen en az") {
				n++
				msg = w
			}
		}
		return
	}
	// RAM < MinRAMMB: uyarı, deploy başarılı.
	m, _, _ := newVMMgr(&VMSupport{Resolve: resolve(512, 4096)})
	if err := m.Deploy(context.Background(), mixedTopo("lr1")); err != nil {
		t.Fatalf("deploy reddedilmemeli: %v", err)
	}
	n, msg := count(m, "lr1")
	if n != 2 || !strings.Contains(msg, "RAM 512 MB, tpl şablonu için önerilen en az 4096 MB; cihaz açılmayabilir") {
		t.Errorf("uyarılar (%d): %q", n, msg)
	}
	// Yeterli RAM ve MinRAMMB=0: uyarı yok.
	for i, c := range [][2]int{{4096, 4096}, {512, 0}} {
		m, _, _ := newVMMgr(&VMSupport{Resolve: resolve(c[0], c[1])})
		id := "lr2"
		if err := m.Deploy(context.Background(), mixedTopo(id)); err != nil {
			t.Fatal(err)
		}
		if n, _ := count(m, id); n != 0 {
			t.Errorf("durum %d: uyarı beklenmiyordu", i)
		}
	}
}
