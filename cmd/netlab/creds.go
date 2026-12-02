package main

import (
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/config"
)

// credentials parola karmasını ve oturum anahtarını config dosyasından güncel tutar:
// dosyanın değişim zamanı/boyutu değiştiyse yeniden okunur (her çağrıda ucuz bir stat),
// ayrıca SIGHUP ile zorla yeniden yüklenir. `netlab passwd` sessionSecret'ı yenilediği
// için eski parola da eski oturum çerezleri de hemen geçersiz olur.
type credentials struct {
	path string
	log  *slog.Logger

	mu     sync.Mutex
	hash   string
	secret []byte
	mtime  time.Time
	size   int64
	// fallbackSecret config'te anahtar yoksa açılışta üretilen rastgele anahtardır.
	fallbackSecret []byte
}

func newCredentials(path string, cfg config.Config, fallback []byte, log *slog.Logger) *credentials {
	c := &credentials{path: path, log: log, hash: cfg.PasswordHash, fallbackSecret: fallback}
	c.secret = c.pick(cfg.SessionSecret)
	if fi, err := os.Stat(path); err == nil {
		c.mtime, c.size = fi.ModTime(), fi.Size()
	}
	return c
}

func (c *credentials) pick(secret string) []byte {
	if secret == "" {
		return c.fallbackSecret
	}
	return []byte(secret)
}

// Get güncel (karma, anahtar) çiftini döner.
func (c *credentials) Get() (string, []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if fi, err := os.Stat(c.path); err == nil && (!fi.ModTime().Equal(c.mtime) || fi.Size() != c.size) {
		c.reloadLocked()
	}
	return c.hash, c.secret
}

// Reload dosyayı koşulsuz yeniden okur (SIGHUP).
func (c *credentials) Reload() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reloadLocked()
}

func (c *credentials) reloadLocked() {
	cfg, err := config.Load(c.path)
	if err != nil || cfg.PasswordHash == "" {
		// Bozuk/yarım dosya: mevcut kimlik bilgileri geçerli kalır (kilitlenmeyi önler).
		if c.log != nil {
			c.log.Warn("yapılandırma yeniden okunamadı; önceki parola geçerli kalıyor", "err", err)
		}
		return
	}
	if fi, err := os.Stat(c.path); err == nil {
		c.mtime, c.size = fi.ModTime(), fi.Size()
	}
	changed := cfg.PasswordHash != c.hash
	c.hash, c.secret = cfg.PasswordHash, c.pick(cfg.SessionSecret)
	if changed && c.log != nil {
		c.log.Info("parola değişti; eski oturumlar geçersiz")
	}
}
