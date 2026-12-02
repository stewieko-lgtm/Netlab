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
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/api"
	"github.com/stewieko-lgtm/netlab/internal/config"
	"github.com/stewieko-lgtm/netlab/internal/lab"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
	"github.com/stewieko-lgtm/netlab/internal/runtime/docker"
	"github.com/stewieko-lgtm/netlab/internal/runtime/netnsrt"
	"github.com/stewieko-lgtm/netlab/internal/store"
	"github.com/stewieko-lgtm/netlab/internal/trace"
	"github.com/stewieko-lgtm/netlab/internal/version"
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
	secret := cfg.SessionSecret
	if secret == "" {
		if secret, err = config.NewSecret(); err != nil {
			fmt.Fprintln(stderr, "Hata:", err)
			return 1
		}
		log.Warn("sessionSecret yapılandırmada yok; rastgele üretildi (yeniden başlatınca oturumlar kapanır). `netlab passwd` kalıcı bir anahtar yazar.")
	}

	creds := newCredentials(*path, cfg, []byte(secret), log)
	runtimeImpl, err := newRuntime(cfg)
	if err != nil {
		fmt.Fprintln(stderr, "Runtime başlatılamadı:", err)
		return 1
	}
	if d, ok := runtimeImpl.(*docker.Runtime); ok {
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
	mgr := lab.New(runtimeImpl, nil, cfg.Uplink)
	mgr.Log = log

	cctx, ccancel := context.WithTimeout(context.Background(), 2*time.Minute)
	if err := mgr.Cleanup(cctx); err != nil {
		log.Warn("başlangıç temizliği tamamlanamadı", "err", err)
	}
	ccancel()

	tr := trace.New()
	stopAttach := trace.Attach(mgr, tr)

	srv := api.New(api.Options{
		Store: st, Manager: mgr, Tracer: tr, Runtime: runtimeImpl,
		PasswordHash: cfg.PasswordHash, SessionSecret: []byte(secret), Credentials: creds.Get,
		DefaultImages: docker.DefaultImages, Logger: log,
	})
	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		fmt.Fprintln(stderr, "Dinlenemedi:", err)
		stopAttach()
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
	if !destroyAll(mgr, log) {
		code = 1
	}
	stopAttach()
	tr.Close()
	log.Info("kapatıldı")
	return code
}

// destroyAll bilinen tüm lab'ları paralel yıkar; hepsi temizse true döner.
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
