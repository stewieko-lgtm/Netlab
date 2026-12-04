package model

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func node(id string, kind NodeKind) Node {
	return Node{ID: id, Name: id, Kind: kind, Interfaces: DefaultInterfaces(kind)}
}

func link(id, a, ai, b, bi string) Link {
	return Link{ID: id, A: Endpoint{a, ai}, B: Endpoint{b, bi}}
}

func valid() *Topology {
	pc1 := node("pc1", KindPC)
	pc1.Interfaces[0].IPv4 = "10.0.0.2/24"
	pc2 := node("pc2", KindPC)
	pc2.Interfaces[0].IPv4 = "dhcp"
	return &Topology{
		ID:   "lab1",
		Name: "Deneme",
		Nodes: []Node{
			pc1, pc2,
			node("r1", KindRouter),
			node("sw1", KindSwitch),
			node("inet", KindInternet),
		},
		Links: []Link{
			link("l1", "pc1", "eth0", "sw1", "p1"),
			link("l2", "pc2", "eth0", "sw1", "p2"),
			link("l3", "sw1", "p3", "r1", "eth0"),
			link("l4", "r1", "eth1", "inet", "nat0"),
		},
	}
}

func TestDefaultInterfaces(t *testing.T) {
	cases := []struct {
		kind        NodeKind
		n           int
		first, last string
	}{
		{KindPC, 4, "eth0", "eth3"},
		{KindRouter, 8, "eth0", "eth7"},
		{KindSwitch, 16, "p1", "p16"},
		{KindInternet, 1, "nat0", "nat0"},
	}
	for _, c := range cases {
		ifs := DefaultInterfaces(c.kind)
		if len(ifs) != c.n || ifs[0].Name != c.first || ifs[len(ifs)-1].Name != c.last {
			t.Errorf("%s: beklenmeyen arayüzler %v", c.kind, ifs)
		}
	}
}

func TestValidateOK(t *testing.T) {
	if err := valid().Validate(); err != nil {
		t.Fatalf("geçerli topoloji reddedildi: %v", err)
	}
}

func TestValidateErrors(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Topology)
		want   string
	}{
		{"topoloji kimliği", func(x *Topology) { x.ID = "Lab_1" }, "topoloji kimliği"},
		{"düğüm kimliği büyük harf", func(x *Topology) { x.Nodes[0].ID = "PC1" }, "düğüm kimliği"},
		{"düğüm kimliği çok uzun", func(x *Topology) { x.Nodes[0].ID = "abcdefghijklmnop" }, "düğüm kimliği"},
		{"düğüm adı geçersiz", func(x *Topology) { x.Nodes[0].Name = "-pc" }, "ad"},
		{"kimlik tekrarı", func(x *Topology) { x.Nodes[1].ID = "pc1" }, "birden fazla düğümde"},
		{"ad tekrarı", func(x *Topology) { x.Nodes[1].Name = "pc1" }, "zaten"},
		{"bilinmeyen tür", func(x *Topology) { x.Nodes[0].Kind = "foo" }, "bilinmeyen tür"},
		{"link kimliği", func(x *Topology) { x.Links[0].ID = "L 1" }, "link kimliği"},
		{"olmayan düğüm", func(x *Topology) { x.Links[0].A.NodeID = "yok" }, "bulunamadı"},
		{"olmayan arayüz", func(x *Topology) { x.Links[0].A.Interface = "eth9" }, "arayüzü yok"},
		{"arayüz iki linkte", func(x *Topology) { x.Links[1].A.Interface = "eth0"; x.Links[1].A.NodeID = "pc1" }, "zaten"},
		{"kendi kendine", func(x *Topology) { x.Links[0].B = x.Links[0].A }, "kendisine bağlanamaz"},
		{"internet iki link", func(x *Topology) {
			x.Nodes[4].Interfaces = append(x.Nodes[4].Interfaces, Interface{Name: "nat1"})
			x.Links = append(x.Links, link("l5", "r1", "eth2", "inet", "nat1"))
		}, "en fazla 1 linke"},
		{"geçersiz ipv4", func(x *Topology) { x.Nodes[0].Interfaces[0].IPv4 = "10.0.0.2" }, "IPv4"},
		{"ipv6 reddi", func(x *Topology) { x.Nodes[0].Interfaces[0].IPv4 = "fe80::1/64" }, "IPv4"},
		{"switch ipv4", func(x *Topology) { x.Nodes[3].Interfaces[0].IPv4 = "10.0.0.1/24" }, "IPv4 tanımlanamaz"},
		{"internet ipv4", func(x *Topology) { x.Nodes[4].Interfaces[0].IPv4 = "dhcp" }, "IPv4 tanımlanamaz"},
		{"kötü cidr", func(x *Topology) { x.Nodes[0].Interfaces[0].IPv4 = "10.0.0.2/40" }, "IPv4"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			x := valid()
			c.mutate(x)
			err := x.Validate()
			if err == nil {
				t.Fatal("hata bekleniyordu")
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Fatalf("hata %q içermeli, alınan: %v", c.want, err)
			}
		})
	}
}

func vmNode(id, tmpl string, ifs ...string) Node {
	n := Node{ID: id, Name: id, Kind: KindVM, Template: tmpl, Interfaces: []Interface{}}
	for _, i := range ifs {
		n.Interfaces = append(n.Interfaces, Interface{Name: i})
	}
	return n
}

func TestValidateVM(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Topology)
		want   string // boş = geçerli olmalı
	}{
		{"geçerli vm", func(x *Topology) { x.Nodes = append(x.Nodes, vmNode("vm1", "vjunos-switch", "ge-0-0-0", "mgmt0")) }, ""},
		{"arayüzsüz vm", func(x *Topology) { x.Nodes = append(x.Nodes, vmNode("vm1", "vjunos-switch")) }, ""},
		{"imajlı vm", func(x *Topology) {
			v := vmNode("vm1", "vjunos-switch", "ge-0-0-0")
			v.Image = "img-123"
			x.Nodes = append(x.Nodes, v)
		}, ""},
		{"şablon eksik", func(x *Topology) { x.Nodes = append(x.Nodes, vmNode("vm1", "", "ge-0-0-0")) }, "şablon boş"},
		{"kötü şablon", func(x *Topology) { x.Nodes = append(x.Nodes, vmNode("vm1", "Bad_Tmpl", "ge-0-0-0")) }, "şablon kimliği"},
		{"çok uzun şablon", func(x *Topology) {
			x.Nodes = append(x.Nodes, vmNode("vm1", strings.Repeat("a", 33), "ge-0-0-0"))
		}, "şablon kimliği"},
		{"vm ipv4 reddi", func(x *Topology) {
			v := vmNode("vm1", "vjunos-switch", "ge-0-0-0")
			v.Interfaces[0].IPv4 = "10.0.0.5/24"
			x.Nodes = append(x.Nodes, v)
		}, "IPv4 tanımlanamaz"},
		{"vm kötü arayüz adı", func(x *Topology) { x.Nodes = append(x.Nodes, vmNode("vm1", "vjunos-switch", "Ge_0")) }, "arayüz adı"},
		{"vm-switch linki", func(x *Topology) {
			x.Nodes = append(x.Nodes, vmNode("vm1", "vjunos-switch", "ge-0-0-0"))
			x.Links = append(x.Links, link("l5", "vm1", "ge-0-0-0", "sw1", "p4"))
		}, ""},
		{"vm-pc linki", func(x *Topology) {
			x.Nodes = append(x.Nodes, vmNode("vm1", "vjunos-switch", "ge-0-0-0"))
			x.Links = append(x.Links, link("l5", "vm1", "ge-0-0-0", "pc1", "eth1"))
		}, ""},
		{"vm-vm linki", func(x *Topology) {
			x.Nodes = append(x.Nodes, vmNode("vm1", "vjunos-switch", "ge-0-0-0"), vmNode("vm2", "vjunos-switch", "ge-0-0-0"))
			x.Links = append(x.Links, link("l5", "vm1", "ge-0-0-0", "vm2", "ge-0-0-0"))
		}, ""},
		{"vm-router linki", func(x *Topology) {
			x.Nodes = append(x.Nodes, vmNode("vm1", "vjunos-switch", "ge-0-0-0"))
			x.Links = append(x.Links, link("l5", "vm1", "ge-0-0-0", "r1", "eth2"))
		}, ""},
		{"vm-internet linki", func(x *Topology) {
			x.Nodes = append(x.Nodes, vmNode("vm1", "vjunos-switch", "ge-0-0-0"))
			x.Nodes[4].Interfaces = append(x.Nodes[4].Interfaces, Interface{Name: "nat1"})
			x.Links = append(x.Links, link("l5", "vm1", "ge-0-0-0", "inet", "nat1"))
		}, "en fazla 1 linke"},
		{"vm arayüzü iki linkte", func(x *Topology) {
			x.Nodes = append(x.Nodes, vmNode("vm1", "vjunos-switch", "ge-0-0-0"))
			x.Links = append(x.Links,
				link("l5", "vm1", "ge-0-0-0", "sw1", "p4"),
				link("l6", "vm1", "ge-0-0-0", "sw1", "p5"))
		}, "zaten"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			x := valid()
			c.mutate(x)
			err := x.Validate()
			if c.want == "" {
				if err != nil {
					t.Fatalf("geçerli bekleniyordu: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("hata %q içermeli, alınan: %v", c.want, err)
			}
		})
	}
}

func TestDefaultInterfacesVM(t *testing.T) {
	if ifs := DefaultInterfaces(KindVM); ifs != nil {
		t.Fatalf("vm için nil bekleniyordu: %v", ifs)
	}
}

func TestValidateAccumulates(t *testing.T) {
	x := valid()
	x.ID = "BAD"
	x.Links[0].A.NodeID = "yok"
	x.Nodes[0].Interfaces[0].IPv4 = "x"
	err := x.Validate()
	if err == nil {
		t.Fatal("hata bekleniyordu")
	}
	for _, w := range []string{"topoloji kimliği", "bulunamadı", "IPv4"} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("birikmiş hatalarda %q yok: %v", w, err)
		}
	}
}

func TestValidateSameNodeDifferentInterfaces(t *testing.T) {
	x := valid()
	x.Links = append(x.Links, link("l5", "r1", "eth2", "r1", "eth3"))
	if err := x.Validate(); err != nil {
		t.Fatalf("aynı düğümün iki farklı arayüzü arası link serbest olmalı: %v", err)
	}
}

func TestNormalize(t *testing.T) {
	x := &Topology{Nodes: []Node{{ID: "a"}}}
	x.Normalize()
	if x.Links == nil || x.Nodes[0].Interfaces == nil {
		t.Fatal("nil dilimler normalize edilmedi")
	}
	y := &Topology{}
	y.Normalize()
	if y.Nodes == nil || y.Links == nil {
		t.Fatal("Nodes/Links normalize edilmedi")
	}
}

func TestValidateDay0(t *testing.T) {
	tp := valid()
	tp.Nodes[0].Day0 = strings.Repeat("x", MaxDay0Bytes)
	if err := tp.Validate(); err != nil {
		t.Fatalf("sınırdaki day0 kabul edilmeli: %v", err)
	}
	tp.Nodes[0].Day0 += "x"
	if err := tp.Validate(); err == nil || !strings.Contains(err.Error(), "day0") {
		t.Fatalf("büyük day0 reddedilmeli: %v", err)
	}
}

func TestValidateImpair(t *testing.T) {
	ok := []Impairment{{}, {DelayMs: 60000, JitterMs: 10000, LossPct: 100, RateMbit: 100000}, {DelayMs: 5, JitterMs: 50}}
	for _, imp := range ok {
		tp := valid()
		i := imp
		tp.Links[0].Impair = &i
		if err := tp.Validate(); err != nil {
			t.Errorf("%+v kabul edilmeli: %v", imp, err)
		}
	}
	bad := []Impairment{{DelayMs: -1}, {DelayMs: 60001}, {JitterMs: 10001}, {JitterMs: -1},
		{LossPct: -0.1}, {LossPct: 100.1}, {RateMbit: -1}, {RateMbit: 100001}, {LossPct: math.NaN()}}
	for _, imp := range bad {
		tp := valid()
		i := imp
		tp.Links[0].Impair = &i
		if err := tp.Validate(); err == nil || !strings.Contains(err.Error(), "impair") {
			t.Errorf("%+v reddedilmeli: %v", imp, err)
		}
	}
}

func fp(f float64) *float64 { return &f }

func TestAnnotationOpacityNilAndJSON(t *testing.T) {
	var a Annotation
	if err := json.Unmarshal([]byte(`{"id":"n1","kind":"rect"}`), &a); err != nil {
		t.Fatal(err)
	}
	if a.Opacity != nil || a.EffectiveOpacity() != 1 {
		t.Errorf("alan yokken nil/1 beklenir: %v", a.Opacity)
	}
	b, _ := json.Marshal(a)
	if strings.Contains(string(b), "opacity") {
		t.Errorf("nil opaklık JSON'a yazılmamalı: %s", b)
	}
	a.Opacity = fp(0)
	if a.EffectiveOpacity() != 0 {
		t.Errorf("açık 0 korunmalı")
	}
}

func TestValidateAnnotations(t *testing.T) {
	good := Annotation{ID: "n1", Kind: "text", Text: "merhaba", Color: "#a1B2c3", Opacity: fp(0.5), FontSize: 12}
	tp := valid()
	tp.Annotations = []Annotation{good, {ID: "n2", Kind: "rect", Opacity: fp(1)}, {ID: "n3", Kind: "ellipse"}}
	if err := tp.Validate(); err != nil {
		t.Fatalf("geçerli notlar: %v", err)
	}
	mut := map[string]func(a *Annotation){
		"kimlik":  func(a *Annotation) { a.ID = "Bad ID" },
		"tür":     func(a *Annotation) { a.Kind = "line" },
		"metin":   func(a *Annotation) { a.Text = strings.Repeat("x", 2001) },
		"renk":    func(a *Annotation) { a.Color = "red" },
		"renk2":   func(a *Annotation) { a.Color = "#fff" },
		"opaklık": func(a *Annotation) { a.Opacity = fp(1.1) },
		"opak2":   func(a *Annotation) { a.Opacity = fp(-0.1) },
		"yazı":    func(a *Annotation) { a.FontSize = 7 },
		"yazı2":   func(a *Annotation) { a.FontSize = 97 },
	}
	for name, f := range mut {
		a := good
		f(&a)
		tp := valid()
		tp.Annotations = []Annotation{a}
		if err := tp.Validate(); err == nil {
			t.Errorf("%s: reddedilmeli", name)
		}
	}
	tp = valid()
	tp.Annotations = []Annotation{good, good}
	if err := tp.Validate(); err == nil || !strings.Contains(err.Error(), "birden fazla") {
		t.Fatalf("yinelenen kimlik reddedilmeli: %v", err)
	}
}
