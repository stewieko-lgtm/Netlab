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

## Lab başlamıyor

- "imajı bulunamadı": `sudo ./images/build.sh`.
- Başlatma sonrası durum "Hata": `sudo journalctl -u netlab -n 100 --no-pager` içinde ayrıntı vardır.
- Servis çöktüyse: yeniden başlayınca artık kaynakları (konteynerler, `nl-` arayüzleri) kendisi temizler.

## Tamamen temizden kurmak

`sudo ./deploy/uninstall.sh --purge` (lab'larınızı ve parolayı siler), sonra `sudo ./deploy/install.sh`.
