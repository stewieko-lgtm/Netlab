// Package api NetLab'ın HTTP (REST), WebSocket ve gömülü ön yüz sunumunu içerir.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/images"
	"github.com/stewieko-lgtm/netlab/internal/lab"
	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
	"github.com/stewieko-lgtm/netlab/internal/store"
	"github.com/stewieko-lgtm/netlab/internal/templates"
	"github.com/stewieko-lgtm/netlab/internal/trace"
	"github.com/stewieko-lgtm/netlab/internal/webproxy"
)

// MaxBodyBytes istek gövdesi sınırıdır.
const MaxBodyBytes = 1 << 20

// TraceSource izleme katmanının API'nin kullandığı yüzüdür (*trace.Tracer uygular).
type TraceSource interface {
	Subscribe() (<-chan trace.Event, func())
	SubscribeStatus() (<-chan trace.LinkStatus, func())
	Running(labID string) bool
	LastError(labID string) error
}

// Options Server'ın bağımlılıklarıdır.
type Options struct {
	Store   *store.Store
	Manager *lab.Manager
	Tracer  TraceSource
	// Captures paket yakalama servisidir (nil ise yakalama uçları 501 döner).
	Captures CaptureService
	Runtime  rt.Runtime
	// PasswordHash bcrypt karmasıdır; SessionSecret çerez imza anahtarıdır.
	PasswordHash  string
	SessionSecret []byte
	// Credentials verilirse PasswordHash/SessionSecret yerine her istekte buradan okunur
	// (parola `netlab passwd` ile değişince çalışan sunucuya anında yansısın diye).
	Credentials func() (passwordHash string, sessionSecret []byte)
	// DefaultImages /api/devicetypes için tür başına varsayılan imajdır (boş olabilir).
	DefaultImages map[model.NodeKind]string
	Logger        *slog.Logger
	// Images imaj kütüphanesidir (nil ise imaj uçları 503 döner).
	Images *images.Library
	// Templates şablon kataloğudur (nil ise şablon doğrulaması atlanır).
	Templates *templates.Cat
	// MaxUploadBytes tek yüklemenin en büyük boyutudur (0 = sınırsız).
	MaxUploadBytes int64
	// TempDir lab zip içe aktarma geçici dosyalarının dizinidir (boş ise os.TempDir).
	TempDir string
	// WebProxy VM web arayüzü TCP proxy havuzudur (nil ise web ucu 503 döner).
	// Lab durunca/yıkılınca havuzdaki lab portları Server tarafından kapatılır.
	WebProxy *webproxy.Pool
	// Now testlerde saati değiştirmek içindir (nil ise time.Now).
	Now func() time.Time
}

// Server HTTP işleyicisini ve arka plan işlerini yönetir.
type Server struct {
	o   Options
	log *slog.Logger
	now func() time.Time

	locks keyedMutex
	login *rateLimiter

	// sys /api/system için tutulan durumdur (sıfır değeri kullanıma hazır).
	sys sysState

	baseCtx    context.Context
	baseCancel context.CancelFunc
	bg         sync.WaitGroup // arka plan deploy'ları ve WebSocket işleyicileri

	handler http.Handler

	// webTarget web proxy hedefini üretir (testlerde değiştirilebilir).
	webTarget func(ip string, port int) string
}

// creds güncel parola karmasını ve oturum anahtarını döner.
func (s *Server) creds() (string, []byte) {
	if s.o.Credentials != nil {
		return s.o.Credentials()
	}
	return s.o.PasswordHash, s.o.SessionSecret
}

// New Server oluşturur.
func New(o Options) *Server {
	s := &Server{o: o, log: o.Logger, now: o.Now}
	if s.log == nil {
		s.log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if s.now == nil {
		s.now = time.Now
	}
	s.webTarget = webTargetAddr
	s.login = newRateLimiter(10, time.Minute, s.now)
	s.baseCtx, s.baseCancel = context.WithCancel(context.Background())

	s.watchWebProxy()
	mux := http.NewServeMux()
	s.routes(mux)
	s.handler = securityHeaders(s.limitBody(s.csrf(mux)))
	return s
}

// Handler kök http.Handler'dır.
func (s *Server) Handler() http.Handler { return s.handler }

// Close WebSocket bağlantılarını ve sürmekte olan arka plan deploy'larını
// iptal eder ve bitmelerini bekler. Önce http.Server.Shutdown çağrılmalıdır
// (WebSocket'ler hijack edildiği için Shutdown onları kapatmaz).
func (s *Server) Close() {
	s.baseCancel()
	s.bg.Wait()
}

func (s *Server) routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/login", s.handleLogin)
	mux.HandleFunc("POST /api/logout", s.handleLogout)
	mux.Handle("GET /api/me", s.auth(http.HandlerFunc(s.handleMe)))

	a := func(h http.HandlerFunc) http.Handler { return s.auth(h) }
	mux.Handle("GET /api/devicetypes", a(s.handleDeviceTypes))
	mux.Handle("GET /api/labs", a(s.handleListLabs))
	mux.Handle("POST /api/labs", a(s.handleCreateLab))
	mux.Handle("GET /api/labs/{id}", a(s.handleGetLab))
	mux.Handle("PUT /api/labs/{id}", a(s.handleUpdateLab))
	mux.Handle("DELETE /api/labs/{id}", a(s.handleDeleteLab))
	mux.Handle("POST /api/labs/{id}/deploy", a(s.handleDeploy))
	mux.Handle("POST /api/labs/{id}/destroy", a(s.handleDestroy))
	mux.Handle("GET /api/labs/{id}/state", a(s.handleState))

	mux.Handle("POST /api/uploads", a(s.handleNewUpload))
	mux.Handle("GET /api/uploads/{id}", a(s.handleGetUpload))
	mux.Handle("PUT /api/uploads/{id}", a(s.handlePutChunk))
	mux.Handle("POST /api/uploads/{id}/complete", a(s.handleCompleteUpload))
	mux.Handle("DELETE /api/uploads/{id}", a(s.handleAbortUpload))
	mux.Handle("GET /api/images", a(s.handleListImages))
	mux.Handle("PATCH /api/images/{id}", a(s.handlePatchImage))
	mux.Handle("DELETE /api/images/{id}", a(s.handleDeleteImage))

	mux.Handle("GET /ws/events", a(s.handleWSEvents))
	mux.Handle("GET /ws/console/{lab}/{node}", a(s.handleWSConsole))
	mux.Handle("GET /ws/vnc/{lab}/{node}", a(s.handleWSVNC))
	mux.Handle("POST /api/labs/{id}/nodes/{node}/web", a(s.handleNodeWeb))

	s.registerDiskRoutes(mux, a)
	s.registerNodeOpsRoutes(mux, a)
	s.registerImpairRoutes(mux, a)
	s.registerCaptureRoutes(mux, a)
	s.registerSnapshotRoutes(mux, a)
	s.registerLabZipRoutes(mux, a)
	s.registerSystemRoutes(mux, a)
	s.registerDay0Routes(mux, a)

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "Böyle bir uç yok.")
	})
	mux.HandleFunc("/ws/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "Böyle bir uç yok.")
	})
	mux.Handle("/", staticHandler())
}

// ---- ara katmanlar ----

const csp = "default-src 'self'; connect-src 'self' ws: wss:; " +
	"style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; " +
	"object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'"

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

// notImplemented henüz gerçekleştirilmemiş uçlar için 501 döner.
func notImplemented(w http.ResponseWriter) {
	writeError(w, http.StatusNotImplemented, "Bu özellik henüz gerçekleştirilmedi.")
}

func (s *Server) limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil {
			max := int64(MaxBodyBytes)
			unlimited := false
			if r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/uploads/") {
				max = MaxChunkBytes + 1024
			} else if r.Method == http.MethodPost && r.URL.Path == "/api/labs/import" {
				// Lab zip içe aktarma: sınır yükleme sınırıdır (0 = sınırsız).
				if s.o.MaxUploadBytes > 0 {
					max = s.o.MaxUploadBytes
				} else {
					unlimited = true
				}
			}
			if !unlimited {
				r.Body = http.MaxBytesReader(w, r.Body, max)
			}
		}
		next.ServeHTTP(w, r)
	})
}

// sameHost Origin/Referer değerinin sunucunun Host'u ile aynı olup olmadığını söyler.
func sameHost(raw, host string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, host)
}

// originOK Origin başlığı varsa Host ile aynı olmalıdır. Origin yoksa
// (tarayıcı olmayan istemci) kabul edilir; zaten çerez gerekir.
func originOK(r *http.Request) bool {
	if o := r.Header.Get("Origin"); o != "" {
		return sameHost(o, r.Host)
	}
	return true
}

// csrf durum değiştiren isteklerde Origin (yoksa Referer) denetimi yapar.
func (s *Server) csrf(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch:
			ok := true
			if o := r.Header.Get("Origin"); o != "" {
				ok = sameHost(o, r.Host)
			} else if ref := r.Header.Get("Referer"); ref != "" {
				ok = sameHost(ref, r.Host)
			}
			if !ok {
				writeError(w, http.StatusForbidden, "İstek başka bir kaynaktan geldiği için reddedildi.")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// ---- yardımcılar ----

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// decodeJSON gövdeyi v'ye çözer; hata olursa yanıtı yazar ve false döner.
func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	err := dec.Decode(v)
	if err == nil {
		if _, err2 := dec.Token(); err2 != io.EOF {
			err = errors.New("gövdede fazladan veri var")
		}
	}
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeError(w, http.StatusRequestEntityTooLarge, "İstek gövdesi çok büyük (en fazla 1 MB).")
		} else {
			writeError(w, http.StatusBadRequest, "Geçersiz JSON: "+err.Error())
		}
		return false
	}
	return true
}

// keyedMutex anahtar başına karşılıklı dışlama sağlar.
type keyedMutex struct {
	mu sync.Mutex
	m  map[string]*kmEntry
}

type kmEntry struct {
	mu   sync.Mutex
	refs int
}

// lock anahtarı kilitler ve açma fonksiyonunu döner.
func (k *keyedMutex) lock(key string) (unlock func()) {
	k.mu.Lock()
	if k.m == nil {
		k.m = map[string]*kmEntry{}
	}
	e := k.m[key]
	if e == nil {
		e = &kmEntry{}
		k.m[key] = e
	}
	e.refs++
	k.mu.Unlock()
	e.mu.Lock()
	return func() {
		e.mu.Unlock()
		k.mu.Lock()
		if e.refs--; e.refs == 0 {
			delete(k.m, key)
		}
		k.mu.Unlock()
	}
}
