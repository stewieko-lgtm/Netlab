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

## 11. Komutlar

| Komut | Ne yapar |
|---|---|
| `sudo netlab doctor` | Ortamı denetler, sorunlar için çözüm önerir |
| `sudo netlab passwd` | Web arayüzü parolasını değiştirir; çalışan servise hemen yansır (eski parola ve açık oturumlar geçersiz olur) |
| `sudo systemctl status netlab` | Servis durumu |
| `sudo journalctl -u netlab -f` | Canlı günlük |
| `sudo ./deploy/update.sh` | Güncelleme (açık lab'lar kapanır) |
