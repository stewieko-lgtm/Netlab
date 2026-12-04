package netplumb

import (
	"strings"
	"testing"
)

func TestDnsmasqArgs(t *testing.T) {
	base := InternetOpts{Bridge: "br0", CIDR: "10.255.0.1/24", Uplink: "eth0"}
	args, err := dnsmasqArgs(base, "/d")
	if err != nil {
		t.Fatal(err)
	}
	j := strings.Join(args, " ")
	for _, w := range []string{"--dhcp-range=10.255.0.100,10.255.0.199,255.255.255.0,12h", "--interface=br0", "--pid-file=/d/dnsmasq.pid", "option:router,10.255.0.1"} {
		if !strings.Contains(j, w) {
			t.Errorf("%q yok: %s", w, j)
		}
	}
	if strings.Contains(j, "dhcp-host") {
		t.Errorf("Hosts'suz dhcp-host olmamalı: %s", j)
	}

	o := base
	o.Hosts = []DHCPHost{{"52:54:00:aa:bb:cc", "10.255.0.10", "vm1"}, {"52:54:00:aa:bb:dd", "10.255.0.11", ""}}
	args, err = dnsmasqArgs(o, "/d")
	if err != nil {
		t.Fatal(err)
	}
	j = strings.Join(args, " ")
	for _, w := range []string{"--dhcp-host=52:54:00:aa:bb:cc,10.255.0.10,vm1", "--dhcp-host=52:54:00:aa:bb:dd,10.255.0.11 "} {
		if !strings.Contains(j+" ", w) {
			t.Errorf("%q yok: %s", w, j)
		}
	}

	o.NoDHCPRange = true
	args, _ = dnsmasqArgs(o, "/d")
	if j = strings.Join(args, " "); !strings.Contains(j, "--dhcp-range=10.255.0.0,static,255.255.255.0,12h") || strings.Contains(j, "10.255.0.199") {
		t.Errorf("static aralık yok: %s", j)
	}

	for _, bad := range []DHCPHost{{"zz", "10.255.0.10", ""}, {"52:54:00:aa:bb:cc", "10.1.0.10", ""}, {"52:54:00:aa:bb:cc", "10.255.0.10", "a,b"}} {
		o := base
		o.Hosts = []DHCPHost{bad}
		if _, err := dnsmasqArgs(o, "/d"); err == nil {
			t.Errorf("%+v kabul edilmemeliydi", bad)
		}
	}
}
