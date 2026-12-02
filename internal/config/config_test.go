package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadMissingReturnsDefaults(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "yok.json"))
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("err = %v", err)
	}
	if c.Listen != "0.0.0.0:8080" || c.DataDir != "/var/lib/netlab" || c.Runtime != RuntimeDocker {
		t.Errorf("varsayılanlar: %+v", c)
	}
}

func TestSaveLoadRoundTripAndPerm(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "config.json")
	in := Defaults()
	in.PasswordHash, in.Listen, in.Uplink = "hash", "127.0.0.1:1", "eth9"
	if err := Save(p, in); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(p)
	if st.Mode().Perm() != 0o600 {
		t.Errorf("izin %v", st.Mode().Perm())
	}
	out, err := Load(p)
	if err != nil || out != in {
		t.Errorf("out=%+v err=%v", out, err)
	}
}

func TestLoadFillsDefaultsAndRejectsBadRuntime(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.json")
	os.WriteFile(p, []byte(`{"passwordHash":"x"}`), 0o600)
	c, err := Load(p)
	if err != nil || c.Listen == "" || c.Runtime != RuntimeDocker {
		t.Errorf("c=%+v err=%v", c, err)
	}
	os.WriteFile(p, []byte(`{"runtime":"kvm"}`), 0o600)
	if _, err := Load(p); err == nil {
		t.Error("geçersiz runtime kabul edildi")
	}
	os.WriteFile(p, []byte(`{bozuk`), 0o600)
	if _, err := Load(p); err == nil {
		t.Error("bozuk JSON kabul edildi")
	}
}
