package lab

import (
	"context"
	"sync"
	"time"

	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

const (
	defaultBootHold    = 60 * time.Second
	defaultBootSlotMax = 10 * time.Minute
)

// bootQueue eşzamanlı VM açılışını sınırlayan global FIFO kuyruktur.
type bootQueue struct {
	mu      sync.Mutex
	limit   int // en çok aynı anda açılan düğüm sayısı
	active  int // şu an yer tutan düğüm sayısı
	waiters []*bootWaiter
}

// bootWaiter kuyrukta sırasını bekleyen bir düğümdür.
type bootWaiter struct {
	ready   chan struct{} // yer verilince kapanır
	onPos   func(int)     // sıra değişince çağrılır (1 tabanlı); nil olabilir
	granted bool          // yer verildi (bootQueue.mu ile korunur)
}

// posUpdate kilit dışında çağrılacak bir konum bildirimidir.
type posUpdate struct {
	fn  func(int)
	pos int
}

func callPos(us []posUpdate) {
	for _, u := range us {
		if u.fn != nil {
			u.fn(u.pos)
		}
	}
}

// positionsLocked bekleyenlerin güncel konumlarını döner (mu tutulurken çağrılır).
func (q *bootQueue) positionsLocked() []posUpdate {
	us := make([]posUpdate, 0, len(q.waiters))
	for i, w := range q.waiters {
		us = append(us, posUpdate{w.onPos, i + 1})
	}
	return us
}

// releaseSlot bir yeri bırakır ve sıradakilere devreder; konum bildirimlerini döner.
func (q *bootQueue) releaseSlotLocked() []posUpdate {
	q.active--
	changed := false
	for q.active < q.limit && len(q.waiters) > 0 {
		w := q.waiters[0]
		q.waiters = q.waiters[1:]
		w.granted = true
		q.active++
		close(w.ready)
		changed = true
	}
	if !changed {
		return nil
	}
	return q.positionsLocked()
}

// enter sıraya girer: yer varsa hemen verilir (w.granted), yoksa bekleyici eklenir.
// Sıraya girme senkron olduğundan çağrı sırası FIFO sırasını belirler.
func (q *bootQueue) enter(onPos func(int)) *bootWaiter {
	w := &bootWaiter{ready: make(chan struct{}), onPos: onPos}
	q.mu.Lock()
	if q.active < q.limit && len(q.waiters) == 0 {
		q.active++
		w.granted = true
		close(w.ready)
		q.mu.Unlock()
		return w
	}
	q.waiters = append(q.waiters, w)
	pos := len(q.waiters)
	q.mu.Unlock()
	if onPos != nil {
		onPos(pos)
	}
	return w
}

// releaseFunc w için idempotent bırakma işlevi üretir.
func (q *bootQueue) releaseFunc() func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			q.mu.Lock()
			us := q.releaseSlotLocked()
			q.mu.Unlock()
			callPos(us)
		})
	}
}

// wait w'ye yer verilmesini ya da ctx'in iptalini bekler.
func (q *bootQueue) wait(ctx context.Context, w *bootWaiter) (func(), error) {
	rel := q.releaseFunc()
	select {
	case <-w.ready:
		if err := ctx.Err(); err != nil {
			rel() // verilmiş ama iptal edilmiş: yer sızmasın
			return nil, err
		}
		return rel, nil
	case <-ctx.Done():
	}
	q.mu.Lock()
	if w.granted {
		q.mu.Unlock()
		rel()
		return nil, ctx.Err()
	}
	var us []posUpdate
	for i, x := range q.waiters {
		if x == w {
			q.waiters = append(q.waiters[:i:i], q.waiters[i+1:]...)
			us = q.positionsLocked()
			break
		}
	}
	q.mu.Unlock()
	callPos(us)
	return nil, ctx.Err()
}

// acquire sıradan bir açılış yeri alır (FIFO). Yer yoksa bekler; sıra her
// değiştiğinde onPos(konum) çağrılır (1 = sıradaki; kilit dışında). ctx iptalinde
// bekleyici çıkarılır ve ctx.Err döner. Dönen release idempotenttir.
func (q *bootQueue) acquire(ctx context.Context, onPos func(int)) (func(), error) {
	return q.wait(ctx, q.enter(onPos))
}

// bootQueue açılış kuyruğunu döner; BootConcurrency <= 0 ise (sınırsız) nil.
func (m *Manager) bootQueue() *bootQueue {
	m.bootOnce.Do(func() {
		if m.bootHold <= 0 {
			m.bootHold = defaultBootHold
		}
		if m.bootSlotMax <= 0 {
			m.bootSlotMax = defaultBootSlotMax
		}
		if m.BootConcurrency > 0 {
			m.bootQ = &bootQueue{limit: m.BootConcurrency}
		}
	})
	return m.bootQ
}

// gateSpec kuyruk etkin ve runtime rt.BootGate ise spec.StartPaused'ı true yapar.
func (m *Manager) gateSpec(spec *rt.VMSpec) {
	if spec == nil || m.bootQueue() == nil {
		return
	}
	if _, ok := m.rt.(rt.BootGate); ok {
		spec.StartPaused = true
	}
}

// BootStats açılış kuyruğunun sınırını, açılmakta olan ve sırada bekleyen düğüm
// sayısını döner (kuyruk yoksa 0, 0, 0).
func (m *Manager) BootStats() (limit, active, queued int) {
	q := m.bootQueue()
	if q == nil {
		return 0, 0, 0
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.limit, q.active, len(q.waiters)
}
