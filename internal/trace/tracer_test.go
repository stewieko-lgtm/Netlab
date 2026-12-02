package trace

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"testing"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/lab"
	"github.com/stewieko-lgtm/netlab/internal/lab/fakeplumb"
	"github.com/stewieko-lgtm/netlab/internal/model"
	"github.com/stewieko-lgtm/netlab/internal/runtime/fake"
	"github.com/vishvananda/netlink"
)

func loState(id string) lab.LabState {
	return lab.LabState{ID: id, Status: lab.StatusRunning, Links: map[string]lab.LinkState{
		"l1": {
			Endpoints: [2]lab.LinkEndpoint{
				{NodeID: "a", Interface: "lo", NetnsPath: lab.HostNetns, Ifname: "lo"},
				{NodeID: "b", Interface: "x", NetnsPath: lab.HostNetns, Ifname: "x"},
			},
			Capture: lab.Capture{Netns: lab.HostNetns, Ifname: "lo"},
		},
	}}
}

func needRoot(t *testing.T) {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("root gerekli")
	}
}

func TestLocalEndpoint(t *testing.T) {
	ls := lab.LinkState{
		Endpoints: [2]lab.LinkEndpoint{
			{NodeID: "a", NetnsPath: "/ns/a", Ifname: "eth0"},
			{NodeID: "b", NetnsPath: "/ns/b", Ifname: "eth0"},
		},
		Capture: lab.Capture{Netns: "/ns/b", Ifname: "eth0"},
	}
	l, r, err := localEndpoint(ls)
	if err != nil || l != "b" || r != "a" {
		t.Errorf("local=%s remote=%s err=%v", l, r, err)
	}
	ls.Capture.Ifname = "eth9"
	if _, _, err := localEndpoint(ls); err == nil {
		t.Error("eşleşmeyen yakalama noktası hata vermeliydi")
	}
}

func TestStartErrors(t *testing.T) {
	tr := New()
	defer tr.Close()
	st := loState("lab-e")
	ls := st.Links["l1"]
	ls.Capture.Ifname = "yok"
	st.Links["l1"] = ls
	if err := tr.Start(context.Background(), st); err == nil {
		t.Error("eşleşmeyen yakalama noktasında hata bekleniyordu")
	}
	if tr.Running("lab-e") {
		t.Error("hatalı Start sonrası Running olmamalı")
	}
	tr.Close()
	if err := tr.Start(context.Background(), loState("lab-e")); err != ErrClosed {
		t.Errorf("Close sonrası Start = %v", err)
	}
}

// settle goroutine sayısının hedefe inmesini bekler.
func settle(t *testing.T, max int) int {
	t.Helper()
	var n int
	for i := 0; i < 100; i++ {
		n = runtime.NumGoroutine()
		if n <= max {
			return n
		}
		time.Sleep(20 * time.Millisecond)
	}
	return n
}

func TestCaptureOnLoopbackAndNoLeak(t *testing.T) {
	needRoot(t)
	if _, err := exec.LookPath("ping"); err != nil {
		t.Skip("ping yok")
	}
	before := runtime.NumGoroutine()
	for round := 0; round < 3; round++ {
		tr := New()
		ch, cancel := tr.Subscribe()
		if err := tr.Start(context.Background(), loState("lab-lo")); err != nil {
			if round == 0 {
				t.Skipf("AF_PACKET açılamadı: %v", err)
			}
			t.Fatal(err)
		}
		if !tr.Running("lab-lo") {
			t.Fatal("Running false")
		}
		if out, err := exec.Command("ping", "-c", "1", "-W", "2", "127.0.0.1").CombinedOutput(); err != nil {
			t.Fatalf("ping: %v %s", err, out)
		}
		seen := map[string]int{}
		deadline := time.After(3 * time.Second)
		for seen[TypeEchoRequest] == 0 || seen[TypeEchoReply] == 0 {
			select {
			case ev := <-ch:
				seen[ev.Type]++
				if ev.LabID != "lab-lo" || ev.LinkID != "l1" || (ev.From != "a" && ev.From != "b") {
					t.Errorf("olay: %+v", ev)
				}
			case <-deadline:
				t.Fatalf("olaylar gelmedi: %v", seen)
			}
		}
		cancel()
		tr.Stop("lab-lo")
		if tr.Running("lab-lo") {
			t.Error("Stop sonrası Running")
		}
		tr.Stop("lab-lo") // idempotent
		tr.Close()
	}
	if n := settle(t, before); n > before {
		t.Errorf("goroutine sızıntısı: önce=%d sonra=%d", before, n)
	}
}

func TestContextCancelStopsListeners(t *testing.T) {
	needRoot(t)
	before := runtime.NumGoroutine()
	tr := New()
	ctx, cancel := context.WithCancel(context.Background())
	if err := tr.Start(ctx, loState("lab-c")); err != nil {
		t.Skipf("AF_PACKET açılamadı: %v", err)
	}
	cancel()
	if n := settle(t, before); n > before {
		t.Errorf("ctx iptalinden sonra goroutine sızıntısı: önce=%d sonra=%d", before, n)
	}
	if tr.Running("lab-c") {
		t.Error("ctx iptalinden sonra Running")
	}
	tr.Close()
}

// Attach: lab running olunca Start denenir (fake netns yolları açılamaz, bu
// yüzden hata kaydı wiring'i kanıtlar), stopped olunca Stop çağrılır.
func TestAttachWiring(t *testing.T) {
	m := lab.New(fake.New(), fakeplumb.New(), "eth0")
	tr := New()
	defer tr.Close()
	stop := Attach(m, tr)
	defer stop()
	topo := &model.Topology{ID: "lab-att", Name: "att",
		Nodes: []model.Node{
			{ID: "pc1", Name: "pc1", Kind: model.KindPC, Interfaces: []model.Interface{{Name: "eth0"}}},
			{ID: "pc2", Name: "pc2", Kind: model.KindPC, Interfaces: []model.Interface{{Name: "eth0"}}},
		},
		Links: []model.Link{{ID: "l1", A: model.Endpoint{NodeID: "pc1", Interface: "eth0"}, B: model.Endpoint{NodeID: "pc2", Interface: "eth0"}}},
	}
	if err := m.Deploy(context.Background(), topo); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "Start denemesi", func() bool { return tr.LastError("lab-att") != nil })
	if err := m.Destroy(context.Background(), "lab-att"); err != nil {
		t.Fatal(err)
	}
	stop()
	stop() // idempotent
}

func waitFor(t *testing.T, what string, f func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if f() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("zaman aşımı: %s", what)
}

func TestLinkFailureReported(t *testing.T) {
	needRoot(t)
	const name = "nltrdum0"
	la := netlink.NewLinkAttrs()
	la.Name = name
	if err := netlink.LinkAdd(&netlink.Veth{LinkAttrs: la, PeerName: "nltrdum1"}); err != nil {
		t.Skipf("veth çifti oluşturulamadı: %v", err)
	}
	defer func() {
		if l, err := netlink.LinkByName(name); err == nil {
			netlink.LinkDel(l)
		}
	}()
	st := lab.LabState{ID: "lab-fail", Status: lab.StatusRunning, Links: map[string]lab.LinkState{
		"l1": {
			Endpoints: [2]lab.LinkEndpoint{
				{NodeID: "a", Interface: name, NetnsPath: lab.HostNetns, Ifname: name},
				{NodeID: "b", Interface: "x", NetnsPath: lab.HostNetns, Ifname: "x"},
			},
			Capture: lab.Capture{Netns: lab.HostNetns, Ifname: name},
		},
	}}
	tr := New()
	defer tr.Close()
	sch, scancel := tr.SubscribeStatus()
	defer scancel()
	if err := tr.Start(context.Background(), st); err != nil {
		t.Skipf("AF_PACKET açılamadı: %v", err)
	}
	if !tr.Running("lab-fail") || tr.LastError("lab-fail") != nil {
		t.Fatal("başlangıçta Running ve hatasız olmalı")
	}
	l, _ := netlink.LinkByName(name)
	if err := netlink.LinkDel(l); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-sch:
		if ev.LabID != "lab-fail" || ev.LinkID != "l1" || ev.Error == "" {
			t.Errorf("durum olayı: %+v", ev)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("link hatası bildirilmedi")
	}
	if tr.Running("lab-fail") {
		t.Error("link hatasından sonra Running true")
	}
	if tr.LastError("lab-fail") == nil || tr.LinkErrors("lab-fail")["l1"] == nil {
		t.Error("LastError/LinkErrors hatayı yansıtmalı")
	}
	tr.Stop("lab-fail")
}
