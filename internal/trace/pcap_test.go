package trace

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"
)

func TestPcapHeaderAndRecord(t *testing.T) {
	var b bytes.Buffer
	w, err := NewPcapWriter(&b)
	if err != nil {
		t.Fatal(err)
	}
	h := b.Bytes()
	want := []byte{0x4d, 0x3c, 0xb2, 0xa1, 2, 0, 4, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0x00, 0x00, 0x04, 0x00, 1, 0, 0, 0}
	if !bytes.Equal(h, want) {
		t.Fatalf("başlık:\n got  % x\n want % x", h, want)
	}
	frame := []byte{1, 2, 3, 4, 5}
	ts := time.Unix(1700000000, 123456789)
	n, err := w.WritePacket(ts, frame)
	if err != nil || n != PcapRecordSize(frame) || n != 21 {
		t.Fatalf("WritePacket n=%d err=%v", n, err)
	}
	rec := b.Bytes()[24:]
	le := binary.LittleEndian
	if le.Uint32(rec[0:]) != 1700000000 || le.Uint32(rec[4:]) != 123456789 ||
		le.Uint32(rec[8:]) != 5 || le.Uint32(rec[12:]) != 5 || !bytes.Equal(rec[16:], frame) {
		t.Fatalf("kayıt yanlış: % x", rec)
	}
}

func TestPcapTruncatesToSnaplen(t *testing.T) {
	var b bytes.Buffer
	w, _ := NewPcapWriter(&b)
	big := make([]byte, PcapSnapLen+100)
	n, _ := w.WritePacket(time.Unix(1, 0), big)
	if n != 16+PcapSnapLen {
		t.Fatalf("n=%d", n)
	}
	rec := b.Bytes()[24:]
	if binary.LittleEndian.Uint32(rec[8:]) != PcapSnapLen || binary.LittleEndian.Uint32(rec[12:]) != uint32(len(big)) {
		t.Fatal("caplen/origlen yanlış")
	}
}
