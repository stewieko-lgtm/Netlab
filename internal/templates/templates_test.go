package templates

import (
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/stewieko-lgtm/netlab/internal/day0"
)

func TestCatalogInvariants(t *testing.T) {
	idRe := regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	ifRe := regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,14}$`)
	seen := map[string]bool{}
	for _, tp := range Catalog().All() {
		if !idRe.MatchString(tp.ID) {
			t.Errorf("%s: geçersiz ID", tp.ID)
		}
		if seen[tp.ID] {
			t.Errorf("%s: tekrar eden ID", tp.ID)
		}
		seen[tp.ID] = true
		if len(tp.IfNames) != tp.NICs || len(tp.IfLabels) != tp.NICs {
			t.Errorf("%s: IfNames/IfLabels/NICs uyumsuz", tp.ID)
		}
		names := map[string]bool{}
		for _, n := range tp.IfNames {
			if !ifRe.MatchString(n) || n == "mgmt0" || names[n] {
				t.Errorf("%s: geçersiz/çakışan arayüz adı %q", tp.ID, n)
			}
			names[n] = true
		}
		if tp.CPUs <= 0 || tp.RAMMB <= 0 {
			t.Errorf("%s: CPUs/RAMMB > 0 olmalı", tp.ID)
		}
		ok := false
		for _, c := range tp.Consoles {
			ok = ok || c == tp.Console
		}
		if !ok {
			t.Errorf("%s: Console Consoles içinde değil", tp.ID)
		}
		if tp.Firmware != "" && tp.Firmware != "uefi" {
			t.Errorf("%s: Firmware %q geçersiz", tp.ID, tp.Firmware)
		}
		if tp.ReservedNICs < 0 {
			t.Errorf("%s: ReservedNICs < 0", tp.ID)
		}
		if tp.InstallFromISO {
			hasISO := false
			for _, a := range tp.Accept {
				hasISO = hasISO || a == "iso"
			}
			if tp.DiskGB <= 0 || !hasISO {
				t.Errorf("%s: InstallFromISO için DiskGB>0 ve iso gerekli", tp.ID)
			}
		}
	}
}

func TestSuggestWorkspaceNotSpace(t *testing.T) {
	for _, f := range []string{"workspace1.qcow2", "myspace-1.qcow2"} {
		for _, id := range Catalog().Suggest(f) {
			if id == "junos-space" {
				t.Errorf("%s junos-space ile eşleşmemeli", f)
			}
		}
	}
	if got := Catalog().Suggest("junos-space-24.1.qcow2"); len(got) == 0 || got[0] != "junos-space" {
		t.Errorf("junos-space eşleşmeli: %v", got)
	}
}

func TestAllDeepCopy(t *testing.T) {
	a := Catalog().All()
	orig := a[0].IfNames[0]
	a[0].IfNames[0] = "bozuk"
	a[0].Accept[0] = "bozuk"
	b := Catalog().All()
	if b[0].IfNames[0] != orig || b[0].Accept[0] == "bozuk" {
		t.Error("All() kataloğu paylaşıyor")
	}
	g, _ := Catalog().Get(a[0].ID)
	if g.IfNames[0] != orig {
		t.Error("katalog değişti")
	}
}

func TestGet(t *testing.T) {
	if _, ok := Catalog().Get("vsrx"); !ok {
		t.Error("vsrx bulunamadı")
	}
	if _, ok := Catalog().Get("yok"); ok {
		t.Error("yok bulundu")
	}
}

func TestSuggest(t *testing.T) {
	cases := []struct{ file, want string }{
		{"vJunos-switch-23.2R1.14.qcow2", "vjunos-switch"},
		{"vJunos-router-23.2R1.15.qcow2", "vjunos-router"},
		{"junos-vsrx3-x86-64-23.2R1.13.qcow2", "vsrx"},
		{"space-24.1R1.4.qcow2", "junos-space"},
		{"ise-3.3.0.430.SPA.x86_64.iso", "cisco-ise"},
		{"vios-adventerprisek9-m.spa.159-3.m6.qcow2", "cisco-iosv"},
		{"vios_l2-adventerprisek9-m.ssa.high_iron_20200929.qcow2", "cisco-iosvl2"},
		{"c8000v-universalk9_16G_serial.17.13.01a.qcow2", "cisco-c8000v"},
		{"chr-7.16.img", "mikrotik-chr"},
		{"fortios.qcow2", "fortigate"},
		{"alpine-virt-3.20.3-x86_64.iso", "generic-linux"},
		{"asav9-20-2.qcow2", "cisco-asav"},
		{"Cisco_Secure_Firewall_Threat_Defense_Virtual-7.4.1-172.qcow2", "cisco-ftdv"},
		{"Cisco_Secure_Firewall_Management_Center_Virtual-7.4.1-172.qcow2", "cisco-fmcv"},
		{"Cisco_Firepower_Threat_Defense_Virtual-6.2.0-363.qcow2", "cisco-ftdv"},
		{"nexus9300v64.10.3.1.F.qcow2", "cisco-n9kv"},
		{"xrv9k-fullk9-x-7.10.1.qcow2", "cisco-xrv9k"},
		{"C9800-CL-universalk9.17.12.01.qcow2", "cisco-c9800cl"},
		{"PA-VM-KVM-11.1.0.qcow2", "paloalto-vm"},
		{"Check_Point_R81.20_T631.iso", "checkpoint-gaia"},
		{"vEOS-lab-4.32.1F.vmdk", "arista-veos"},
		{"arubaoscx-disk-image-genericx86-p4-20240129.vmdk", "aruba-cx"},
		{"ce12800.qcow2", "huawei-ce12800"},
		{"ne40e.qcow2", "huawei-ne40e"},
		{"SERVER_EVAL_x64FRE_en-us.iso", "windows"},
		{"Win10_22H2_English_x64.iso", "windows"},
		{"random.qcow2", ""},
	}
	for _, c := range cases {
		got := Catalog().Suggest(c.file)
		if c.want == "" {
			if len(got) != 0 {
				t.Errorf("%s: boş bekleniyordu, %v", c.file, got)
			}
			continue
		}
		if len(got) == 0 || got[0] != c.want {
			t.Errorf("%s: %v, ilk beklenen %s", c.file, got, c.want)
		}
		if c.want != "generic-linux" && c.want != "cisco-iosvl2" && len(got) != 1 {
			t.Errorf("%s: tek eşleşme bekleniyordu: %v", c.file, got)
		}
		if c.want == "cisco-iosvl2" && !reflect.DeepEqual(got, []string{"cisco-iosvl2"}) {
			t.Errorf("%s: iosv'ye eşleşmemeli: %v", c.file, got)
		}
	}
}

func TestDay0Templates(t *testing.T) {
	valid := map[string]bool{}
	for _, m := range day0.MediaMethods() {
		valid[string(m)] = true
	}
	n := 0
	for _, tp := range Catalog().All() {
		if tp.Day0 == "" {
			if tp.Day0Skeleton != "" {
				t.Errorf("%s: Day0 boşken iskelet var", tp.ID)
			}
			continue
		}
		n++
		if !valid[tp.Day0] {
			t.Errorf("%s: geçersiz Day0 yöntemi %q", tp.ID, tp.Day0)
		}
		if tp.Day0Skeleton == "" {
			t.Errorf("%s: iskelet boş", tp.ID)
		}
		out, err := day0.Render(tp.Day0Skeleton, day0.RenderData{Hostname: "r1", NodeID: "n1", LabID: "l1", MgmtIP: "10.0.0.2",
			Interfaces: []day0.RenderIface{{Name: "eth0", IPv4: "10.0.0.1/24"}}})
		if err != nil || !strings.Contains(out, "r1") {
			t.Errorf("%s: iskelet işlenemedi: %v", tp.ID, err)
		}
		m, text, ok := day0.Skeleton("vm", tp.ID)
		if !ok || m != tp.Day0 || text != tp.Day0Skeleton {
			t.Errorf("%s: iskelet kaydı: %q %v", tp.ID, m, ok)
		}
	}
	if n == 0 {
		t.Error("day0 destekleyen şablon yok")
	}
	for _, id := range []string{"cisco-n9kv", "arista-veos", "mikrotik-chr", "windows"} {
		if tp, _ := Catalog().Get(id); tp.Day0 != "" {
			t.Errorf("%s day0 desteklememeli", id)
		}
	}
}

func TestCatalogMinRAM(t *testing.T) {
	want := map[string]int{"vjunos-switch": 5120, "vjunos-router": 5120, "vsrx": 4096, "junos-space": 16384}
	for _, tp := range Catalog().All() {
		if tp.MinRAMMB != want[tp.ID] {
			t.Errorf("%s MinRAMMB = %d, beklenen %d", tp.ID, tp.MinRAMMB, want[tp.ID])
		}
	}
}
