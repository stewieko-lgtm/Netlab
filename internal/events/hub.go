// Package events yavaş abonileri bloklamayan, genel (generic) bir yayın hub'ı sağlar.
package events

import (
	"sync"
	"sync/atomic"
)

// DefaultBuffer abone kanalının varsayılan tampon boyutudur.
const DefaultBuffer = 256

// Hub T türünde olayları tüm abonelere dağıtır. Bir abonenin tamponu doluysa
// o olay o abone için atılır (Publish asla bloklanmaz) ve sayaç artar.
// Eşzamanlılık güvenlidir.
type Hub[T any] struct {
	buf int

	mu      sync.RWMutex
	subs    map[uint64]chan T
	next    uint64
	closed  bool
	dropped atomic.Uint64
}

// NewHub abone başına buf tamponlu bir Hub döner (buf<=0 ise DefaultBuffer).
func NewHub[T any](buf int) *Hub[T] {
	if buf <= 0 {
		buf = DefaultBuffer
	}
	return &Hub[T]{buf: buf, subs: map[uint64]chan T{}}
}

// Subscribe yeni bir abone kanalı ve iptal fonksiyonu döner. cancel idempotenttir
// ve kanalı kapatır. Hub kapalıysa kanal kapalı döner.
func (h *Hub[T]) Subscribe() (ch <-chan T, cancel func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	c := make(chan T, h.buf)
	if h.closed {
		close(c)
		return c, func() {}
	}
	id := h.next
	h.next++
	h.subs[id] = c
	var once sync.Once
	return c, func() {
		once.Do(func() {
			h.mu.Lock()
			defer h.mu.Unlock()
			if cc, ok := h.subs[id]; ok {
				delete(h.subs, id)
				close(cc)
			}
		})
	}
}

// Publish olayı tüm abonelere bloklamadan iletir.
func (h *Hub[T]) Publish(v T) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, c := range h.subs {
		select {
		case c <- v:
		default:
			h.dropped.Add(1)
		}
	}
}

// Dropped yavaş aboneler yüzünden atılan toplam olay sayısıdır.
func (h *Hub[T]) Dropped() uint64 { return h.dropped.Load() }

// Subscribers geçerli abone sayısıdır.
func (h *Hub[T]) Subscribers() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.subs)
}

// Close tüm abone kanallarını kapatır; sonraki Publish'ler yok sayılır.
func (h *Hub[T]) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	h.closed = true
	for id, c := range h.subs {
		delete(h.subs, id)
		close(c)
	}
}
