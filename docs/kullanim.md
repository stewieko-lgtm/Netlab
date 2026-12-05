# NetLab kullanım kılavuzu

Kurulum için [README](../README.md) ve (Windows kullanıyorsanız) [VMware hazırlığı](vmware-hazirlik.md).
Bir şey çalışmazsa: [Sorun giderme](sorun-giderme.md).

## 1. Editör

Giriş yaptıktan sonra **Yeni lab** ile boş bir tuval açılır. Ekran üç bölümdür:

- **Sol: Cihazlar paleti** — Bilgisayar, Yönlendirici, Anahtar, İnternet. Tuvale sürükleyin ya da tıklayın.
- **Orta: tuval** — cihazları taşıyın, kabloları çizin. Fare tekeriyle yakınlaştırın; Delete tuşu seçili cihazı/kabloyu siler.
- **Sağ: Özellikler** — seçili cihazın adı, arayüz IP'leri, ağ geçidi, Konsol düğmesi.

Üstte lab adı, durum rozeti, **Kaydet** (Ctrl+S), **Başlat/Durdur**, tema ve çıkış düğmeleri vardır.
Lab'larınız **Laboratuvarlar** listesinde saklanır; kaydetmeden çıkarsanız "Kaydedilmemiş değişiklik" uyarısı görürsünüz.
Cihazlar yalnızca lab **durmuşken** düzenlenir.

## 2. Kablo çekme ve port seçimi

Bir cihazın üzerine gelince kenarında küçük bir nokta (port) belirir; oradan diğer cihazın üzerine sürükleyip bırakın.
Açılan pencerede her iki uç için **arayüz** seçilir (eth0, eth1...). İlk boş arayüz önerilir; bir arayüz yalnızca
bir kabloda kullanılabilir. Kablonun üzerindeki etiketler arayüz adlarını gösterir. Kabloyu silmek için seçip Delete'e basın.

Anahtar (switch) ikiden fazla cihazı birbirine bağlar; İnternet bulutuna yalnızca bir kablo bağlanabilir.

## 3. IP, DHCP ve ağ geçidi

Cihazı seçin; **Arayüzler (IPv4)** altında her bağlı arayüz için bir alan görürsünüz:

- `10.1.1.10/24` gibi **CIDR** yazın (önek uzunluğu `/24` zorunlu), ya da
- `dhcp` yazın: adres İnternet bulutunun DHCP'sinden alınır (yalnızca İnternet'e bağlı segmentte işe yarar), ya da
- boş bırakın.

Bilgisayarlarda **Varsayılan ağ geçidi** alanına bulunduğu ağdaki yönlendirici adresini yazın (örn. `10.1.1.1`).
Yönlendiriciler kendi bağlı ağlarını bilir; başka ağlar için OSPF/statik rota gerekir (bkz. bölüm 7).

## 4. İnternet bulutu

İnternet düğümü lab'ı gerçek İnternet'e NAT ile bağlar (VM WiFi'den de çıksa çalışır).

- Alt ağ **10.255.0.0/24**; bulut/ağ geçidi `10.255.0.1`.
- DHCP aralığı **10.255.0.100 – 10.255.0.199**; düşük adresler (örn. `.10`) statik atamalar içindir.
- Bir PC'yi doğrudan buluta (ya da anahtar üzerinden) bağlayıp IP olarak `dhcp` yazın; ağ geçidi ve DNS otomatik gelir.
  Statik kullanacaksanız ağ geçidini `10.255.0.1` yapın. Dışarıdaki bir yönlendirici üzerinden gidecekseniz
  yönlendiricide varsayılan rota `10.255.0.1`'e olmalıdır.
- Test: PC konsolunda `ping 1.1.1.1`, `ping google.com`.

## 5. Başlat / Durdur

**Başlat** her cihaz için bir konteyner açar ve kabloları kurar; rozet "Dağıtılıyor"dan "Çalışıyor"a geçer
(ilk başlatma birkaç saniye sürer). Çalışırken alanlar kilitlidir ("Düzenlemek için durdurun"). **Durdur** konteynerleri
ve ağ kaynaklarını temizler; yapılandırmanız (IP'ler) kayıtlı kalır. Cihaz içinde yaptığınız değişiklikler
(örn. vtysh ayarları) durdurunca **kaybolur** — kalıcı olması için IP/ağ geçidini editörden verin.

## 6. Konsol

Çalışan bir cihaza **çift tıklayın** ya da seçip **Konsol**'a basın; alt panelde sekme olarak açılır.

- **PC:** `bash` açılır. `ip a`, `ip route`, `ping`, `traceroute`, `tcpdump`, `dig`, `curl`, `iperf3`, `mtr`, `telnet`, `nano` hazırdır.
- **Yönlendirici:** varsayılan olarak **vtysh** (FRR kabuğu) açılır. vtysh'te `exit` yazarsanız **bağlantı kapanır**;
  konsolu yeniden açın. Bash kabuğu isterseniz cihazın yapılandırmasında (`Config`) `"shell": "bash"` ayarlayın
  (lab JSON'unda düğümün `config` alanı; her tür için varsayılanı geçersiz kılar). Bash'ten `vtysh` yazarak
  yönlendirici kabuğuna yine ulaşılır.

## 7. Örnek: iki yönlendirici ve OSPF

Topoloji: `pc1 — r1 — r2 — pc2`. Arayüzler: pc1.eth0–r1.eth0, r1.eth1–r2.eth0, r2.eth1–pc2.eth0.

Editörde IP'ler: pc1 `10.1.1.10/24` (ağ geçidi `10.1.1.1`), r1.eth0 `10.1.1.1/24`, r1.eth1 `10.0.12.1/24`,
r2.eth0 `10.0.12.2/24`, r2.eth1 `10.1.2.1/24`, pc2 `10.1.2.10/24` (ağ geçidi `10.1.2.1`). Başlatın.

r1 konsolunda (vtysh):

```
configure terminal
router ospf
 ospf router-id 1.1.1.1
 network 10.1.1.0/24 area 0
 network 10.0.12.0/24 area 0
end
show ip ospf neighbor
```

r2 konsolunda:

```
configure terminal
router ospf
 ospf router-id 2.2.2.2
 network 10.0.12.0/24 area 0
 network 10.1.2.0/24 area 0
end
show ip route ospf
```

Birkaç saniye sonra komşuluk `Full` olur ve rotalar öğrenilir. pc1'de `ping 10.1.2.10` ve `traceroute 10.1.2.10`
çalıştırıp Paket İzi'ni izleyin (3 hop: r1, r2, pc2).

## 8. Paket İzi paneli ve animasyon

Alttaki **Paket İzi** paneli PC'lerde çalıştırdığınız `ping`/`traceroute` oturumlarını listeler ve kablolar üzerinde
paketleri canlı gösterir. Bir oturumu seçince yolu ve hop numaraları tuvalde işaretlenir. Renkler:

| Renk | Anlamı |
|---|---|
| Mavi | Ping isteği (echo request) |
| Yeşil | Ping yanıtı (echo reply) |
| Turuncu | Süre doldu (TTL = 0): traceroute'ta her hop'un cevabı |
| Kırmızı | Ulaşılamaz (destination unreachable) |
| Açık mavi | Traceroute denemesi (UDP) |

## 9. Cihaz imajları

İmajlar `images/build.sh` ile derlenir (`sudo make images` ya da `sudo ./images/build.sh`):

| İmaj | Kullanım |
|---|---|
| `netlab/alpine-pc:latest` | PC: ip, ping, traceroute, tcpdump, dig, curl, iperf3, mtr, telnet, nano |
| `netlab/frr-router:latest` | Yönlendirici: FRR (zebra, staticd, ospfd, ospf6d, bgpd, ripd, isisd) |

İmaj yerelde yoksa başlatma "imajı bulunamadı — `images/build.sh` çalıştırın" hatasıyla durur.

NetLab dışında elle denemek için (ağ ve yetki izolasyonu olmadan, yalnızca merak içindir):

```
sudo docker run --rm -it --privileged netlab/alpine-pc:latest bash
sudo docker run --rm -it --privileged netlab/frr-router:latest bash   # içinde: vtysh
```

## 10. VM cihazlar

Paletteki marka şablonları (Juniper vJunos/vSRX/Junos Space, Cisco ISE/IOSv/IOSvL2/C8000V, MikroTik CHR, FortiGate,
**Linux VM**) gerçek VM imajlarını çalıştırır. Kullanım: üst çubuktaki **İmajlar** sayfasından kendi imajınızı yükleyin
ve şablona atayın; palette şablon etkinleşir. Sonra kablo çekip lab'ı başlatın. VM önce **Açılıyor…**
(booting), konsolda giriş istemi görününce **Çalışıyor** olur. İlk açılış dakikalar sürebilir. Inspector'dan CPU, RAM,
konsol türü seçilir; yönetim IP'si ve **Web arayüzünü aç** düğmesi orada görünür.

Ayrıntılar: [VM imajları ve VM cihazlar](vm-imajlari.md).

## 11. Düğüm başına başlat / durdur / yeniden başlat

Lab **çalışırken** tek bir cihazı lab'ı durdurmadan yönetebilirsiniz.

1. Cihaza **sağ tıklayın**; açılan menüde **Başlat**, **Durdur** ya da **Yeniden başlat** görünür
   (duruma uymayan eylemler pasif olur, üzerine gelince nedeni yazar).
2. Birden çok cihaz için önce hepsini seçin (Shift/Ctrl + tıklama ya da sürükleyerek çerçeveleme), sonra seçililerden
   birine sağ tıklayın; menüde "3 düğümü durdur" gibi toplu eylemler çıkar.
3. Reddedilen düğümler (örn. zaten durmuş olanlar) ekranda "Reddedildi: ad (neden)" iletisiyle bildirilir.

Durdurulan düğümün kabloları kurulu kalmaz; karşı uç çalışmaya devam eder. Düğüm yeniden başlayınca kabloları
yeniden kurulur. Durdurulan düğüm rozette "Durdu" görünür. Menüde ayrıca **Konsol aç**, **Diski sıfırla** ve VM'ler
için **Snapshot'lar…** vardır.

## 12. Kalıcı diskler ve sıfırlama

- **VM'ler:** disk (qcow2 overlay) ve UEFI VARS dosyası lab durdurulunca **silinmez**; sonraki başlatmada VM kaldığı
  yerden, yaptığınız değişikliklerle açılır.
- **Docker konteynerleri** (PC, yönlendirici) durdurulunca silinmez, içindeki veriler korunur. Konteynerin tanımı
  (imaj, ortam, tür) değişirse konteyner silinip yeniden oluşturulur, içindeki veriler kaybolur ve bu lab uyarılarında yazar.
- **netns tabanlı düğümler** (Docker'sız geliştirme çalışma zamanı) kalıcı değildir.

Sıfırlamak için lab **durmuş** olmalı (çalışırken 409 döner):

1. Cihaza sağ tıklayıp **Diski sıfırla**, ya da Özellikler panelinde **Çalışma zamanı → Kalıcı disk → Diski sıfırla**
   (düğüm başına boyut, güncelleme zamanı ve snapshot sayısı orada görünür).
2. Tüm düğümler için üst çubuktaki **Diskler** (⟲) düğmesi → **Hepsini sıfırla**.
3. Onaylayın: kalıcı disk **ve tüm snapshot'lar** silinir, cihaz sonraki başlatmada imajdan temiz başlar.

Düğüme atanan imaj değişirse disk eski imaja bağlı kalır ve başlatma "disk farklı bir imajdan oluşturulmuş" hatası
verir; çözüm **Diski sıfırla**'dır ([Sorun giderme](sorun-giderme.md#disk-farklı-bir-imajdan-oluşturulmuş)).
Bir lab'ın kalıcı diski tarafından kullanılan imaj **İmajlar** sayfasından silinemez.

## 13. Snapshot'lar (yalnızca VM)

VM düğümünü seçin (ya da sağ tık → **Snapshot'lar…**); Özellikler panelinde **Snapshot'lar** bölümü açılır.

1. **Snapshot adı** alanına bir ad yazın (harf/rakamla başlar; harf, rakam, `.`, `_`, `-`; en çok 32 karakter) ve
   **Snapshot al**'a basın.
2. Listede her snapshot için tarih ve türü görünür: **VM durumu dahil** (bellek dahil, VM çalışırken alınır) ya da
   **Yalnız disk** (VM durmuşken alınır).
3. **Dön** ile snapshot'a dönülür, **Sil** ile silinir (ikisi de onay ister).

Kurallar:

- UEFI'li VM'lerde (UEFI VARS ham sürücü olduğundan) **çalışırken snapshot alınamaz**; VM'i durdurup alın.
- **Yalnız disk** snapshot'a VM çalışırken dönülemez; önce VM'i durdurun.
- Aynı adlı ikinci snapshot alınamaz. Kurallara aykırı işlemler 409 ile reddedilir.
- Snapshot'lar kalıcı diskin parçasıdır: **Diski sıfırla** hepsini siler; lab zip dışa aktarmasına **dahil edilmez**.

## 14. Day-0 başlangıç yapılandırması

Özellikler panelindeki **Başlangıç yapılandırması (day-0)** bölümü (açılır başlık), cihaz açılırken uygulanacak metni
tutar (en çok 64 KiB). **Yöntem** satırı cihaza göre belirlenir:

| Cihaz | Yöntem | Ne yazılır |
|---|---|---|
| Yönlendirici | FRR | `frr.conf` biçimi; vtysh ile uygulanır |
| Bilgisayar | kabuk | `/bin/sh` betiği |
| VM | şablona göre medya (ISO/FAT/disk) | Üreticiye özgü yapılandırma; tablo: [vm-imajlari.md](vm-imajlari.md#6-vm-day-0-yapılandırması) |

Editörde başlangıç metni (iskelet) hazır gelir. Metinde Go şablon değişkenleri kullanılabilir:
`{{.Hostname}}` (düğüm adı), `{{.MgmtIP}}` (VM yönetim adresi; yoksa boş), `{{range .Interfaces}}` ile arayüz
listesi (`{{.Name}}`, `{{.IPv4}}`, `{{.Peer}}`).

- Konteynerlerde day-0 **her başlatmada** (düğümü yeniden başlatınca da) IP/DHCP ayarlarından sonra uygulanır.
- **Kalıcı diskli VM**'ler day-0'ı çoğunlukla yalnızca **ilk açılışta** uygular; değişikliği uygulamak için
  **Diski sıfırla**.
- Lab çalışırken alan kilitlidir; değiştirmek için lab'ı durdurun. Hata/atlanan durumlar lab uyarılarında görünür.
- Şablon day-0'ı desteklemiyorsa bölümde "Bu şablon day-0 yapılandırmasını desteklemiyor." yazar.

## 15. Link bozma (gecikme, jitter, kayıp, hız)

1. Kabloya **sağ tıklayıp** **Bağlantı bozma…** öğesini seçin ya da kabloyu seçip Özellikler panelindeki
   **Bağlantı bozma** bölümünü açın.
2. **Hazır ayarlar**'dan birini seçin (Yok, WAN 50ms, Kötü Wi-Fi, Uydu 600ms, 1 Mbit) ya da alanları doldurun:
   **Gecikme (ms)** 0–60000, **Jitter (ms)** 0–10000, **Kayıp (%)** 0–100, **Hız (Mbit/s, 0 = sınırsız)** 0–100000.
3. **Uygula**'ya basın.

Bozma **simetriktir**: her iki yönde uygulanır, dolayısıyla RTT yaklaşık **2 × gecikme** olur (50 ms için ping ~100 ms).
Lab çalışırken değişiklik **canlı** uygulanır; çalışmıyorsa ayar kaydedilir ve lab başlayınca uygulanır.
Çekirdekte `sch_netem` gerekir; yoksa uyarı alırsınız ([Sorun giderme](sorun-giderme.md#link-bozma-netem-çalışmıyor)).

## 16. Paket yakalama

1. Lab'ı başlatın. Kabloyu seçin ve Özellikler panelinde **Paket yakalama** bölümüne gidin (ya da kabloya sağ tıklayıp **Yakalamayı başlat (a ucu)**).
2. **Yakalanacak uç**: "A ucu — ad" ya da "B ucu — ad" (hangi cihazın arayüzünden bakılacağı).
3. İsteğe bağlı **En çok süre (sn)** ve **En çok boyut (MiB)** girin, **Yakalamayı başlat**'a basın.
4. Listede paket sayısı, bayt ve süre canlı görünür; **Canlı izle** (kablo menüsünde de var) paket özetlerini (zaman, kaynak, hedef, protokol,
   bilgi; saniyede en çok 50 satır) alt panelde gösterir. **Durdur** yakalamayı bitirir, **İndir (.pcap)** dosyayı
   indirir, **Sil** kaydı ve dosyayı siler.

Sınırlar: aynı anda **8** yakalama; oturum başına en çok **1 GiB** ve **1 saat** (üst sınır, daha küçük
değer girebilirsiniz); tüm yakalamalar için toplam **2 GiB** disk kotası (dolunca eskileri silin). Sınıra gelen oturum
kendiliğinden durur, nedeni listede yazar.

**Wireshark'a canlı aktarım.** Bölümdeki **Wireshark'a canlı aktar** başlığını açın ve komutu kopyalayın:

```
curl -b 'netlab_session=…' 'http://HOST/api/labs/LAB/links/LINK/pcap-stream?maxSeconds=600' | wireshark -k -i -
```

Oturum çerezi `httpOnly` olduğundan sayfadan okunamaz: tarayıcıda geliştirici araçlarını açın (F12) →
**Uygulama/Depolama → Çerezler** → `netlab_session` değerini kopyalayıp `…` yerine yazın. Akış `maxSeconds`
sonunda biter (uç için `&end=a` ya da `&end=b` eklenebilir).

## 17. Notlar ve şekiller

Tuvalin sol üstündeki araç çubuğundan **Not**, **Dikdörtgen** ya da **Elips** ekleyin. Nesneyi seçince metin, renk,
saydamlık, yazı boyutu gibi ayarlar çıkar. Notlar ve şekiller lab **çalışırken de** düzenlenir, lab ile birlikte
kaydedilir ve PNG/SVG çıktısına girer.

## 18. PNG / SVG dışa aktarma

Üst çubuktaki **Görüntü** düğmesi (başlık: "Diyagramı görüntü olarak dışa aktar") → **PNG** ya da **SVG**.
Tuvaldeki tüm cihaz, kablo, not ve şekilleri içeren diyagram indirilir. Tuval boşsa düğme pasiftir.

## 19. Kaynak göstergesi

Üst çubuktaki kaynak göstergesi sunucunun CPU yüzdesini gösterir; tıklayınca ayrıntı açılır: CPU, load, RAM, disk
(boş alan) ve açık lab'daki çalışan düğümlerin **CPU %** ve **RSS MiB** değerleri. Birçok VM çalıştırırken RAM
ve disk doluluğunu buradan izleyin.

## 20. Lab zip dışa / içe aktarma

**Dışa aktarma:** **Laboratuvarlar** listesinde lab satırındaki **Dışa aktar** düğmesi. Açılan pencerede:

- **Diskleri dahil et** (isteğe bağlı): VM diskleri ve UEFI VARS arşive girer; lab ve VM'ler **durmuş** olmalıdır
  (çalışırken 409). Disksiz arşiv küçüktür ve yalnızca topolojiyi taşır.
- Arşiv yalnızca **kayıtlı** sürümü içerir; kaydedilmemiş değişiklik varsa pencere **Önce kaydet** önerir.
- Snapshot'lar taşınmaz.

**İçe aktarma:** Laboratuvarlar listesinde **İçe aktar** → `.zip` dosyasını bırakın ya da seçin → **İçe aktar**.
Sonuçta lab listeye eklenir; pencerede **Uyarılar** ve **Eksik imajlar** (düğüm, şablon, imaj, neden) tablosu çıkar.
İmajlar arşivle taşınmaz: eksik imajı **İmajlar** sayfasından yükleyip şablona atayın. Arşiv sunucudaki yükleme sınırını
(`maxUploadGB`, varsayılan 64 GB) aşarsa 413 döner.

## 21. Komutlar

| Komut | Ne yapar |
|---|---|
| `sudo netlab doctor` | Ortamı denetler, sorunlar için çözüm önerir |
| `sudo netlab passwd` | Web arayüzü parolasını değiştirir; çalışan servise hemen yansır (eski parola ve açık oturumlar geçersiz olur) |
| `sudo systemctl status netlab` | Servis durumu |
| `sudo journalctl -u netlab -f` | Canlı günlük |
| `sudo ./deploy/update.sh` | Güncelleme (açık lab'lar kapanır) |
