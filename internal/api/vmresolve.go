package api

import (
	"fmt"
	"strconv"

	"github.com/stewieko-lgtm/netlab/internal/images"
	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
	"github.com/stewieko-lgtm/netlab/internal/templates"
)

const (
	vmMinCPUs  = 1
	vmMaxCPUs  = 64
	vmMinRAMMB = 256
	vmMaxRAMMB = 262144
	vmISODisk  = 40
)

// NewVMResolver şablon kataloğu ve imaj kütüphanesinden VM düğümü için
// runtime.VMSpec üreten çözümleyiciyi döndürür (lab.VMSupport.Resolve için).
func NewVMResolver(cat *templates.Cat, lib *images.Library) func(lab string, n model.Node) (rt.VMSpec, error) {
	return func(_ string, n model.Node) (rt.VMSpec, error) {
		return resolveVM(cat, lib, n)
	}
}

func resolveVM(cat *templates.Cat, lib *images.Library, n model.Node) (rt.VMSpec, error) {
	if cat == nil {
		return rt.VMSpec{}, fmt.Errorf("bilinmeyen şablon %q", n.Template)
	}
	t, ok := cat.Get(n.Template)
	if !ok {
		return rt.VMSpec{}, fmt.Errorf("bilinmeyen şablon %q", n.Template)
	}
	if lib == nil {
		return rt.VMSpec{}, fmt.Errorf("%s için yüklenmiş imaj yok — İmajlar sayfasından yükleyin", t.ID)
	}

	// İmaj seçimi (List yeni olan önde döner).
	var img images.Image
	if n.Image == "" {
		found := false
		for _, im := range lib.List() {
			if im.Status == images.StatusReady && im.Template == t.ID {
				img, found = im, true
				break
			}
		}
		if !found {
			return rt.VMSpec{}, fmt.Errorf("%s için yüklenmiş imaj yok — İmajlar sayfasından yükleyin", t.ID)
		}
	} else {
		im, ok := lib.Get(n.Image)
		if !ok {
			return rt.VMSpec{}, fmt.Errorf("imaj %q bulunamadı", n.Image)
		}
		if im.Status != images.StatusReady {
			return rt.VMSpec{}, fmt.Errorf("imaj %q hazır değil (durum: %s)", n.Image, im.Status)
		}
		if im.Template != t.ID {
			return rt.VMSpec{}, fmt.Errorf("imaj %q şablonu %q, düğüm şablonu %q", n.Image, im.Template, t.ID)
		}
		img = im
	}
	path, format, err := lib.Resolve(img.ID)
	if err != nil {
		return rt.VMSpec{}, err
	}

	cpus, ram := t.CPUs, t.RAMMB
	if v, ok := n.Config["cpus"]; ok && v != "" {
		c, err := strconv.Atoi(v)
		if err != nil || c < vmMinCPUs || c > vmMaxCPUs {
			return rt.VMSpec{}, fmt.Errorf("cpus %q geçersiz (%d..%d)", v, vmMinCPUs, vmMaxCPUs)
		}
		cpus = c
	}
	if v, ok := n.Config["ramMb"]; ok && v != "" {
		r, err := strconv.Atoi(v)
		if err != nil || r < vmMinRAMMB || r > vmMaxRAMMB {
			return rt.VMSpec{}, fmt.Errorf("ramMb %q geçersiz (%d..%d)", v, vmMinRAMMB, vmMaxRAMMB)
		}
		ram = r
	}
	cpuLimit := 0
	if v, ok := n.Config["cpuLimitPct"]; ok && v != "" && v != "0" {
		c, err := strconv.Atoi(v)
		if err != nil || c < 10 || c > 6400 {
			return rt.VMSpec{}, fmt.Errorf("cpuLimitPct %q geçersiz: 10–6400 arası olmalı (100 = 1 çekirdek)", v)
		}
		cpuLimit = c
	}
	if v, ok := n.Config["console"]; ok && v != "" {
		okc := false
		for _, c := range t.Consoles {
			if c == v {
				okc = true
			}
		}
		if !okc {
			return rt.VMSpec{}, fmt.Errorf("konsol %q bu şablonda desteklenmiyor (%v)", v, t.Consoles)
		}
	}
	vnc := false
	for _, c := range t.Consoles {
		if c == "vnc" {
			vnc = true
		}
	}
	if t.Console == "vnc" {
		vnc = true
	}

	allowed := map[string]bool{}
	for _, name := range t.IfNames {
		allowed[name] = true
	}
	for _, ifc := range n.Interfaces {
		if allowed[ifc.Name] || (t.MgmtNIC && ifc.Name == rt.MgmtIfName) {
			continue
		}
		return rt.VMSpec{}, fmt.Errorf("arayüz %q şablonda yok (%s)", ifc.Name, t.ID)
	}

	spec := rt.VMSpec{
		Template:     t.ID,
		ImagePath:    path,
		ImageFormat:  format,
		CPUs:         cpus,
		RAMMB:        ram,
		MinRAMMB:     t.MinRAMMB,
		CPULimitPct:  cpuLimit,
		DiskGB:       t.DiskGB,
		Machine:      t.Machine,
		CPU:          t.CPU,
		DiskBus:      t.DiskBus,
		NICModel:     t.NICModel,
		IfNames:      append([]string(nil), t.IfNames...),
		MgmtNIC:      t.MgmtNIC,
		ReservedNICs: t.ReservedNICs,
		Firmware:     t.Firmware,
		SMBIOS:       append([]string(nil), t.SMBIOS...),
		ExtraArgs:    append([]string(nil), t.ExtraArgs...),
		VNC:          vnc,
		ReadyRegex:   t.ReadyRegex,
		RequiresKVM:  t.RequiresKVM,
	}
	if format == "iso" {
		spec.ISO = true
		if spec.DiskGB <= 0 {
			spec.DiskGB = vmISODisk
		}
	}
	if err := rt.ValidateVMSpec(&spec); err != nil {
		return rt.VMSpec{}, err
	}
	return spec, nil
}
