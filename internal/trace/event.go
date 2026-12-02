// Package trace lab linkleri üzerinden geçen ICMP ve UDP-probe paketlerini
// (ping/traceroute) AF_PACKET + klasik BPF ile yakalar, çözümler ve canlı
// olay olarak yayınlar. Yalnızca IPv4 desteklenir; VLAN etiketli çerçeveler
// yok sayılır. cgo ve gopacket gerekmez.
package trace

import "time"

// Proto değerleri.
const (
	ProtoICMP = "icmp"
	ProtoUDP  = "udp"
)

// Type değerleri.
const (
	TypeEchoRequest     = "echo-request"
	TypeEchoReply       = "echo-reply"
	TypeTimeExceeded    = "time-exceeded"
	TypeDestUnreachable = "dest-unreachable"
	TypeUDPProbe        = "udp-probe"
)

// Event bir linkte görülen tek paketi anlatır.
type Event struct {
	LabID  string `json:"labId"`
	LinkID string `json:"linkId"`
	// From ve To paketin hangi düğümden hangi düğüme gittiğidir (düğüm kimlikleri).
	From string    `json:"from"`
	To   string    `json:"to"`
	Time time.Time `json:"time"` // çekirdek zaman damgası (yoksa alım anı)
	// Proto "icmp" | "udp".
	Proto string `json:"proto"`
	// Type "echo-request" | "echo-reply" | "time-exceeded" | "dest-unreachable" | "udp-probe".
	Type string `json:"type"`
	// Src ve Dst dış IP başlığındaki adreslerdir (time-exceeded için yanıtı
	// üreten yönlendirici -> probe sahibi).
	Src string `json:"src"`
	Dst string `json:"dst"`
	// ID/Seq: ICMP echo için kimlik/sıra; time-exceeded ve dest-unreachable
	// için iç (orijinal) paketin değerleri. UDP probe'da (ve iç UDP'de)
	// ID=kaynak portu, Seq=hedef portudur.
	ID  uint16 `json:"id"`
	Seq uint16 `json:"seq"`
	// TTL dış IP başlığındaki TTL'dir (yakalama noktasında görülen değer).
	TTL uint8 `json:"ttl"`
	// Flow aynı ping/traceroute oturumuna ait paketleri gruplar:
	//   ICMP echo:  "icmp:<istekte bulunan>><hedef>:<id>" (yanıt da aynı anahtarı üretir)
	//   UDP probe:  "udp:<src>><dst>:<sport>"
	//   time-exceeded / dest-unreachable: iç başlıktaki orijinal pakete göre
	//   türetilir; böylece probe ile eşleşir.
	Flow string `json:"flow"`
	// Session bir ping/traceroute oturumunun tüm paketlerini (probe'lar ve
	// yanıtlar) tek anahtarda toplar: "<istekçi IP>><hedef IP>". Echo yanıtı ve
	// time-exceeded/dest-unreachable için istekçi/hedef iç (orijinal) pakete göre
	// belirlenir; yani yanıt ile istek aynı Session değerini taşır.
	Session string `json:"session"`
}
