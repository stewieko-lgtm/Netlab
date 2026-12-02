package events

import (
	"sync"
	"testing"
	"time"
)

func TestFanOut(t *testing.T) {
	h := NewHub[int](4)
	a, ca := h.Subscribe()
	b, cb := h.Subscribe()
	defer ca()
	defer cb()
	h.Publish(1)
	h.Publish(2)
	for _, ch := range []<-chan int{a, b} {
		if v := <-ch; v != 1 {
			t.Fatalf("v=%d", v)
		}
		if v := <-ch; v != 2 {
			t.Fatalf("v=%d", v)
		}
	}
}

func TestSlowSubscriberDropsNotBlocks(t *testing.T) {
	h := NewHub[int](2)
	slow, cs := h.Subscribe()
	fast, cf := h.Subscribe()
	defer cs()
	defer cf()
	done := make(chan struct{})
	go func() {
		for i := 0; i < 10; i++ {
			h.Publish(i)
			<-fast // hızlı abone hep tüketir
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Publish bloklandı")
	}
	if h.Dropped() != 8 {
		t.Fatalf("Dropped=%d, 8 bekleniyordu", h.Dropped())
	}
	if len(slow) != 2 {
		t.Fatalf("slow tampon=%d", len(slow))
	}
}

func TestCancelIdempotentAndCloses(t *testing.T) {
	h := NewHub[string](1)
	ch, cancel := h.Subscribe()
	cancel()
	cancel()
	if _, ok := <-ch; ok {
		t.Fatal("kanal kapanmalıydı")
	}
	h.Publish("x") // panik olmamalı
	if h.Subscribers() != 0 {
		t.Fatal("abone kaldı")
	}
}

func TestCloseHub(t *testing.T) {
	h := NewHub[int](1)
	ch, cancel := h.Subscribe()
	h.Close()
	h.Close()
	cancel()
	if _, ok := <-ch; ok {
		t.Fatal("kapanmalıydı")
	}
	c2, _ := h.Subscribe()
	if _, ok := <-c2; ok {
		t.Fatal("kapalı hub'da kanal kapalı olmalı")
	}
}

func TestConcurrent(t *testing.T) {
	h := NewHub[int](8)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			ch, cancel := h.Subscribe()
			for j := 0; j < 20; j++ {
				select {
				case <-ch:
				default:
				}
			}
			cancel()
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				h.Publish(j)
			}
		}()
	}
	wg.Wait()
}
