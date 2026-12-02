package trace

import (
	"encoding/binary"
	"fmt"
	"net/netip"
)

const (
	ethHdrLen   = 14
	etherIPv4   = 0x0800
	ipProtoICMP = 1
	ipProtoUDP  = 17

	icmpEchoReply     = 0
	icmpDestUnreach   = 3
	icmpEchoRequest   = 8
	icmpTimeExceeded  = 11
	icmpErrInnerExtra = 8 // ICMP hata başlığı (4) + kullanılmayan (4)
)

// ip4 IPv4 başlığından çıkan alanlardır.
type ip4 struct {
	src, dst netip.Addr
	proto    uint8
	ttl      uint8
	payload  []byte // IP yükü (parçalı değilse)
	frag     bool   // ilk olmayan parça
}

func parseIPv4(b []byte) (ip4, bool) {
	if len(b) < 20 || b[0]>>4 != 4 {
		return ip4{}, false
	}
	ihl := int(b[0]&0x0f) * 4
	if ihl < 20 || len(b) < ihl {
		return ip4{}, false
	}
	p := ip4{
		src:     netip.AddrFrom4([4]byte(b[12:16])),
		dst:     netip.AddrFrom4([4]byte(b[16:20])),
		proto:   b[9],
		ttl:     b[8],
		payload: b[ihl:],
		frag:    binary.BigEndian.Uint16(b[6:8])&0x1fff != 0,
	}
	return p, true
}

func flowEcho(requester, target netip.Addr, id uint16) string {
	return fmt.Sprintf("icmp:%s>%s:%d", requester, target, id)
}

// session bir ping/traceroute oturumunun anahtarıdır: "<istekçi>><hedef>".
func session(requester, target netip.Addr) string {
	return requester.String() + ">" + target.String()
}

func flowUDP(src, dst netip.Addr, sport uint16) string {
	return fmt.Sprintf("udp:%s>%s:%d", src, dst, sport)
}

// parseFrame bir Ethernet çerçevesinden Event'in paket alanlarını (Proto,
// Type, Src, Dst, ID, Seq, TTL, Flow) çıkarır. İlgisiz paketler için ok=false.
func parseFrame(b []byte) (ev Event, ok bool) {
	if len(b) < ethHdrLen || binary.BigEndian.Uint16(b[12:14]) != etherIPv4 {
		return Event{}, false
	}
	ip, ok := parseIPv4(b[ethHdrLen:])
	if !ok || ip.frag {
		return Event{}, false
	}
	ev.Src, ev.Dst, ev.TTL = ip.src.String(), ip.dst.String(), ip.ttl
	switch ip.proto {
	case ipProtoUDP:
		if len(ip.payload) < 8 {
			return Event{}, false
		}
		sport := binary.BigEndian.Uint16(ip.payload[0:2])
		dport := binary.BigEndian.Uint16(ip.payload[2:4])
		ev.Proto, ev.Type = ProtoUDP, TypeUDPProbe
		ev.ID, ev.Seq = sport, dport
		ev.Flow = flowUDP(ip.src, ip.dst, sport)
		ev.Session = session(ip.src, ip.dst)
		return ev, true
	case ipProtoICMP:
		return parseICMP(ev, ip)
	}
	return Event{}, false
}

func parseICMP(ev Event, ip ip4) (Event, bool) {
	p := ip.payload
	if len(p) < 8 {
		return Event{}, false
	}
	ev.Proto = ProtoICMP
	switch p[0] {
	case icmpEchoRequest:
		ev.Type = TypeEchoRequest
		ev.ID, ev.Seq = binary.BigEndian.Uint16(p[4:6]), binary.BigEndian.Uint16(p[6:8])
		ev.Flow = flowEcho(ip.src, ip.dst, ev.ID)
		ev.Session = session(ip.src, ip.dst)
		return ev, true
	case icmpEchoReply:
		ev.Type = TypeEchoReply
		ev.ID, ev.Seq = binary.BigEndian.Uint16(p[4:6]), binary.BigEndian.Uint16(p[6:8])
		ev.Flow = flowEcho(ip.dst, ip.src, ev.ID) // istekte bulunan = yanıtın hedefi
		ev.Session = session(ip.dst, ip.src)
		return ev, true
	case icmpTimeExceeded, icmpDestUnreach:
		ev.Type = TypeTimeExceeded
		if p[0] == icmpDestUnreach {
			ev.Type = TypeDestUnreachable
		}
		in, ok := parseIPv4(p[icmpErrInnerExtra:])
		if !ok || len(in.payload) < 8 {
			return Event{}, false // iç başlık + 8 bayt yok
		}
		switch in.proto {
		case ipProtoUDP:
			sport := binary.BigEndian.Uint16(in.payload[0:2])
			ev.ID, ev.Seq = sport, binary.BigEndian.Uint16(in.payload[2:4])
			ev.Flow = flowUDP(in.src, in.dst, sport)
			ev.Session = session(in.src, in.dst)
		case ipProtoICMP:
			id, seq := binary.BigEndian.Uint16(in.payload[4:6]), binary.BigEndian.Uint16(in.payload[6:8])
			ev.ID, ev.Seq = id, seq
			if in.payload[0] == icmpEchoReply {
				ev.Flow = flowEcho(in.dst, in.src, id)
				ev.Session = session(in.dst, in.src)
			} else {
				ev.Flow = flowEcho(in.src, in.dst, id)
				ev.Session = session(in.src, in.dst)
			}
		default:
			ev.Flow = fmt.Sprintf("ip:%s>%s:%d", in.src, in.dst, in.proto)
			ev.Session = session(in.src, in.dst)
		}
		return ev, true
	}
	return Event{}, false
}
