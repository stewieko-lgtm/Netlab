package qemurt

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strings"
	"time"
)

// HMP (insan monitörü) yardımcıları: mon.sock üzerinden tek komut çalıştırır.
// Dikkat: bağlantıyı "quit" göndermeden kapatın; "quit" VM'i öldürür.

const hmpPrompt = "(qemu) "

// hmpTimeout savevm/loadvm/delvm için komut zaman aşımıdır.
const hmpTimeout = 10 * time.Minute

var ansiRe = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

// hmpErrRe HMP yanıtındaki hata ifadelerini yakalar.
var hmpErrRe = regexp.MustCompile(`(?i)\berror\b|does not support|not support|is writable|could not|cannot|can't|failed|does not exist|not found|no block device|unknown command`)

// hmpClean ham monitör çıktısından kaçış dizilerini, komut yankısını ve
// bitiş istemini ayıklar.
func hmpClean(raw, cmd string) string {
	s := ansiRe.ReplaceAllString(raw, "")
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.TrimSuffix(s, hmpPrompt)
	s = strings.TrimSuffix(s, strings.TrimRight(hmpPrompt, " "))
	lines := strings.Split(s, "\n")
	if len(lines) > 0 && strings.Contains(lines[0], cmd) {
		lines = lines[1:]
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// hmpFailure temizlenmiş yanıt hata içeriyorsa hata döner (boş yanıt başarıdır).
func hmpFailure(out string) error {
	if out == "" || !hmpErrRe.MatchString(out) {
		return nil
	}
	return errors.New(out)
}

// hmpReadPrompt "(qemu) " istemine dek okur.
func hmpReadPrompt(c net.Conn, deadline time.Time) (string, error) {
	_ = c.SetReadDeadline(deadline)
	var buf bytes.Buffer
	b := make([]byte, 4096)
	for {
		n, err := c.Read(b)
		buf.Write(b[:n])
		if strings.HasSuffix(ansiRe.ReplaceAllString(buf.String(), ""), hmpPrompt) {
			return buf.String(), nil
		}
		if err != nil {
			return buf.String(), fmt.Errorf("monitör yanıtı alınamadı: %w", err)
		}
	}
}

// hmpDo mon.sock'a bağlanıp tek komut çalıştırır ve temizlenmiş yanıtı döner.
// ctx iptali bağlantıyı keser (QEMU komutu yine de sürdürebilir).
func hmpDo(ctx context.Context, sock, cmd string, timeout time.Duration) (string, error) {
	d := net.Dialer{Timeout: 5 * time.Second}
	c, err := d.DialContext(ctx, "unix", sock)
	if err != nil {
		return "", fmt.Errorf("monitöre bağlanılamadı: %w", err)
	}
	defer c.Close()
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		select {
		case <-ctx.Done():
			c.Close()
		case <-stop:
		}
	}()
	if _, err := hmpReadPrompt(c, time.Now().Add(15*time.Second)); err != nil {
		return "", fmt.Errorf("monitör meşgul ya da yanıt vermiyor: %w", err)
	}
	_ = c.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Write([]byte(cmd + "\n")); err != nil {
		return "", err
	}
	raw, err := hmpReadPrompt(c, time.Now().Add(timeout))
	if err != nil {
		return "", err
	}
	return hmpClean(raw, cmd), nil
}
