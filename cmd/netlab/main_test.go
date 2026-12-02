package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/stewieko-lgtm/netlab/internal/config"
)

func stdinWith(t *testing.T, s string) *os.File {
	t.Helper()
	p := filepath.Join(t.TempDir(), "stdin")
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

func TestVersionAndUnknown(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run([]string{"version"}, &out, &errb); code != 0 || !strings.HasPrefix(out.String(), "netlab ") {
		t.Errorf("version: %d %q", code, out.String())
	}
	if code := run([]string{"bilinmeyen"}, &out, &errb); code != 2 || !strings.Contains(errb.String(), "Bilinmeyen komut") {
		t.Errorf("bilinmeyen: %d %q", code, errb.String())
	}
}

func TestServeRefusesWithoutPassword(t *testing.T) {
	dir := t.TempDir()
	var out, errb bytes.Buffer
	if code := cmdServe([]string{"-config", filepath.Join(dir, "yok.json")}, &out, &errb); code != 1 || !strings.Contains(errb.String(), "netlab passwd") {
		t.Errorf("config yok: %d %q", code, errb.String())
	}
	errb.Reset()
	p := filepath.Join(dir, "c.json")
	if err := config.Save(p, config.Defaults()); err != nil {
		t.Fatal(err)
	}
	if code := cmdServe([]string{"-config", p}, &out, &errb); code != 1 || !strings.Contains(errb.String(), "netlab passwd") {
		t.Errorf("parola yok: %d %q", code, errb.String())
	}
}

func TestPasswd(t *testing.T) {
	p := filepath.Join(t.TempDir(), "etc", "config.json")
	var out, errb bytes.Buffer
	if code := cmdPasswd([]string{"-config", p}, stdinWith(t, "kisa\n"), &out, &errb); code != 1 {
		t.Errorf("kısa parola kabul edildi: %d", code)
	}
	if _, err := os.Stat(p); err == nil {
		t.Error("başarısız passwd dosya yazdı")
	}
	if code := cmdPasswd([]string{"-config", p}, stdinWith(t, "uzun-parola-1\n"), &out, &errb); code != 0 {
		t.Fatalf("passwd: %d %s", code, errb.String())
	}
	c, err := config.Load(p)
	if err != nil || bcrypt.CompareHashAndPassword([]byte(c.PasswordHash), []byte("uzun-parola-1")) != nil || len(c.SessionSecret) != 64 {
		t.Fatalf("config: %+v err=%v", c, err)
	}
	old := c.SessionSecret
	if code := cmdPasswd([]string{"-config", p}, stdinWith(t, "baska-parola-2"), &out, &errb); code != 0 {
		t.Fatal(errb.String())
	}
	c, _ = config.Load(p)
	if c.SessionSecret == old || bcrypt.CompareHashAndPassword([]byte(c.PasswordHash), []byte("baska-parola-2")) != nil {
		t.Error("parola değişince sessionSecret yenilenmeli ve hash güncellenmeli")
	}
}

func TestDoctorRuns(t *testing.T) {
	var out, errb bytes.Buffer
	cmdDoctor([]string{"-config", filepath.Join(t.TempDir(), "yok.json")}, &out, &errb)
	if !strings.Contains(out.String(), "✗ Yapılandırma dosyası yok") || !strings.Contains(out.String(), "nft") {
		t.Errorf("doctor çıktısı:\n%s", out.String())
	}
}
