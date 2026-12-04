package trace

import (
	"context"
	"sync"

	"github.com/stewieko-lgtm/netlab/internal/lab"
)

// Attach Manager olaylarını dinler: lab "running" olunca t.Start, "stopped"
// veya "error" olunca t.Stop çağırır; "lab.links" olayında çalışan lab için
// t.Start ile yakalamayı yeniden başlatır. Attach anında zaten running olan
// lab'lar da başlatılır. Dönen stop fonksiyonu izlemeyi bırakır ve
// goroutine'in bitmesini bekler (başlatılmış dinleyicileri durdurmaz; bunun
// için Tracer.Stop/Close kullanın). Start hataları t.LastError(labID) ile okunur.
func Attach(m *lab.Manager, t *Tracer) (stop func()) {
	ctx := context.Background()
	ch, cancel := m.Subscribe()
	done := make(chan struct{})
	quit := make(chan struct{})
	// Abone olduktan sonra mevcut durum taranır: kaçan olay olmaz.
	for _, st := range m.List() {
		if st.Status == lab.StatusRunning {
			t.startRecord(ctx, st)
		}
	}
	go func() {
		defer close(done)
		for {
			select {
			case <-quit:
				return
			case ev, ok := <-ch:
				if !ok {
					return
				}
				if ev.Type == lab.EventLinksChanged {
					// Link kümesi değişti: çalışan lab için yakalamayı yeniden başlat.
					if st, ok := m.State(ev.LabID); ok && st.Status == lab.StatusRunning {
						t.startRecord(ctx, st)
					}
					continue
				}
				if ev.Type != lab.EventLabStatus {
					continue
				}
				switch lab.Status(ev.Status) {
				case lab.StatusRunning:
					if st, ok := m.State(ev.LabID); ok && st.Status == lab.StatusRunning {
						t.startRecord(ctx, st)
					}
				case lab.StatusStopped, lab.StatusError:
					t.Stop(ev.LabID)
				}
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			close(quit)
			cancel()
			<-done
		})
	}
}
