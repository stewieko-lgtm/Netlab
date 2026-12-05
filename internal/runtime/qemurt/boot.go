package qemurt

import (
	"context"
	"fmt"
	"net"
	"os"
	"time"

	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

var _ rt.BootGate = (*Runtime)(nil)

// monWait monitör soketinin açılması için en uzun bekleme süresidir.
var monWait = 15 * time.Second

// ResumeBoot -S ile duraklatılmış başlatılan VM'in açılışını sürdürür ("cont").
// Duraklatılmış değilse nil döner (idempotent); VM çalışmıyorsa hata verir.
func (r *Runtime) ResumeBoot(ctx context.Context, h rt.Handle) error {
	v, err := r.get(h)
	if err != nil {
		return err
	}
	v.mu.Lock()
	paused := v.paused
	running := v.running() != 0
	sock := v.paths.MonSock()
	v.mu.Unlock()
	if !paused {
		return nil
	}
	if !running {
		return fmt.Errorf("qemurt: %s çalışmıyor, açılış sürdürülemez", v.name)
	}
	deadline := time.Now().Add(monWait)
	for {
		if _, err := os.Stat(sock); err == nil {
			if c, err := net.DialTimeout("unix", sock, time.Second); err == nil {
				c.Close()
				break
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("qemurt: monitör soketi %v içinde hazır olmadı", monWait)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	out, err := hmpDo(ctx, sock, "cont", 30*time.Second)
	if err != nil {
		return fmt.Errorf("qemurt: cont: %w", err)
	}
	if ferr := hmpFailure(out); ferr != nil {
		return fmt.Errorf("qemurt: cont: %w", ferr)
	}
	v.mu.Lock()
	v.paused = false
	v.mu.Unlock()
	return nil
}
