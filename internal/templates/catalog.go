package templates

import "regexp"

func re(s string) *regexp.Regexp { return regexp.MustCompile("(?i)" + s) }

func builtin() []Template {
	jn, jl := junosIfaces(10)
	rn, rl := junosIfaces(10)
	sn, sl := junosIfaces(8)
	jsn, jsl := seqIfaces("eth", "eth", 1, 3)
	isn, isl := seqIfaces("gi", "GigabitEthernet", 1, 3)
	vn, vl := ciscoGi("GigabitEthernet", "gi", 8)
	l2n, l2l := ciscoGi("Gi", "gi", 8)
	cn, cl := seqIfaces("gi", "GigabitEthernet", 1, 8)
	mn, ml := seqIfaces("ether", "ether", 1, 8)
	fn, fl := seqIfaces("port", "port", 1, 8)
	gn, gl := seqIfaces("eth", "eth", 0, 4)

	const juniperDL = "Juniper hesabınızla juniper.net'ten indirin; NetLab imaj dağıtmaz."
	const ciscoDL = "Cisco hesabınızla cisco.com'dan (veya lisanslı kaynağınızdan) edinin; NetLab imaj dağıtmaz."
	const kvmNote = "İç içe sanallaştırma (KVM) gerekir."

	return []Template{
		{
			ID: "vjunos-switch", Vendor: "Juniper", Model: "vJunos-switch", Label: "vJunos-switch",
			Icon: "juniper-switch", Accept: []string{"qcow2"}, Match: re(`vjunos-?switch|vjunos-ex|vjunosswitch`),
			CPUs: 4, RAMMB: 5120, Machine: "pc", CPU: "host", DiskBus: "virtio", NICModel: "virtio-net-pci",
			NICs: 10, MgmtNIC: true, IfNames: jn, IfLabels: jl, MgmtLabel: "fxp0",
			SMBIOS:  []string{"type=1,product=VM-VEX"},
			Console: "serial", Consoles: []string{"serial"}, ReadyRegex: `login:`, RequiresKVM: true,
			LoginNote:    "root / parolasız (ilk girişte parola belirleyin)",
			BootNote:     "İlk açılış 5–10 dk; iç içe sanallaştırma gerekir",
			DownloadNote: juniperDL,
		},
		{
			ID: "vjunos-router", Vendor: "Juniper", Model: "vJunos-router", Label: "vJunos-router",
			Icon: "juniper-router", Accept: []string{"qcow2"}, Match: re(`vjunos-?router|vjunos-?mx`),
			CPUs: 4, RAMMB: 5120, Machine: "pc", CPU: "host", DiskBus: "virtio", NICModel: "virtio-net-pci",
			NICs: 10, MgmtNIC: true, IfNames: rn, IfLabels: rl, MgmtLabel: "fxp0",
			SMBIOS:  []string{"type=1,product=VM-VMX,family=lab"},
			Console: "serial", Consoles: []string{"serial"}, ReadyRegex: `login:`, RequiresKVM: true,
			LoginNote:    "root / parolasız (ilk girişte parola belirleyin)",
			BootNote:     "İlk açılış 5–10 dk; iç içe sanallaştırma gerekir",
			DownloadNote: juniperDL,
		},
		{
			ID: "vsrx", Vendor: "Juniper", Model: "vSRX", Label: "vSRX",
			Icon: "juniper-firewall", Accept: []string{"qcow2"}, Match: re(`vsrx|junos-vsrx3`),
			CPUs: 2, RAMMB: 4096, Machine: "pc", CPU: "host", DiskBus: "virtio", NICModel: "virtio-net-pci",
			NICs: 8, MgmtNIC: true, IfNames: sn, IfLabels: sl, MgmtLabel: "fxp0",
			Console: "serial", Consoles: []string{"serial"}, WebPort: 443, ReadyRegex: `login:`, RequiresKVM: true,
			LoginNote:    "root / parolasız; J-Web https://<mgmt-ip> (doğrulanmadı)",
			BootNote:     "İlk açılış birkaç dk sürer; " + kvmNote + " Varsayılanlar doğrulanmadı.",
			DownloadNote: juniperDL,
		},
		// NOT: RequiresKVM=false olup CPU="host" olan şablonlar (junos-space) KVM yokken
		// qemurt'ın "-cpu host" yerine "max" koymasına (TCG) dayanır.
		{
			ID: "junos-space", Vendor: "Juniper", Model: "Junos Space", Label: "Junos Space",
			Icon: "juniper-mgmt", Accept: []string{"qcow2", "ova", "vmdk"}, Match: re(`(^|[^a-z])space-?\d|junos-?space`),
			CPUs: 8, RAMMB: 32768, Machine: "pc", CPU: "host", DiskBus: "ide", NICModel: "e1000",
			NICs: 3, MgmtNIC: true, IfNames: jsn, IfLabels: jsl, MgmtLabel: "eth0",
			Console: "vnc", Consoles: []string{"vnc", "serial"}, WebPort: 443, RequiresKVM: false,
			LoginNote:    "admin / abc123 (ilk açılışta değiştirilir)",
			BootNote:     "Kurulum sihirbazı konsolda; 30+ dk; 32 GB RAM önerilir. Makine/CPU değerleri doğrulanmadı.",
			DownloadNote: juniperDL,
		},
		{
			ID: "cisco-ise", Vendor: "Cisco", Model: "ISE", Label: "Cisco ISE",
			Icon: "cisco-server", Accept: []string{"iso"}, Match: re(`^ise-.*\.iso$|cisco-ise`),
			CPUs: 4, RAMMB: 16384, DiskGB: 300, Machine: "q35", CPU: "host", DiskBus: "virtio", NICModel: "virtio-net-pci",
			NICs: 3, MgmtNIC: true, IfNames: isn, IfLabels: isl, MgmtLabel: "GigabitEthernet0",
			SMBIOS:  []string{"type=1,product=KVM"},
			Console: "vnc", Consoles: []string{"vnc", "serial"}, InstallFromISO: true, WebPort: 443,
			BootNote:     "ISO'dan kurulum 45–90 dk; setup sihirbazı (hostname, IP, DNS, NTP)",
			DownloadNote: ciscoDL,
		},
		{
			ID: "cisco-iosv", Vendor: "Cisco", Model: "IOSv", Label: "Cisco IOSv",
			Icon: "cisco-router", Accept: []string{"qcow2"}, Match: re(`^vios-|^iosv-`),
			CPUs: 1, RAMMB: 1024, Machine: "pc", DiskBus: "virtio", NICModel: "e1000",
			NICs: 8, MgmtNIC: false, IfNames: vn, IfLabels: vl,
			Console: "serial", Consoles: []string{"serial"}, ReadyRegex: `Press RETURN|>`,
			BootNote:     "Disk veriyolu virtio (EVE-NG gibi); doğrulanmadı.",
			DownloadNote: ciscoDL,
		},
		{
			ID: "cisco-iosvl2", Vendor: "Cisco", Model: "IOSvL2", Label: "Cisco IOSvL2",
			Icon: "cisco-switch", Accept: []string{"qcow2"}, Match: re(`vios_?l2|iosvl2`),
			CPUs: 1, RAMMB: 1024, Machine: "pc", DiskBus: "virtio", NICModel: "e1000",
			NICs: 8, MgmtNIC: false, IfNames: l2n, IfLabels: l2l,
			Console: "serial", Consoles: []string{"serial"}, ReadyRegex: `Press RETURN|>`,
			BootNote:     "Disk veriyolu virtio; doğrulanmadı.",
			DownloadNote: ciscoDL,
		},
		{
			ID: "cisco-c8000v", Vendor: "Cisco", Model: "Catalyst 8000V", Label: "Cisco C8000V",
			Icon: "cisco-router", Accept: []string{"qcow2", "iso"}, Match: re(`c8000v`),
			CPUs: 2, RAMMB: 4096, Machine: "pc", CPU: "host", DiskBus: "virtio", NICModel: "virtio-net-pci",
			NICs: 8, MgmtNIC: false, IfNames: cn, IfLabels: cl,
			Console: "serial", Consoles: []string{"serial"}, WebPort: 443, ReadyRegex: `Press RETURN|>`,
			BootNote:     "Seri konsollu (serial) imaj varyantı önerilir; doğrulanmadı.",
			DownloadNote: ciscoDL,
		},
		{
			ID: "mikrotik-chr", Vendor: "MikroTik", Model: "CHR", Label: "MikroTik CHR",
			Icon: "mikrotik", Accept: []string{"img", "vmdk", "qcow2"}, Match: re(`^chr-`),
			CPUs: 1, RAMMB: 256, Machine: "pc", DiskBus: "virtio", NICModel: "virtio-net-pci",
			NICs: 8, MgmtNIC: false, IfNames: mn, IfLabels: ml,
			Console: "serial", Consoles: []string{"serial"}, WebPort: 80, ReadyRegex: `MikroTik Login:|login:`,
			LoginNote:    "admin / parolasız",
			DownloadNote: "mikrotik.com/download adresinden Cloud Hosted Router imajını indirin; NetLab imaj dağıtmaz.",
		},
		{
			ID: "fortigate", Vendor: "Fortinet", Model: "FortiGate-VM", Label: "FortiGate",
			Icon: "fortinet", Accept: []string{"qcow2"}, Match: re(`fortios|fgt_vm|fortigate`),
			CPUs: 1, RAMMB: 2048, Machine: "pc", CPU: "host", DiskBus: "virtio", NICModel: "virtio-net-pci",
			NICs: 8, MgmtNIC: false, IfNames: fn, IfLabels: fl, MgmtLabel: "port1",
			Console: "serial", Consoles: []string{"serial"}, WebPort: 443, ReadyRegex: `login:`,
			LoginNote:    "admin / parolasız",
			BootNote:     "port1 yönetim için kullanılabilir; değerler doğrulanmadı.",
			DownloadNote: "Fortinet destek portalından (support.fortinet.com) indirin; NetLab imaj dağıtmaz.",
		},
		{
			ID: "generic-linux", Vendor: "Genel", Model: "Linux / diğer", Label: "Linux VM",
			Icon: "vm", Accept: []string{"qcow2", "iso", "img", "raw"},
			Match: re(`(^|[^a-z])(alpine|ubuntu|debian|rocky|alma|cirros|fedora|centos)`),
			CPUs:  1, RAMMB: 512, DiskGB: 8, Machine: "pc", CPU: "host", DiskBus: "virtio", NICModel: "virtio-net-pci",
			NICs: 4, MgmtNIC: false, IfNames: gn, IfLabels: gl,
			Console: "serial", Consoles: []string{"serial", "vnc"}, ReadyRegex: `login:`,
			LoginNote:    "Dağıtıma göre değişir (Alpine ISO: root, parolasız)",
			BootNote:     "ISO ise canlı sistem açılır (kalıcı kurulum için setup-alpine vb.); konsol serial/VNC.",
			DownloadNote: "Dağıtımın kendi sitesinden (alpinelinux.org, ubuntu.com, debian.org vb.) indirin; NetLab imaj dağıtmaz.",
		},
	}
}
