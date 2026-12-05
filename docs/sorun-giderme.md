# Sorun giderme

İlk adım her zaman: `sudo netlab doctor`. Her satır ✓ (tamam), ⚠ (uyarı) ya da ✗ (düzeltilmeli) ile başlar;
✗ satırının altındaki `→` size ne yapacağınızı söyler. Aşağıda her ✗ için ayrıntı var.

## netlab doctor ✗ satırları

| Satır | Çözüm |
|---|---|
| **root değil** | `sudo netlab doctor` ile çalıştırın. |
| **Yapılandırma dosyası yok** | `sudo netlab passwd` (dosyayı oluşturur) ya da `sudo ./deploy/install.sh`. |
| **Yapılandırma okunamadı** | `/etc/netlab/config.json` bozuk JSON'dur. Düzeltin ya da silip `sudo netlab passwd` çalıştırın. |
| **Yapılandırma izinleri 0644...** | `sudo chmod 600 /etc/netlab/config.json` (parola karması içerir). |
| **Web arayüzü parolası ayarlanmamış** | `sudo netlab passwd` (çalışan servise hemen yansır). |
| **Docker API'sine ulaşılamıyor** | `sudo systemctl enable --now docker`. Sürüyorsa `sudo journalctl -u docker -n 50`. |
| **docker komutu bulunamadı** | `sudo apt-get install -y docker.io`. |
| **netlab/...:latest imajı yok** | Depo dizininde `sudo ./images/build.sh` (internet gerekir, birkaç dakika). |
| **nft / iptables / dnsmasq bulunamadı** | `sudo apt-get install -y nftables iptables dnsmasq-base`. |
| **FORWARD politikası DROP ama DOCKER-USER yok** | `sudo systemctl restart docker && sudo systemctl restart netlab`, sonra lab'ı yeniden başlatın. |
| **adresi kullanılamıyor** | Port başka programda: `sudo ss -ltnp \| grep :8080`. Ya da `/etc/netlab/config.json` içinde `"listen"` değerini değiştirip servisi yeniden başlatın. |

⚠ uyarıları çıkış kodunu bozmaz: "İnternete çıkış yok", "Uplink bulunamadı" (bkz. aşağıdaki İnternet bölümü) ve
"NetLab şu an dinlemiyor" (servis kapalı; bkz. "Sayfa açılmıyor").

## Sayfa açılmıyor

1. Servis çalışıyor mu: `sudo systemctl status netlab`. Çalışmıyorsa `sudo systemctl restart netlab`.
2. Neden durdu: `sudo journalctl -u netlab -n 50 --no-pager` (canlı: `-f`). Sık nedenler: parola yok, port dolu, Docker kapalı.
3. VM'in IP'si doğru mu: `ip a` (VMware'de ağ kartı **NAT** olmalı).
4. Port dinleniyor mu: `sudo ss -ltnp | grep 8080`.
5. Ubuntu güvenlik duvarı (UFW) etkinse: `sudo ufw allow from 192.168.1.0/24 to any port 8080 proto tcp` (kendi ağınızı yazın).
6. Başka cihazdan açılmıyorsa VMware NAT port yönlendirmesi ve Windows Güvenlik Duvarı gerekir: [VMware hazırlığı](vmware-hazirlik.md#7-ev-ağındaki-başka-cihazdan-erişim-isteğe-bağlı).

## Parolamı unuttum

```
sudo netlab passwd
```

Yeni parolayı yazın (en az 8 karakter). Çalışan NetLab config dosyasındaki değişikliği hemen görür (servisi
yeniden başlatmanız gerekmez): **yeni parola hemen geçerli olur, eski parola ve tarayıcılardaki açık oturumlar
hemen geçersiz kalır** (tarayıcıda yeniden giriş yaparsınız). Config'i elle düzenlediyseniz
`sudo systemctl kill -s HUP netlab` ile yeniden okutabilirsiniz.

Kurulum terminal olmadan çalıştıysa ilk parola ekrana yazılmaz; `/root/netlab-ilk-parola.txt` dosyasındadır
(`sudo cat /root/netlab-ilk-parola.txt`). Girişten sonra parolayı değiştirin ve dosyayı silin: `sudo rm /root/netlab-ilk-parola.txt`.

## Switch'e bağlı cihazlar birbirine ulaşamıyor

Belirti: iki PC aynı anahtara bağlı, IP'ler doğru ama ping gitmiyor. Neden: Docker, iptables FORWARD politikasını
DROP yapar ve anahtar (Linux bridge) trafiğini de engeller. NetLab bunun için `DOCKER-USER` zincirine kurallar ekler;
Docker yeniden başlarsa bu kurallar kaybolur.

Çözüm: `sudo systemctl restart docker` (NetLab de birlikte yeniden başlar), sonra lab'ı **Başlat**. Kontrol:
`sudo iptables -S DOCKER-USER` çıktısında `nl-` ile başlayan bir ACCEPT kuralı görünmelidir; `sudo netlab doctor`
FORWARD satırı ✓ olmalıdır.

## İnternete çıkamıyorum

1. Önce VM'in kendisi çıkabiliyor mu: `ping -c2 1.1.1.1`, `ping -c2 google.com`. Çıkamıyorsa VMware/KVM ağını (NAT) düzeltin.
2. Lab'da **İnternet** düğümü var mı ve bir cihaza/anahtara kabloyla bağlı mı?
3. PC'de IP `dhcp` ya da `10.255.0.0/24` içinde (örn. `10.255.0.10/24`) ve ağ geçidi `10.255.0.1` mi? (`ip route` ile bakın.)
4. Yönlendirici üzerinden gidiyorsanız: yönlendiricide `0.0.0.0/0` rotası `10.255.0.1`'e olmalı (vtysh: `ip route 0.0.0.0/0 10.255.0.1`).
5. İsim çözülmüyorsa `ping 1.1.1.1` ile deneyin; çalışıyorsa sorun DNS'tedir (`dig @1.1.1.1 google.com`).
6. `sudo netlab doctor`: "Uplink bulunamadı" varsa VM'de varsayılan rota yoktur (`ip route`).
7. VM WiFi kullanan bir bilgisayarda çalışıyorsa sorun yoktur: NetLab köprü değil NAT kullanır.

## "VT-x hatası" (VM açılırken)

"VT-x/AMD-V is not available" / "This virtual machine cannot run with hardware virtualization": Aşama 1 için
**gerekli değildir**; VMware'de Processors → "Virtualize Intel VT-x/EPT" kutusunun işaretini kaldırıp VM'i açın.
Aşama 2 (VM imajları) için gerekliyse BIOS'ta VT-x'i açın ve Windows'ta Hyper-V/Bellek bütünlüğünü kapatın:
[VMware hazırlığı, bölüm 3](vmware-hazirlik.md#3-sanallaştırmayı-açın-aşama-2-için-şimdilik-isteğe-bağlı).

## VM cihazlar

**KVM yok / nested kapalı.** `sudo netlab doctor` "/dev/kvm yok" ya da "KVM nested kapalı" uyarısı veriyorsa
sunucuda iç içe sanallaştırmayı açın (VMware: Processors → Virtualize Intel VT-x/EPT; Proxmox: CPU türü `host`;
KVM: `nested=1`). Ayrıntı: [vm-imajlari.md](vm-imajlari.md#3-sunucu-gereksinimleri). KVM'siz çalışırken
vJunos/vSRX gibi şablonlar başlamaz; küçük imajlar (Linux, CHR) yavaş da olsa TCG ile açılır.

**VM "Açılıyor…"da kalıyor.** Çoğu imaj ilk açılışta uzun sürer (vJunos 5-10 dk, ISE/Space 30+ dk; KVM'siz çok daha
fazla). Düğüme çift tıklayıp **seri konsolu** açın ve çıktıyı izleyin. Giriş istemi (`login:`) hiç gelmiyorsa imajın
seri konsol desteği yoktur (VNC konsolunu deneyin) ya da imaj bozuktur. 15 dk içinde giriş istemi görülmezse NetLab uyarı verip VM'i "çalışıyor" kabul eder; ayrıntı için
`sudo journalctl -u netlab -n 100 --no-pager` bakın.

**Disk dolu (yükleme 507).** İmaj yüklemesi "Insufficient Storage" (507) ile reddedildiyse `/var/lib/netlab`
bulunan diskte yer kalmamıştır (`df -h /var/lib/netlab`). Kullanılmayan imajları İmajlar sayfasından silin veya
diski büyütün; yarım kalan yüklemeler zaman aşımıyla kendiliğinden temizlenir. Çalışan VM'lerin qcow2 katmanları da
yer tutar.

**RAM yetersiz hatası.** Deploy "Yetersiz RAM" hatası verirse toplam VM RAM'i sınırı aşıyordur
([Aşama 4 bölümü](#yetersiz-ram-mesajı)). Düğüm RAM'ini Inspector'dan düşürün, başka lab'ları durdurun ya da sunucu
RAM'ini artırın (`free -m`).

**Web arayüzü açılmıyor.** (1) VM tamamen açıldı mı (durum Çalışıyor)? (2) Inspector'da yönetim IP'si göründü mü?
Cihazın web servisi açılış sonrası bir süre daha gecikebilir. (3) Sunucuda UFW varsa proxy portlarını açın:
`sudo ufw allow from <yerel-ağ>/24 to any port 40000:40099 proto tcp`. (4) Tarayıcı sertifika uyarısını kabul edin;
adres `https://` ise cihazın kendinden imzalı sertifikası normaldir. (5) Düğümün şablonunda web portu yoksa düğme
görünmez (IOSv, genel Linux vb.).

## Aşama 3 özellikleri

### Link bozma (netem) çalışmıyor
`sudo netlab doctor` "sch_netem yok" ya da "yüklü değil" uyarısı veriyorsa gecikme/kayıp ayarı uygulanamaz.
Ubuntu'da: `sudo apt install linux-modules-extra-$(uname -r)` (bulut çekirdeklerinde modül bu pakettedir), sonra
`sudo modprobe sch_netem`. Kalıcı yapmak için: `echo sch_netem | sudo tee /etc/modules-load.d/netlab.conf`.
Modülü yükledikten sonra bozmayı yeniden **Uygula**'yın.

### Day-0 medya araçları eksik
VM day-0 için ISO/FAT medya üretilir; `genisoimage`, `dosfstools`, `mtools` gerekir:
`sudo apt install genisoimage dosfstools mtools`. Eksikken deploy bozulmaz; lab uyarılarında "day0 medyası
üretilemedi" yazar ve VM day-0'sız açılır. Kalıcı diskli VM'in day-0'ı çoğunlukla yalnızca ilk açılışta uygulanır
(**Diski sıfırla** ile yeniden uygulatılır).

### "disk farklı bir imajdan oluşturulmuş"
Düğümün kalıcı diski başka bir imaja bağlıdır (şablona atanan imajı değiştirdiniz ya da imaj yeniden yüklendi).
Düğüme sağ tıklayıp **Diski sıfırla** (ya da üst çubukta **Diskler → Hepsini sıfırla**) deyin; disk ve snapshot'lar
silinir, VM yeni imajdan açılır. Lab çalışıyorsa önce durdurun (çalışırken sıfırlama 409 verir).

### UEFI VM'de snapshot hatası
"bu VM'de canlı snapshot desteklenmiyor (UEFI VARS/ham sürücü)": UEFI'li VM çalışırken snapshot alınamaz. VM'i
durdurup (sağ tık → **Durdur**) disk snapshot'ı alın. Benzer şekilde "disk-only bir snapshot; VM'i durdurup geri
dönün": yalnız disk snapshot'ına dönmek için VM durmuş olmalı. Aynı ad ikinci kez kullanılamaz. Bu kurallar 409 döner.

### Paket yakalama 409 / 507
- **409 "Lab çalışmıyor"**: yakalama için lab çalışıyor olmalı.
- **409 "Eşzamanlı yakalama sınırı (8)"**: bir yakalamayı durdurun ya da silin.
- **507 "disk kotası (2 GiB)"**: eski yakalamaları **Sil** ile temizleyin. Oturum başına sınırlar 1 GiB ve 1 saattir;
  sınıra gelen oturum kendiliğinden durur (nedeni listede görünür).

### Lab içe aktarma: 413 ve eksik imaj
- **413 "Dosya çok büyük"**: zip, sunucunun yükleme sınırını aşıyor. `/etc/netlab/config.json` içinde
  `vm.maxUploadGB` (varsayılan 64) değerini artırıp `sudo systemctl restart netlab` yapın.
- **507**: `/var/lib/netlab` diskinde yer yok (`df -h /var/lib/netlab`).
- **"Eksik imajlar" tablosu**: arşiv imaj taşımaz; lab içe aktarılır ama listedeki şablonların imajları bu sunucuda
  yoktur. **İmajlar** sayfasından yükleyip şablona atayın; o zamana dek o düğümler başlamaz.
- **409** (disksiz içe aktarmada çakışma ya da disklerle dışa aktarmada çalışan VM'ler): çalışan lab'ı durdurun.

### Durdurulan düğümün linkleri
Lab çalışırken tek bir düğümü durdurunca ona bağlı kablolar kurulu kalmaz; karşı uçtaki cihaz arayüzü "bağlantı yok"
görür. Düğümü **Başlat**ınca kablolar otomatik yeniden kurulur. İki uç da durmuşsa ikisi birden başlayınca kurulur.
Yakalama ve link bozma durmuş düğümün kablosunda çalışmaz.

## Aşama 4 özellikleri (kaynak tasarrufu)

### CPU tavanı uygulanamadı
Lab uyarılarında "CPU tavanı uygulanamadı" benzeri bir ileti görürseniz düğümün **CPU tavanı (%)** ayarı etkisizdir;
VM yine açılır. Nedenler:

- NetLab `systemd` servisi olarak çalışmıyor (örn. elle `sudo netlab serve`). Tavan yalnızca `netlab.service` içinde çalışırken uygulanır.
- Servis birimi eski: `Delegate=yes` yok. Denetleyin: `systemctl show netlab -p Delegate` (`Delegate=yes` olmalı).
  Düzeltme: `sudo ./deploy/update.sh` (birimi yeniler) ya da `sudo systemctl daemon-reload && sudo systemctl restart netlab`.
- cgroup v2 yok. Denetleyin: `stat -fc %T /sys/fs/cgroup` (`cgroup2fs` olmalı) ya da `ls /sys/fs/cgroup/cgroup.controllers`.
  Ubuntu 24.04 varsayılanı cgroup v2'dir; eski çekirdek/ayarlarda `systemd.unified_cgroup_hierarchy=1` ile açılır.
- `cpu` denetleyicisi kullanılamıyor (kapsayıcı/sanal ortam kısıtı). `sudo netlab doctor` ayrıntı verir.

### KSM kapalı
`sudo netlab doctor` "KSM kapalı" diyorsa ya da kaynak göstergesinde KSM satırı yoksa: `cat /sys/kernel/mm/ksm/run`
(1 olmalı). `sudo ./deploy/install.sh` bellek ayarını kurar; `--no-memtune` ile kurduysanız yeniden çalıştırın. Elle:
`systemctl status netlab-memtune`, `sudo systemctl enable --now netlab-memtune`. Sanal/konteyner ortamda
`/sys/kernel/mm/ksm` yoksa servis hiç başlamaz; çekirdek KSM desteklemiyordur. KSM tasarrufu açıldıktan sonra
dakikalar içinde yavaş yavaş artar.

### zram yok / swap yok
`sudo netlab doctor` "Swap yok: RAM aşırı tahsisinde OOM riski" ya da "zram swap yok" diyorsa: `swapon --show` ve `systemctl status zramswap`. `zram-tools` kurulamadıysa
(paket deposu erişimi) `sudo apt install zram-tools` ile kurup `sudo ./deploy/install.sh` çalıştırın. Sistemde zaten bir
`/dev/zram*` swap varsa NetLab ona dokunmaz. Kapatmak için kurulumu `--no-memtune` ile yapın.

### "Yetersiz RAM" mesajı
Mesaj biçimi: "Yetersiz RAM: X GB gerekli, Y GB boş (sınır Z GB = boş × 0,9 × aşırı tahsis f). <KSM notu> ..."
Yani lab'ın istediği toplam RAM (X) sınırı (Z) aşıyor. Seçenekler:

1. Düğüm RAM'lerini Inspector'dan düşürün (şablonun önerilen en azının altına inmeyin).
2. Çalışan başka lab'ları durdurun (`free -m`).
3. `/etc/netlab/config.json` içinde `"vm": {"ramOvercommit": 1.3}` gibi bir değer verin (1.0–4.0), sonra
   `sudo systemctl restart netlab`. KSM ve zram açıksa güvenlidir; KSM tasarrufunu önce kaynak göstergesinden ölçün.
   Aşırı tahsiste "OOM riski" uyarısı çıkabilir; 1.5 üstünde zram'sız çekirdek VM'leri öldürebilir.
4. KSM notu "KSM kapalı" diyorsa önceki başlığa bakın.

### VM "Sırada"da takılı kalıyor
Sıralı açılışta aynı anda en çok 3 VM açılır ([kullanım, bölüm 23](kullanim.md#23-sıralı-vm-açılışı)). "Sırada (n)"
beklemesi normaldir; sıradaki yer, öndeki VM hazır olunca açılır.

- Önce öndeki "Açılıyor…" VM'lerin ilerleyip ilerlemediğine bakın (konsolu açın). Giriş istemi hiç gelmeyen VM yeri en
  çok 10 dk tutar; ReadyRegex'i olmayan şablonlar (Junos Space, Cisco ISE, Windows) 60 sn tutar.
- Kuyruktan çıkmak için bekleyen VM'i **Durdur** ya da **Yeniden başlat** yapabilirsiniz.
- Daha fazla paralellik için `vm.bootConcurrency` değerini artırın (`-1` = sınırsız); disk/CPU boğulursa düşürün.
- Sıradaki VM'de snapshot al/dön/sil 409 verir; açılana dek bekleyin.

## Lab başlamıyor

- "imajı bulunamadı": `sudo ./images/build.sh`.
- Başlatma sonrası durum "Hata": `sudo journalctl -u netlab -n 100 --no-pager` içinde ayrıntı vardır.
- Servis çöktüyse: yeniden başlayınca artık kaynakları (konteynerler, `nl-` arayüzleri) kendisi temizler.

## Tamamen temizden kurmak

`sudo ./deploy/uninstall.sh --purge` (lab'larınızı ve parolayı siler), sonra `sudo ./deploy/install.sh`.
