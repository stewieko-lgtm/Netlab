package console

import (
	"context"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
	"github.com/stewieko-lgtm/netlab/internal/runtime/fake"
)

type msg struct {
	bin  bool
	data []byte
}

type chanConn struct {
	in  chan msg    // istemci -> sunucu
	out chan []byte // sunucu -> istemci
}

func newChanConn() *chanConn { return &chanConn{in: make(chan msg, 16), out: make(chan []byte, 16)} }

func (c *chanConn) Read(ctx context.Context) (bool, []byte, error) {
	select {
	case m, ok := <-c.in:
		if !ok {
			return false, nil, io.EOF
		}
		return m.bin, m.data, nil
	case <-ctx.Done():
		return false, nil, ctx.Err()
	}
}

func (c *chanConn) WriteBinary(ctx context.Context, d []byte) error {
	select {
	case c.out <- append([]byte(nil), d...):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func newPTY(t *testing.T) *fake.PTY {
	t.Helper()
	r := fake.New()
	ctx := context.Background()
	h, err := r.Create(ctx, rt.NodeSpec{LabID: "l", NodeID: "n", Kind: model.KindPC})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Start(ctx, h); err != nil {
		t.Fatal(err)
	}
	p, err := r.AttachPTY(ctx, h, nil)
	if err != nil {
		t.Fatal(err)
	}
	return p.(*fake.PTY)
}

func TestEchoAndResize(t *testing.T) {
	p := newPTY(t)
	c := newChanConn()
	done := make(chan error, 1)
	go func() { done <- Serve(context.Background(), c, p) }()

	c.in <- msg{true, []byte("merhaba")}
	select {
	case got := <-c.out:
		if string(got) != "merhaba" {
			t.Errorf("yankı %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("yankı gelmedi")
	}

	c.in <- msg{false, []byte(`{"type":"resize","cols":120,"rows":40}`)}
	c.in <- msg{false, []byte(`{"type":"resize","cols":0,"rows":40}`)}    // geçersiz
	c.in <- msg{false, []byte(`{"type":"resize","cols":5000,"rows":40}`)} // çok büyük
	c.in <- msg{false, []byte(`bozuk json`)}                              // yok sayılır
	c.in <- msg{false, []byte(`{"type":"baska","cols":1,"rows":1}`)}      // yok sayılır
	c.in <- msg{true, []byte("x")}                                        // sıralama: önceki mesajlar işlendi
	<-c.out
	sizes := p.Sizes()
	if len(sizes) != 1 || sizes[0] != [2]uint16{120, 40} {
		t.Errorf("resize çağrıları: %v", sizes)
	}

	close(c.in) // bağlantı kapandı
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Serve: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Serve bitmedi")
	}
	if _, err := p.Write([]byte("a")); err == nil {
		t.Error("PTY kapatılmamış")
	}
}

func TestPTYEndClosesServe(t *testing.T) {
	p := newPTY(t)
	c := newChanConn()
	done := make(chan error, 1)
	go func() { done <- Serve(context.Background(), c, p) }()
	p.Close() // kabuk çıktı
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("PTY bitince Serve dönmedi")
	}
}

func TestContextCancel(t *testing.T) {
	p := newPTY(t)
	c := newChanConn()
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); Serve(ctx, c, p) }()
	cancel()
	ch := make(chan struct{})
	go func() { wg.Wait(); close(ch) }()
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatal("ctx iptali Serve'ü bitirmedi")
	}
}
