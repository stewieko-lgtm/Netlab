# NetLab — Uygulama planı

**Hedef:** Ubuntu 24.04 VM (VMware/KVM üzerinde, iç içe sanallaştırma) içinde tek binary olarak çalışan,
tarayıcıdan kullanılan ağ emülatörü. MVP: konteyner cihazlar, İnternet bulutu (NAT), web konsol,
kaydet/aç ve ping/traceroute paketlerinin canlı animasyonu.

## Teknoloji kararları
- **Backend: Go** — docker client, vishvananda/netlink + netns, gopacket/afpacket, tusd tek dilde; tek statik binary.
- **Ön yüz: React + Vite + TypeScript + React Flow** — build çıktısı `go:embed` ile binary'ye gömülür.
- **Konsol: xterm.js + WebSocket** (konteyner: pty; ileride QEMU telnet).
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
docs/                vmware-hazirlik.md, kullanim.md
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

## Aşama 2
tusd + Uppy sürükle-bırak imaj yükleme, `qemu-img info` tanıma, imaj kütüphanesi; qemu runtime (tap, seri konsol);
vIOS/CSR/CHR şablonları; tap üzerinde trace.

## Aşama 3
IOL, VNC/noVNC, çoklu lab ve kota, temalar, şekil/not, PNG dışa aktarma, lab zip içe/dışa aktarma.

## Bitti ölçütü (MVP)
Burada: `go test ./...`, `go test -tags integration ./test/...`, `npm run build`, Vitest, shellcheck geçer.
Kullanıcı VM'inde: install.sh biter, `netlab doctor` yeşil; PC–Router–Switch–İnternet topolojisi çizilir,
kaydedilir/açılır, deploy edilir; `ping 8.8.8.8` ve `traceroute` çalışır, yol canlı animasyonla görünür.
