// Package webproxy VM web arayüzleri için gelen TCP bağlantılarını yönetim
// ağındaki hedefe ileten, yalnızca izinli istemcilere açık port havuzudur.
package webproxy

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"
)

const dialTimeout = 5 * time.Second

// ErrNoPort havuzda boş port kalmadığında döner.
var ErrNoPort = errors.New("webproxy: boş port yok")

// Pool bir port aralığındaki proxy dinleyicilerini yönetir.
type Pool struct {
	Lo, Hi int
	// Allow bağlanan istemcinin kabul edilip edilmeyeceğini söyler.
	// nil ise yalnızca loopback, RFC1918, link-local ve ULA adresleri kabul edilir.
	Allow func(remote netip.Addr) bool
	Log   func(string, ...any)
	// BindAddr dinleme adresidir (varsayılan "0.0.0.0").
	BindAddr string

	mu      sync.Mutex
	entries map[string]*entry
	used    map[int]bool
	wg      sync.WaitGroup // serve ve handle goroutine'leri (CloseAll bekler)
}

type entry struct {
	key, target string
	port        int
	ln          net.Listener
	mu          sync.Mutex
	conns       map[net.Conn]struct{}
	closed      bool
}

func (p *Pool) logf(f string, a ...any) {
	if p.Log != nil {
		p.Log(f, a...)
	}
}

// DefaultAllow loopback, özel (RFC1918/ULA) ve link-local adresleri kabul eder.
func DefaultAllow(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast()
}

// Open key için target'a ileten bir port döner; aynı key+target için mevcut
// port yeniden kullanılır. key aynı ama target farklıysa eski proxy kapatılır.
func (p *Pool) Open(key, target string) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.entries == nil {
		p.entries, p.used = map[string]*entry{}, map[int]bool{}
	}
	if e := p.entries[key]; e != nil {
		if e.target == target {
			return e.port, nil
		}
		p.removeLocked(e)
	}
	bind := p.BindAddr
	if bind == "" {
		bind = "0.0.0.0"
	}
	for port := p.Lo; port <= p.Hi; port++ {
		if p.used[port] {
			continue
		}
		ln, err := net.Listen("tcp", net.JoinHostPort(bind, strconv.Itoa(port)))
		if err != nil {
			continue
		}
		e := &entry{key: key, target: target, port: port, ln: ln, conns: map[net.Conn]struct{}{}}
		p.entries[key], p.used[port] = e, true
		p.wg.Add(1)
		go p.serve(e)
		return port, nil
	}
	return 0, fmt.Errorf("%w (%d-%d)", ErrNoPort, p.Lo, p.Hi)
}

func (p *Pool) removeLocked(e *entry) {
	delete(p.entries, e.key)
	delete(p.used, e.port)
	e.mu.Lock()
	e.closed = true
	_ = e.ln.Close()
	for c := range e.conns {
		_ = c.Close()
	}
	e.mu.Unlock()
}

// Close key'in proxy'sini ve açık bağlantılarını kapatır.
func (p *Pool) Close(key string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if e := p.entries[key]; e != nil {
		p.removeLocked(e)
	}
}

// CloseLab "labID/" önekli tüm proxy'leri kapatır.
func (p *Pool) CloseLab(labID string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for k, e := range p.entries {
		if strings.HasPrefix(k, labID+"/") {
			p.removeLocked(e)
		}
	}
}

// CloseAll tüm proxy'leri kapatır ve arka plan goroutine'lerinin bitmesini bekler
// (bundan sonra Log çağrılmaz).
func (p *Pool) CloseAll() {
	p.mu.Lock()
	for _, e := range p.entries {
		p.removeLocked(e)
	}
	p.mu.Unlock()
	p.wg.Wait()
}

func (p *Pool) serve(e *entry) {
	defer p.wg.Done()
	for {
		c, err := e.ln.Accept()
		if err != nil {
			return
		}
		p.wg.Add(1) // serve hâlâ sayıldığı için Wait ile yarışmaz
		go func() {
			defer p.wg.Done()
			p.handle(e, c)
		}()
	}
}

func (e *entry) track(c net.Conn) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return false
	}
	e.conns[c] = struct{}{}
	return true
}

func (e *entry) untrack(c net.Conn) {
	e.mu.Lock()
	delete(e.conns, c)
	e.mu.Unlock()
}

func (p *Pool) handle(e *entry, c net.Conn) {
	allow := p.Allow
	if allow == nil {
		allow = DefaultAllow
	}
	ap, err := netip.ParseAddrPort(c.RemoteAddr().String())
	if err != nil || !allow(ap.Addr().Unmap()) {
		p.logf("webproxy: %s istemcisi reddedildi (%s)", c.RemoteAddr(), e.key)
		_ = c.Close()
		return
	}
	if !e.track(c) {
		_ = c.Close()
		return
	}
	defer e.untrack(c)
	defer c.Close()
	up, err := net.DialTimeout("tcp", e.target, dialTimeout)
	if err != nil {
		p.logf("webproxy: %s hedefine bağlanılamadı: %v", e.target, err)
		return
	}
	if !e.track(up) {
		_ = up.Close()
		return
	}
	defer e.untrack(up)
	defer up.Close()

	done := make(chan struct{}, 2)
	pipe := func(dst, src net.Conn) {
		_, _ = io.Copy(dst, src)
		if cw, ok := dst.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite() // yarım kapanış
		} else {
			_ = dst.Close()
		}
		done <- struct{}{}
	}
	go pipe(up, c)
	go pipe(c, up)
	<-done
	<-done
}
