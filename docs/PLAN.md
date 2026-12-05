# NetLab — Uygulama planı

**Hedef:** Ubuntu 24.04 VM (VMware/KVM üzerinde, iç içe sanallaştırma) içinde tek binary olarak çalışan,
tarayıcıdan kullanılan ağ emülatörü. MVP: konteyner cihazlar, İnternet bulutu (NAT), web konsol,
kaydet/aç ve ping/traceroute paketlerinin canlı animasyonu.

## Teknoloji kararları
- **Backend: Go** — docker client, vishvananda/netlink + netns, gopacket/afpacket tek dilde; tek statik binary.
- **Ön yüz: React + Vite + TypeScript + React Flow** — build çıktısı `go:embed` ile binary'ye gömülür.
- **Konsol: xterm.js + WebSocket** (konteyner: pty; VM: seri konsol; VNC için noVNC).
- **Kalıcılık:** topoloji başına JSON (`/var/lib/netlab/labs/*.json`).
- **Ağ:** p2p linkler veth, çok uçlu segmentler Linux bridge; İnternet: `br-inet` + nftables masquerade + dnsmasq.
  WiFi L2 köprülenemez → NAT şart.
- **Runtime arayüzü:** `docker` (gerçek), `netnsrt` (Docker'sız geliştirme/test), `fake` (birim test).
- Arayüz dili Türkçe; erişim parolalı; LAN'a açık, internete kapalı.

## Klasör yapısı
```
cmd/netlab/main.go
internal/model/      Topology, Node, Link, doğrulama
internal/store/      JSON kaydet/aç
internal/runtime/    Runtime arayüzü; docker/, netnsrt/, fake/
internal/netplumb/   veth, bridge, NAT (netlink)
internal/lab/        deploy/destroy/durum orkestrasyonu
internal/trace/      AF_PACKET+BPF ICMP yakalama, olay hub'ı
internal/console/    pty <-> websocket
internal/api/        REST + WS, gömülü web
web/                 React uygulaması
images/              Dockerfile: alpine-pc, frr-router
deploy/              install.sh, netlab.service
docs/                vmware-hazirlik.md, kullanim.md, vm-imajlari.md, sorun-giderme.md, asama3-plan.md
test/integration/    root + netns testleri (-tags integration)
```

## Aşama 1 (MVP) adımları
1. **İskelet ve model** — go.mod, main.go, model (pc/router/switch/internet, arayüzler, link uçları), doğrulama
   (aynı arayüz iki kez kullanılamaz, internet en fazla bir link, güvenli adlar), JSON store, Makefile.
   Test: `go test ./internal/model ./internal/store`.
2. **netplumb** — CreateVethPair, CreateBridge, AttachToBridge, SetupInternet (ip_forward, nft `netlab` tablosu,
   dnsmasq `--interface=br-inet --bind-interfaces`), Teardown; tüm kaynaklar `nl-<labid>-` önekli.
   Test: integration, netns'ler arası veth ping, bridge'de 3 netns.
3. **Runtime** — Create/Start/Stop/Remove/NetnsPath/Exec/AttachPTY; netnsrt, docker (network none, privileged), fake.
4. **Lab orkestrasyonu** — düğümler → linkler (cihaz-cihaz veth; switch/internet ucu bridge) → IP/DHCP → durum;
   destroy ve önekle artık temizliği. Test: PC–Router–PC ve 3 PC–switch, uçtan uca ping, artık kaynak yok.
5. **trace** — link ucu başına goroutine (LockOSThread + setns), AF_PACKET + BPF `icmp or (udp and ip[8]<=30)`;
   olay `{linkId, from, to, ts, type, id, seq, ttl}`, dedupe, hub. Test: netns zincirinde ping/traceroute sırası.
6. **API + WS** — `/api/labs` CRUD, deploy/destroy, `/api/devicetypes`; `/ws/events`, `/ws/console/{node}`;
   parola + oturum çerezi. Test: httptest + fake runtime; WS echo.
7. **Ön yüz editör** — palet, sürükle-bırak, kablo + arayüz seçimi, özellik paneli, kaydet/aç, deploy/destroy,
   durum rozetleri, SVG ikonlar, koyu/açık tema. Test: Vitest, build, Playwright duman testi.
8. **Ön yüz animasyon + konsol** — olaylarla kenar üzerinde paket noktası (istek mavi, yanıt yeşil,
   time-exceeded turuncu), iz paneli, çift tıkla xterm.js.
9. **Cihaz imajları** — images/alpine-pc, images/frr-router (zebra/ospfd/bgpd, vtysh); switch = Linux bridge.
10. **Kurulum + doküman** — idempotent install.sh (paketler, binary, imaj derleme, systemd, uplink tespiti,
    parola, `netlab doctor`), docs/vmware-hazirlik.md. Test: shellcheck, `--dry-run`.

## Aşama 2 — tamamlandı (kullanıcı VM'inde doğrulanacak: gerçek üretici imajları, KVM'li açılış süreleri, web arayüzü proxy'si)
Kendi parçalı/devam ettirilebilir yükleme protokolü (16 MB parça, offset sorgu; SHA-256, qemu-img info, ISO tanıma,
OVA→qcow2; backing-file'lı imaj reddi), imaj kütüphanesi. Gömülü şablon kataloğu (Juniper vJunos-switch/router, vSRX,
Junos Space; Cisco ISE, IOSv, IOSvL2, C8000v; MikroTik CHR; FortiGate; genel Linux); imajsız şablon palette pasif.
Yeni tür vm; router runtime (docker/netns + qemurt): düğüm başına netns, qcow2 overlay, tap↔arayüz tc mirred, seri
konsol (fan-out), VNC/noVNC, KVM yoksa TCG. Lab başına otomatik yönetim ağı (NAT + DHCP rezervasyonu), web arayüzü
için LAN'a sınırlı TCP proxy. Deploy öncesi RAM kontrolü, booting durumu. doctor/install.sh: qemu, /dev/kvm, nested,
boş alan. Ayrıntı: [vm-imajlari.md](vm-imajlari.md).

## Aşama 3 — tamamlandı (16 öneriden 7–16; kullanıcı VM'inde doğrulanacak: netem, gerçek VM day-0 medyaları, canlı snapshot)
Geliştirici planı: [asama3-plan.md](asama3-plan.md); kullanıcı belgesi: [kullanim.md](kullanim.md).
- **7 Kalıcı diskler:** VM overlay + UEFI VARS, docker konteynerleri korunur; "Diski sıfırla" (düğüm/lab); imaj uyuşmazlık hatası.
- **8 Day-0 (konteyner):** router FRR (vtysh), pc kabuk betiği; şablon değişkenleri; iskelet uç noktası.
- **9 Snapshot:** VM canlı (bellek dahil) ve disk-only; geri dön/sil; UEFI ve çalışırken dönüş kuralları (409).
- **10 Lab zip:** diskli/disksiz dışa aktarma, içe aktarma, eksik imaj raporu.
- **11 Düğüm başına başlat/durdur/yeniden başlat:** sağ tık menüsü, çoklu seçim.
- **12 Paket yakalama:** pcap, canlı özet, Wireshark'a akış; 8 oturum / 1 GiB / 1 saat / 2 GiB kota.
- **13 Link bozma:** netem ile gecikme, jitter, kayıp, hız; canlı uygulama.
- **14 Notlar ve şekiller:** metin, dikdörtgen, elips.
- **15 PNG/SVG dışa aktarma:** diyagram görüntüsü.
- **16 Kaynak göstergesi:** sunucu ve düğüm CPU/RAM/disk.
- VM day-0 medyası: ISO/FAT/disk yöntemleri, şablon başına ([vm-imajlari.md](vm-imajlari.md#6-vm-day-0-yapılandırması)).

## Aşama 4 — uygulanıyor (kaynak tasarrufu)
Geliştirici planı: [asama4-plan.md](asama4-plan.md); kullanıcı belgesi: [kullanim.md](kullanim.md#22-kaynak-ayarları-ve-cpu-tavanı).
- **KSM + zram + RAM aşırı tahsisi:** `netlab-memtune.service`, zram-tools (zstd, %50), `vm.ramOvercommit` (1.0–4.0); `--no-memtune`; doctor uyarıları.
- **CPU tavanı:** düğüm başına `cpuLimitPct` (cgroup v2, `Delegate=yes`); şablon en az RAM uyarısı (`MinRAMMB`).
- **Sıralı VM açılışı:** qemu `-S` + ortak kuyruk (`vm.bootConcurrency`, varsayılan 3); "Sırada (n)" durumu.
- **Kaynak göstergesi:** KSM tasarrufu, swap/zram, açılış sırası.

## Bitti ölçütü (MVP)
Burada: `go test ./...`, `go test -tags integration ./test/...`, `npm run build`, Vitest, shellcheck geçer.
Kullanıcı VM'inde: install.sh biter, `netlab doctor` yeşil; PC–Router–Switch–İnternet topolojisi çizilir,
kaydedilir/açılır, deploy edilir; `ping 8.8.8.8` ve `traceroute` çalışır, yol canlı animasyonla görünür.
