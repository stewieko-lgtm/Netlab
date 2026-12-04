package trace

import (
	"encoding/binary"
	"io"
	"time"
)

// pcap dosya biçimi sabitleri (nanosaniye çözünürlüklü, klasik pcap).
const (
	PcapMagicNano   = 0xa1b23c4d
	PcapLinkEther   = 1
	PcapSnapLen     = 262144
	pcapGlobalLen   = 24
	pcapRecordHdrLn = 16
)

// PcapHeaderLen pcap genel başlığının bayt uzunluğudur.
const PcapHeaderLen = pcapGlobalLen

// PcapWriter pcap (nanosaniye, Ethernet) yazar. Eşzamanlılık güvenli değildir.
type PcapWriter struct {
	w io.Writer
}

// NewPcapWriter genel başlığı yazar ve yazıcıyı döner.
func NewPcapWriter(w io.Writer) (*PcapWriter, error) {
	var h [pcapGlobalLen]byte
	binary.LittleEndian.PutUint32(h[0:], PcapMagicNano)
	binary.LittleEndian.PutUint16(h[4:], 2) // sürüm 2.4
	binary.LittleEndian.PutUint16(h[6:], 4)
	// h[8:16] thiszone, sigfigs = 0
	binary.LittleEndian.PutUint32(h[16:], PcapSnapLen)
	binary.LittleEndian.PutUint32(h[20:], PcapLinkEther)
	if _, err := w.Write(h[:]); err != nil {
		return nil, err
	}
	return &PcapWriter{w: w}, nil
}

// PcapRecordSize bir çerçevenin dosyada kaplayacağı bayt sayısını döner.
func PcapRecordSize(frame []byte) int { return pcapRecordHdrLn + min(len(frame), PcapSnapLen) }

// WritePacket tek kaydı tek Write çağrısıyla yazar; snaplen'den uzun çerçeve
// kırpılır (orig uzunluk korunur). Yazılan bayt sayısını döner.
func (p *PcapWriter) WritePacket(ts time.Time, frame []byte) (int, error) {
	capLen := min(len(frame), PcapSnapLen)
	buf := make([]byte, pcapRecordHdrLn+capLen)
	binary.LittleEndian.PutUint32(buf[0:], uint32(ts.Unix()))
	binary.LittleEndian.PutUint32(buf[4:], uint32(ts.Nanosecond()))
	binary.LittleEndian.PutUint32(buf[8:], uint32(capLen))
	binary.LittleEndian.PutUint32(buf[12:], uint32(len(frame)))
	copy(buf[pcapRecordHdrLn:], frame[:capLen])
	return p.w.Write(buf)
}
