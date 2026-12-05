package qemurt

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestResumeBootPaused(t *testing.T) {
	r, spec, _ := fakeEnv(t)
	contLog := t.TempDir() + "/cont"
	t.Setenv("FAKE_QEMU_CONTLOG", contLog)
	spec.VM.StartPaused = true
	ctx := context.Background()
	h, err := r.Create(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Remove(ctx, h) })
	if err := r.Start(ctx, h); err != nil {
		t.Fatal(err)
	}
	v, _ := r.get(h)
	if !v.paused {
		t.Fatal("paused true olmalı")
	}
	if err := r.ResumeBoot(ctx, h); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(contLog); string(b) != "cont" {
		t.Errorf("cont gönderilmedi: %q", b)
	}
	if v.paused {
		t.Error("paused false olmalı")
	}
	_ = os.Remove(contLog)
	if err := r.ResumeBoot(ctx, h); err != nil {
		t.Fatalf("ikinci çağrı: %v", err)
	}
	if _, err := os.Stat(contLog); err == nil {
		t.Error("ikinci çağrı cont göndermemeli")
	}
}

func TestResumeBootNotPaused(t *testing.T) {
	r, spec, _ := fakeEnv(t)
	ctx := context.Background()
	h, err := r.Create(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Remove(ctx, h) })
	if err := r.Start(ctx, h); err != nil {
		t.Fatal(err)
	}
	if err := r.ResumeBoot(ctx, h); err != nil {
		t.Fatal(err)
	}
}

func TestPausedStopAndRemoveFast(t *testing.T) {
	r, spec, _ := fakeEnv(t)
	spec.VM.StartPaused = true
	ctx := context.Background()
	h, err := r.Create(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Start(ctx, h); err != nil {
		t.Fatal(err)
	}
	t0 := time.Now()
	if err := r.Stop(ctx, h); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(t0); d > 4*time.Second {
		t.Errorf("paused Stop yavaş: %v", d)
	}
	if err := r.Start(ctx, h); err != nil {
		t.Fatal(err)
	}
	t0 = time.Now()
	if err := r.Remove(ctx, h); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(t0); d > 4*time.Second {
		t.Errorf("paused Remove yavaş: %v", d)
	}
}
