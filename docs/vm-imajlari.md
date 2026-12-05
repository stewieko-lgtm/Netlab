# VM imajları ve VM cihazlar

NetLab konteyner cihazların yanında gerçek sanal makine (VM) imajlarını da çalıştırır: Juniper vJunos, Cisco IOSv /
C8000v / ISE / ASAv / FTDv / FMCv / Nexus 9000v / XRv 9000 / C9800-CL, Palo Alto VM-Series, Check Point Gaia,
Arista vEOS, Aruba AOS-CX, Huawei CE12800 / NE40E, MikroTik CHR, FortiGate, Windows ve genel Linux. **NetLab hiçbir üretici imajı dağıtmaz.** İmajları kendi
hesabınızla, lisans koşullarına uygun olarak indirip İmajlar sayfasından yüklersiniz.

## 1. Desteklenen şablonlar

Önerilen değerler şablonun varsayılanlarıdır; düğüm özelliklerinden (Inspector) CPU ve RAM değiştirilebilir.
"Doğrulanmadı" işaretli değerler üretici belgelerine göre girilmiştir ve gerçek imajla denenmemiştir.

| Marka | Model | Dosya türü | CPU / RAM / Disk | Konsol | Web portu | Giriş notu | Nereden (kendi hesabınızla) |
|---|---|---|---|---|---|---|---|
| Juniper | vJunos-switch | qcow2 | 4 / 5 GB / imajdan | seri | - | root, parolasız | juniper.net |
| Juniper | vJunos-router | qcow2 | 4 / 5 GB / imajdan | seri | - | root, parolasız | juniper.net |
| Juniper | vSRX | qcow2 | 2 / 4 GB / imajdan | seri | 443 (J-Web) | root, parolasız (doğrulanmadı) | juniper.net |
| Juniper | Junos Space | qcow2, ova, vmdk | 8 / 32 GB / imajdan | VNC (sihirbaz), seri | 443 | admin / abc123 (ilk açılışta değişir) | juniper.net |
| Cisco | ISE | iso | 4 / 16 GB / 300 GB | VNC, seri | 443 | kurulum sihirbazında belirlenir | cisco.com |
| Cisco | IOSv | qcow2 | 1 / 1 GB / imajdan | seri | - | parolasız (doğrulanmadı) | cisco.com |
| Cisco | IOSvL2 | qcow2 | 1 / 1 GB / imajdan | seri | - | parolasız (doğrulanmadı) | cisco.com |
| Cisco | Catalyst 8000V | qcow2, iso | 2 / 4 GB / imajdan | seri | 443 | doğrulanmadı | cisco.com |
| Cisco | ASAv | qcow2 | 1 / 2 GB / imajdan | seri, VNC | 443 (ASDM) | kullanıcı yok; enable parolası boş | cisco.com |
| Cisco | Secure Firewall Threat Defense Virtual (FTDv) | qcow2, vmdk | 4 / 8 GB / imajdan | seri, VNC | 443 (FDM) | admin / Admin123 | cisco.com |
| Cisco | Secure Firewall Management Center Virtual (FMCv) | qcow2, vmdk | 4 / 32 GB / imajdan | seri, VNC | 443 | admin / Admin123 | cisco.com |
| Cisco | Nexus 9000v | qcow2 | 2 / 8 GB / imajdan | seri | - | admin / parolasız (POAP'ı iptal edin) | cisco.com |
| Cisco | IOS XRv 9000 | qcow2, iso | 4 / 16 GB / imajdan | seri | - | ilk açılışta root kullanıcı oluşturulur | cisco.com |
| Cisco | Catalyst 9800-CL (WLC) | qcow2, iso | 4 / 8 GB / imajdan | seri | 443 (doğrulanmadı) | doğrulanmadı | cisco.com |
| Palo Alto | VM-Series | qcow2 | 2 / 6,5 GB / imajdan (doğrulanmadı) | seri | 443 | admin / admin (ilk girişte değişir) | support.paloaltonetworks.com |
| Check Point | Gaia (Security Gateway / Management) | iso | 4 / 8 GB / 100 GB | VNC, seri | 443 | kurulumda belirlenir | support.checkpoint.com |
| Arista | vEOS-lab | vmdk, qcow2 | 1 / 2 GB / imajdan | seri | - | admin / parolasız | arista.com |
| HPE Aruba | AOS-CX Switch Simulator | ova, vmdk, qcow2 | 2 / 4 GB / imajdan | seri | 443 | admin / parolasız (doğrulanmadı) | HPE/Aruba portalı |
| Huawei | CloudEngine CE12800 | qcow2 | 2 / 2 GB / imajdan | seri | - | doğrulanmadı | support.huawei.com |
| Huawei | NetEngine NE40E | qcow2 | 2 / 2 GB / imajdan | seri | - | doğrulanmadı | support.huawei.com |
| Microsoft | Windows (Server / masaüstü) | iso, qcow2, vmdk | 2 / 4 GB / 60 GB | VNC | - | kurulumda belirlenir | Microsoft Evaluation Center |
| MikroTik | CHR | img, vmdk, qcow2 | 1 / 256 MB / imajdan | seri | 80 | admin / parolasız | mikrotik.com/download |
| Fortinet | FortiGate-VM | qcow2 | 1 / 2 GB / imajdan | seri | 443 | admin / parolasız | support.fortinet.com |
| Genel | Linux / diğer | qcow2, iso, img, raw | 1 / 512 MB / 8 GB | seri, VNC | - | dağıtıma göre (Alpine ISO: root, parolasız) | dağıtımın kendi sitesi |

Notlar:

- **Linux / diğer** ISO ise canlı sistem açılır; diske kalıcı kurulum için dağıtımın kurulum aracını (ör. Alpine'de
  `setup-alpine`) kullanın. Disk 8 GB varsayılandır.
- Cisco ISE ISO'dan kurulur (45-90 dk, 16 GB RAM, 300 GB seyrek disk). Junos Space kurulum sihirbazı konsoldadır;
  30+ dakika sürer.
- **Windows:** Windows 11 desteklenmez (UEFI + TPM gerekir); Windows Server 2019/2022 ve Windows 10 kullanın.
  ISO'dan kurulum 20-40 dk sürer, kurulum grafik (VNC) konsoldadır.
- **Check Point Gaia** ISO'dan kurulur (grafik konsol); ardından web arayüzünde First Time Wizard çalıştırılır.
- **XRv 9000:** ilk NIC yönetimdir; sonraki iki NIC kontrol/geliştirici içindir ve bağlantısız bırakılır (arayüz olarak
  görünmez). Veri arayüzleri `GigabitEthernet0/0/0/0` ile başlar.
- **Nokia SR Linux** bir konteyner imajıdır (VM değil); ileride Docker cihazı olarak eklenecek.
- Yeni şablonlardaki çoğu değer GNS3 registry tanımlarından alınmıştır; "doğrulanmadı" işaretli olanlar gerçek imajla
  denenmemiştir.
- İmajı olmayan şablon paletinde pasif (soluk) görünür.

## 2. İmajlar sayfası

Üst çubuktaki **İmajlar** sayfasında:

1. **Sürükle-bırak:** imaj dosyasını (qcow2, vmdk, img, raw, iso, ova) sayfaya bırakın. Dosya 16 MB'lık parçalarla
   yüklenir; ilerleme çubuğu görünür.
2. **Devam etme:** bağlantı koparsa ya da sekmeyi kapatırsanız aynı dosyayı yeniden bırakın; yükleme kaldığı
   yerden sürer (sunucudaki offset sorgulanır).
3. **İşleme:** yükleme bitince sunucu SHA-256 hesaplar, `qemu-img info` ile türü tanır, ISO'yu ayırt eder, OVA'yı
   qcow2'ye çevirir. Başka bir imaja bağlı (backing-file'lı) qcow2 güvenlik nedeniyle reddedilir.
4. **Şablon atama:** dosya adından şablon önerilir (ör. `vJunos-switch-23.2R1.14.qcow2` → vJunos-switch). Önerilen
   yanlışsa listeden değiştirin. Şablon atanana kadar imaj kullanılamaz.
5. **Sürüm:** isteğe bağlı sürüm etiketi (ör. `23.2R1`) girin; aynı şablonun birden çok imajı varsa Inspector'dan
   hangisinin kullanılacağını seçersiniz (varsayılan: en yenisi).

Bir lab'da kullanılan imaj silinemez; önce o lab'ı silin veya düğümden kaldırın.

## 3. Sunucu gereksinimleri

- **qemu-system-x86, qemu-utils, ovmf** (`install.sh` kurar), `/dev/kvm`, yeterli RAM ve boş disk.
- **KVM (donanım sanallaştırma) önemlidir.** KVM yoksa NetLab TCG (yazılım emülasyonu) ile çalışır: açılış dakikalar
  yerine çok daha uzun sürer ve Juniper vJunos / vSRX çalışmaz. Alpine gibi küçük Linux imajları TCG'de yaklaşık
  1,5 dk'da açılır.
- NetLab'ın kendisi sanal bir sunucuda çalışıyorsa **iç içe (nested) sanallaştırma** açılmalıdır:
  - **VMware Workstation / ESXi:** VM kapalıyken Processors → **Virtualize Intel VT-x/EPT or AMD-V/RVI**
    ("Expose hardware assisted virtualization to the guest OS") kutusunu işaretleyin
    ([ayrıntı](vmware-hazirlik.md#3-sanallaştırmayı-açın-aşama-2-için-şimdilik-isteğe-bağlı)).
  - **Proxmox:** VM'in CPU türünü `host` yapın (`qm set <vmid> --cpu host`).
  - **KVM/libvirt (ana makine):** `kvm_intel` (AMD'de `kvm_amd`) modülünü `nested=1` ile yükleyin:
    `echo 'options kvm_intel nested=1' | sudo tee /etc/modprobe.d/kvm-nested.conf`, ardından modülü yeniden
    yükleyin ya da yeniden başlatın; konuk CPU modu `host-passthrough` olmalıdır.
- **Kontrol:** `sudo netlab doctor` `/dev/kvm` ve nested durumunu, qemu araçlarını ve boş alanı denetler.
- **RAM:** Deploy öncesinde toplam VM RAM'i sınırı (boş bellek × 0,9 × `vm.ramOvercommit`; varsayılan aşırı tahsis 1.0)
  aşıyorsa lab başlatılmaz ve hata mesajı gerekli/boş/sınır değerlerini gösterir.
- **Üç kat iç içe uyarı:** vJunos-switch/router kendi içinde ayrıca bir VM (Junos'un Linux üstünde çalışan
  sanal Routing Engine / PFE'si) çalıştırır. Windows (VMware) → Ubuntu (NetLab) → vJunos zinciri üç kat iç içe
  sanallaştırmadır; çok yavaş olabilir ve kararsızdır. Mümkünse NetLab'ı çıplak donanımda veya nested'ı doğrudan
  destekleyen bir sunucuda çalıştırın.
- **Kaynak uyarısı:** Cisco ISE (16 GB RAM, 300 GB disk) ve Junos Space (32 GB RAM) çok ağırdır; küçük bir
  laboratuvar sunucusunda tek başına bile sığmayabilir. Diğer cihazlarla birlikte açmadan önce RAM'inizi hesaplayın.
- **Çok VM ve bellek tasarrufu:** KSM, zram, RAM aşırı tahsisi ve sıralı açılış için
  [kullanım kılavuzu, bölüm 22–25](kullanim.md#22-kaynak-ayarları-ve-cpu-tavanı).
- İmajlar `/var/lib/netlab` altında saklanır; VM başına oluşan qcow2 katmanı lab silinince kaldırılır.

### Önerilen en az RAM

RAM bu değerlerin altına düşürülürse Inspector'da sarı uyarı çıkar ve lab uyarılarına yazılır; lab engellenmez, ancak
cihaz açılmayabilir.

| Şablon | Önerilen en az RAM |
|---|---|
| vJunos-switch | 5 GB (5120 MB) |
| vJunos-router | 5 GB (5120 MB) |
| vSRX | 4 GB (4096 MB) |
| Junos Space | 16 GB (16384 MB; şablon varsayılanı 32 GB) |

Diğer şablonlarda en az değer tanımlı değildir. Örnek hesap: [kullanım, bölüm 25](kullanim.md#25-örnek-hesap-23-vjunos-switch--junos-space).

### UEFI gerektiren cihazlar

Nexus 9000v gibi bazı cihazlar BIOS yerine UEFI firmware ister. NetLab bunun için **OVMF** kullanır (`ovmf` paketi;
`install.sh` kurar, elle: `sudo apt install ovmf`). Salt okunur kod dosyası `/usr/share/OVMF/OVMF_CODE_4M.fd`
(yoksa `OVMF_CODE.fd`), yazılabilir değişken deposu ise her VM için dizinine kopyalanan `OVMF_VARS.fd`'dir; böylece
UEFI ayarları VM'e özeldir ve lab silinince kaldırılır. OVMF yoksa VM oluşturulurken açık bir hata verilir;
`sudo netlab doctor` eksikliği uyarır.

### FTDv'yi FMC'ye bağlama

FTDv ve FMCv'yi aynı lab'a koyun ve ikisini de başlatın (FMCv'nin açılışı 30-60 dk, FTDv'nin 15-30 dk sürebilir).
Her iki düğümün yönetim IP'leri Inspector'da görünür (aynı yönetim ağındadırlar, ek bağlantı gerekmez). FTD konsolunda
(`admin / Admin123`) ilk kurulum sorularını yanıtlayıp şunu çalıştırın:

```
configure manager add <FMC-IP> <anahtar>
```

`<anahtar>` FMC'de cihaz eklerken belirlediğiniz kayıt anahtarıdır (FMC web arayüzü: Devices → Device Management →
Add → Device). FTD'yi FMC yerine yerel FDM ile yönetmek isterseniz bu adım gerekmez.

## 4. Yönetim ağı ve web arayüzü

Yönetim arayüzü (mgmt) olan şablonlarda (vJunos, vSRX, Junos Space, ISE) NetLab lab başına otomatik bir yönetim
ağı kurar:

- Her lab `172.30.x.0/24` aralığından bir alt ağ alır; bu ağ NAT'lıdır, VM'ler İnternet'e çıkabilir.
- VM'in yönetim arayüzüne IP, DHCP rezervasyonuyla **otomatik** verilir; elle ayar gerekmez.
- Düğümü seçince **Inspector** panelinde yönetim IP'si görünür.
- Web portu tanımlı cihazlarda (vSRX, Junos Space, ISE, CHR, FortiGate, C8000V) Inspector'daki
  **Web arayüzünü aç** düğmesi, LAN'dan erişilebilir bir portu VM'in web portuna yönlendirir (TCP proxy) ve
  yeni sekmede açar.
- Cihazlar kendinden imzalı sertifika kullanır: tarayıcının **sertifika uyarısını** kabul etmeniz gerekir
  ("Gelişmiş" → "Devam et").
- Proxy portları **40000-40099** aralığındandır. Sunucuda UFW açıksa bu aralığı LAN'ınıza açın:
  `sudo ufw allow from <yerel-ağ>/24 to any port 40000:40099 proto tcp`.

Yönetim arayüzü olmayan şablonlar (IOSv, CHR, C8000V, FortiGate, genel Linux) yalnızca lab linkleriyle ağa bağlanır;
yönetim için bir arayüzünü ayrı bir PC/anahtara bağlayıp o ağdan erişin.

## 5. Konsollar

- **Seri konsol:** düğüme çift tıklayın; xterm.js ile açılır. Birden çok sekme aynı konsolu paylaşır. VM "Açılıyor…" durumundayken bile açılabilir; takılma teşhisi için
  ilk bakılacak yerdir.
- **Grafik konsol (VNC):** ISE ve Junos Space gibi sihirbazlı kurulumlarda ya da genel Linux'ta, konsol türünü
  Inspector'dan **VNC** seçin; tarayıcıda noVNC ile grafik konsol açılır (ek istemci gerekmez).

## 6. VM day-0 yapılandırması

Düğümün Day-0 alanı doluysa ve şablon destekliyorsa NetLab metni (`{{.Hostname}}`, `{{.MgmtIP}}`,
`{{range .Interfaces}}` ... alanlarıyla) işler, küçük bir yapılandırma medyası üretir ve VM'e **salt okunur**
ek sürücü olarak takar. Medya `<vms>/<lab>/<düğüm>/day0/` altındadır (düğümle birlikte silinir) ve her
başlatmada yeniden üretilir. Araçlar: `genisoimage` (ISO), `dosfstools` + `mtools` (FAT);
`netlab install` bunları kurar, `netlab doctor` denetler. Araç eksikse ya da şablon desteklemiyorsa
deploy bozulmaz, uyarı verilir ve medya takılmaz.

**Önemli:** Kalıcı diskli VM'ler (overlay diski korunur) day-0'ı çoğunlukla yalnızca **ilk açılışta**
uygular; sonraki başlatmalarda konuk işletim sistemi yapılandırmayı yeniden okumaz. Day-0'ı değiştirdikten
sonra uygulamak için **Diski sıfırla** gerekir (bkz. [kullanim.md](kullanim.md#12-kalıcı-diskler-ve-sıfırlama)).

| Şablon | Yöntem | Dosya / etiket | Arayüz | Doğrulama |
|---|---|---|---|---|
| vJunos-switch, vJunos-router | `junos-usb` | FAT kökünde `juniper.conf` | usb | doğrulanmadı (vrnetlab/Juniper belgelerindeki USB yaklaşımı, bellekten) |
| vSRX | `configdrive` | ISO etiket `config-2`, `openstack/latest/user_data` (Junos yapılandırması) | cdrom | doğrulanmadı |
| Cisco ASAv | `asav-iso` | ISO kökünde `day0-config` | cdrom | doğrulanmadı |
| Cisco FTDv | `asav-iso` | `day0-config` (JSON) | cdrom | doğrulanmadı (FTDv KVM'de cloud-init biçimi gerekebilir) |
| Cisco C8000V | `iosxe-iso` | ISO kökünde `iosxe_config.txt` | cdrom | doğrulanmadı |
| Cisco C9800-CL | `iosxe-iso` | `iosxe_config.txt` | cdrom | doğrulanmadı |
| Cisco XRv 9000 | `iosxr-iso` | ISO kökünde `iosxr_config.txt` | cdrom | doğrulanmadı |
| Cisco IOSv / IOSvL2 | `iosv-disk` | FAT kökünde `ios_config.txt` (ikinci disk) | disk | doğrulanmadı |
| Palo Alto VM-Series | `panos-iso` | ISO etiket `bootstrap`; `config/init-cfg.txt` (veya `config/bootstrap.xml`) | cdrom | doğrulanmadı |
| FortiGate | `configdrive` | ISO etiket `config-2`, `openstack/latest/user_data` | cdrom | doğrulanmadı |
| Linux VM (cloud-init) | `nocloud` | ISO etiket `cidata`, `user-data` + `meta-data` | cdrom | cloud-init belgesine uygun; mevcut kurulumla denenmedi |
| Nexus 9000v | desteklenmiyor | POAP kullanır | - | - |
| Arista vEOS | desteklenmiyor | flash'ta `startup-config` gerekir | - | - |
| MikroTik CHR | desteklenmiyor | cloud-init/config-drive yok | - | - |
| Aruba CX, Huawei CE/NE | desteklenmiyor | bilinen bir medya yöntemi yok | - | - |
| Windows | desteklenmiyor | cloudbase-init imaja kurulu olmalı; kurulum ISO akışıyla uyuşmaz | - | - |
| Check Point Gaia | desteklenmiyor | kurulum ISO'su; cloud-init desteği doğrulanmadı | - | - |
| Cisco ISE, FMCv, Junos Space | desteklenmiyor | kurulum sihirbazı / belirsiz | - | - |

`GET /api/devicetypes` VM girişlerinde `day0Method` alanını (boşsa desteklenmez), 
`GET /api/day0/skeleton?kind=vm&template=<id>` şablonun başlangıç metnini döndürür.

## 7. Kalıcı disk ve snapshot notları

- VM'in qcow2 overlay'i ve (UEFI'li ise) `OVMF_VARS` dosyası lab durunca korunur; **Diski sıfırla** ikisini ve tüm
  snapshot'ları siler. Imaj değişirse "disk farklı bir imajdan oluşturulmuş" hatası alınır; çözüm yine **Diski sıfırla**.
- Kalıcı diskin bağlı olduğu imaj **İmajlar** sayfasından silinemez.
- Snapshot: çalışan VM'de bellek dahil (canlı), durmuş VM'de yalnız disk. UEFI'li VM'lerde canlı snapshot yoktur;
  yalnız disk snapshot'ına çalışırken dönülemez. Lab zip dışa aktarmada snapshot'lar taşınmaz.
- Day-0 medyası kalıcı disklerle çelişmez: medya her başlatmada yeniden üretilir, ancak konuk çoğunlukla yalnızca
  ilk açılışta okur (bkz. §6). Ayrıntı: [kullanim.md](kullanim.md#13-snapshotlar-yalnızca-vm).
