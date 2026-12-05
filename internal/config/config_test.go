package config

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadMissingReturnsDefaults(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "yok.json"))
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("err = %v", err)
	}
	if c.Listen != "0.0.0.0:8080" || c.DataDir != "/var/lib/netlab" || c.Runtime != RuntimeDocker {
		t.Errorf("varsayılanlar: %+v", c)
	}
}

func TestSaveLoadRoundTripAndPerm(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "config.json")
	in := Defaults()
	in.PasswordHash, in.Listen, in.Uplink = "hash", "127.0.0.1:1", "eth9"
	if err := Save(p, in); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(p)
	if st.Mode().Perm() != 0o600 {
		t.Errorf("izin %v", st.Mode().Perm())
	}
	out, err := Load(p)
	if err != nil || out != in {
		t.Errorf("out=%+v err=%v", out, err)
	}
}

func TestLoadFillsDefaultsAndRejectsBadRuntime(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.json")
	os.WriteFile(p, []byte(`{"passwordHash":"x"}`), 0o600)
	c, err := Load(p)
	if err != nil || c.Listen == "" || c.Runtime != RuntimeDocker {
		t.Errorf("c=%+v err=%v", c, err)
	}
	os.WriteFile(p, []byte(`{"runtime":"kvm"}`), 0o600)
	if _, err := Load(p); err == nil {
		t.Error("geçersiz runtime kabul edildi")
	}
	os.WriteFile(p, []byte(`{bozuk`), 0o600)
	if _, err := Load(p); err == nil {
		t.Error("bozuk JSON kabul edildi")
	}
}

func TestVMDefaultsOldConfig(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.json")
	if err := os.WriteFile(p, []byte(`{"listen":"0.0.0.0:8080","dataDir":"/d","runtime":"docker"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.VM.QemuBinary != "qemu-system-x86_64" || c.VM.QemuImg != "qemu-img" || c.VM.MaxUploadGB != 64 {
		t.Errorf("varsayılanlar: %+v", c.VM)
	}
	if !c.VM.TCGAllowed() || !c.VM.RAMCheckEnabled() {
		t.Error("TCG ve RAM kontrolü varsayılan açık olmalı")
	}
	if c.ImagesDir() != "/d/images" || c.VMsDir() != "/d/vms" {
		t.Errorf("dizinler: %s %s", c.ImagesDir(), c.VMsDir())
	}
	lo, hi, err := c.VM.WebPortRange()
	if err != nil || lo != 40000 || hi != 40099 {
		t.Errorf("port aralığı: %d %d %v", lo, hi, err)
	}
	pf, err := c.VM.MgmtPrefix()
	if err != nil || pf.String() != "172.30.0.0/16" {
		t.Errorf("mgmt: %v %v", pf, err)
	}
	if c.VM.WebBind != "0.0.0.0" {
		t.Errorf("webBind varsayılanı: %q", c.VM.WebBind)
	}
	f := false
	v := VMConfig{AllowTCG: &f, RAMCheck: &f}
	if v.TCGAllowed() || v.RAMCheckEnabled() {
		t.Error("açıkça false verilmiş")
	}
}

func TestVMValidate(t *testing.T) {
	cases := []struct {
		name string
		vm   VMConfig
		ok   bool
	}{
		{"varsayılan", VMConfig{}, true},
		{"/24", VMConfig{MgmtPool: "192.168.50.0/24"}, true},
		{"/25 küçük", VMConfig{MgmtPool: "172.30.0.0/25"}, false},
		{"/7 büyük", VMConfig{MgmtPool: "10.0.0.0/7"}, false},
		{"ipv6", VMConfig{MgmtPool: "fd00::/16"}, false},
		{"çöp", VMConfig{MgmtPool: "abc"}, false},
		{"internet köprüsüyle çakışır", VMConfig{MgmtPool: "10.255.0.0/24"}, false},
		{"internet köprüsünü kapsar", VMConfig{MgmtPool: "10.0.0.0/8"}, false},
		{"port düşük", VMConfig{WebPorts: "80-90"}, false},
		{"port ters", VMConfig{WebPorts: "5000-4000"}, false},
		{"port büyük", VMConfig{WebPorts: "60000-70000"}, false},
		{"port geniş", VMConfig{WebPorts: "20000-21001"}, false},
		{"port biçim", VMConfig{WebPorts: "40000"}, false},
		{"port sayı değil", VMConfig{WebPorts: "a-b"}, false},
		{"listen portunu içerir", VMConfig{WebPorts: "8000-8100"}, false},
		{"port geçerli", VMConfig{WebPorts: "50000-50010"}, true},
		{"webBind geçerli", VMConfig{WebBind: "127.0.0.1"}, true},
		{"webBind ipv6", VMConfig{WebBind: "::1"}, true},
		{"webBind çöp", VMConfig{WebBind: "localhost"}, false},
		{"negatif yükleme", VMConfig{MaxUploadGB: -1}, false},
		{"overcommit 1.0", VMConfig{RAMOvercommit: 1.0}, true},
		{"overcommit 4.0", VMConfig{RAMOvercommit: 4.0}, true},
		{"overcommit 0.5", VMConfig{RAMOvercommit: 0.5}, false},
		{"overcommit 4.1", VMConfig{RAMOvercommit: 4.1}, false},
		{"overcommit negatif", VMConfig{RAMOvercommit: -1}, false},
		{"overcommit NaN", VMConfig{RAMOvercommit: math.NaN()}, false},
		{"boot -1", VMConfig{BootConcurrency: -1}, true},
		{"boot 64", VMConfig{BootConcurrency: 64}, true},
		{"boot -2", VMConfig{BootConcurrency: -2}, false},
		{"boot 65", VMConfig{BootConcurrency: 65}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := Defaults()
			c.VM = tc.vm
			if err := c.Validate(); (err == nil) != tc.ok {
				t.Errorf("Validate() = %v, ok=%v bekleniyordu", err, tc.ok)
			}
		})
	}
}

func TestOvercommitFactorAndBootLimit(t *testing.T) {
	for in, want := range map[float64]float64{0: 1.0, 1.5: 1.5, 4: 4} {
		if got := (VMConfig{RAMOvercommit: in}).OvercommitFactor(); got != want {
			t.Errorf("OvercommitFactor(%v) = %v, want %v", in, got, want)
		}
	}
	for in, want := range map[int]int{0: 3, -1: 0, 1: 1, 64: 64} {
		if got := (VMConfig{BootConcurrency: in}).BootLimit(); got != want {
			t.Errorf("BootLimit(%d) = %d, want %d", in, got, want)
		}
	}
}
