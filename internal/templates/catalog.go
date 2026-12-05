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

	asn, asl := ciscoGi("GigabitEthernet", "gi", 8)
	ftn, ftl := ciscoGi("GigabitEthernet", "gi", 8)
	ftn, ftl = append([]string{"diag0-0"}, ftn...), append([]string{"Diagnostic0/0"}, ftl...)
	n9n, n9l := numIfaces("eth1-%d", "Ethernet1/%d", 1, 16)
	xrn, xrl := numIfaces("gi0-0-0-%d", "GigabitEthernet0/0/0/%d", 0, 8)
	wcn, wcl := seqIfaces("gi", "GigabitEthernet", 1, 3)
	pan, pal := numIfaces("eth1-%d", "ethernet1/%d", 1, 8)
	ckn, ckl := seqIfaces("eth", "eth", 1, 7)
	arn, arl := seqIfaces("eth", "Ethernet", 1, 12)
	cxn, cxl := numIfaces("p1-1-%d", "1/1/%d", 1, 8)
	cen, cel := numIfaces("ge1-0-%d", "GE1/0/%d", 0, 12)
	nen, nel := numIfaces("e1-0-%d", "Ethernet1/0/%d", 0, 12)
	win, wil := seqIfaces("eth", "Ethernet", 0, 4)

	const juniperDL = "Juniper hesabınızla juniper.net'ten indirin; NetLab imaj dağıtmaz."
	const ciscoDL = "Cisco hesabınızla cisco.com'dan (veya lisanslı kaynağınızdan) edinin; NetLab imaj dağıtmaz."
	const paloDL = "Palo Alto Networks destek portalından (support.paloaltonetworks.com) edinin; NetLab imaj dağıtmaz."
	const checkpointDL = "Check Point UserCenter / support.checkpoint.com adresinden Gaia ISO'sunu indirin; NetLab imaj dağıtmaz."
	const aristaDL = "arista.com yazılım indirme sayfasından (hesap gerekir) vEOS-lab imajını indirin; NetLab imaj dağıtmaz."
	const arubaDL = "HPE Networking Support Portal / Aruba Developer Hub'dan AOS-CX Switch Simulator imajını indirin; NetLab imaj dağıtmaz."
	const huaweiDL = "Huawei destek sitesinden (support.huawei.com) ya da lisanslı kaynağınızdan edinin; NetLab imaj dağıtmaz."
	const msDL = "Microsoft Evaluation Center'dan (Windows Server deneme ISO'su) ya da lisanslı ISO'nuzu edinin; NetLab imaj dağıtmaz."
	const kvmNote = "İç içe sanallaştırma (KVM) gerekir."

	return []Template{
		{
			ID: "vjunos-switch", Vendor: "Juniper", Model: "vJunos-switch", Label: "vJunos-switch",
			Day0: "junos-usb", Day0Skeleton: skelJunos,
			Icon: "juniper-switch", Accept: []string{"qcow2"}, Match: re(`vjunos-?switch|vjunos-ex|vjunosswitch`),
			CPUs: 4, RAMMB: 5120, MinRAMMB: 5120, Machine: "pc", CPU: "host", DiskBus: "virtio", NICModel: "virtio-net-pci",
			NICs: 10, MgmtNIC: true, IfNames: jn, IfLabels: jl, MgmtLabel: "fxp0",
			SMBIOS:  []string{"type=1,product=VM-VEX"},
			Console: "serial", Consoles: []string{"serial"}, ReadyRegex: `login:`, RequiresKVM: true,
			LoginNote:    "root / parolasız (ilk girişte parola belirleyin)",
			BootNote:     "İlk açılış 5–10 dk; iç içe sanallaştırma gerekir",
			DownloadNote: juniperDL,
		},
		{
			ID: "vjunos-router", Vendor: "Juniper", Model: "vJunos-router", Label: "vJunos-router",
			Day0: "junos-usb", Day0Skeleton: skelJunos,
			Icon: "juniper-router", Accept: []string{"qcow2"}, Match: re(`vjunos-?router|vjunos-?mx`),
			CPUs: 4, RAMMB: 5120, MinRAMMB: 5120, Machine: "pc", CPU: "host", DiskBus: "virtio", NICModel: "virtio-net-pci",
			NICs: 10, MgmtNIC: true, IfNames: rn, IfLabels: rl, MgmtLabel: "fxp0",
			SMBIOS:  []string{"type=1,product=VM-VMX,family=lab"},
			Console: "serial", Consoles: []string{"serial"}, ReadyRegex: `login:`, RequiresKVM: true,
			LoginNote:    "root / parolasız (ilk girişte parola belirleyin)",
			BootNote:     "İlk açılış 5–10 dk; iç içe sanallaştırma gerekir",
			DownloadNote: juniperDL,
		},
		{
			ID: "vsrx", Vendor: "Juniper", Model: "vSRX", Label: "vSRX",
			Day0: "configdrive", Day0Skeleton: skelJunos,
			Icon: "juniper-firewall", Accept: []string{"qcow2"}, Match: re(`vsrx|junos-vsrx3`),
			CPUs: 2, RAMMB: 4096, MinRAMMB: 4096, Machine: "pc", CPU: "host", DiskBus: "virtio", NICModel: "virtio-net-pci",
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
			CPUs: 8, RAMMB: 32768, MinRAMMB: 16384, Machine: "pc", CPU: "host", DiskBus: "ide", NICModel: "e1000",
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
			Day0: "iosv-disk", Day0Skeleton: skelIOSv,
			Icon: "cisco-router", Accept: []string{"qcow2"}, Match: re(`^vios-|^iosv-`),
			CPUs: 1, RAMMB: 1024, Machine: "pc", DiskBus: "virtio", NICModel: "e1000",
			NICs: 8, MgmtNIC: false, IfNames: vn, IfLabels: vl,
			Console: "serial", Consoles: []string{"serial"}, ReadyRegex: `Press RETURN|>`,
			BootNote:     "Disk veriyolu virtio (EVE-NG gibi); doğrulanmadı.",
			DownloadNote: ciscoDL,
		},
		{
			ID: "cisco-iosvl2", Vendor: "Cisco", Model: "IOSvL2", Label: "Cisco IOSvL2",
			Day0: "iosv-disk", Day0Skeleton: skelIOSv,
			Icon: "cisco-switch", Accept: []string{"qcow2"}, Match: re(`vios_?l2|iosvl2`),
			CPUs: 1, RAMMB: 1024, Machine: "pc", DiskBus: "virtio", NICModel: "e1000",
			NICs: 8, MgmtNIC: false, IfNames: l2n, IfLabels: l2l,
			Console: "serial", Consoles: []string{"serial"}, ReadyRegex: `Press RETURN|>`,
			BootNote:     "Disk veriyolu virtio; doğrulanmadı.",
			DownloadNote: ciscoDL,
		},
		{
			ID: "cisco-c8000v", Vendor: "Cisco", Model: "Catalyst 8000V", Label: "Cisco C8000V",
			Day0: "iosxe-iso", Day0Skeleton: skelIOSXE,
			Icon: "cisco-router", Accept: []string{"qcow2", "iso"}, Match: re(`c8000v`),
			CPUs: 2, RAMMB: 4096, Machine: "pc", CPU: "host", DiskBus: "virtio", NICModel: "virtio-net-pci",
			NICs: 8, MgmtNIC: false, IfNames: cn, IfLabels: cl,
			Console: "serial", Consoles: []string{"serial"}, WebPort: 443, ReadyRegex: `Press RETURN|>`,
			BootNote:     "Seri konsollu (serial) imaj varyantı önerilir; doğrulanmadı.",
			DownloadNote: ciscoDL,
		},
		{
			ID: "cisco-asav", Vendor: "Cisco", Model: "ASAv", Label: "Cisco ASAv",
			Day0: "asav-iso", Day0Skeleton: skelASAv,
			Icon: "cisco-firewall", Accept: []string{"qcow2"}, Match: re(`^asav[-_]?\d`),
			CPUs: 1, RAMMB: 2048, Machine: "pc", DiskBus: "virtio", NICModel: "e1000",
			NICs: 8, MgmtNIC: true, IfNames: asn, IfLabels: asl, MgmtLabel: "Management0/0",
			Console: "serial", Consoles: []string{"serial", "vnc"}, WebPort: 443, ReadyRegex: `ciscoasa[>#]`, RequiresKVM: true,
			LoginNote:    "Kullanıcı yok; enable parolası boş",
			BootNote:     "İlk açılışta iki kez yeniden başlar (normal). Seri konsol boş kalırsa Grafik konsolu kullanın. ASDM için: http server enable / http 0.0.0.0 0.0.0.0 management",
			DownloadNote: ciscoDL,
		},
		{
			ID: "cisco-ftdv", Vendor: "Cisco", Model: "Secure Firewall Threat Defense Virtual (FTDv)", Label: "Cisco FTDv",
			Day0: "asav-iso", Day0Skeleton: skelFTDv,
			Icon: "cisco-firewall", Accept: []string{"qcow2", "vmdk"}, Match: re(`threat_defense_virtual|^ftdv`),
			CPUs: 4, RAMMB: 8192, Machine: "pc", CPU: "host", DiskBus: "ide", NICModel: "e1000",
			NICs: 9, MgmtNIC: true, IfNames: ftn, IfLabels: ftl, MgmtLabel: "Management0/0",
			Console: "serial", Consoles: []string{"serial", "vnc"}, WebPort: 443, ReadyRegex: `firepower login:`, RequiresKVM: true,
			LoginNote:    "admin / Admin123",
			BootNote:     "İlk açılış 15–30 dk. FDM (yerel web) ya da FMC ile yönetilir.",
			DownloadNote: ciscoDL,
		},
		{
			ID: "cisco-fmcv", Vendor: "Cisco", Model: "Secure Firewall Management Center Virtual (FMCv)", Label: "Cisco FMCv",
			Icon: "cisco-server", Accept: []string{"qcow2", "vmdk"}, Match: re(`management_center_virtual|^fmcv`),
			CPUs: 4, RAMMB: 32768, Machine: "pc", CPU: "host", DiskBus: "scsi", NICModel: "virtio-net-pci",
			NICs: 0, MgmtNIC: true, MgmtLabel: "eth0",
			Console: "serial", Consoles: []string{"serial", "vnc"}, WebPort: 443, ReadyRegex: `login:`, RequiresKVM: true,
			LoginNote:    "admin / Admin123",
			BootNote:     "İlk açılış 30–60 dk. 7.x için 28–32 GB RAM önerilir (doğrulanmadı).",
			DownloadNote: ciscoDL,
		},
		{
			ID: "cisco-n9kv", Vendor: "Cisco", Model: "Nexus 9000v", Label: "Cisco Nexus 9000v",
			Icon: "cisco-switch", Accept: []string{"qcow2"}, Match: re(`nexus9|n9kv|nxosv`),
			CPUs: 2, RAMMB: 8192, Machine: "q35", CPU: "host", DiskBus: "sata", NICModel: "e1000",
			NICs: 16, MgmtNIC: true, IfNames: n9n, IfLabels: n9l, MgmtLabel: "mgmt0", Firmware: "uefi",
			Console: "serial", Consoles: []string{"serial"}, ReadyRegex: `login:|switch\(boot\)#|loader >`, RequiresKVM: true,
			LoginNote:    "admin / parolasız (ilk girişte POAP'ı iptal edin: yes)",
			BootNote:     "Açılış 5–10 dk. UEFI firmware (OVMF) gerekir. Makine tipi q35 doğrulanmadı.",
			DownloadNote: ciscoDL,
		},
		{
			ID: "cisco-xrv9k", Vendor: "Cisco", Model: "IOS XRv 9000", Label: "Cisco XRv 9000",
			Day0: "iosxr-iso", Day0Skeleton: skelIOSXR,
			Icon: "cisco-router", Accept: []string{"qcow2", "iso"}, Match: re(`xrv9k|xrv-9k|iosxrv9000`),
			CPUs: 4, RAMMB: 16384, Machine: "pc", CPU: "host", DiskBus: "ide", NICModel: "virtio-net-pci",
			NICs: 8, MgmtNIC: true, ReservedNICs: 2, IfNames: xrn, IfLabels: xrl, MgmtLabel: "MgmtEthernet0/RP0/CPU0/0",
			Console: "serial", Consoles: []string{"serial"}, ReadyRegex: `RP/0/RP0/CPU0:.*#|Username:|login:`, RequiresKVM: true,
			LoginNote:    "İlk açılışta root kullanıcı oluşturulur",
			BootNote:     "Açılış 10–15 dk. NIC0 yönetim; NIC1 ve NIC2 kontrol/geliştirici için ayrılmıştır (bağlantısız, kullanılmaz).",
			DownloadNote: ciscoDL,
		},
		{
			ID: "cisco-c9800cl", Vendor: "Cisco", Model: "Catalyst 9800-CL (WLC)", Label: "Cisco C9800-CL",
			Day0: "iosxe-iso", Day0Skeleton: skelIOSXE,
			Icon: "cisco-wlc", Accept: []string{"qcow2", "iso"}, Match: re(`c9800-?cl|C9800-CL`),
			CPUs: 4, RAMMB: 8192, Machine: "pc", CPU: "host", DiskBus: "virtio", NICModel: "virtio-net-pci",
			NICs: 3, MgmtNIC: false, IfNames: wcn, IfLabels: wcl,
			Console: "serial", Consoles: []string{"serial"}, WebPort: 443, ReadyRegex: `Press RETURN|(?m)^[A-Za-z0-9_.-]+[>#]\s*$`, RequiresKVM: true,
			BootNote:     "Gi1 genelde yönetim olarak kullanılır; web kurulum sihirbazı 443'te (doğrulanmadı).",
			DownloadNote: ciscoDL,
		},
		{
			ID: "paloalto-vm", Vendor: "Palo Alto", Model: "VM-Series", Label: "Palo Alto VM-Series",
			Day0: "panos-iso", Day0Skeleton: skelPANOS,
			Icon: "paloalto", Accept: []string{"qcow2"}, Match: re(`^pa-vm|pa_vm`),
			CPUs: 2, RAMMB: 6656, Machine: "pc", CPU: "host", DiskBus: "virtio", NICModel: "virtio-net-pci",
			NICs: 8, MgmtNIC: true, IfNames: pan, IfLabels: pal, MgmtLabel: "management",
			Console: "serial", Consoles: []string{"serial"}, WebPort: 443, ReadyRegex: `PA-VM login:|login:`, RequiresKVM: true,
			LoginNote:    "admin / admin (ilk girişte değiştirilir)",
			BootNote:     "Açılış 10+ dk; yönetim IP'si varsayılan DHCP. 2 CPU / 6656 MB (VM-50 en düşük) doğrulanmadı.",
			DownloadNote: paloDL,
		},
		{
			ID: "checkpoint-gaia", Vendor: "Check Point", Model: "Gaia (Security Gateway / Management)", Label: "Check Point Gaia",
			Icon: "checkpoint", Accept: []string{"iso"}, Match: re(`check[-_ ]?point|gaia.*\.iso|^ckp`),
			CPUs: 4, RAMMB: 8192, DiskGB: 100, Machine: "pc", CPU: "host", DiskBus: "ide", NICModel: "e1000",
			NICs: 7, MgmtNIC: true, IfNames: ckn, IfLabels: ckl, MgmtLabel: "eth0",
			Console: "vnc", Consoles: []string{"vnc", "serial"}, InstallFromISO: true, WebPort: 443, ReadyRegex: `login:`, RequiresKVM: true,
			LoginNote:    "Kurulumda belirlediğiniz admin parolası",
			BootNote:     "ISO'dan kurulum (grafik konsol), ardından web ile First Time Wizard.",
			DownloadNote: checkpointDL,
		},
		{
			ID: "arista-veos", Vendor: "Arista", Model: "vEOS-lab", Label: "Arista vEOS",
			Icon: "arista", Accept: []string{"vmdk", "qcow2"}, Match: re(`(^|[^a-z])veos`),
			CPUs: 1, RAMMB: 2048, Machine: "pc", CPU: "host", DiskBus: "ide", NICModel: "e1000",
			NICs: 12, MgmtNIC: true, IfNames: arn, IfLabels: arl, MgmtLabel: "Management1",
			Console: "serial", Consoles: []string{"serial"}, ReadyRegex: `login:`, RequiresKVM: false,
			LoginNote:    "admin / parolasız",
			BootNote:     "vEOS ile birlikte Aboot ISO'su da gerekebilir (eski sürümler) — doğrulanmadı; ZTP'yi iptal etmek için 'zerotouch cancel'.",
			DownloadNote: aristaDL,
		},
		{
			ID: "aruba-cx", Vendor: "HPE Aruba", Model: "AOS-CX Switch Simulator", Label: "Aruba AOS-CX",
			Icon: "aruba", Accept: []string{"ova", "vmdk", "qcow2"}, Match: re(`arubaos-cx|aos-?cx|cx_simulator|^arubaoscx`),
			CPUs: 2, RAMMB: 4096, Machine: "pc", CPU: "host", DiskBus: "virtio", NICModel: "e1000",
			NICs: 8, MgmtNIC: true, IfNames: cxn, IfLabels: cxl, MgmtLabel: "mgmt",
			Console: "serial", Consoles: []string{"serial"}, WebPort: 443, ReadyRegex: `login:`, RequiresKVM: true,
			LoginNote:    "admin / parolasız",
			BootNote:     "Disk veriyolu (virtio), NIC modeli ve açılış süresi doğrulanmadı.",
			DownloadNote: arubaDL,
		},
		{
			ID: "huawei-ce12800", Vendor: "Huawei", Model: "CloudEngine CE12800", Label: "Huawei CE12800",
			Icon: "huawei-switch", Accept: []string{"qcow2"}, Match: re(`ce12800|ce-12800`),
			CPUs: 2, RAMMB: 2048, Machine: "pc", CPU: "host", DiskBus: "ide", NICModel: "e1000",
			NICs: 12, MgmtNIC: false, IfNames: cen, IfLabels: cel,
			Console: "serial", Consoles: []string{"serial"}, ReadyRegex: `<HUAWEI>|Username:|login:`, RequiresKVM: true,
			BootNote:     "Değerler GNS3 tanımından alındı; doğrulanmadı.",
			DownloadNote: huaweiDL,
		},
		{
			ID: "huawei-ne40e", Vendor: "Huawei", Model: "NetEngine NE40E", Label: "Huawei NE40E",
			Icon: "huawei-router", Accept: []string{"qcow2"}, Match: re(`(^|[^a-z0-9])ne40e`),
			CPUs: 2, RAMMB: 2048, Machine: "pc", CPU: "host", DiskBus: "ide", NICModel: "e1000",
			NICs: 12, MgmtNIC: false, IfNames: nen, IfLabels: nel,
			Console: "serial", Consoles: []string{"serial"}, ReadyRegex: `<HUAWEI>|Username:|login:`, RequiresKVM: true,
			BootNote:     "Değerler GNS3 tanımından alındı; doğrulanmadı.",
			DownloadNote: huaweiDL,
		},
		{
			ID: "windows", Vendor: "Microsoft", Model: "Windows (Server / masaüstü)", Label: "Windows",
			Icon: "windows", Accept: []string{"iso", "qcow2", "vmdk"},
			Match: re(`(^|[^a-z])win(dows)?[-_ ]?(server|10|11|20\d\d)|^(en|tr)[-_].*windows|SERVER_EVAL`),
			CPUs:  2, RAMMB: 4096, DiskGB: 60, Machine: "q35", CPU: "host", DiskBus: "sata", NICModel: "e1000e",
			NICs: 4, MgmtNIC: false, IfNames: win, IfLabels: wil,
			Console: "vnc", Consoles: []string{"vnc"}, InstallFromISO: true, RequiresKVM: true,
			LoginNote:    "Kurulumda belirlediğiniz parola",
			BootNote:     "Windows 11 desteklenmez (UEFI + TPM gerekir); Server 2019/2022 ve Windows 10 kullanın. Kurulum 20–40 dk.",
			DownloadNote: msDL,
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
			Day0: "configdrive", Day0Skeleton: skelFortiGate,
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
			Day0: "nocloud", Day0Skeleton: skelNoCloud,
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
