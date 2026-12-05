package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/api"
	"github.com/stewieko-lgtm/netlab/internal/cgroups"
	"github.com/stewieko-lgtm/netlab/internal/config"
	"github.com/stewieko-lgtm/netlab/internal/images"
	"github.com/stewieko-lgtm/netlab/internal/lab"
	"github.com/stewieko-lgtm/netlab/internal/labzip"
	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
	"github.com/stewieko-lgtm/netlab/internal/runtime/docker"
	"github.com/stewieko-lgtm/netlab/internal/runtime/netnsrt"
	"github.com/stewieko-lgtm/netlab/internal/runtime/qemurt"
	"github.com/stewieko-lgtm/netlab/internal/runtime/router"
	"github.com/stewieko-lgtm/netlab/internal/store"
	"github.com/stewieko-lgtm/netlab/internal/sysinfo"
	"github.com/stewieko-lgtm/netlab/internal/templates"
	"github.com/stewieko-lgtm/netlab/internal/trace"
	"github.com/stewieko-lgtm/netlab/internal/version"
	"github.com/stewieko-lgtm/netlab/internal/webproxy"
)

func newRuntime(cfg config.Config) (rt.Runtime, error) {
	switch cfg.Runtime {
	case config.RuntimeNetns:
		return netnsrt.New()
	default:
		return docker.New(""), nil
	}
}

func cmdServe(args []string, stdout, stderr io.Writer) int {
	fs, path := commonFlags("serve", stderr)
	showVersion := fs.Bool("version", false, "sürümü yazdır ve çık")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *showVersion {
		fmt.Fprintln(stdout, "netlab", version.Version)
		return 0
	}
	log := slog.New(slog.NewTextHandler(stderr, nil))

	cfg, err := config.Load(*path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		fmt.Fprintf(stderr, "Yapılandırma dosyası bulunamadı (%s).\nÖnce parolayı ayarlayın: sudo netlab passwd\n", *path)
		return 1
	case err != nil:
		fmt.Fprintln(stderr, "Hata:", err)
		return 1
	case cfg.PasswordHash == "":
		fmt.Fprintf(stderr, "Web arayüzü parolası ayarlanmamış (%s).\nÖnce şunu çalıştırın: sudo netlab passwd\n", *path)
		return 1
	}

	// cgroup v2 CPU tavanı: hiçbir alt süreç başlamadan önce kurulur (süreçler taşınır).
	cgMgr, err := cgroups.Setup(cgroups.Options{})
	if err != nil {
		log.Warn("cgroup kurulumu başarısız; CPU tavanı kullanılamaz", "err", err)
	}
	if !cgMgr.Available() {
		log.Info("cgroup CPU tavanı kullanılamıyor", "neden", cgMgr.Reason())
	} else if err := cgMgr.Sweep(); err != nil {
		log.Warn("cgroup süpürme başarısız", "err", err)
	}

	secret := cfg.SessionSecret
	if secret == "" {
		if secret, err = config.NewSecret(); err != nil {
			fmt.Fprintln(stderr, "Hata:", err)
			return 1
		}
		log.Warn("sessionSecret yapılandırmada yok; rastgele üretildi (yeniden başlatınca oturumlar kapanır). `netlab passwd` kalıcı bir anahtar yazar.")
	}

	creds := newCredentials(*path, cfg, []byte(secret), log)
	baseRT, err := newRuntime(cfg)
	if err != nil {
		fmt.Fprintln(stderr, "Runtime başlatılamadı:", err)
		return 1
	}
	qemuOpts := qemurt.Options{
		VMsDir: cfg.VMsDir(), QemuBinary: cfg.VM.QemuBinary, QemuImg: cfg.VM.QemuImg,
		AllowTCG: cfg.VM.TCGAllowed(),
		Log:      func(msg string, a ...any) { log.Info(msg, a...) },
	}
	if cgMgr.Available() {
		qemuOpts.Cgroups = cgMgr
	}
	qemuRT := qemurt.New(qemuOpts)
	runtimeImpl, err := router.New(map[model.NodeKind]rt.Runtime{
		model.KindPC: baseRT, model.KindRouter: baseRT, model.KindVM: qemuRT,
	})
	if err != nil {
		fmt.Fprintln(stderr, "Runtime başlatılamadı:", err)
		return 1
	}
	if d, ok := baseRT.(*docker.Runtime); ok {
		d.Log = func(msg string, a ...any) { log.Warn(fmt.Sprintf(msg, a...)) }
		pctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := d.Ping(pctx); err != nil {
			log.Warn("Docker'a ulaşılamıyor; lab deploy başarısız olur (netlab doctor ile bakın)", "err", err)
		}
		cancel()
	}

	if err := os.MkdirAll(cfg.LabsDir(), 0o755); err != nil {
		fmt.Fprintln(stderr, "Veri dizini oluşturulamadı:", err)
		return 1
	}
	st := &store.Store{Dir: cfg.LabsDir()}
	for _, d := range []string{cfg.ImagesDir(), cfg.VMsDir()} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			fmt.Fprintln(stderr, "Veri dizini oluşturulamadı:", err)
			return 1
		}
	}
	cat := templates.Catalog()
	lib := &images.Library{
		Dir: cfg.ImagesDir(), QemuImg: cfg.VM.QemuImg, Suggest: cat.Suggest,
		Log:            func(f string, a ...any) { log.Info(fmt.Sprintf(f, a...)) },
		MaxUploadBytes: int64(cfg.VM.MaxUploadGB) << 30,
	}
	if err := lib.Init(); err != nil {
		fmt.Fprintln(stderr, "İmaj kütüphanesi başlatılamadı:", err)
		return 1
	}
	lib.DiskInUse = qemuRT.DisksUsingImage
	lib.CleanupStale(7 * 24 * time.Hour)
	// Çöken süreçlerden kalan lab zip geçici girdileri (açılışta hiçbir istek
	// çalışmadığından 1 saatlik eşik güvenlidir).
	sweepLabzipTmp := func(maxAge time.Duration) {
		now := time.Now()
		n := labzip.SweepStale(filepath.Join(cfg.DataDir, "tmp"), labzip.ImportTmpPrefixes, maxAge, now) +
			labzip.SweepStale(filepath.Join(cfg.VMsDir(), ".tmp"), labzip.ExportTmpPrefixes, maxAge, now)
		if n > 0 {
			log.Info("eski lab zip geçici girdileri silindi", "adet", n)
		}
	}
	sweepLabzipTmp(time.Hour)
	mgmtPool, err := cfg.VM.MgmtPrefix()
	if err != nil {
		fmt.Fprintln(stderr, "Hata:", err)
		return 1
	}
	lo, hi, err := cfg.VM.WebPortRange()
	if err != nil {
		fmt.Fprintln(stderr, "Hata:", err)
		return 1
	}
	wp := &webproxy.Pool{Lo: lo, Hi: hi, BindAddr: cfg.VM.WebBind, Log: func(m string, a ...any) { log.Info(m, a...) }}
	qemuBin, qemuInfo := cfg.VM.QemuBinary, "yok"
	if qemuBin == "" {
		qemuBin = config.DefaultQemuBinary
	}
	if p, err := exec.LookPath(qemuBin); err == nil {
		qemuInfo = p
	}
	kvmInfo := "yok (TCG)"
	if _, err := os.Stat("/dev/kvm"); err == nil {
		kvmInfo = "var"
	}
	log.Info(fmt.Sprintf("VM desteği: qemu=%s, kvm=%s, imaj dizini=%s", qemuInfo, kvmInfo, cfg.ImagesDir()))

	mgr := lab.New(runtimeImpl, nil, cfg.Uplink)
	mgr.Log = log
	mgr.VM = &lab.VMSupport{
		Resolve: api.NewVMResolver(cat, lib), MemAvailable: lab.MemAvailableFromProc,
		RAMCheck: cfg.VM.RAMCheckEnabled(), MgmtPool: mgmtPool,
		RAMOvercommit: cfg.VM.OvercommitFactor(),
		KSM:           func() (sysinfo.KSMInfo, error) { return sysinfo.ReadKSM("/sys") },
	}
	mgr.BootConcurrency = cfg.VM.BootLimit()

	cctx, ccancel := context.WithTimeout(context.Background(), 2*time.Minute)
	if err := mgr.Cleanup(cctx); err != nil {
		log.Warn("başlangıç temizliği tamamlanamadı", "err", err)
	}
	ccancel()
	purgeOrphans(mgr, runtimeImpl, qemuRT, cfg.LabsDir(), log)

	tr := trace.New()
	stopAttach := trace.Attach(mgr, tr)
	capMgr := trace.NewCaptureManager(trace.CaptureOptions{
		Dir: filepath.Join(cfg.DataDir, "captures"), Resolve: mgr.LinkEndpoint, Log: log,
	})
	stopCapAttach := trace.AttachCaptures(mgr, capMgr)

	srv := api.New(api.Options{
		Store: st, Manager: mgr, Tracer: tr, Captures: capMgr, Runtime: runtimeImpl,
		PasswordHash: cfg.PasswordHash, SessionSecret: []byte(secret), Credentials: creds.Get,
		DefaultImages: docker.DefaultImages, Logger: log,
		Images: lib, Templates: cat, MaxUploadBytes: lib.MaxUploadBytes, WebProxy: wp,
		TempDir: filepath.Join(cfg.DataDir, "tmp"),
	})
	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		fmt.Fprintln(stderr, "Dinlenemedi:", err)
		stopAttach()
		stopCapAttach()
		capMgr.Close()
		tr.Close()
		return 1
	}
	httpSrv := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout: 120 * time.Second,
	}
	fmt.Fprintf(stdout, "NetLab %s dinleniyor: http://%s (runtime: %s)\n", version.Version, ln.Addr(), runtimeImpl.Name())

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	// SIGHUP: config'teki parola/anahtarı hemen yeniden oku.
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	defer signal.Stop(hup)
	go func() {
		for range hup {
			creds.Reload()
		}
	}()
	go func() {
		t := time.NewTicker(6 * time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				lib.CleanupStale(7 * 24 * time.Hour)
				// Çalışan uzun bir indirme/yükleme silinmesin diye periyodik eşik 24 saat.
				sweepLabzipTmp(24 * time.Hour)
			}
		}
	}()
	serveErr := make(chan error, 1)
	go func() { serveErr <- httpSrv.Serve(ln) }()

	code := 0
	select {
	case <-ctx.Done():
		log.Info("kapatılıyor")
	case err := <-serveErr:
		log.Error("HTTP sunucusu durdu", "err", err)
		code = 1
	}

	// Temiz kapanış: HTTP -> WS/arka plan deploy'lar -> lab'lar -> izleme.
	sctx, scancel := context.WithTimeout(context.Background(), 5*time.Second)
	_ = httpSrv.Shutdown(sctx)
	scancel()
	srv.Close()
	wp.CloseAll()
	if !destroyAll(mgr, log) {
		code = 1
	}
	stopAttach()
	stopCapAttach()
	capMgr.Close()
	tr.Close()
	log.Info("kapatıldı")
	return code
}

// destroyAll bilinen tüm lab'ları paralel yıkar; hepsi temizse true döner.
// purgeOrphans store'da olmayan lab'ların kalıcı verisini (VM diskleri, durmuş
// konteynerler) siler. Cleanup'tan sonra, hiçbir lab kurulmadan önce çağrılır.
func purgeOrphans(m *lab.Manager, r rt.Runtime, q *qemurt.Runtime, labsDir string, log *slog.Logger) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cand := map[string]bool{}
	if ids, err := q.PersistedLabs(ctx); err == nil {
		for _, id := range ids {
			cand[id] = true
		}
	}
	if hs, err := r.ListAll(ctx); err == nil {
		for _, h := range hs {
			if h.LabID != "" {
				cand[h.LabID] = true
			}
		}
	}
	for id := range cand {
		// Bozuk (okunamayan) topoloji dosyası da lab'ın var olduğunu gösterir; yalnızca dosyası olmayanlar silinir.
		if _, err := os.Stat(filepath.Join(labsDir, id+".json")); err == nil || !model.ValidID(id) {
			continue
		}
		if err := m.PurgeLab(ctx, id); err != nil {
			log.Warn("sahipsiz lab verisi silinemedi", "lab", id, "err", err)
		} else {
			log.Info("sahipsiz lab verisi silindi", "lab", id)
		}
	}
}

func destroyAll(m *lab.Manager, log *slog.Logger) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := true
	for _, st := range m.List() {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := m.Destroy(ctx, st.ID); err != nil {
				log.Error("lab yıkılamadı", "lab", st.ID, "err", err)
				mu.Lock()
				ok = false
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return ok
}
