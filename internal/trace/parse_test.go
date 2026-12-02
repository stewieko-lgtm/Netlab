package trace

import (
	"encoding/binary"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"
)

func csum(b []byte) uint16 {
	var s uint32
	for i := 0; i+1 < len(b); i += 2 {
		s += uint32(binary.BigEndian.Uint16(b[i:]))
	}
	for s>>16 != 0 {
		s = s&0xffff + s>>16
	}
	return ^uint16(s)
}

// ipv4 IP başlığı + yük üretir.
func ipv4(src, dst string, proto, ttl uint8, payload []byte) []byte {
	h := make([]byte, 20)
	h[0] = 0x45
	binary.BigEndian.PutUint16(h[2:], uint16(20+len(payload)))
	h[8], h[9] = ttl, proto
	copy(h[12:], netip.MustParseAddr(src).AsSlice())
	copy(h[16:], netip.MustParseAddr(dst).AsSlice())
	binary.BigEndian.PutUint16(h[10:], csum(h))
	return append(h, payload...)
}

func eth(ip []byte) []byte {
	f := make([]byte, 14, 14+len(ip))
	copy(f[0:6], []byte{2, 0, 0, 0, 0, 1})
	copy(f[6:12], []byte{2, 0, 0, 0, 0, 2})
	binary.BigEndian.PutUint16(f[12:], etherIPv4)
	return append(f, ip...)
}

func icmp(typ, code uint8, rest [4]byte, data []byte) []byte {
	b := append([]byte{typ, code, 0, 0}, rest[:]...)
	return append(b, data...)
}

func echo(typ uint8, id, seq uint16) []byte {
	var r [4]byte
	binary.BigEndian.PutUint16(r[0:], id)
	binary.BigEndian.PutUint16(r[2:], seq)
	return icmp(typ, 0, r, []byte("abcdefgh"))
}

func udp(sport, dport uint16) []byte {
	b := make([]byte, 8, 12)
	binary.BigEndian.PutUint16(b[0:], sport)
	binary.BigEndian.PutUint16(b[2:], dport)
	binary.BigEndian.PutUint16(b[4:], 12)
	return append(b, 1, 2, 3, 4)
}

func mustParse(t *testing.T, f []byte) Event {
	t.Helper()
	ev, ok := parseFrame(f)
	if !ok {
		t.Fatal("çerçeve ayrıştırılamadı")
	}
	return ev
}

func TestParseEcho(t *testing.T) {
	req := mustParse(t, eth(ipv4("10.1.1.10", "10.1.2.10", 1, 64, echo(8, 0x1234, 7))))
	if req.Type != TypeEchoRequest || req.Proto != ProtoICMP || req.Src != "10.1.1.10" || req.Dst != "10.1.2.10" ||
		req.ID != 0x1234 || req.Seq != 7 || req.TTL != 64 {
		t.Errorf("echo-request: %+v", req)
	}
	rep := mustParse(t, eth(ipv4("10.1.2.10", "10.1.1.10", 1, 63, echo(0, 0x1234, 7))))
	if rep.Type != TypeEchoReply || rep.Src != "10.1.2.10" || rep.TTL != 63 || rep.Seq != 7 {
		t.Errorf("echo-reply: %+v", rep)
	}
	if req.Flow != rep.Flow {
		t.Errorf("istek/yanıt flow farklı: %q %q", req.Flow, rep.Flow)
	}
	other := mustParse(t, eth(ipv4("10.1.1.10", "10.1.2.10", 1, 64, echo(8, 0x9999, 7))))
	if other.Flow == req.Flow {
		t.Error("farklı id aynı flow")
	}
}

func TestParseTimeExceededInnerUDP(t *testing.T) {
	probe := ipv4("10.1.1.10", "10.1.2.10", 17, 1, udp(40000, 33436))
	pe := mustParse(t, eth(probe))
	if pe.Type != TypeUDPProbe || pe.Proto != ProtoUDP || pe.ID != 40000 || pe.Seq != 33436 || pe.TTL != 1 {
		t.Errorf("udp-probe: %+v", pe)
	}
	inner := probe[:28] // IP başlığı + 8 bayt
	te := mustParse(t, eth(ipv4("10.1.1.1", "10.1.1.10", 1, 64, icmp(11, 0, [4]byte{}, inner))))
	if te.Type != TypeTimeExceeded || te.Proto != ProtoICMP || te.Src != "10.1.1.1" || te.Dst != "10.1.1.10" ||
		te.ID != 40000 || te.Seq != 33436 {
		t.Errorf("time-exceeded: %+v", te)
	}
	if te.Flow != pe.Flow {
		t.Errorf("time-exceeded flow %q probe flow %q ile eşleşmeli", te.Flow, pe.Flow)
	}
}

func TestParseDestUnreachablePort(t *testing.T) {
	probe := ipv4("10.1.1.10", "10.1.2.10", 17, 3, udp(40000, 33436))
	pe := mustParse(t, eth(probe))
	du := mustParse(t, eth(ipv4("10.1.2.10", "10.1.1.10", 1, 64, icmp(3, 3, [4]byte{}, probe[:28]))))
	if du.Type != TypeDestUnreachable || du.Src != "10.1.2.10" || du.Flow != pe.Flow || du.Seq != 33436 {
		t.Errorf("dest-unreachable: %+v", du)
	}
}

func TestParseTimeExceededInnerEcho(t *testing.T) {
	probe := ipv4("10.1.1.10", "10.1.2.10", 1, 1, echo(8, 77, 3))
	pe := mustParse(t, eth(probe))
	te := mustParse(t, eth(ipv4("10.1.1.1", "10.1.1.10", 1, 64, icmp(11, 0, [4]byte{}, probe[:28]))))
	if te.Flow != pe.Flow || te.ID != 77 || te.Seq != 3 || te.Type != TypeTimeExceeded {
		t.Errorf("time-exceeded(echo): %+v (probe flow %q)", te, pe.Flow)
	}
}

func TestParseRejects(t *testing.T) {
	good := ipv4("10.0.0.1", "10.0.0.2", 1, 64, echo(8, 1, 1))
	cases := map[string][]byte{
		"boş":             nil,
		"kısa":            make([]byte, 10),
		"ipv6 ethertype":  func() []byte { f := eth(good); binary.BigEndian.PutUint16(f[12:], 0x86dd); return f }(),
		"vlan":            func() []byte { f := eth(good); binary.BigEndian.PutUint16(f[12:], 0x8100); return f }(),
		"tcp":             eth(ipv4("10.0.0.1", "10.0.0.2", 6, 64, make([]byte, 20))),
		"icmp redirect":   eth(ipv4("10.0.0.1", "10.0.0.2", 1, 64, icmp(5, 0, [4]byte{}, good[:28]))),
		"kesik iç başlık": eth(ipv4("10.0.0.1", "10.0.0.2", 1, 64, icmp(11, 0, [4]byte{}, good[:24]))),
		"kesik icmp":      eth(ipv4("10.0.0.1", "10.0.0.2", 1, 64, []byte{8, 0, 0})),
		"kesik udp":       eth(ipv4("10.0.0.1", "10.0.0.2", 17, 5, []byte{1, 2})),
		"parça": func() []byte {
			ip := ipv4("10.0.0.1", "10.0.0.2", 1, 64, echo(8, 1, 1))
			binary.BigEndian.PutUint16(ip[6:], 0x00b9)
			return eth(ip)
		}(),
	}
	for name, f := range cases {
		if ev, ok := parseFrame(f); ok {
			t.Errorf("%s: kabul edildi: %+v", name, ev)
		}
	}
}

// FuzzParseFrame rastgele girdide panik olmamalı.
func FuzzParseFrame(f *testing.F) {
	f.Add(eth(ipv4("10.0.0.1", "10.0.0.2", 1, 64, echo(8, 1, 1))))
	f.Fuzz(func(t *testing.T, b []byte) { parseFrame(b) })
}

func TestProcessorDirection(t *testing.T) {
	var drops atomic.Uint64
	p := newProcessor("lab", "l1", "pc1", "r1", &drops)
	frame := eth(ipv4("10.1.1.10", "10.1.2.10", 1, 64, echo(8, 1, 1)))
	now := time.Unix(1000, 0)
	ev, ok := p.process(frame, true, now)
	if !ok || ev.From != "pc1" || ev.To != "r1" || ev.LabID != "lab" || ev.LinkID != "l1" || !ev.Time.Equal(now) {
		t.Errorf("giden: %+v", ev)
	}
	rep := eth(ipv4("10.1.2.10", "10.1.1.10", 1, 63, echo(0, 1, 1)))
	ev, ok = p.process(rep, false, now.Add(time.Second))
	if !ok || ev.From != "r1" || ev.To != "pc1" {
		t.Errorf("gelen: %+v", ev)
	}
}

func TestDedupe(t *testing.T) {
	var drops atomic.Uint64
	p := newProcessor("lab", "l1", "a", "b", &drops)
	f := eth(ipv4("10.0.0.1", "10.0.0.2", 1, 64, echo(8, 1, 1)))
	t0 := time.Unix(1000, 0)
	if _, ok := p.process(f, true, t0); !ok {
		t.Fatal("ilk olay atıldı")
	}
	if _, ok := p.process(f, false, t0.Add(2*time.Millisecond)); ok {
		t.Error("5 ms içindeki tekrar atılmalıydı")
	}
	if _, ok := p.process(f, true, t0.Add(10*time.Millisecond)); !ok {
		t.Error("5 ms sonrası tekrar geçmeliydi")
	}
	// Farklı seq ve farklı ttl tekrar sayılmaz.
	if _, ok := p.process(eth(ipv4("10.0.0.1", "10.0.0.2", 1, 64, echo(8, 1, 2))), true, t0.Add(11*time.Millisecond)); !ok {
		t.Error("farklı seq atıldı")
	}
	if _, ok := p.process(eth(ipv4("10.0.0.1", "10.0.0.2", 1, 63, echo(8, 1, 2))), true, t0.Add(12*time.Millisecond)); !ok {
		t.Error("farklı ttl atıldı")
	}
	if drops.Load() != 0 {
		t.Errorf("dedupe hız sınırı sayacını artırmamalı: %d", drops.Load())
	}
}

func TestRateLimit(t *testing.T) {
	var drops atomic.Uint64
	p := newProcessor("lab", "l1", "a", "b", &drops)
	t0 := time.Unix(1000, 0)
	pass := 0
	for i := 0; i < 500; i++ { // 500 farklı seq, 1 sn içinde
		f := eth(ipv4("10.0.0.1", "10.0.0.2", 1, 64, echo(8, 1, uint16(i))))
		if _, ok := p.process(f, true, t0.Add(time.Duration(i)*time.Millisecond)); ok {
			pass++
		}
	}
	if pass != MaxEventsPerSecond || drops.Load() != uint64(500-MaxEventsPerSecond) {
		t.Errorf("geçen=%d atılan=%d", pass, drops.Load())
	}
	// Yeni saniyede yeniden akmalı.
	f := eth(ipv4("10.0.0.1", "10.0.0.2", 1, 64, echo(8, 1, 9999)))
	if _, ok := p.process(f, true, t0.Add(1500*time.Millisecond)); !ok {
		t.Error("yeni pencerede olay geçmeliydi")
	}
}

// runBPF klasik BPF yorumlayıcısıdır (yalnızca bpfProgram'ın kullandığı komutlar).
func runBPF(t *testing.T, frame []byte) bool {
	t.Helper()
	prog := bpfProgram()
	var a uint32
	for pc := 0; pc < len(prog); {
		in := prog[pc]
		pc++
		switch in.Code {
		case 0x28: // ldh abs
			if int(in.K)+2 > len(frame) {
				return false
			}
			a = uint32(binary.BigEndian.Uint16(frame[in.K:]))
		case 0x30: // ldb abs
			if int(in.K) >= len(frame) {
				return false
			}
			a = uint32(frame[in.K])
		case 0x15: // jeq k
			if a == in.K {
				pc += int(in.Jt)
			} else {
				pc += int(in.Jf)
			}
		case 0x25: // jgt k
			if a > in.K {
				pc += int(in.Jt)
			} else {
				pc += int(in.Jf)
			}
		case 0x06: // ret k
			return in.K != 0
		default:
			t.Fatalf("bilinmeyen komut %#x", in.Code)
		}
	}
	t.Fatal("program ret olmadan bitti")
	return false
}

func TestBPFProgram(t *testing.T) {
	cases := []struct {
		name  string
		frame []byte
		want  bool
	}{
		{"icmp echo", eth(ipv4("1.1.1.1", "2.2.2.2", 1, 64, echo(8, 1, 1))), true},
		{"icmp ttl 255", eth(ipv4("1.1.1.1", "2.2.2.2", 1, 255, echo(0, 1, 1))), true},
		{"udp ttl 1", eth(ipv4("1.1.1.1", "2.2.2.2", 17, 1, udp(1, 2))), true},
		{"udp ttl 30", eth(ipv4("1.1.1.1", "2.2.2.2", 17, 30, udp(1, 2))), true},
		{"udp ttl 31", eth(ipv4("1.1.1.1", "2.2.2.2", 17, 31, udp(1, 2))), false},
		{"udp ttl 64", eth(ipv4("1.1.1.1", "2.2.2.2", 17, 64, udp(1, 2))), false},
		{"tcp", eth(ipv4("1.1.1.1", "2.2.2.2", 6, 1, make([]byte, 20))), false},
		{"arp", func() []byte { f := eth(make([]byte, 28)); binary.BigEndian.PutUint16(f[12:], 0x0806); return f }(), false},
		{"kısa", []byte{1, 2, 3}, false},
	}
	for _, c := range cases {
		if got := runBPF(t, c.frame); got != c.want {
			t.Errorf("%s: filtre=%v, %v bekleniyordu", c.name, got, c.want)
		}
	}
}

func TestParseSession(t *testing.T) {
	const want = "10.1.1.10>10.1.2.10"
	// echo isteği ve yanıtı
	req := mustParse(t, eth(ipv4("10.1.1.10", "10.1.2.10", 1, 64, echo(8, 5, 1))))
	rep := mustParse(t, eth(ipv4("10.1.2.10", "10.1.1.10", 1, 63, echo(0, 5, 1))))
	if req.Session != want || rep.Session != want {
		t.Errorf("echo session: %q %q, beklenen %q", req.Session, rep.Session, want)
	}
	// UDP probe + time-exceeded (iç pakete göre) + dest-unreachable
	probe := ipv4("10.1.1.10", "10.1.2.10", 17, 1, udp(40000, 33436))
	pe := mustParse(t, eth(probe))
	te := mustParse(t, eth(ipv4("10.1.1.1", "10.1.1.10", 1, 64, icmp(11, 0, [4]byte{}, probe[:28]))))
	du := mustParse(t, eth(ipv4("10.1.2.10", "10.1.1.10", 1, 64, icmp(3, 3, [4]byte{}, probe[:28]))))
	for name, e := range map[string]Event{"probe": pe, "time-exceeded": te, "dest-unreachable": du} {
		if e.Session != want {
			t.Errorf("%s session %q, beklenen %q", name, e.Session, want)
		}
	}
	// iç paket echo isteği olan time-exceeded
	ep := ipv4("10.1.1.10", "10.1.2.10", 1, 1, echo(8, 77, 3))
	te2 := mustParse(t, eth(ipv4("10.1.1.1", "10.1.1.10", 1, 64, icmp(11, 0, [4]byte{}, ep[:28]))))
	if te2.Session != want {
		t.Errorf("time-exceeded(echo) session %q", te2.Session)
	}
}
