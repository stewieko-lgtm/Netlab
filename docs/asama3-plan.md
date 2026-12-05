# Aşama 3 — uygulama planı (geliştirici referansı)

> Bu belge uygulama sırasında kullanılan geliştirici planıdır; güncel kullanıcı belgeleri için [kullanim.md](kullanim.md).

Kararlar: kalıcılık her zaman açık; imaj (backing) değişince VM diski için hata + "Diski sıfırla";
docker konteynerinde spec özeti değişince yeniden oluştur + uyarı; netnsrt kalıcı değil; day-0
yöntemlerinin hepsi; notlar lab çalışırken de düzenlenebilir; impair simetrik (her iki uç egress'i);
UEFI VARS dosyası kalıcı diskle birlikte korunur.

Genel: yeni isteğe bağlı runtime arayüzleri `internal/runtime/extensions.go`'da. Go 1.22,
GOTOOLCHAIN=local, yeni Go bağımlılığı yok. Ön yüzde tek yeni bağımlılık `html-to-image@1.11.11`.

## Model (S0a)
- `Node.Day0 string json:"day0,omitempty"` (≤64 KiB)
- `Link.Impair *Impairment json:"impair,omitempty"`;
  `Impairment{DelayMs, JitterMs int; LossPct, RateMbit float64}` (json: delayMs, jitterMs, lossPct, rateMbit);
  sınırlar: gecikme 0–60000, jitter 0–10000 (≤ gecikme değil, bağımsız), kayıp 0–100, hız 0–100000 (0 = sınırsız).
- `Topology.Annotations []Annotation json:"annotations,omitempty"`;
  `Annotation{ID string; Kind string ("text"|"rect"|"ellipse"); X, Y, W, H float64; Text string (≤2000);
  Color string (#rrggbb); Opacity *float64 (0–1, yoksa 1); FontSize int (8–96, 0=varsayılan); Z int}`; ID ValidID.

## Runtime eklentileri (S0a: arayüzler; S1/S5/S8/S9: uygulamalar)
```go
var ErrBusy = errors.New("işlem şu an yapılamaz: cihaz çalışıyor")
type Persister interface {
  Release(ctx context.Context, h Handle) error // durdur, ns/süreç bırak, kalıcı veriyi koru
  ResetNode(ctx context.Context, labID, nodeID string) error // çalışıyorsa ErrBusy
  PurgeLab(ctx context.Context, labID string) error
  Persisted(ctx context.Context, labID string) ([]PersistInfo, error)
}
type PersistInfo struct{ NodeID, Runtime string; SizeBytes int64; Snapshots int; UpdatedAt time.Time }
type Snapshotter interface {
  Snapshots(ctx context.Context, lab, node string) ([]Snapshot, error)
  TakeSnapshot(ctx context.Context, lab, node, name string) error
  RevertSnapshot(ctx context.Context, lab, node, name string) error
  DeleteSnapshot(ctx context.Context, lab, node, name string) error
}
type Snapshot struct{ Name string; Created time.Time; VMState bool; VMStateBytes int64 }
type Usage struct{ CPUNanos, RSSBytes uint64 }
type UsageProber interface{ Usage(ctx context.Context, h Handle) (Usage, error) }
type DiskPorter interface {
  ExportDisk(ctx context.Context, lab, node string) (path, backing string, cleanup func(), err error)
  ImportDisk(ctx context.Context, lab, node, src, backingPath string) error
}
```
Router: Release/Usage `pick(h)`; ResetNode/PurgeLab/Persisted tüm uygulayıcılara dağıtılır
(sonuçlar birleşir); Snapshotter/DiskPorter `byKind[vm]`'e. Uygulamayan için: Release → Remove'a
düşer; Usage/Snapshot/Disk → ErrUnsupported; ResetNode/PurgeLab → no-op; Persisted → boş.

## Lab (S0a iskelet)
- `entry`'ye `topo *model.Topology` ve `namer *netplumb.Namer` saklanır (deploy'da).
- Olay `EventLinksChanged = "lab.links"` (LabState ile); trace/attach.go bu olayda yakalamayı yeniden başlatır.
- Düğüm durumu `StatusStopped` lab çalışırken tek düğüm durdurulmuşsa kullanılır.
- Kancalar ayrı dosyalarda saplama: `persist.go: m.releaseNode(ctx, h)` (şimdilik rt.Remove),
  `impair.go: m.applyImpairs(e, topo)` (şimdilik no-op), `day0.go: m.applyDay0(ctx, e, topo)` (no-op).
  manager.go: destroyLocked ve Cleanup → releaseNode; deploy'da linkler kurulduktan sonra applyImpairs;
  cihaz yapılandırmasından (IP/DHCP) sonra applyDay0.
- Plumber: `SetImpairment(ns, ifname string, imp model.Impairment) error`, `SetLinkUp(ns, ifname string, up bool) error`;
  netplumb/impair.go saplama (S2 doldurur); fakeplumb çağrı kaydı.

## API sözleşmesi (S0a'da route + 501 saplama; özellik adımları doldurur)
| Özellik | Uç | Gövde → yanıt |
|---|---|---|
| 7 | GET /api/labs/{id}/disks | → {"nodes":[{"nodeId","runtime","sizeBytes","snapshots","updatedAt"}]} |
| 7 | POST /api/labs/{id}/nodes/{node}/reset ; POST /api/labs/{id}/reset | → {"ok":true}; çalışıyorsa 409 |
| 8 | GET /api/day0/skeleton?kind=router&template= | → {"method":"frr","text":"hostname {{.Hostname}}\n…"} |
| 9 | GET /api/labs/{id}/nodes/{node}/snapshots | → {"snapshots":[{"name","created","vmState","vmStateBytes"}]} |
| 9 | POST /api/labs/{id}/nodes/{node}/snapshots {"name"} (`^[A-Za-z0-9][A-Za-z0-9._-]{0,31}$`) | → 201 Snapshot |
| 9 | POST …/snapshots/{snap}/revert ; DELETE …/snapshots/{snap} | → {"ok":true}; 409 kurallara aykırı |
| 11 | POST /api/labs/{id}/nodes/actions {"action":"start\|stop\|restart","nodes":["r1"]} | → 202 {"accepted":[],"rejected":{"sw1":"neden"}} |
| 12 | POST /api/labs/{id}/links/{link}/captures {"maxBytes","maxSeconds","end":"a\|b\|"} | → 201 Capture |
| 12 | GET /api/labs/{id}/captures ; POST …/captures/{c}/stop ; GET …/captures/{c}/pcap ; DELETE …/captures/{c} | Capture = {id,linkId,status:"running\|stopped",bytes,packets,startedAt,endedAt,reason} ; liste {"captures":[...]} |
| 12 | GET /api/labs/{id}/links/{link}/pcap-stream?maxSeconds= | chunked application/vnd.tcpdump.pcap |
| 12 | GET /ws/capture/{lab}/{c} | metin mesajları {"t","len","src","dst","proto","info"} (≤50/sn) |
| 13 | PUT /api/labs/{id}/links/{link}/impair {"delayMs","jitterMs","lossPct","rateMbit"} | → {"version":n,"applied":bool,"warnings":[]} |
| 10 | GET /api/labs/{id}/export?disks=0\|1 | application/zip |
| 10 | POST /api/labs/import (gövde zip; limitBody istisnası, sınır MaxUploadBytes) | → 201 {"lab":Topology,"warnings":[],"missingImages":[{"nodeId","template","image","reason"}]} |
| 16 | GET /api/system[?lab=] | → {"cpu":{"pct","cores"},"mem":{"total","used","avail"},"disk":{"path","total","free"},"load":[1,5,15],"labs":[{"labId","nodes":[{"nodeId","cpuPct","rssBytes"}]}],"time"} |

İşleyici dosyaları: api/{disks,nodeops,impair,capture,snapshots,labzip,system,day0}.go.

## Adımlar
- Dalga 0: S0a backend iskeleti; S0b ön yüz iskeleti (types, convert.ts yeni alanları korur, store, client sarmalayıcıları,
  boş bileşenler inspector/{Day0Section,NodeRuntimeSection,LinkImpairSection,CaptureSection}.tsx, menus/{NodeMenu,EdgeMenu}.tsx,
  topbar/{ExportImageButton,ResourceIndicator}.tsx, Editor bağlam menüsü olayları).
- Dalga 1 (paralel, dosyalar ayrık): S1 kalıcı disk (qemurt.go, docker/docker.go, lab/persist.go, api/disks.go, serve.go);
  S2 impair (netplumb/impair.go, lab/impair.go, api/impair.go); S3 pcap (trace/pcap.go, trace/capture_session.go, api/capture.go);
  S4 düğüm işlemleri (lab/nodeops.go + manager.go refaktörü, api/nodeops.go); S5 kaynak (internal/sysinfo, qemurt/usage.go,
  docker/usage.go, api/system.go); S6 day0 konteyner (internal/day0/{skeleton,render}.go, lab/day0.go, api/day0.go);
  S7 day0 medya (internal/day0/media.go); F1 notlar; F2 PNG/SVG; F3 kaynak UI.
- Dalga 2: S8 snapshot (qemurt/snapshot.go, hmp.go); S9 zip (internal/labzip, api/labzip.go); F4a-d UI.
- Dalga 3: S11 VM day0 entegrasyonu (templates Day0/Day0Skeleton, VMSpec.ConfigMedia, args, vmresolve, devicetypes day0Method,
  lab/vm.go, install.sh/doctor genisoimage dosfstools mtools).

## Uygulamada değişenler
Plandan sapmalar (kod gerçeği bu listedir):
- `day0.done` işareti kaldırıldı; day-0 her başlatmada uygulanır (kalıcı diskli VM'de konuk ilk açılışta okur).
- `SetLinkImpairLive` ve store güncellemesi (kaydedilen `impair`) lab katmanında değil API işleyicisinde (`api/impair.go`) yapılır.
- Docker konteyner uyarıları (spec değişti, yeniden oluşturuldu) lab uyarılarına (`m.warn`) taşındı.
- `iosxr-iso` day-0 yöntemi eklendi (Cisco XRv 9000, `iosxr_config.txt`).
- Snapshot hata kodları: kural ihlalleri (UEFI canlı snapshot, disk-only snapshot'a çalışırken dönüş, aynı ad, VM olmayan düğüm,
  meşgul disk) 409; bulunamayan disk/snapshot 404; geçersiz ad 400; diğerleri 500.
- Yakalama: lab çalışmıyor ve eşzamanlı sınır 409, disk kotası 507, kapanış 503; içe aktarmada boyut aşımı 413, boş alan 507.
- Disk sıfırlama çalışan lab'da 409; `POST /api/labs/{id}/nodes/actions` çalışmayan lab'da 409.
