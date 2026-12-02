package trace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/events"
	"github.com/stewieko-lgtm/netlab/internal/lab"
)

// ErrClosed Close edilmiş bir Tracer'a Start çağrılırsa döner.
var ErrClosed = errors.New("trace: tracer kapatılmış")

// Tracer lab linklerini dinler ve Event yayınlar. Eşzamanlılık güvenlidir.
type Tracer struct {
	hub    *events.Hub[Event]
	status *events.Hub[LinkStatus]

	rateDropped atomic.Uint64

	mu     sync.Mutex
	runs   map[string]*run
	errs   map[string]error // Attach ile başlatılan lab'ların son Start hatası
	closed bool
}

type run struct {
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	failed map[string]error // linkID -> yakalama hatası (Tracer.mu ile korunur)
}

// LinkStatus bir link dinleyicisinin beklenmedik biçimde durduğunu bildirir
// (ör. arayüz yok oldu). Bilinçli Stop/Close için yayınlanmaz.
type LinkStatus struct {
	LabID  string    `json:"labId"`
	LinkID string    `json:"linkId"`
	Error  string    `json:"error"`
	Time   time.Time `json:"time"`
}

// New yeni bir Tracer döner.
func New() *Tracer {
	return &Tracer{hub: events.NewHub[Event](1024), status: events.NewHub[LinkStatus](64), runs: map[string]*run{}, errs: map[string]error{}}
}

// Subscribe olay akışına abone olur; cancel kanalı kapatır. Yavaş abone
// bloklamaz (tampon dolunca olaylar atılır, bkz. DroppedSlow).
func (t *Tracer) Subscribe() (<-chan Event, func()) { return t.hub.Subscribe() }

// SubscribeStatus link dinleyicisi hatalarına abone olur; cancel kanalı kapatır.
func (t *Tracer) SubscribeStatus() (<-chan LinkStatus, func()) { return t.status.Subscribe() }

// LinkErrors lab'ın kalıcı hatayla duran link dinleyicilerini (linkID -> hata) döner.
func (t *Tracer) LinkErrors(labID string) map[string]error {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := map[string]error{}
	if r, ok := t.runs[labID]; ok {
		for k, v := range r.failed {
			out[k] = v
		}
	}
	return out
}

// Dropped hız sınırı (link başına saniyede MaxEventsPerSecond) yüzünden
// atılan olay sayısıdır.
func (t *Tracer) Dropped() uint64 { return t.rateDropped.Load() }

// DroppedSlow yavaş aboneler yüzünden atılan olay sayısıdır.
func (t *Tracer) DroppedSlow() uint64 { return t.hub.Dropped() }

// Running lab için tüm dinleyicilerin etkin olup olmadığını döner; bir link
// dinleyicisi kalıcı hatayla durduysa false olur (bkz. LinkErrors).
func (t *Tracer) Running(labID string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	r, ok := t.runs[labID]
	return ok && r.ctx.Err() == nil && len(r.failed) == 0
}

// localEndpoint yakalama noktasının hangi link ucuna ait olduğunu döner.
func localEndpoint(ls lab.LinkState) (local, remote string, err error) {
	for i, ep := range ls.Endpoints {
		if ep.NetnsPath == ls.Capture.Netns && ep.Ifname == ls.Capture.Ifname {
			return ep.NodeID, ls.Endpoints[1-i].NodeID, nil
		}
	}
	return "", "", fmt.Errorf("yakalama noktası %s/%s hiçbir link ucuyla eşleşmiyor", ls.Capture.Netns, ls.Capture.Ifname)
}

// processor tek bir linkin çerçevelerini olaya çevirir (soketten bağımsız,
// birim testlenebilir). Tek goroutine kullanır.
type processor struct {
	labID, linkID string
	local, remote string
	dedupe        *deduper
	limit         limiter
	dropped       *atomic.Uint64
}

func newProcessor(labID, linkID, local, remote string, dropped *atomic.Uint64) *processor {
	return &processor{labID: labID, linkID: linkID, local: local, remote: remote,
		dedupe: newDeduper(), limit: limiter{max: MaxEventsPerSecond}, dropped: dropped}
}

func (p *processor) process(frame []byte, outgoing bool, ts time.Time) (Event, bool) {
	ev, ok := parseFrame(frame)
	if !ok {
		return Event{}, false
	}
	ev.LabID, ev.LinkID, ev.Time = p.labID, p.linkID, ts
	if outgoing {
		ev.From, ev.To = p.local, p.remote
	} else {
		ev.From, ev.To = p.remote, p.local
	}
	if p.dedupe.dup(ev) {
		return Event{}, false
	}
	if !p.limit.allow(ts) {
		p.dropped.Add(1)
		return Event{}, false
	}
	return ev, true
}

// Start lab'ın her linki için yakalama noktasında bir dinleyici başlatır.
// Aynı lab için çalışan dinleyiciler önce durdurulur. Herhangi bir link
// açılamazsa açılanlar kapatılır ve hata döner. ctx iptal edilince
// dinleyiciler de durur.
func (t *Tracer) Start(ctx context.Context, st lab.LabState) error {
	t.Stop(st.ID)

	type target struct {
		linkID        string
		local, remote string
		cap           lab.Capture
	}
	ids := make([]string, 0, len(st.Links))
	for id := range st.Links {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var targets []target
	for _, id := range ids {
		ls := st.Links[id]
		local, remote, err := localEndpoint(ls)
		if err != nil {
			return fmt.Errorf("link %s: %w", id, err)
		}
		targets = append(targets, target{id, local, remote, ls.Capture})
	}

	rctx, cancel := context.WithCancel(ctx)
	r := &run{ctx: rctx, cancel: cancel, failed: map[string]error{}}
	files := make([]*os.File, 0, len(targets))
	for _, tg := range targets {
		f, err := openCapture(tg.cap.Netns, tg.cap.Ifname)
		if err != nil {
			for _, f := range files {
				f.Close()
			}
			cancel()
			return fmt.Errorf("link %s: %w", tg.linkID, err)
		}
		files = append(files, f)
	}

	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		for _, f := range files {
			f.Close()
		}
		cancel()
		return ErrClosed
	}
	if old, ok := t.runs[st.ID]; ok { // eşzamanlı Start yarışı: eskisini bırak
		old.cancel()
	}
	t.runs[st.ID] = r
	t.mu.Unlock()

	for i, tg := range targets {
		f := files[i]
		p := newProcessor(st.ID, tg.linkID, tg.local, tg.remote, &t.rateDropped)
		labID, linkID := st.ID, tg.linkID
		r.wg.Add(1)
		go func() {
			defer r.wg.Done()
			stop := context.AfterFunc(rctx, func() { f.Close() })
			defer stop()
			defer f.Close()
			err := readLoop(f, func(frame []byte, outgoing bool, ts time.Time) {
				if ev, ok := p.process(frame, outgoing, ts); ok {
					t.hub.Publish(ev)
				}
			})
			if err != nil && rctx.Err() == nil {
				t.mu.Lock()
				r.failed[linkID] = err
				t.mu.Unlock()
				t.status.Publish(LinkStatus{LabID: labID, LinkID: linkID, Error: err.Error(), Time: time.Now()})
			}
		}()
	}
	return nil
}

// Stop lab'ın dinleyicilerini durdurur ve bitmelerini bekler; idempotenttir.
func (t *Tracer) Stop(labID string) {
	t.mu.Lock()
	r, ok := t.runs[labID]
	delete(t.runs, labID)
	t.mu.Unlock()
	if ok {
		r.cancel()
		r.wg.Wait()
	}
}

// Close tüm lab'ları durdurur ve abone kanallarını kapatır.
func (t *Tracer) Close() {
	t.mu.Lock()
	t.closed = true
	ids := make([]string, 0, len(t.runs))
	for id := range t.runs {
		ids = append(ids, id)
	}
	t.mu.Unlock()
	for _, id := range ids {
		t.Stop(id)
	}
	t.hub.Close()
	t.status.Close()
}

// startRecord Start çağırır ve sonucu LastError için saklar (Attach kullanır).
func (t *Tracer) startRecord(ctx context.Context, st lab.LabState) {
	err := t.Start(ctx, st)
	t.mu.Lock()
	if err != nil {
		t.errs[st.ID] = err
	} else {
		delete(t.errs, st.ID)
	}
	t.mu.Unlock()
}

// LastError lab için son hatadır: Attach'in yaptığı son Start çağrısının
// hatası ya da (o yoksa) çalışırken kalıcı hatayla duran link dinleyicilerinin
// birleşik hatası; yoksa nil.
func (t *Tracer) LastError(labID string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.errs[labID]; err != nil {
		return err
	}
	if r, ok := t.runs[labID]; ok && len(r.failed) > 0 {
		ids := make([]string, 0, len(r.failed))
		for id := range r.failed {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		var errs []error
		for _, id := range ids {
			errs = append(errs, fmt.Errorf("link %s: %w", id, r.failed[id]))
		}
		return errors.Join(errs...)
	}
	return nil
}
