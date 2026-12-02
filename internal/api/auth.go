package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	cookieName = "netlab_session"
	sessionTTL = 7 * 24 * time.Hour
)

func (s *Server) sign(payload string) string {
	_, secret := s.creds()
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(payload))
	return hex.EncodeToString(m.Sum(nil))
}

// newToken "<bitiş unix>.<hmac>" biçiminde imzalı oturum değeri üretir.
func (s *Server) newToken() (string, time.Time) {
	exp := s.now().Add(sessionTTL)
	p := strconv.FormatInt(exp.Unix(), 10)
	return p + "." + s.sign(p), exp
}

// validToken imzayı ve süreyi doğrular.
func (s *Server) validToken(tok string) bool {
	p, sig, ok := strings.Cut(tok, ".")
	if _, secret := s.creds(); !ok || len(secret) == 0 {
		return false
	}
	if !hmac.Equal([]byte(sig), []byte(s.sign(p))) {
		return false
	}
	exp, err := strconv.ParseInt(p, 10, 64)
	return err == nil && s.now().Unix() < exp
}

func (s *Server) authenticated(r *http.Request) bool {
	c, err := r.Cookie(cookieName)
	return err == nil && s.validToken(c.Value)
}

// auth çerezsiz istekleri 401 ile reddeder.
func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.authenticated(r) {
			writeError(w, http.StatusUnauthorized, "Oturum gerekli; lütfen giriş yapın.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) setCookie(w http.ResponseWriter, r *http.Request, value string, exp time.Time, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: value, Path: "/", Expires: exp, MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil,
	})
}

func clientIP(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if ok, wait := s.login.allow(clientIP(r)); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		writeError(w, http.StatusTooManyRequests, "Çok fazla giriş denemesi; bir dakika sonra tekrar deneyin.")
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	hash, _ := s.creds()
	if hash == "" ||
		bcrypt.CompareHashAndPassword([]byte(hash), []byte(req.Password)) != nil {
		writeError(w, http.StatusUnauthorized, "Parola yanlış.")
		return
	}
	tok, exp := s.newToken()
	s.setCookie(w, r, tok, exp, int(sessionTTL.Seconds()))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	s.setCookie(w, r, "", time.Unix(0, 0), -1)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"authenticated": true})
}

// rateLimiter IP başına sabit pencereli deneme sınırlayıcıdır.
type rateLimiter struct {
	max    int
	window time.Duration
	now    func() time.Time

	mu sync.Mutex
	m  map[string]*bucket
}

type bucket struct {
	start time.Time
	n     int
}

func newRateLimiter(max int, window time.Duration, now func() time.Time) *rateLimiter {
	return &rateLimiter{max: max, window: window, now: now, m: map[string]*bucket{}}
}

// allow bir deneme sayar; sınır aşıldıysa false ve kalan bekleme süresini döner.
func (l *rateLimiter) allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if len(l.m) > 1024 { // bellek şişmesin: süresi dolanları temizle
		for k, b := range l.m {
			if now.Sub(b.start) >= l.window {
				delete(l.m, k)
			}
		}
	}
	b := l.m[key]
	if b == nil || now.Sub(b.start) >= l.window {
		b = &bucket{start: now}
		l.m[key] = b
	}
	if b.n >= l.max {
		return false, l.window - now.Sub(b.start)
	}
	b.n++
	return true, 0
}
