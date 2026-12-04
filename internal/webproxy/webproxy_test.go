package webproxy

import (
	"errors"
	"io"
	"net"
	"net/netip"
	"strconv"
	"testing"
	"time"
)

func echoServer(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); _, _ = io.Copy(c, c) }()
		}
	}()
	return ln.Addr().String()
}

// freeRange boş ardışık n port arar.
func freeRange(t *testing.T, n int) (int, int) {
	t.Helper()
	for lo := 41000; lo < 60000; lo += 50 {
		var lns []net.Listener
		ok := true
		for i := 0; i < n; i++ {
			ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(lo+i))
			if err != nil {
				ok = false
				break
			}
			lns = append(lns, ln)
		}
		for _, l := range lns {
			l.Close()
		}
		if ok {
			return lo, lo + n - 1
		}
	}
	t.Fatal("boş port aralığı yok")
	return 0, 0
}

func newPool(t *testing.T, n int) *Pool {
	lo, hi := freeRange(t, n)
	p := &Pool{Lo: lo, Hi: hi, BindAddr: "127.0.0.1", Log: t.Logf}
	t.Cleanup(p.CloseAll)
	return p
}

func TestProxyEcho(t *testing.T) {
	p := newPool(t, 3)
	port, err := p.Open("lab/n1", echoServer(t))
	if err != nil {
		t.Fatal(err)
	}
	c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := c.Write([]byte("selam")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 5)
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "selam" {
		t.Fatalf("yankı: %q %v", buf, err)
	}
	// yarım kapanış: yazma yönü kapanınca karşı taraf EOF görür, yanıt yine de gelir
	c.(*net.TCPConn).CloseWrite()
	if _, err := io.ReadAll(c); err != nil {
		t.Fatal(err)
	}
}

func TestAllowFalseCloses(t *testing.T) {
	p := newPool(t, 2)
	p.Allow = func(netip.Addr) bool { return false }
	port, err := p.Open("lab/n1", echoServer(t))
	if err != nil {
		t.Fatal(err)
	}
	c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	if n, err := c.Read(make([]byte, 1)); n != 0 || err == nil {
		t.Fatalf("bağlantı kapanmalıydı: %d %v", n, err)
	}
}

func TestOpenSameKeyAndExhaustion(t *testing.T) {
	p := newPool(t, 2)
	target := echoServer(t)
	a, err := p.Open("lab/a", target)
	if err != nil {
		t.Fatal(err)
	}
	if a2, err := p.Open("lab/a", target); err != nil || a2 != a {
		t.Fatalf("aynı key: %d %v (beklenen %d)", a2, err, a)
	}
	b, err := p.Open("lab/b", target)
	if err != nil || b == a {
		t.Fatalf("ikinci: %d %v", b, err)
	}
	if _, err := p.Open("lab/c", target); !errors.Is(err, ErrNoPort) {
		t.Fatalf("aralık dolu hatası bekleniyordu: %v", err)
	}
	p.Close("lab/a")
	if _, err := p.Open("lab/c", target); err != nil {
		t.Fatalf("Close sonrası yer açılmalıydı: %v", err)
	}
}

func TestCloseLab(t *testing.T) {
	p := newPool(t, 3)
	target := echoServer(t)
	p1, _ := p.Open("lab1/a", target)
	p2, _ := p.Open("lab1/b", target)
	p3, _ := p.Open("lab10/a", target)
	p.CloseLab("lab1")
	listening := func(port int) bool {
		c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), time.Second)
		if err == nil {
			c.Close()
		}
		return err == nil
	}
	if listening(p1) || listening(p2) {
		t.Error("CloseLab sonrası port hâlâ dinleniyor")
	}
	if !listening(p3) {
		t.Error("lab10 etkilenmemeliydi (önek labID+\"/\")")
	}
}

func TestDefaultAllow(t *testing.T) {
	for s, want := range map[string]bool{
		"127.0.0.1": true, "10.1.2.3": true, "192.168.1.1": true, "172.16.0.1": true, "169.254.1.1": true,
		"fd00::1": true, "::1": true, "8.8.8.8": false, "2001:4860::1": false,
	} {
		if got := DefaultAllow(netip.MustParseAddr(s)); got != want {
			t.Errorf("%s: %v", s, got)
		}
	}
}
