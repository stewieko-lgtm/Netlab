package qemurt

import (
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/stewieko-lgtm/netlab/internal/netplumb"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

// Paths bir VM'in çalışma dizinindeki dosya yollarıdır.
type Paths struct {
	Node string // QEMU -name
	Dir  string // çalışma dizini
	Disk string // qcow2 disk ya da overlay
	ISO  string // ISO kurulumunda cdrom imajı (aksi hâlde boş)
	// OVMFCode UEFI firmware'inin salt okunur CODE dosyası (Firmware=="uefi" iken zorunlu);
	// yazılabilir VARS kopyası VM dizinindeki OVMF_VARS.fd'dir.
	OVMFCode string
	Hash     [2]byte
	// SockDir unix soketlerinin (serial/monitor/vnc) dizinidir; boşsa Dir. Düğüm
	// dizini uzunsa sun_path sınırı (108 bayt) yüzünden kısa bir dizin kullanılır (sockdir.go).
	SockDir string
}

func (p Paths) sockDir() string {
	if p.SockDir != "" {
		return p.SockDir
	}
	return p.Dir
}

func (p Paths) PidFile() string    { return filepath.Join(p.Dir, "qemu.pid") }
func (p Paths) SerialSock() string { return filepath.Join(p.sockDir(), "serial.sock") }
func (p Paths) MonSock() string    { return filepath.Join(p.sockDir(), "mon.sock") }
func (p Paths) VNCSock() string    { return filepath.Join(p.sockDir(), "vnc.sock") }
func (p Paths) LogFile() string    { return filepath.Join(p.Dir, "qemu.log") }
func (p Paths) OVMFVars() string   { return filepath.Join(p.Dir, "OVMF_VARS.fd") }

// nodeHash (lab,düğüm) özetinin ilk iki baytıdır (netns adı ve MAC için).
func nodeHash(labID, nodeID string) [2]byte {
	sum := sha256.Sum256([]byte(labID + "/" + nodeID))
	return [2]byte{sum[0], sum[1]}
}

// nsName netns adıdır: nl<8hex lab>v<4hex düğüm> (netnsrt ile aynı özet
// yöntemi; tür harfi "v"). salt > 0 çakışma çözümü içindir.
func nsName(labID, nodeID string, salt int) string {
	in := labID + "/" + nodeID
	if salt > 0 {
		in = fmt.Sprintf("%s/%d", in, salt)
	}
	sum := sha256.Sum256([]byte(in))
	return netplumb.NewNamer(labID).Prefix() + "v" + fmt.Sprintf("%02x%02x", sum[0], sum[1])
}

// dataMAC veri NIC'i n için deterministik MAC'tir.
func dataMAC(h [2]byte, n int) string {
	return fmt.Sprintf("52:54:00:%02x:%02x:%02x", h[0], h[1], n&0xff)
}

func tapName(n int) string { return "t" + strconv.Itoa(n) }

const mgmtTap = "tm"

// qesc QEMU seçenek değerlerinde virgülü ",," olarak kaçırır.
func qesc(s string) string { return strings.ReplaceAll(s, ",", ",,") }

// BuildArgs qemu komut satırını (ikili adı hariç) üretir. Saf fonksiyondur.
// accel "kvm" ya da "tcg" olmalıdır.
func BuildArgs(spec *rt.VMSpec, p Paths, accel string) []string {
	machine := spec.Machine
	if machine == "" {
		machine = "pc"
	}
	cpu := spec.CPU
	if cpu == "" {
		cpu = "host"
	}
	if accel != "kvm" && cpu == "host" {
		cpu = "max"
	}
	bus := spec.DiskBus
	if bus == "" {
		bus = "virtio"
	}
	model := spec.NICModel
	if model == "" {
		model = "virtio-net-pci"
	}
	a := []string{
		"-name", p.Node,
		"-machine", machine + ",accel=" + accel + ",mem-merge=on",
		"-cpu", cpu,
		"-smp", strconv.Itoa(spec.CPUs),
		"-m", strconv.Itoa(spec.RAMMB),
	}
	if spec.StartPaused {
		a = append(a, "-S")
	}
	for _, s := range spec.SMBIOS {
		a = append(a, "-smbios", s)
	}
	a = append(a,
		"-nodefaults", "-no-user-config", "-display", "none",
		"-serial", "unix:"+qesc(p.SerialSock())+",server=on,wait=off",
		"-monitor", "unix:"+qesc(p.MonSock())+",server=on,wait=off",
		"-pidfile", p.PidFile(),
	)
	if spec.VNC {
		a = append(a, "-vnc", "unix:"+qesc(p.VNCSock()), "-vga", "std")
	} else {
		a = append(a, "-vga", "none")
	}
	if spec.Firmware == "uefi" {
		a = append(a,
			"-drive", "if=pflash,format=raw,readonly=on,file="+qesc(p.OVMFCode),
			"-drive", "if=pflash,format=raw,file="+qesc(p.OVMFVars()))
	}
	switch bus {
	case "scsi":
		a = append(a, "-device", "virtio-scsi-pci,id=scsi0",
			"-drive", "file="+qesc(p.Disk)+",if=none,id=d0,format=qcow2,cache=writeback",
			"-device", "scsi-hd,drive=d0,bus=scsi0.0")
	case "sata":
		a = append(a, "-device", "ahci,id=ahci",
			"-drive", "id=d0,if=none,file="+qesc(p.Disk)+",format=qcow2,cache=writeback",
			"-device", "ide-hd,drive=d0,bus=ahci.0")
	default:
		a = append(a, "-drive", "file="+qesc(p.Disk)+",if="+bus+",format=qcow2,cache=writeback")
	}
	if p.ISO != "" {
		a = append(a, "-drive", "file="+qesc(p.ISO)+",media=cdrom,readonly=on,if=ide",
			"-boot", "order=cd,once=d")
	}
	a = append(a, day0Args(spec, bus)...)
	if spec.MgmtNIC {
		a = append(a,
			"-netdev", "tap,id=nm,ifname="+mgmtTap+",script=no,downscript=no",
			"-device", model+",netdev=nm,mac="+spec.MgmtMAC)
	}
	for i := 0; i < spec.ReservedNICs; i++ {
		id := "r" + strconv.Itoa(i)
		a = append(a,
			"-netdev", "user,id="+id+",restrict=on",
			"-device", model+",netdev="+id)
	}
	for i := range spec.IfNames {
		id := "n" + strconv.Itoa(i)
		a = append(a,
			"-netdev", "tap,id="+id+",ifname="+tapName(i)+",script=no,downscript=no",
			"-device", model+",netdev="+id+",mac="+dataMAC(p.Hash, i))
	}
	return append(a, spec.ExtraArgs...)
}

// day0Args day-0 medyası için salt okunur sürücü argümanlarını üretir (savevm
// salt okunur sürücüleri engellemez). Medya yoksa nil.
func day0Args(spec *rt.VMSpec, bus string) []string {
	cm := spec.ConfigMedia
	if cm == nil {
		return nil
	}
	f := qesc(cm.Path)
	switch cm.Iface {
	case "cdrom":
		return []string{"-drive", "file=" + f + ",id=day0,format=raw,media=cdrom,readonly=on,if=ide"}
	case "usb":
		var a []string
		dev := "usb-storage,drive=day0"
		hasXHCI := false
		for _, x := range spec.ExtraArgs {
			if strings.Contains(x, "xhci") {
				hasXHCI = true
			}
		}
		if !hasXHCI {
			a = append(a, "-device", "qemu-xhci,id=day0xhci")
			dev += ",bus=day0xhci.0"
		}
		return append(a,
			"-drive", "if=none,id=day0,format=raw,file="+f+",readonly=on",
			"-device", dev)
	case "disk":
		switch bus {
		case "scsi":
			return []string{"-drive", "if=none,id=day0,format=raw,file=" + f + ",readonly=on",
				"-device", "scsi-hd,drive=day0,bus=scsi0.0"}
		case "sata":
			return []string{"-drive", "if=none,id=day0,format=raw,file=" + f + ",readonly=on",
				"-device", "ide-hd,drive=day0,bus=ahci.1"}
		default:
			return []string{"-drive", "file=" + f + ",id=day0,if=" + bus + ",format=raw,readonly=on"}
		}
	}
	return nil
}
