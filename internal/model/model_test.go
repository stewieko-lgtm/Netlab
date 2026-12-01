package model

import (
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
