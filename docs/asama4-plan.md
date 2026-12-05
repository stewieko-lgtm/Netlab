# Aşama 4 — kaynak tasarrufu uygulama planı (geliştirici referansı)

> Bu belge uygulama sırasında kullanılan geliştirici planıdır; güncel kullanıcı belgeleri için [kullanim.md](kullanim.md).

Hedef senaryo: tek sunucuda 23 × vJunos-switch (4 vCPU, 5 GB) + Junos Space (8 vCPU, 32 GB).
Üç özellik: (A) KSM + zram + RAM aşırı tahsisi, (B) düğüm başına CPU tavanı (cgroup v2) + şablon
en az RAM uyarısı, (C) sıralı VM açılışı (qemu `-S` + global kuyruk).

Genel: Go 1.22, GOTOOLCHAIN=local, yeni Go bağımlılığı yok, ön yüzde yeni bağımlılık yok. Yeni isteğe
bağlı runtime arayüzleri `internal/runtime/extensions.go`'da. Yeni Go paketi yalnızca `internal/cgroups`.

## Kararlar
- **A1 KSM**: yeni `deploy/netlab-memtune.service` (oneshot; `pages_to_scan=1000`, `sleep_millisecs=50`,
  `run=1`; `After=qemu-kvm.service`; `ConditionPathExists=/sys/kernel/mm/ksm/run`; ExecStop `run=0`).
  args.go `-machine` satırına `,mem-merge=on` açıkça eklenir (Machine `vmTokenRe` virgüle izin vermez → güvenli).
- **A2 zram**: `zram-tools` (zramswap); `/etc/default/zramswap` NetLab işaretli başlıkla `ALGO=zstd`,
  `PERCENT=50`, `PRIORITY=100`. `/proc/swaps`'ta zaten `/dev/zram*` varsa atlanır; paket kurulamazsa uyarı.
  install.sh varsayılan olarak bellek ayarını yapar; `--no-memtune` atlar; `--dry-run`'a uyar. uninstall.sh
  birimi ve (yalnızca NetLab işaretliyse) zramswap'ı kapatır/kaldırır, paketi silmez. `vm.swappiness`'e dokunulmaz.
- **A3** `config.VMConfig.RAMOvercommit float64 json:"ramOvercommit,omitempty"`: 0 → 1.0; geçerli 1.0–4.0
  (NaN/diğer → yapılandırma hatası). RAM denetimi: `need > free × 0.9 × factor` ise ret.
- **B1 Düğüm başına vCPU/RAM ZATEN VAR**: `Node.Config["cpus"]`/`Config["ramMb"]` (api/vmresolve.go:72-86,
  Inspector.tsx:244-267). Yeni `model.Node.Resources` alanı EKLENMEZ (çift kaynak olmasın). Bunun yerine
  aynı desenle `Config["cpuLimitPct"]` eklenir: 0/boş = sınırsız, geçerli 10–6400 (100 = 1 çekirdek);
  vmresolve doğrular (geçersizse mevcut desendeki gibi çözüm hatası) ve `VMSpec.CPULimitPct`'e yazar.
  `addNode` cpus/ramMb kopyalamaya devam eder (davranış değişmez). Konteyner CPU tavanı bu aşamada YOK.
- **B2 cgroup v2 CPU tavanı**: `netlab.service`'e `Delegate=yes`. Açılışta (serve, alt süreç başlamadan)
  yalnızca şu koşullarda etkin: `/sys/fs/cgroup/cgroup.controllers` var, `/proc/self/cgroup` yolu
  `.service` ile bitiyor, `cgroup.subtree_control` yazılabilir. Etkinse tüm `cgroup.procs` pid'leri
  `<self>/main`'e taşınır, `<self>/cgroup.subtree_control`'a `+cpu` (sonra `+memory`, hatası yalnızca uyarı).
  Her VM için `<self>/vm-<hex(sha256(lab+"/"+node))[:12]>`; `cpu.max` = `max 100000` ya da
  `<pct*1000> 100000`. qemu (nsenter) `SysProcAttr.UseCgroupFD/CgroupFD` ile doğrudan gruba başlatılır;
  `cmd.Start` ENOSYS/EINVAL/EPERM/EBUSY dönerse komut yeniden kurulup fd'siz başlatılır ve pid
  `cgroup.procs`'a yazılır. Kullanılamıyorsa `CPULimitPct>0` düğüm için qemurt `WarningSource` uyarısı,
  VM yine başlar. Release/Remove'da grup rmdir (EBUSY'de 10 × 50 ms). Açılışta boş `vm-*` süpürülür.
  Kök dizinler enjekte edilebilir (testte sahte cgroupfs).
- **B3** `templates.Template.MinRAMMB`: vjunos-switch 5120, vjunos-router 5120, vsrx 4096, junos-space 16384,
  diğerleri 0. `VMSpec.MinRAMMB` (bilgi). RAM altındaysa ret YOK, `m.warn` uyarısı. Junos Space varsayılanı
  32768 kalır. devicetypes `defaults.minRamMb` (omitempty).
- **C1** `config.VMConfig.BootConcurrency int json:"bootConcurrency,omitempty"`: 0 → 3; -1 → sınırsız
  (Manager'a 0); 1..64 aynen; diğerleri hata. `lab.Manager.BootConcurrency` 0 = sınırsız (testler değişmez);
  varsayılan 3 yalnızca serve.go'dan. Sınır tüm lab'lar için ortak, FIFO.
- **C2** Kuyruk etkin ve runtime `rt.BootGate` ise `VMSpec.StartPaused=true` → qemu `-S`. Düğüm izleyicisi
  (nodeops.go watchNodeVM) önce kuyruktan yer alır (durum `queued`, `queuePos`), sonra `ResumeBoot`
  (HMP `cont`), sonra mevcut WaitReady. Yer bırakılır: hazır/hata/zaman aşımı/ctx iptali (stop, restart,
  destroy) ya da en geç `bootSlotMax = 10 dk`. ReadyRegex olmayan şablonlarda yer `bootHold = 60 sn` tutulur
  (alanlar testte değiştirilebilir).
- **C3** Router `ResumeBoot`'u `pick(h)` ile iletir; uygulamayan → `rt.ErrUnsupported` (lab başarı sayar).
- **C4** queued düğümde snapshot al/dön/sil → `rt.ErrSnapshotRule` (409); listeleme serbest.
- **C5** `NodeState.QueuePos` / `Event.QueuePos` (`json:"queuePos,omitempty"`).
- **C6** qemurt `vm.paused` (bellekte): Start'ta `spec.VM.StartPaused`'tan; ResumeBoot sonrası false;
  `stopLocked`/Release paused ise nazik kapatmayı atlayıp doğrudan öldürür (yoksa 20 sn takılır).
- **C7** `linkLive`, konsol kapıları (api/vnc.go, api/ws.go) ve `labUsage` (api/system.go) queued'u da canlı sayar;
  `NodeAction` queued düğümde stop/restart'a izin verir.

## Model/Config
- config.go: `RAMOvercommit`, `BootConcurrency`; `func (v VMConfig) OvercommitFactor() float64`,
  `func (v VMConfig) BootLimit() int`; Validate genişler; normalize dokunmaz.
- runtime.go VMSpec: `CPULimitPct int`, `StartPaused bool`, `MinRAMMB int`; ValidateVMSpec CPULimitPct 0|10..6400.
- templates.go: `MinRAMMB int`.
- lab/state.go: `StatusQueued Status = "queued"`; `NodeState.QueuePos`, `Event.QueuePos`.
- lab.VMSupport: `RAMOvercommit float64`; `KSM func() (sysinfo.KSMInfo, error)` (nil → sysinfo.ReadKSM varsayılanı).
- lab.Manager: `BootConcurrency int` (dışa açık); dışa kapalı `bootOnce`, `bootQ`, `bootHold`, `bootSlotMax`.

## Runtime eklentileri
```go
// BootGate isteğe bağlıdır: StartPaused ile duraklatılmış başlatılan düğümün açılışını sürdürür.
// Duraklatılmış değilse nil (idempotent); çalışmıyorsa hata.
type BootGate interface{ ResumeBoot(ctx context.Context, h Handle) error }
```
- qemurt: args.go `-S` (yalnızca StartPaused) + `mem-merge=on`; boot.go ResumeBoot (mon.sock ≤15 sn bekle,
  `hmpDo(ctx, MonSock, "cont", 30s)` + `hmpFailure`, HMP sırasında `v.mu` tutulmaz); cgroup.go
  `CgroupPlacer{Available() bool; Create(name string, cpuPct int) (*os.File, error); AddProc(name string, pid int) error; Remove(name string) error}`,
  `Options.Cgroups` (nil = yok), `cgName(lab,node)`; qemurt `TakeWarnings` (WarningSource).
- router: ResumeBoot; fake: `Call{Method:"ResumeBoot"}`, `WithResume(delay, err)`.

## Lab
- vm.go prepareVMs: döngüde Resolve sonrası `m.checkNodeResources(e, n, &spec)` (resources.go) ve
  `m.gateSpec(&spec)` (bootqueue.go); RAM bloğu `m.checkRAM(e, totalMB)` (ramcheck.go).
- ramcheck.go: hata `Yetersiz RAM: %.1f GB gerekli, sınır %.1f GB (boş %.1f GB × 0,9 × aşırı tahsis %.2g). <KSM notu> Düğüm RAM'lerini düşürün ya da config.json'da vm.ramOvercommit (1.0–4.0) değerini artırın.`
  KSM notu: "KSM açık (şu an %.1f GB tasarruf)" / "KSM kapalı — sudo ./deploy/install.sh ile açılabilir" /
  "KSM durumu okunamadı". factor>1 ve need > free×0.9 → uyarı "RAM aşırı tahsisli; KSM/swap yoksa OOM riski".
- resources.go: MinRAMMB uyarısı `"%s: RAM %d MB, %s şablonu için önerilen en az %d MB; cihaz açılmayabilir"`.
- manager.go startNode: vm ve StartPaused → StatusQueued, yoksa booting. setNode/setNodeIfHandle QueuePos'u olaya taşır.
- bootqueue.go: `bootQueue{mu; limit, active int; waiters}`; `acquire(ctx, onPos func(int)) (release func(), err error)`
  (release sync.Once; iptal/verilmiş yarışında sızıntı yok; konum geri çağrıları kilit dışında);
  `m.bootQueue()` (BootConcurrency<=0 → nil); `m.gateSpec`; `m.BootStats() (limit, active, queued int)`.
- nodeops.go watchNodeVM: plandaki akış (gated ise acquire → booting → ResumeBoot → WaitReady → gerekirse bootHold).
- snapshots.go: queued → `fmt.Errorf("%w: düğüm açılış sırasında bekliyor", rt.ErrSnapshotRule)`.

## API
| Uç | Değişiklik |
|---|---|
| GET /api/devicetypes | vm `defaults.minRamMb` (omitempty) |
| GET /api/system | `"ksm":{"enabled","sharedBytes","savedBytes"}` (yoksa alan yok); `"swap":{"total","free","zram"}`; `"boot":{"limit","active","queued"}`; labs[].nodes queued'u içerir |
| WS lab olayı / state | `status:"queued"`, `queuePos` |
| Snapshot al/dön/sil | queued → 409 |
| VNC / seri konsol WS | queued da kabul |
| Topoloji | `nodes[].config.cpuLimitPct` (vmresolve doğrular) |

## Ön yüz
- types.ts: Status'a `'queued'`; NodeState/LabEvent `queuePos?`; DeviceType.defaults `minRamMb?`; SystemInfo `ksm?`, `swap?`, `boot?`.
- store/editor.ts: `RuntimeInfo.queuePos`; `setNodeStatus(id, status, queuePos?)`; Editor.tsx olayı iletir.
- STATUS_TEXT.queued = 'Sırada' (DeviceNode.tsx, TopBar.tsx); `.status-queued` CSS; rozet "Sırada (n)".
- nodeops.ts/actions.ts/Inspector canConsole: queued; SnapshotList queued'da devre dışı; NodeRuntimeSection "Açılış sırasında: n.".
- Inspector VM kaynak alanları: mevcut vCPU/RAM'e "CPU tavanı %" (config.cpuLimitPct; yer tutucu "sınırsız",
  ipucu "100 = 1 çekirdek") ve RAM < minRamMb sarı uyarısı; doğrulama yardımcıları `model/resources.ts`.
- ResourceIndicator: düğme "RAM x/y GiB · KSM −z GiB"; panelde KSM, Swap (zram), "Açılış sırası: a açılıyor, q sırada (sınır n)".

## Kurulum/doctor
- install.sh: sch_netem bloğundan sonra "Bellek ayarı (KSM + zram)" adımı; netlab-memtune.service kurulur/etkinleştirilir.
- netlab.service: `Delegate=yes` (+ yorum).
- doctor.go (levelWarn): KSM kapalı / swap-zram yok; KSM tasarruf bilgisi; cgroup v2 yok; `systemctl show netlab -p Delegate` = no.

## Adımlar
- **Dalga 0 (paralel)**: S0a backend iskeleti (config, runtime.go, extensions.go, router, fake, templates.go,
  lab/state.go, manager.go, vm.go kancaları, lab/{ramcheck,resources,bootqueue}.go saplamaları, sysinfo türleri,
  internal/cgroups API saplaması, qemurt Options.Cgroups + paused + newCmd + cgroup.go no-op, serve.go kablolama);
  S0b ön yüz iskeleti (types.ts, editor.ts, Editor.tsx, STATUS_TEXT, Inspector canConsole).
- **Dalga 1 (paralel, dosyalar ayrık)**: A1 bellek backend (sysinfo, ramcheck, api/system); A2 kurulum/doctor;
  B1 cgroups paketi; B2 qemurt cgroup; B3 kaynak çözümü (vmresolve, catalog, devicetypes, lab/resources);
  C1 kuyruk (lab/bootqueue, nodeops, snapshots, api/vnc, api/ws); C2 qemurt açılış (args, boot.go, fake_test);
  F1 kaynak göstergesi; F2 Inspector kaynak alanları; F3 kuyruk UI.
- **Dalga 2**: entegrasyon testi (vm_boot_queue), `make web`, belgeler.

## Riskler
- Delegate=yes yalnızca birim yeniden kurulunca etkin; elle `sudo netlab serve` (.scope) → tavan yok, uyarı.
- clone3/UseCgroupFD başarısızlığında geri düşüş; seccomp'lu ortamda ENOSYS.
- KillMode=mixed alt grupları da öldürür; adopt yeniden başlatmalar arası fiilen olmaz.
- ReadyRegex hiç eşleşmezse yer en fazla 10 dk tutulur.
- Duraklatılmış VM'lerin RAM'i henüz ayrılmamıştır; ardışık deploy'lar birlikte aşırı tahsis edebilir.
- KSM THP'leri böler ve ksmd CPU harcar; tasarruf kurulu sistemde ölçülmeli.
- ramOvercommit > 1.5 ve zram yoksa OOM riski.

## Uygulamada değişenler
Plandan sapmalar (kod gerçeği bu listedir):
- `model.Node.Resources` eklenmedi; düğüm başına vCPU/RAM mevcut `Config["cpus"]`/`Config["ramMb"]` ile, CPU tavanı yeni `Config["cpuLimitPct"]` ile ayarlanır (boş = sınırsız).
- Konteyner (docker/netnsrt) CPU tavanı bu aşamada yok.
- "Yetersiz RAM" hata metni eski öneki korur: `Yetersiz RAM: X GB gerekli, Y GB boş (sınır Z GB = boş × 0,9 × aşırı tahsis f). <KSM notu>. …`
- KSM `savedBytes` = `pages_sharing × sayfa boyutu` (çekirdek belgesindeki "ne kadar tasarruf" tanımı).
- Kuyruk iki aşamalıdır: `enter` izleyici goroutine'inden önce senkron çağrılır (FIFO sırası ID sırası), `wait` goroutine'de beklenir.
- cgroup geri düşüş hata listesine `EBADF` eklendi (fd bir cgroup dizini değilse clone3 bunu döndürür).
- install.sh: `/etc/default/zramswap` yalnızca tümü yorum (paket stoku) ise `.netlab-yedek` yedeğiyle üzerine yazılır; elle düzenlenmişse dokunulmaz.
