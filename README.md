# NetLab

NetLab, tarayıcıdan kullanılan bir **ağ emülatörüdür**: bilgisayar, yönlendirici (FRR), anahtar ve İnternet bulutunu
tuvale sürükleyip kablolarla bağlarsınız, IP adreslerini girip **Başlat**'a basarsınız; cihazlar gerçek Linux
konteynerleri olarak çalışır. Cihazların konsoluna tarayıcıdan bağlanır, `ping` ve `traceroute` çalıştırır ve
paketlerin kablolar üzerindeki yolunu **canlı animasyonla** izlersiniz. Ağ derslerinde, sertifika çalışmasında ve
ev laboratuvarında Cisco/GNS3 kurmadan ağ denemek için tasarlandı.

![Editör](docs/img/editor.png)

![Paket izi: traceroute animasyonu](docs/img/trace.png)

## Özellikler

- Sürükle-bırak topoloji editörü: Bilgisayar, Yönlendirici, Anahtar, İnternet
- Kablo çizerken arayüz (eth0, eth1...) seçimi; IP, DHCP ve varsayılan ağ geçidi ayarı
- Gerçek yönlendirici yazılımı: FRR (OSPF, BGP, RIP, IS-IS, statik) ve `vtysh`
- İnternet bulutu: NAT + DHCP ile lab'dan gerçek İnternet'e çıkış (WiFi'de bile çalışır)
- Tarayıcıda konsol (xterm.js): PC'de `bash`, yönlendiricide `vtysh`
- Paket İzi paneli: ping/traceroute paketleri kablo üzerinde renkli noktalarla canlı akar
- VM cihazlar: kendi imajlarınızla Juniper vJunos/vSRX, Cisco IOSv/C8000V/ISE, MikroTik CHR, FortiGate ve genel Linux ([ayrıntı](docs/vm-imajlari.md))
- Kalıcı VM diskleri ve VM snapshot'ları (bellek dahil canlı snapshot); düğüm başına başlat/durdur/yeniden başlat
- Day-0 başlangıç yapılandırması (FRR, kabuk betiği, VM medyaları)
- Link bozma (gecikme, jitter, kayıp, hız) ve paket yakalama (pcap indirme, Wireshark'a canlı aktarım)
- Notlar ve şekiller, PNG/SVG dışa aktarma, kaynak göstergesi, lab zip dışa/içe aktarma ([ayrıntı](docs/kullanim.md))
- Kaynak tasarrufu: KSM + zram, RAM aşırı tahsisi, düğüm başına CPU tavanı (cgroup v2), şablon en az RAM uyarısı ([ayrıntı](docs/kullanim.md#22-kaynak-ayarları-ve-cpu-tavanı))
- Sıralı VM açılışı: VM'ler kuyrukla (varsayılan 3 eşzamanlı) açılır, durum "Sırada (n)" gösterilir
- Lab'ları kaydet / aç; koyu ve açık tema; parola korumalı arayüz
- Tek binary, Docker dışında bağımlılık yok

## Hızlı kurulum

Ubuntu 24.04 Server (VM veya fiziksel) üzerinde:

```
sudo apt-get install -y git
git clone https://github.com/stewieko-lgtm/netlab.git
cd netlab
sudo ./deploy/install.sh
```

Betik gerekli paketleri kurar, NetLab'ı ve cihaz imajlarını derler, bir parola belirlemenizi ister, servisi başlatır ve
sonunda `Tarayıcıdan açın: http://<IP>:8080` adresini yazar. İlk kurulum internet hızına göre 5–10 dakika sürer.
Önce ne yapacağını görmek için: `sudo ./deploy/install.sh --dry-run`.

Kurulum terminalsiz çalışırsa rastgele bir ilk parola `/root/netlab-ilk-parola.txt` dosyasına yazılır (ekrana basılmaz);
girişten sonra `sudo netlab passwd` ile değiştirip dosyayı silin. Parola değişikliği çalışan servise hemen yansır.

Windows + VMware Workstation kullanıyorsanız önce [VMware hazırlığı](docs/vmware-hazirlik.md) belgesini izleyin.

Güncelleme: `sudo ./deploy/update.sh` — Kaldırma: `sudo ./deploy/uninstall.sh` (`--purge` ile her şeyi siler).

## İlk kullanım

1. Tarayıcıda `http://<VM-IP>:8080` açın ve kurulumda belirlediğiniz parolayla **giriş yapın**.
2. **Yeni lab** düğmesine basın.
3. Soldaki paletten iki **Bilgisayar** ve bir **Yönlendirici**'yi tuvale **sürükleyin**.
4. Bir cihazın üzerine gelip beliren noktadan diğer cihaza sürükleyerek **kablo** çekin; arayüz adlarını seçip Tamam deyin.
5. Cihazı seçin, sağ panelden **IP** yazın (örn. `10.1.1.10/24`) ve bilgisayarlara **ağ geçidi** girin (örn. `10.1.1.1`).
6. Üstteki **Başlat**'a basın; tüm cihazlar "Çalışıyor" olunca hazırdır.
7. Bir cihaza **çift tıklayın** ya da seçip **Konsol**'a basın.
8. PC konsolunda `ping 10.1.2.10` ve `traceroute 10.1.2.10` çalıştırın.
9. Alttaki **Paket İzi** panelini açın: paketler kablolar üzerinde mavi/yeşil/turuncu noktalarla akar.

Ayrıntılar: [Kullanım kılavuzu](docs/kullanim.md).

## VM cihazlar

Konteyner cihazların yanında kendi imajlarınızı (qcow2, iso, ova...) **İmajlar** sayfasından yükleyip gerçek
VM'ler olarak çalıştırabilirsiniz. NetLab imaj dağıtmaz; imajlar sizin hesabınızla edinilir. KVM (iç içe
sanallaştırma) önerilir; `sudo netlab doctor` denetler. Ayrıntılar: [VM imajları](docs/vm-imajlari.md).

## Sistem gereksinimleri

- Önerilen: 2 vCPU, 4 GB RAM, 20 GB disk (Ubuntu 24.04 Server, amd64)
- İnternet erişimi (kurulumda paket ve imaj indirme)
- Tarayıcı: güncel Chrome, Edge veya Firefox

## Sorun mu var?

Önce `sudo netlab doctor` çalıştırın; her sorun için ne yapılacağını yazar. Ayrıca
[Sorun giderme](docs/sorun-giderme.md) belgesine bakın.

## Lisans ve imajlar notu

Cihaz imajları (Alpine + FRR) açık kaynaktır ve kurulumda derlenir. Kendi sahip olduğunuz
Cisco, Juniper vb. üretici imajlarını yükleyebilirsiniz; bu imajlar **size aittir**, NetLab ile dağıtılmaz ve lisans
koşulları sizin sorumluluğunuzdadır.
