package trace

import "time"

const (
	// DedupeWindow aynı (flow, type, seq, ttl) olayının tekrar sayılacağı süredir.
	DedupeWindow = 5 * time.Millisecond
	// MaxEventsPerSecond link başına saniyede yayınlanabilecek en çok olaydır.
	MaxEventsPerSecond = 200
)

type dedupeKey struct {
	flow, typ string
	seq       uint16
	ttl       uint8
}

// deduper kısa aralıkla gelen aynı olayları eler. Tek goroutine kullanır.
type deduper struct {
	seen map[dedupeKey]time.Time
}

func newDeduper() *deduper { return &deduper{seen: map[dedupeKey]time.Time{}} }

// dup olay tekrar ise true döner; değilse kaydeder.
func (d *deduper) dup(ev Event) bool {
	k := dedupeKey{ev.Flow, ev.Type, ev.Seq, ev.TTL}
	if last, ok := d.seen[k]; ok && ev.Time.Sub(last) < DedupeWindow && ev.Time.Sub(last) > -DedupeWindow {
		return true
	}
	if len(d.seen) >= 512 { // eski kayıtları buda
		for kk, t := range d.seen {
			if ev.Time.Sub(t) > DedupeWindow {
				delete(d.seen, kk)
			}
		}
	}
	d.seen[k] = ev.Time
	return false
}

// limiter sabit pencereli (1 sn) hız sınırlayıcıdır. Tek goroutine kullanır.
type limiter struct {
	max   int
	start time.Time
	n     int
}

func (l *limiter) allow(now time.Time) bool {
	if l.start.IsZero() || now.Sub(l.start) >= time.Second {
		l.start, l.n = now, 0
	}
	if l.n >= l.max {
		return false
	}
	l.n++
	return true
}
