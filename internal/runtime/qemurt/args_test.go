package qemurt

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

func testPaths() Paths {
	return Paths{Node: "r1", Dir: "/v/lab/r1", Disk: "/v/lab/r1/overlay.qcow2", Hash: [2]byte{0xab, 0xcd}}
}

func TestBuildArgsKVMBasic(t *testing.T) {
	spec := &rt.VMSpec{CPUs: 2, RAMMB: 1024, DiskBus: "virtio", NICModel: "virtio-net-pci",
		SMBIOS: []string{"type=1,product=VM-VMX"}, ExtraArgs: []string{"-rtc", "base=utc"}}
	got := BuildArgs(spec, testPaths(), "kvm")
	want := []string{
		"-name", "r1", "-machine", "pc,accel=kvm,mem-merge=on", "-cpu", "host", "-smp", "2", "-m", "1024",
		"-smbios", "type=1,product=VM-VMX",
		"-nodefaults", "-no-user-config", "-display", "none",
		"-serial", "unix:/v/lab/r1/serial.sock,server=on,wait=off",
		"-monitor", "unix:/v/lab/r1/mon.sock,server=on,wait=off",
		"-pidfile", "/v/lab/r1/qemu.pid",
		"-vga", "none",
		"-drive", "file=/v/lab/r1/overlay.qcow2,if=virtio,format=qcow2,cache=writeback",
		"-rtc", "base=utc",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%q\nwant\n%q", got, want)
	}
}

func TestBuildArgsTCGIDEISOVNCNics(t *testing.T) {
	spec := &rt.VMSpec{CPUs: 1, RAMMB: 256, Machine: "q35", DiskBus: "ide", ISO: true, VNC: true,
		MgmtNIC: true, MgmtMAC: "52:54:00:00:00:01", NICModel: "e1000",
		IfNames: []string{"eth1", "eth2", "eth3"}}
	p := testPaths()
	p.ISO = "/img/install.iso"
	got := strings.Join(BuildArgs(spec, p, "tcg"), " ")
	want := "-name r1 -machine q35,accel=tcg,mem-merge=on -cpu max -smp 1 -m 256 " +
		"-nodefaults -no-user-config -display none " +
		"-serial unix:/v/lab/r1/serial.sock,server=on,wait=off " +
		"-monitor unix:/v/lab/r1/mon.sock,server=on,wait=off -pidfile /v/lab/r1/qemu.pid " +
		"-vnc unix:/v/lab/r1/vnc.sock -vga std " +
		"-drive file=/v/lab/r1/overlay.qcow2,if=ide,format=qcow2,cache=writeback " +
		"-drive file=/img/install.iso,media=cdrom,readonly=on,if=ide -boot order=cd,once=d " +
		"-netdev tap,id=nm,ifname=tm,script=no,downscript=no -device e1000,netdev=nm,mac=52:54:00:00:00:01 " +
		"-netdev tap,id=n0,ifname=t0,script=no,downscript=no -device e1000,netdev=n0,mac=52:54:00:ab:cd:00 " +
		"-netdev tap,id=n1,ifname=t1,script=no,downscript=no -device e1000,netdev=n1,mac=52:54:00:ab:cd:01 " +
		"-netdev tap,id=n2,ifname=t2,script=no,downscript=no -device e1000,netdev=n2,mac=52:54:00:ab:cd:02"
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestBuildArgsSATAAndCPU(t *testing.T) {
	spec := &rt.VMSpec{CPUs: 1, RAMMB: 128, DiskBus: "sata", CPU: "Haswell"}
	got := strings.Join(BuildArgs(spec, testPaths(), "tcg"), " ")
	if !strings.Contains(got, "-cpu Haswell ") {
		t.Errorf("açık cpu korunmalı: %s", got)
	}
	want := "-device ahci,id=ahci -drive id=d0,if=none,file=/v/lab/r1/overlay.qcow2,format=qcow2,cache=writeback -device ide-hd,drive=d0,bus=ahci.0"
	if !strings.Contains(got, want) {
		t.Errorf("sata bulunamadı: %s", got)
	}
}

func TestBuildArgsSCSI(t *testing.T) {
	spec := &rt.VMSpec{CPUs: 4, RAMMB: 8192, DiskBus: "scsi", NICModel: "virtio-net-pci"}
	got := strings.Join(BuildArgs(spec, testPaths(), "kvm"), " ")
	want := "-vga none -device virtio-scsi-pci,id=scsi0 " +
		"-drive file=/v/lab/r1/overlay.qcow2,if=none,id=d0,format=qcow2,cache=writeback " +
		"-device scsi-hd,drive=d0,bus=scsi0.0"
	if !strings.Contains(got, want) {
		t.Errorf("scsi bulunamadı: %s", got)
	}
}

func TestBuildArgsUEFI(t *testing.T) {
	spec := &rt.VMSpec{CPUs: 2, RAMMB: 8192, Machine: "q35", DiskBus: "sata", Firmware: "uefi"}
	p := testPaths()
	p.OVMFCode = "/usr/share/OVMF/OVMF_CODE_4M.fd"
	got := strings.Join(BuildArgs(spec, p, "kvm"), " ")
	want := "-vga none " +
		"-drive if=pflash,format=raw,readonly=on,file=/usr/share/OVMF/OVMF_CODE_4M.fd " +
		"-drive if=pflash,format=raw,file=/v/lab/r1/OVMF_VARS.fd " +
		"-device ahci,id=ahci"
	if !strings.Contains(got, want) {
		t.Errorf("uefi bulunamadı: %s", got)
	}
	spec.Firmware = ""
	if strings.Contains(strings.Join(BuildArgs(spec, p, "kvm"), " "), "pflash") {
		t.Error("bios'ta pflash olmamalı")
	}
}

func TestBuildArgsReservedNICs(t *testing.T) {
	spec := &rt.VMSpec{CPUs: 4, RAMMB: 16384, DiskBus: "ide", NICModel: "virtio-net-pci",
		MgmtNIC: true, MgmtMAC: "52:54:00:00:00:01", ReservedNICs: 2, IfNames: []string{"gi0-0-0-0"}}
	got := strings.Join(BuildArgs(spec, testPaths(), "kvm"), " ")
	want := "-netdev tap,id=nm,ifname=tm,script=no,downscript=no -device virtio-net-pci,netdev=nm,mac=52:54:00:00:00:01 " +
		"-netdev user,id=r0,restrict=on -device virtio-net-pci,netdev=r0 " +
		"-netdev user,id=r1,restrict=on -device virtio-net-pci,netdev=r1 " +
		"-netdev tap,id=n0,ifname=t0,script=no,downscript=no -device virtio-net-pci,netdev=n0,mac=52:54:00:ab:cd:00"
	if !strings.Contains(got, want) {
		t.Errorf("ayrılmış NIC sırası yanlış: %s", got)
	}
}

func TestFindOVMF(t *testing.T) {
	d := t.TempDir()
	if _, _, err := findOVMFIn([]string{d}); err == nil || !strings.Contains(err.Error(), "OVMF") {
		t.Errorf("açık Türkçe hata bekleniyordu: %v", err)
	}
	for _, f := range []string{"OVMF_CODE.fd", "OVMF_VARS.fd"} {
		if err := os.WriteFile(filepath.Join(d, f), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	c, v, err := findOVMFIn([]string{d})
	if err != nil || filepath.Base(c) != "OVMF_CODE.fd" || filepath.Base(v) != "OVMF_VARS.fd" {
		t.Errorf("%q %q %v", c, v, err)
	}
}

func TestDeterministicNames(t *testing.T) {
	if dataMAC([2]byte{1, 2}, 3) != "52:54:00:01:02:03" {
		t.Error("mac")
	}
	a, b := nodeHash("lab1", "r1"), nodeHash("lab1", "r1")
	if a != b || a == nodeHash("lab1", "r2") {
		t.Error("hash deterministik/ayırt edici olmalı")
	}
	n := nsName("lab1", "r1", 0)
	if !nsNameRe.MatchString(n) || len(n) != 15 {
		t.Errorf("ad deseni: %s", n)
	}
	if n != nsName("lab1", "r1", 0) || n == nsName("lab1", "r1", 1) {
		t.Error("ad deterministik, tuz farklı olmalı")
	}
}

func TestBuildArgsDay0Media(t *testing.T) {
	has := func(a []string, want ...string) bool {
		for i := 0; i+len(want) <= len(a); i++ {
			if reflect.DeepEqual(a[i:i+len(want)], want) {
				return true
			}
		}
		return false
	}
	mk := func(bus, iface, path string, extra ...string) []string {
		spec := &rt.VMSpec{CPUs: 1, RAMMB: 256, DiskBus: bus, ExtraArgs: extra,
			ConfigMedia: &rt.ConfigMedia{Path: path, Format: "raw", Iface: iface}}
		return BuildArgs(spec, testPaths(), "kvm")
	}
	if a := mk("virtio", "cdrom", "/m/d,x.iso"); !has(a, "-drive", "file=/m/d,,x.iso,id=day0,format=raw,media=cdrom,readonly=on,if=ide") {
		t.Errorf("cdrom: %q", a)
	}
	a := mk("virtio", "usb", "/m/d.img")
	if !has(a, "-device", "qemu-xhci,id=day0xhci") ||
		!has(a, "-drive", "if=none,id=day0,format=raw,file=/m/d.img,readonly=on") ||
		!has(a, "-device", "usb-storage,drive=day0,bus=day0xhci.0") {
		t.Errorf("usb: %q", a)
	}
	// ExtraArgs zaten xhci içeriyorsa ikinci denetleyici eklenmez.
	a = mk("virtio", "usb", "/m/d.img", "-device", "qemu-xhci,id=xhci")
	n := 0
	for _, x := range a {
		if strings.Contains(x, "qemu-xhci") {
			n++
		}
	}
	if n != 1 || !has(a, "-device", "usb-storage,drive=day0") {
		t.Errorf("usb ortak xhci: %q", a)
	}
	if a := mk("virtio", "disk", "/m/d.img"); !has(a, "-drive", "file=/m/d.img,id=day0,if=virtio,format=raw,readonly=on") {
		t.Errorf("disk virtio: %q", a)
	}
	if a := mk("scsi", "disk", "/m/d.img"); !has(a, "-device", "scsi-hd,drive=day0,bus=scsi0.0") {
		t.Errorf("disk scsi: %q", a)
	}
	if a := mk("sata", "disk", "/m/d.img"); !has(a, "-device", "ide-hd,drive=day0,bus=ahci.1") {
		t.Errorf("disk sata: %q", a)
	}
	spec := &rt.VMSpec{CPUs: 1, RAMMB: 256}
	for _, x := range BuildArgs(spec, testPaths(), "kvm") {
		if strings.Contains(x, "day0") {
			t.Errorf("medya yokken day0 argümanı: %q", x)
		}
	}
}

func TestBuildArgsStartPaused(t *testing.T) {
	spec := &rt.VMSpec{CPUs: 1, RAMMB: 64, StartPaused: true}
	got := BuildArgs(spec, testPaths(), "kvm")
	if !slices.Contains(got, "-S") {
		t.Fatalf("-S yok: %q", got)
	}
	spec.StartPaused = false
	if slices.Contains(BuildArgs(spec, testPaths(), "kvm"), "-S") {
		t.Fatal("StartPaused olmadan -S olmamalı")
	}
}
