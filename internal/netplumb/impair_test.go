package netplumb

import (
	"testing"

	"github.com/vishvananda/netlink"

	"github.com/stewieko-lgtm/netlab/internal/model"
)

func TestNetemAttrs(t *testing.T) {
	a := netemAttrs(model.Impairment{DelayMs: 50, JitterMs: 5, LossPct: 1.5, RateMbit: 8})
	if a.Latency != 50000 || a.Jitter != 5000 || a.Loss != 1.5 || a.Rate64 != 1_000_000 {
		t.Errorf("attrs = %+v", a)
	}
	// gecikme yoksa jitter yok sayılır
	if a := netemAttrs(model.Impairment{JitterMs: 5}); a.Jitter != 0 {
		t.Errorf("jitter gecikmesiz = %d", a.Jitter)
	}
	if a := netemAttrs(model.Impairment{RateMbit: 0.000001}); a.Rate64 != 1 {
		t.Errorf("küçük hız = %d", a.Rate64)
	}
}

func TestImpairIsZero(t *testing.T) {
	if !impairIsZero(model.Impairment{}) {
		t.Error("sıfır impair sıfır sayılmadı")
	}
	if impairIsZero(model.Impairment{LossPct: 0.1}) {
		t.Error("kayıp>0 sıfır sayıldı")
	}
}

func TestShouldDeleteRoot(t *testing.T) {
	root := func(h uint32, typ string) netlink.Qdisc {
		a := netlink.QdiscAttrs{Parent: netlink.HANDLE_ROOT, Handle: h}
		if typ == "netem" {
			return netlink.NewNetem(a, netlink.NetemQdiscAttrs{})
		}
		return &netlink.GenericQdisc{QdiscAttrs: a, QdiscType: typ}
	}
	ingress := &netlink.Ingress{QdiscAttrs: netlink.QdiscAttrs{Parent: netlink.HANDLE_INGRESS, Handle: netlink.MakeHandle(0xffff, 0)}}
	cases := []struct {
		name string
		qs   []netlink.Qdisc
		want bool
	}{
		{"boş", nil, false},
		{"bizim netem", []netlink.Qdisc{root(impairHandle, "netem")}, true},
		{"ingress ile birlikte", []netlink.Qdisc{ingress, root(impairHandle, "netem")}, true},
		{"başka tür root", []netlink.Qdisc{root(impairHandle, "tbf")}, false},
		{"başka tutamaçlı netem", []netlink.Qdisc{root(netlink.MakeHandle(2, 0), "netem")}, false},
		{"yalnız ingress", []netlink.Qdisc{ingress}, false},
	}
	for _, c := range cases {
		if got := shouldDeleteRoot(c.qs); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
