package api

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/images"
	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
	"github.com/stewieko-lgtm/netlab/internal/templates"
)

// uploadReady yükleme akışıyla ready bir imaj ekler ve kimliğini döndürür.
func uploadReady(t *testing.T, e *env, lib *images.Library, name, tmpl, ver string) string {
	t.Helper()
	data := qcow2Bytes(t)
	id := newUpload(t, e, name, len(data))
	e.expect("PUT", "/api/uploads/"+id+"?offset=0", data, 200)
	var im map[string]any
	json.Unmarshal(e.expect("POST", "/api/uploads/"+id+"/complete", map[string]string{"template": tmpl, "version": ver}, 202), &im)
	lib.Wait()
	return im["id"].(string)
}

func TestDeviceTypesVM(t *testing.T) {
	e, lib := newImgEnv(t, 0)
	get := func() (vm map[string]any, n int) {
		var l []map[string]any
		json.Unmarshal(e.expect("GET", "/api/devicetypes", nil, 200), &l)
		for _, d := range l {
			if d["template"] == "vjunos-switch" {
				vm = d
			}
		}
		return vm, len(l)
	}
	vm, n := get()
	if n != len(templates.Catalog().All())+4 || vm == nil || vm["available"] != false || len(vm["images"].([]any)) != 0 {
		t.Fatalf("imajsız: %d %v", n, vm)
	}
	id := uploadReady(t, e, lib, "vjunos-switch.qcow2", "vjunos-switch", "23.2R1")
	vm, _ = get()
	imgs := vm["images"].([]any)
	if vm["available"] != true || len(imgs) != 1 || imgs[0].(map[string]any)["id"] != id || imgs[0].(map[string]any)["version"] != "23.2R1" {
		t.Fatalf("imajlı: %v", vm)
	}
	labels := vm["interfaceLabels"].(map[string]any)
	if labels["mgmt0"] != "fxp0" || labels["ge-0-0-0"] != "ge-0/0/0" || vm["kind"] != "vm" || vm["mgmt"] != true {
		t.Fatalf("etiketler: %v", labels)
	}
	if vm["day0Method"] != "junos-usb" {
		t.Fatalf("day0Method: %v", vm["day0Method"])
	}
	for _, x := range vm["defaultInterfaces"].([]any) {
		if x == "mgmt0" {
			t.Fatal("defaultInterfaces mgmt0 içermemeli")
		}
	}
}

func TestDeviceTypesNoTemplates(t *testing.T) {
	e := newEnv(t)
	e.login()
	var l []map[string]any
	json.Unmarshal(e.expect("GET", "/api/devicetypes", nil, 200), &l)
	if len(l) != 4 {
		t.Fatalf("len %d", len(l))
	}
}

func vmNode(tmpl string, cfg map[string]string, ifs ...string) model.Node {
	n := model.Node{ID: "v1", Kind: model.KindVM, Template: tmpl, Config: cfg}
	for _, i := range ifs {
		n.Interfaces = append(n.Interfaces, model.Interface{Name: i})
	}
	return n
}

func TestResolveVM(t *testing.T) {
	e, lib := newImgEnv(t, 0)
	res := NewVMResolver(templates.Catalog(), lib)
	wantErr := func(n model.Node, sub string) {
		t.Helper()
		if _, err := res("l", n); err == nil || !strings.Contains(err.Error(), sub) {
			t.Fatalf("hata %v, beklenen %q", err, sub)
		}
	}
	wantErr(vmNode("yok", nil), `bilinmeyen şablon "yok"`)
	wantErr(vmNode("vjunos-switch", nil), "vjunos-switch için yüklenmiş imaj yok — İmajlar sayfasından yükleyin")

	old := uploadReady(t, e, lib, "a.qcow2", "vjunos-switch", "1")
	time.Sleep(10 * time.Millisecond)
	newer := uploadReady(t, e, lib, "b.qcow2", "vjunos-switch", "2")
	other := uploadReady(t, e, lib, "c.qcow2", "vsrx", "1")

	spec, err := res("l", vmNode("vjunos-switch", nil, "ge-0-0-0", "ge-0-0-1"))
	if err != nil {
		t.Fatal(err)
	}
	wantPath, _, _ := lib.Resolve(newer)
	if spec.ImagePath != wantPath || spec.Template != "vjunos-switch" || spec.CPUs != 4 || spec.RAMMB != 5120 ||
		!spec.MgmtNIC || spec.MgmtMAC != "" || spec.ISO || spec.VNC || !spec.RequiresKVM || spec.ReadyRegex == "" ||
		len(spec.IfNames) != 10 || len(spec.SMBIOS) != 1 || spec.Machine != "pc" {
		t.Fatalf("spec: %+v", spec)
	}
	if err := rt.ValidateVMSpec(&spec); err != nil {
		t.Fatal(err)
	}
	// açık imaj
	n := vmNode("vjunos-switch", nil)
	n.Image = old
	spec, err = res("l", n)
	if p, _, _ := lib.Resolve(old); err != nil || spec.ImagePath != p {
		t.Fatalf("açık imaj: %v %v", spec.ImagePath, err)
	}
	// yanlış şablonlu imaj
	n.Image = other
	wantErr(n, "şablonu")
	n.Image = "yok"
	wantErr(n, "bulunamadı")

	// geçersiz kılma ve sınırlar
	spec, err = res("l", vmNode("vjunos-switch", map[string]string{"cpus": "8", "ramMb": "8192", "console": "serial"}))
	if err != nil || spec.CPUs != 8 || spec.RAMMB != 8192 {
		t.Fatalf("override: %+v %v", spec, err)
	}
	for _, c := range []map[string]string{
		{"cpus": "0"}, {"cpus": "65"}, {"cpus": "x"}, {"ramMb": "255"}, {"ramMb": "262145"}, {"console": "vnc"},
	} {
		if _, err := res("l", vmNode("vjunos-switch", c)); err == nil {
			t.Errorf("%v hata vermeli", c)
		}
	}
	wantErr(vmNode("vjunos-switch", nil, "eth9"), `arayüz "eth9"`)
}

func TestResolveVMISO(t *testing.T) {
	// ISO imajı: kütüphaneye gerçek ISO (qemu-img doğrulamaz; uzantı iso) yüklenir.
	e, lib := newImgEnv(t, 0)
	data := make([]byte, 64*1024)
	copy(data[0x8001:], "CD001")
	id := newUpload(t, e, "ise-3.3.iso", len(data))
	e.expect("PUT", "/api/uploads/"+id+"?offset=0", data, 200)
	var im map[string]any
	json.Unmarshal(e.expect("POST", "/api/uploads/"+id+"/complete", map[string]string{"template": "cisco-ise", "version": "3.3"}, 202), &im)
	lib.Wait()
	if got, ok := lib.Get(im["id"].(string)); !ok || got.Status != images.StatusReady {
		t.Skipf("ISO imajı hazır değil: %+v", got)
	}
	spec, err := NewVMResolver(templates.Catalog(), lib)("l", vmNode("cisco-ise", nil, "gi1"))
	if err != nil || !spec.ISO || spec.DiskGB != 300 || !spec.VNC || spec.ImageFormat != "iso" {
		t.Fatalf("iso: %+v %v", spec, err)
	}
	if err := rt.ValidateVMSpec(&spec); err != nil {
		t.Fatal(err)
	}
}

func TestResolveVMFirmwareReservedNICs(t *testing.T) {
	e, lib := newImgEnv(t, 0)
	res := NewVMResolver(templates.Catalog(), lib)
	uploadReady(t, e, lib, "nexus9300v.qcow2", "cisco-n9kv", "10.3")
	uploadReady(t, e, lib, "xrv9k.qcow2", "cisco-xrv9k", "7.10")
	uploadReady(t, e, lib, "vjunos.qcow2", "vjunos-switch", "1")

	spec, err := res("l", vmNode("cisco-n9kv", nil))
	if err != nil {
		t.Fatal(err)
	}
	if spec.Firmware != "uefi" || spec.ReservedNICs != 0 || spec.Machine != "q35" || spec.DiskBus != "sata" || len(spec.IfNames) != 16 {
		t.Errorf("n9kv: %+v", spec)
	}
	spec, err = res("l", vmNode("cisco-xrv9k", nil))
	if err != nil {
		t.Fatal(err)
	}
	if spec.Firmware != "" || spec.ReservedNICs != 2 || !spec.MgmtNIC || len(spec.IfNames) != 8 {
		t.Errorf("xrv9k: %+v", spec)
	}
	if spec, _ = res("l", vmNode("vjunos-switch", nil)); spec.Firmware != "" || spec.ReservedNICs != 0 {
		t.Errorf("vjunos: %+v", spec)
	}
}

func TestResolveVMCPULimitAndMinRAM(t *testing.T) {
	e, lib := newImgEnv(t, 0)
	uploadReady(t, e, lib, "a.qcow2", "vjunos-switch", "1")
	res := NewVMResolver(templates.Catalog(), lib)
	for cfg, want := range map[string]int{"": 0, "0": 0, "10": 10, "250": 250, "6400": 6400} {
		spec, err := res("l", vmNode("vjunos-switch", map[string]string{"cpuLimitPct": cfg}))
		if err != nil || spec.CPULimitPct != want {
			t.Errorf("cpuLimitPct %q: %d %v", cfg, spec.CPULimitPct, err)
		}
	}
	spec, err := res("l", vmNode("vjunos-switch", nil))
	if err != nil || spec.CPULimitPct != 0 || spec.MinRAMMB != 5120 {
		t.Fatalf("varsayılan: %+v %v", spec, err)
	}
	for _, v := range []string{"9", "6401", "-5", "x", "1.5"} {
		_, err := res("l", vmNode("vjunos-switch", map[string]string{"cpuLimitPct": v}))
		if err == nil || !strings.Contains(err.Error(), "cpuLimitPct") || !strings.Contains(err.Error(), "10–6400") {
			t.Errorf("%q: hata %v", v, err)
		}
	}
}
