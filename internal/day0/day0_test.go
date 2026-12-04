package day0

import (
	"strings"
	"testing"
)

func TestRender(t *testing.T) {
	d := RenderData{Hostname: "r1", NodeID: "n1", LabID: "lab", MgmtIP: "10.250.0.2",
		Interfaces: []RenderIface{{Name: "eth0", IPv4: "10.0.0.1/24", Peer: "pc1:eth0", Label: "pc1"}}}
	out, err := Render("hostname {{.Hostname | upper}}\n{{range .Interfaces}}{{.Name}} {{.IPv4}} {{.Peer}}\n{{end}}{{.MgmtIP}} {{.LabID}}", d)
	if err != nil {
		t.Fatal(err)
	}
	want := "hostname R1\neth0 10.0.0.1/24 pc1:eth0\n10.250.0.2 lab"
	if out != want {
		t.Errorf("got %q want %q", out, want)
	}
}

func TestRenderErrors(t *testing.T) {
	for _, tc := range []string{"{{.Hostname", "{{.Yok}}", "{{call .Hostname}}", "{{exec \"ls\"}}", "{{template \"x\"}}"} {
		out, err := Render(tc, RenderData{})
		if err == nil || out != "" {
			t.Errorf("%q: hata bekleniyordu (out=%q err=%v)", tc, out, err)
		}
	}
	// Çıktı sınırı.
	if _, err := Render(`{{range $i := .Interfaces}}x{{end}}`+strings.Repeat("y", MaxRenderBytes+1), RenderData{}); err == nil {
		t.Error("büyük çıktı reddedilmeli")
	}
}

func TestSkeleton(t *testing.T) {
	m, txt, ok := Skeleton("router", "")
	if !ok || m != "frr" || !strings.Contains(txt, "!router ospf") {
		t.Errorf("router: %q %v", m, ok)
	}
	if _, err := Render(txt, RenderData{Hostname: "r", Interfaces: []RenderIface{{Name: "eth0", IPv4: "dhcp"}, {Name: "eth1", IPv4: "1.1.1.1/24", Peer: "a:b"}}}); err != nil {
		t.Errorf("router iskeleti işlenemedi: %v", err)
	}
	m, txt, ok = Skeleton("pc", "")
	if !ok || m != "shell" {
		t.Errorf("pc: %q %v", m, ok)
	}
	if _, err := Render(txt, RenderData{}); err != nil {
		t.Errorf("pc iskeleti işlenemedi: %v", err)
	}
	if _, _, ok := Skeleton("vm", "tpl-x"); ok {
		t.Error("kayıtsız vm şablonu ok=false olmalı")
	}
	RegisterSkeleton("tpl-x", "cli", "abc")
	if m, txt, ok := Skeleton("vm", "tpl-x"); !ok || m != "cli" || txt != "abc" {
		t.Errorf("kayıtlı: %q %q %v", m, txt, ok)
	}
	if _, _, ok := Skeleton("switch", ""); ok {
		t.Error("switch için iskelet olmamalı")
	}
}
