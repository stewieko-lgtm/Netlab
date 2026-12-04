package qemurt

import (
	"errors"
	"io"
	"net"
	"sync"
	"time"
)

// connectFor seri sokete bağlanma süresidir (testlerde kısaltılır).
var connectFor = 10 * time.Second

const (
	ringSize = 64 << 10
	subBuf   = 256
	writeFor = 5 * time.Second
)

// hub tek kalıcı seri soket bağlantısını tutar; çıktıyı halka tampona ve
// abonelere dağıtır.
type hub struct {
	sock string
	log  func(string, ...any)

	mu     sync.Mutex
	conn   net.Conn
	ring   []byte
	subs   map[*sub]struct{}
	closed bool
	done   chan struct{}
}

type sub struct {
	ch chan []byte
}

func newHub(sock string, log func(string, ...any)) *hub {
	h := &hub{sock: sock, log: log, subs: map[*sub]struct{}{}, done: make(chan struct{})}
	go h.run()
	return h
}

func (h *hub) isClosed() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.closed
}

func (h *hub) dial() net.Conn {
	deadline := time.Now().Add(connectFor)
	for !h.isClosed() {
		c, err := net.Dial("unix", h.sock)
		if err == nil {
			return c
		}
		if time.Now().After(deadline) {
			h.log("qemurt: seri soket %s bağlanılamadı: %v", h.sock, err)
			return nil
		}
		select {
		case <-h.done:
			return nil
		case <-time.After(100 * time.Millisecond):
		}
	}
	return nil
}

func (h *hub) run() {
	// Çıkışta hub kapanır: abone kanalları kapanır, Read io.EOF döner ve
	// ensureHub ölü hub'ı yenisiyle değiştirir.
	defer h.close()
	buf := make([]byte, 4096)
	for {
		c := h.dial()
		if c == nil {
			return
		}
		h.mu.Lock()
		if h.closed {
			h.mu.Unlock()
			c.Close()
			return
		}
		h.conn = c
		h.mu.Unlock()
		for {
			n, err := c.Read(buf)
			if n > 0 {
				h.publish(buf[:n])
			}
			if err != nil {
				break
			}
		}
		c.Close()
		h.mu.Lock()
		if h.conn == c {
			h.conn = nil
		}
		h.mu.Unlock()
		// VM yeniden başlamış olabilir: tekrar bağlanmayı dene.
		select {
		case <-h.done:
			return
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func (h *hub) publish(b []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.ring = append(h.ring, b...)
	// Tampon 2*ringSize'ı aşınca bir kez sıkıştırılır (amorti O(1)).
	if len(h.ring) > 2*ringSize {
		h.ring = append(h.ring[:0], h.ring[len(h.ring)-ringSize:]...)
	}
	for s := range h.subs {
		select {
		case s.ch <- append([]byte(nil), b...):
		default: // yavaş abone düşürülür
			delete(h.subs, s)
			close(s.ch)
		}
	}
}

// subscribe geri kaydırma tamponunun kopyasını ve yeni aboneliği atomik döner.
func (h *hub) subscribe() ([]byte, *sub, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, nil, errors.New("qemurt: seri konsol kapalı")
	}
	s := &sub{ch: make(chan []byte, subBuf)}
	h.subs[s] = struct{}{}
	back := h.ring
	if len(back) > ringSize {
		back = back[len(back)-ringSize:]
	}
	return append([]byte(nil), back...), s, nil
}

func (h *hub) unsubscribe(s *sub) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.subs[s]; ok {
		delete(h.subs, s)
		close(s.ch)
	}
}

func (h *hub) write(b []byte) (int, error) {
	h.mu.Lock()
	c := h.conn
	h.mu.Unlock()
	if c == nil {
		return 0, errors.New("qemurt: seri konsol bağlı değil")
	}
	_ = c.SetWriteDeadline(time.Now().Add(writeFor))
	return c.Write(b)
}

func (h *hub) close() {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.closed = true
	close(h.done)
	if h.conn != nil {
		h.conn.Close()
	}
	for s := range h.subs {
		delete(h.subs, s)
		close(s.ch)
	}
	h.mu.Unlock()
}

// serialPTY rt.PTY gerçekleştirimidir.
type serialPTY struct {
	h       *hub
	s       *sub
	pending []byte
	once    sync.Once
}

func newSerialPTY(h *hub) (*serialPTY, error) {
	back, s, err := h.subscribe()
	if err != nil {
		return nil, err
	}
	return &serialPTY{h: h, s: s, pending: back}, nil
}

func (p *serialPTY) Read(b []byte) (int, error) {
	if len(p.pending) == 0 {
		d, ok := <-p.s.ch
		if !ok {
			return 0, io.EOF
		}
		p.pending = d
	}
	n := copy(b, p.pending)
	p.pending = p.pending[n:]
	return n, nil
}

func (p *serialPTY) Write(b []byte) (int, error)    { return p.h.write(b) }
func (p *serialPTY) Resize(cols, rows uint16) error { return nil }

func (p *serialPTY) Close() error {
	p.once.Do(func() { p.h.unsubscribe(p.s) })
	return nil
}
