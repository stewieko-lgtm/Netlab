package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/stewieko-lgtm/netlab/internal/api"
	"github.com/stewieko-lgtm/netlab/internal/config"
)

// serve açıkken `netlab passwd` çalışınca yeni parola geçerli, eski parola ve eski çerez geçersiz olmalı.
func TestPasswordChangeReachesRunningServer(t *testing.T) {
	path := t.TempDir() + "/config.json"
	var out, errb bytes.Buffer
	if code := cmdPasswd([]string{"-config", path}, stdinWith(t, "eski-parola-1\n"), &out, &errb); code != 0 {
		t.Fatalf("passwd: %d %s", code, errb.String())
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	creds := newCredentials(path, cfg, []byte("rastgele"), nil)
	srv := api.New(api.Options{PasswordHash: cfg.PasswordHash, SessionSecret: []byte(cfg.SessionSecret), Credentials: creds.Get})
	defer srv.Close()
	h := srv.Handler()

	login := func(pw string) (int, *http.Cookie) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"password":"`+pw+`"}`))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "10.0.0.1:1234"
		h.ServeHTTP(rec, req)
		for _, c := range rec.Result().Cookies() {
			if c.Name == "netlab_session" {
				return rec.Code, c
			}
		}
		return rec.Code, nil
	}
	me := func(c *http.Cookie) int {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/me", nil)
		req.AddCookie(c)
		h.ServeHTTP(rec, req)
		return rec.Code
	}

	code, oldCookie := login("eski-parola-1")
	if code != 200 || oldCookie == nil || me(oldCookie) != 200 {
		t.Fatalf("ilk giriş: %d", code)
	}

	// çalışan sunucu dururken parola değişir
	if c := cmdPasswd([]string{"-config", path}, stdinWith(t, "yeni-parola-2\n"), &out, &errb); c != 0 {
		t.Fatal(errb.String())
	}
	if code, _ := login("yeni-parola-2"); code != 200 {
		t.Errorf("yeni parola: %d, beklenen 200", code)
	}
	if code, _ := login("eski-parola-1"); code != 401 {
		t.Errorf("eski parola: %d, beklenen 401", code)
	}
	if got := me(oldCookie); got != 401 {
		t.Errorf("eski çerez: %d, beklenen 401", got)
	}
}

func TestCredentialsKeepOldOnBrokenFile(t *testing.T) {
	path := t.TempDir() + "/config.json"
	var out, errb bytes.Buffer
	cmdPasswd([]string{"-config", path}, stdinWith(t, "parola-12345\n"), &out, &errb)
	cfg, _ := config.Load(path)
	creds := newCredentials(path, cfg, []byte("x"), nil)
	h0, s0 := creds.Get()
	if err := writeFile(path, "{bozuk"); err != nil {
		t.Fatal(err)
	}
	if h, s := creds.Get(); h != h0 || string(s) != string(s0) {
		t.Error("bozuk dosyada önceki kimlik bilgisi korunmalı")
	}
	creds.Reload() // SIGHUP yolu da bozulmamalı
}

func writeFile(p, s string) error { return os.WriteFile(p, []byte(s), 0o600) }
