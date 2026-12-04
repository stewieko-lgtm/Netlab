# VM imajları ve VM cihazlar

NetLab konteyner cihazların yanında gerçek sanal makine (VM) imajlarını da çalıştırır: Juniper vJunos, Cisco IOSv /
C8000v / ISE, MikroTik CHR, FortiGate ve genel Linux. **NetLab hiçbir üretici imajı dağıtmaz.** İmajları kendi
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
| MikroTik | CHR | img, vmdk, qcow2 | 1 / 256 MB / imajdan | seri | 80 | admin / parolasız | mikrotik.com/download |
| Fortinet | FortiGate-VM | qcow2 | 1 / 2 GB / imajdan | seri | 443 | admin / parolasız | support.fortinet.com |
| Genel | Linux / diğer | qcow2, iso, img, raw | 1 / 512 MB / 8 GB | seri, VNC | - | dağıtıma göre (Alpine ISO: root, parolasız) | dağıtımın kendi sitesi |

Notlar:

- **Linux / diğer** ISO ise canlı sistem açılır; diske kalıcı kurulum için dağıtımın kurulum aracını (ör. Alpine'de
  `setup-alpine`) kullanın. Disk 8 GB varsayılandır.
- Cisco ISE ISO'dan kurulur (45-90 dk, 16 GB RAM, 300 GB seyrek disk). Junos Space kurulum sihirbazı konsoldadır;
  30+ dakika sürer.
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

- **qemu-system-x86, qemu-utils** (`install.sh` kurar), `/dev/kvm`, yeterli RAM ve boş disk.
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
- **RAM:** Deploy öncesinde toplam VM RAM'i boş belleğin %90'ını aşıyorsa lab başlatılmaz ve hata mesajı hangi
  düğümlerin ne kadar istediğini gösterir.
- **Üç kat iç içe uyarı:** vJunos-switch/router kendi içinde ayrıca bir VM (Junos'un Linux üstünde çalışan
  sanal Routing Engine / PFE'si) çalıştırır. Windows (VMware) → Ubuntu (NetLab) → vJunos zinciri üç kat iç içe
  sanallaştırmadır; çok yavaş olabilir ve kararsızdır. Mümkünse NetLab'ı çıplak donanımda veya nested'ı doğrudan
  destekleyen bir sunucuda çalıştırın.
- **Kaynak uyarısı:** Cisco ISE (16 GB RAM, 300 GB disk) ve Junos Space (32 GB RAM) çok ağırdır; küçük bir
  laboratuvar sunucusunda tek başına bile sığmayabilir. Diğer cihazlarla birlikte açmadan önce RAM'inizi hesaplayın.
- İmajlar `/var/lib/netlab` altında saklanır; VM başına oluşan qcow2 katmanı lab silinince kaldırılır.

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
