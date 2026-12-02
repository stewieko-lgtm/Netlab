// Package console bir PTY oturumunu WebSocket benzeri bir mesaj bağlantısına
// köprüler. Hem runtime'dan (PTY) hem de WebSocket kütüphanesinden bağımsızdır;
// ikisi de küçük arayüzlerle verilir, böylece birim testlenebilir.
//
// Protokol: ikili mesajlar terminal verisidir (her iki yönde); istemciden
// gelen metin mesajı {"type":"resize","cols":N,"rows":M} biçiminde bir
// denetim mesajıdır. Bilinmeyen/bozuk denetim mesajları yok sayılır.
package console

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"syscall"
)

// MaxDim izin verilen en büyük sütun/satır sayısıdır.
const MaxDim = 1000

// ReadBuf PTY'den tek okumada alınan en çok bayttır.
const ReadBuf = 32 * 1024

// Session bir PTY oturumudur (runtime.PTY ile uyumlu).
type Session interface {
	io.ReadWriteCloser
	Resize(cols, rows uint16) error
}

// Conn mesaj yönelimli bir bağlantıdır.
type Conn interface {
	// Read bir mesaj okur; binary=false metin mesajıdır.
	Read(ctx context.Context) (binary bool, data []byte, err error)
	// WriteBinary ikili mesaj yazar.
	WriteBinary(ctx context.Context, data []byte) error
}

type controlMsg struct {
	Type string `json:"type"`
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
}

// Serve s ile c arasında veriyi iki yönde taşır. Taraflardan biri biterse
// (PTY EOF'u, bağlantı kapanması, ctx iptali) diğeri de sonlandırılır; s her
// durumda Close edilir. Dönen hata normal kapanışlarda nil'dir.
func Serve(ctx context.Context, c Conn, s Session) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var once sync.Once
	closeSession := func() { once.Do(func() { _ = s.Close() }) }
	defer closeSession()

	type result struct {
		err  error
		from string
	}
	res := make(chan result, 2)

	// PTY -> bağlantı
	go func() {
		buf := make([]byte, ReadBuf)
		for {
			n, err := s.Read(buf)
			if n > 0 {
				if werr := c.WriteBinary(ctx, buf[:n]); werr != nil {
					res <- result{werr, "write"}
					return
				}
			}
			if err != nil {
				res <- result{err, "pty"}
				return
			}
		}
	}()

	// bağlantı -> PTY
	go func() {
		for {
			bin, data, err := c.Read(ctx)
			if err != nil {
				res <- result{err, "conn"}
				return
			}
			if bin {
				if _, err := s.Write(data); err != nil {
					res <- result{err, "pty"}
					return
				}
				continue
			}
			var m controlMsg
			if json.Unmarshal(data, &m) != nil || m.Type != "resize" {
				continue
			}
			if m.Cols <= 0 || m.Rows <= 0 || m.Cols > MaxDim || m.Rows > MaxDim {
				continue
			}
			_ = s.Resize(uint16(m.Cols), uint16(m.Rows))
		}
	}()

	r := <-res
	cancel()
	closeSession() // diğer goroutine'in PTY okuma/yazmasını da bitirir
	<-res          // ikisinin de çıkmasını bekle (sızıntı olmasın)
	switch {
	case r.err == nil, errors.Is(r.err, io.EOF), errors.Is(r.err, context.Canceled),
		errors.Is(r.err, syscall.EIO): // Linux pty: kabuk çıkınca okuma EIO verir

		return nil
	}
	return r.err
}
