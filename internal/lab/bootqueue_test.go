package lab

import (
	"context"
	"sync"
	"testing"
	"time"
)

func newTestQueue(limit int) *bootQueue { return &bootQueue{limit: limit} }

func qStats(q *bootQueue) (active, waiting int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.active, len(q.waiters)
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("zaman aşımı: %s", what)
}

func TestBootQueueLimitAndFIFO(t *testing.T) {
	q := newTestQueue(2)
	ctx := context.Background()
	r1, err := q.acquire(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	r2, _ := q.acquire(ctx, nil)
	if a, w := qStats(q); a != 2 || w != 0 {
		t.Fatalf("active=%d waiting=%d", a, w)
	}
	var mu sync.Mutex
	var order []int
	var wg sync.WaitGroup
	rels := make([]func(), 4)
	for i := 0; i < 4; i++ {
		tk := q.enter(nil) // senkron: sıra belirli
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			rel, err := q.wait(ctx, tk)
			if err != nil {
				t.Error(err)
				return
			}
			mu.Lock()
			order = append(order, i)
			rels[i] = rel
			mu.Unlock()
		}(i)
	}
	if a, w := qStats(q); a != 2 || w != 4 {
		t.Fatalf("active=%d waiting=%d", a, w)
	}
	r1()
	waitUntil(t, "ilk bekleyen", func() bool { mu.Lock(); defer mu.Unlock(); return len(order) == 1 })
	r2()
	waitUntil(t, "ikinci bekleyen", func() bool { mu.Lock(); defer mu.Unlock(); return len(order) == 2 })
	for done := 2; done < 4; done++ {
		mu.Lock()
		r := rels[order[done-2]]
		mu.Unlock()
		r()
		waitUntil(t, "sonraki", func() bool { mu.Lock(); defer mu.Unlock(); return len(order) == done+1 })
	}
	mu.Lock()
	for i, v := range order {
		if v != i {
			t.Errorf("FIFO bozuk: %v", order)
			break
		}
	}
	mu.Unlock()
	mu.Lock()
	rr2, rr3 := rels[2], rels[3]
	mu.Unlock()
	rr2()
	rr3()
	wg.Wait()
	if a, w := qStats(q); a != 0 || w != 0 {
		t.Errorf("sızıntı: active=%d waiting=%d", a, w)
	}
}

func TestBootQueuePositions(t *testing.T) {
	q := newTestQueue(1)
	ctx := context.Background()
	r0, _ := q.acquire(ctx, nil)
	var mu sync.Mutex
	pos := map[string][]int{}
	rec := func(k string) func(int) {
		return func(p int) { mu.Lock(); pos[k] = append(pos[k], p); mu.Unlock() }
	}
	ta := q.enter(rec("a"))
	tb := q.enter(rec("b"))
	tc := q.enter(rec("c"))
	got := make(chan func(), 1)
	go func() {
		rel, _ := q.wait(ctx, ta)
		got <- rel
	}()
	r0() // a yer alır; b 1, c 2 olur
	ra := <-got
	mu.Lock()
	if len(pos["a"]) != 1 || pos["a"][0] != 1 {
		t.Errorf("a: %v", pos["a"])
	}
	if p := pos["b"]; len(p) != 2 || p[0] != 2 || p[1] != 1 {
		t.Errorf("b: %v", p)
	}
	if p := pos["c"]; len(p) != 2 || p[0] != 3 || p[1] != 2 {
		t.Errorf("c: %v", p)
	}
	mu.Unlock()
	// b iptal: c 1'e iner.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := q.wait(cctx, tb); err == nil {
		t.Error("iptal hatası bekleniyordu")
	}
	mu.Lock()
	if p := pos["c"]; p[len(p)-1] != 1 {
		t.Errorf("c: %v", p)
	}
	mu.Unlock()
	ra()
	rc, err := q.wait(ctx, tc)
	if err != nil {
		t.Fatal(err)
	}
	rc()
	if a, w := qStats(q); a != 0 || w != 0 {
		t.Errorf("sızıntı: %d %d", a, w)
	}
}

func TestBootQueueCancelWaiter(t *testing.T) {
	q := newTestQueue(1)
	r0, _ := q.acquire(context.Background(), nil)
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() { _, err := q.acquire(ctx, nil); errc <- err }()
	waitUntil(t, "bekleyen", func() bool { _, w := qStats(q); return w == 1 })
	cancel()
	if err := <-errc; err != context.Canceled {
		t.Errorf("err=%v", err)
	}
	if a, w := qStats(q); a != 1 || w != 0 {
		t.Errorf("active=%d waiting=%d", a, w)
	}
	r0()
	if a, _ := qStats(q); a != 0 {
		t.Errorf("active=%d", a)
	}
}

func TestBootQueueGrantedThenCancelled(t *testing.T) {
	q := newTestQueue(1)
	r0, _ := q.acquire(context.Background(), nil)
	tk := q.enter(nil)
	r0() // yer tk'ye verildi
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := q.wait(ctx, tk); err == nil {
		t.Fatal("hata bekleniyordu")
	}
	if a, w := qStats(q); a != 0 || w != 0 {
		t.Errorf("yer sızdı: active=%d waiting=%d", a, w)
	}
}

func TestBootQueueReleaseIdempotent(t *testing.T) {
	q := newTestQueue(1)
	r, _ := q.acquire(context.Background(), nil)
	r()
	r()
	r()
	if a, _ := qStats(q); a != 0 {
		t.Errorf("active=%d", a)
	}
	// Çift bırakma başkasının yerini düşürmemeli.
	r2, _ := q.acquire(context.Background(), nil)
	r()
	if a, _ := qStats(q); a != 1 {
		t.Errorf("active=%d", a)
	}
	r2()
}

func TestBootQueueDisabled(t *testing.T) {
	m, _, _ := newVMMgr(nil)
	if m.bootQueue() != nil {
		t.Error("BootConcurrency=0 için kuyruk olmamalı")
	}
	if l, a, w := m.BootStats(); l != 0 || a != 0 || w != 0 {
		t.Errorf("stats %d %d %d", l, a, w)
	}
}
