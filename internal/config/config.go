// Package config NetLab sunucusunun yapılandırma dosyasını okur ve yazar.
package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// DefaultPath varsayılan yapılandırma dosyasının yoludur.
const DefaultPath = "/etc/netlab/config.json"

// Runtime değerleri.
const (
	RuntimeDocker = "docker"
	RuntimeNetns  = "netns"
)

// Config yapılandırma dosyasının içeriğidir.
type Config struct {
	// Listen dinlenecek adres (varsayılan 0.0.0.0:8080).
	Listen string `json:"listen"`
	// DataDir veri dizini (varsayılan /var/lib/netlab); topolojiler <DataDir>/labs altındadır.
	DataDir string `json:"dataDir"`
	// Runtime "docker" | "netns" (varsayılan docker).
	Runtime string `json:"runtime"`
	// Uplink internet çıkış arayüzü; boşsa otomatik bulunur.
	Uplink string `json:"uplink"`
	// PasswordHash bcrypt karmasıdır.
	PasswordHash string `json:"passwordHash"`
	// SessionSecret oturum çerezlerini imzalayan gizli anahtardır (hex).
	SessionSecret string `json:"sessionSecret"`
}

// Defaults varsayılan değerleri döner.
func Defaults() Config {
	return Config{Listen: "0.0.0.0:8080", DataDir: "/var/lib/netlab", Runtime: RuntimeDocker}
}

// Load dosyayı okur; dosya yoksa varsayılanları ve os.ErrNotExist'i sarmalayan
// bir hata döner (çağıran varsayılanlarla devam edebilir). Eksik alanlar
// varsayılanla doldurulur.
func Load(path string) (Config, error) {
	c := Defaults()
	data, err := os.ReadFile(path)
	if err != nil {
		return c, fmt.Errorf("yapılandırma okunamadı: %w", err)
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return Defaults(), fmt.Errorf("yapılandırma %s çözümlenemedi: %w", path, err)
	}
	d := Defaults()
	if c.Listen == "" {
		c.Listen = d.Listen
	}
	if c.DataDir == "" {
		c.DataDir = d.DataDir
	}
	if c.Runtime == "" {
		c.Runtime = d.Runtime
	}
	return c, c.Validate()
}

// Validate değerleri doğrular.
func (c Config) Validate() error {
	switch c.Runtime {
	case RuntimeDocker, RuntimeNetns:
	default:
		return fmt.Errorf("runtime %q geçersiz: \"docker\" veya \"netns\" olmalı", c.Runtime)
	}
	return nil
}

// LabsDir topolojilerin saklandığı dizindir.
func (c Config) LabsDir() string { return filepath.Join(c.DataDir, "labs") }

// Save yapılandırmayı 0600 izinle atomik yazar (parola karması içerir).
func Save(path string, c Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(append(data, '\n')); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// NewSecret 32 baytlık rastgele hex gizli anahtar üretir.
func NewSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
