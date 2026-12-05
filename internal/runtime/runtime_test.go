package runtime

import (
	"errors"
	"testing"

	"github.com/stewieko-lgtm/netlab/internal/model"
)

func TestValidateSpec(t *testing.T) {
	ok := NodeSpec{LabID: "lab1", NodeID: "pc-1", Kind: model.KindPC, Env: map[string]string{"_A1": "x", "PATH": "/bin"}}
	if err := ValidateSpec(ok); err != nil {
		t.Fatal(err)
	}
	for _, k := range []model.NodeKind{model.KindSwitch, model.KindInternet} {
		s := ok
		s.Kind = k
		if err := ValidateSpec(s); !errors.Is(err, ErrUnsupportedKind) {
			t.Errorf("%s: %v", k, err)
		}
	}
	for _, bad := range []NodeSpec{
		{LabID: "", NodeID: "a", Kind: model.KindPC},
		{LabID: "a b", NodeID: "a", Kind: model.KindPC},
		{LabID: "a", NodeID: "../x", Kind: model.KindPC},
		{LabID: "a", NodeID: "a", Kind: "foo"},
		{LabID: "a", NodeID: "a", Kind: model.KindPC, Env: map[string]string{"1A": "x"}},
		{LabID: "a", NodeID: "a", Kind: model.KindPC, Env: map[string]string{"A=B": "x"}},
		{LabID: "a", NodeID: "a", Kind: model.KindPC, Env: map[string]string{"": "x"}},
	} {
		if ValidateSpec(bad) == nil {
			t.Errorf("%+v reddedilmeli", bad)
		}
	}
}

func TestValidateVMSpec(t *testing.T) {
	good := func() *VMSpec {
		return &VMSpec{CPUs: 1, RAMMB: 64, ImagePath: "/a/b.qcow2", ImageFormat: "qcow2"}
	}
	cases := []struct {
		name string
		mod  func(v *VMSpec)
		ok   bool
	}{
		{"geçerli", func(v *VMSpec) {}, true},
		{"cpu 0", func(v *VMSpec) { v.CPUs = 0 }, false},
		{"ram 63", func(v *VMSpec) { v.RAMMB = 63 }, false},
		{"göreli yol", func(v *VMSpec) { v.ImagePath = "b.qcow2" }, false},
		{"bilinmeyen biçim", func(v *VMSpec) { v.ImageFormat = "vdi" }, false},
		{"iso diskgb 0", func(v *VMSpec) { v.ISO, v.ImageFormat = true, "iso" }, false},
		{"iso diskgb>0", func(v *VMSpec) { v.ISO, v.ImageFormat, v.DiskGB = true, "iso", 8 }, true},
		{"tekrarlı ifname", func(v *VMSpec) { v.IfNames = []string{"eth0", "eth0"} }, false},
		{"mgmt0 çakışma", func(v *VMSpec) { v.IfNames = []string{"mgmt0"} }, false},
		{"firmware uefi", func(v *VMSpec) { v.Firmware = "uefi" }, true},
		{"firmware bozuk", func(v *VMSpec) { v.Firmware = "coreboot" }, false},
		{"scsi disk", func(v *VMSpec) { v.DiskBus = "scsi" }, true},
		{"ayrılmış nic 2", func(v *VMSpec) { v.ReservedNICs = 2 }, true},
		{"ayrılmış nic negatif", func(v *VMSpec) { v.ReservedNICs = -1 }, false},
		{"ayrılmış nic çok", func(v *VMSpec) { v.ReservedNICs = 9 }, false},
		{"cpu 65", func(v *VMSpec) { v.CPUs = 65 }, false},
		{"cpu 64", func(v *VMSpec) { v.CPUs = 64 }, true},
		{"ram büyük", func(v *VMSpec) { v.RAMMB = 262145 }, false},
		{"ram sınır", func(v *VMSpec) { v.RAMMB = 262144 }, true},
		{"disk büyük", func(v *VMSpec) { v.DiskGB = 4097 }, false},
		{"disk negatif", func(v *VMSpec) { v.DiskGB = -1 }, false},
		{"mac geçerli", func(v *VMSpec) { v.MgmtMAC = "52:54:00:12:34:56" }, true},
		{"mac bozuk", func(v *VMSpec) { v.MgmtMAC = "zz" }, false},
		{"mac multicast", func(v *VMSpec) { v.MgmtMAC = "01:00:5e:00:00:01" }, false},
		{"mac 8 bayt", func(v *VMSpec) { v.MgmtMAC = "00:00:00:00:00:00:00:01" }, false},
		{"regex bozuk", func(v *VMSpec) { v.ReadyRegex = "(" }, false},
		{"regex geçerli", func(v *VMSpec) { v.ReadyRegex = `login:` }, true},
		{"machine geçerli", func(v *VMSpec) { v.Machine, v.CPU, v.NICModel, v.DiskBus = "q35", "host", "virtio-net-pci", "virtio" }, true},
		{"cpu özellikli", func(v *VMSpec) { v.CPU = "qemu64,+ssse3" }, true},
		{"machine virgül", func(v *VMSpec) { v.Machine = "pc,accel=tcg" }, false},
		{"machine büyük harf", func(v *VMSpec) { v.Machine = "PC" }, false},
		{"cpu satır sonu", func(v *VMSpec) { v.CPU = "host\n" }, false},
		{"nic boşluk", func(v *VMSpec) { v.NICModel = "e1000 x" }, false},
		{"diskbus kontrol", func(v *VMSpec) { v.DiskBus = "ide\x00" }, false},
		{"smbios kontrol", func(v *VMSpec) { v.SMBIOS = []string{"type=1\n"} }, false},
		{"extraargs kontrol", func(v *VMSpec) { v.ExtraArgs = []string{"-x\x07"} }, false},
		{"extraargs geçerli", func(v *VMSpec) { v.ExtraArgs = []string{"-device", "foo,bar=1"} }, true},
		{"yol virgül", func(v *VMSpec) { v.ImagePath = "/a/b,c.qcow2" }, false},
		{"yol kontrol", func(v *VMSpec) { v.ImagePath = "/a/b\n.qcow2" }, false},
		{"day0 cdrom", func(v *VMSpec) { v.ConfigMedia = &ConfigMedia{Path: "/m/d.iso", Format: "iso", Iface: "cdrom"} }, true},
		{"day0 usb", func(v *VMSpec) { v.ConfigMedia = &ConfigMedia{Path: "/m/d.img", Format: "raw", Iface: "usb"} }, true},
		{"day0 göreli yol", func(v *VMSpec) { v.ConfigMedia = &ConfigMedia{Path: "d.iso", Format: "iso", Iface: "cdrom"} }, false},
		{"day0 virgül", func(v *VMSpec) { v.ConfigMedia = &ConfigMedia{Path: "/m/a,b.iso", Format: "iso", Iface: "cdrom"} }, false},
		{"day0 kontrol", func(v *VMSpec) { v.ConfigMedia = &ConfigMedia{Path: "/m/a\n.iso", Format: "iso", Iface: "cdrom"} }, false},
		{"day0 biçim", func(v *VMSpec) { v.ConfigMedia = &ConfigMedia{Path: "/m/d.iso", Format: "qcow2", Iface: "cdrom"} }, false},
		{"day0 arayüz", func(v *VMSpec) { v.ConfigMedia = &ConfigMedia{Path: "/m/d.iso", Format: "iso", Iface: "floppy"} }, false},
		{"cpu tavanı 0", func(v *VMSpec) { v.CPULimitPct = 0 }, true},
		{"cpu tavanı 10", func(v *VMSpec) { v.CPULimitPct = 10 }, true},
		{"cpu tavanı 6400", func(v *VMSpec) { v.CPULimitPct = 6400 }, true},
		{"cpu tavanı 9", func(v *VMSpec) { v.CPULimitPct = 9 }, false},
		{"cpu tavanı 6401", func(v *VMSpec) { v.CPULimitPct = 6401 }, false},
		{"cpu tavanı negatif", func(v *VMSpec) { v.CPULimitPct = -1 }, false},
		{"tekil ifname", func(v *VMSpec) { v.IfNames = []string{"eth0", "eth1"} }, true},
	}
	for _, c := range cases {
		v := good()
		c.mod(v)
		if err := ValidateVMSpec(v); (err == nil) != c.ok {
			t.Errorf("%s: err=%v", c.name, err)
		}
	}
	if ValidateVMSpec(nil) == nil {
		t.Error("nil hata vermeli")
	}
}

func TestValidateSpecVMKind(t *testing.T) {
	s := NodeSpec{LabID: "l", NodeID: "vm1", Kind: model.KindVM}
	if err := ValidateSpec(s); !errors.Is(err, ErrUnsupportedKind) {
		t.Errorf("ValidateSpec vm: %v", err)
	}
	if ValidateSpecVM(s) == nil {
		t.Error("VM spec nil hata vermeli")
	}
	s.VM = &VMSpec{CPUs: 1, RAMMB: 64, ImagePath: "/a", ImageFormat: "raw"}
	if err := ValidateSpecVM(s); err != nil {
		t.Error(err)
	}
}
