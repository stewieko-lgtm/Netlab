package docker

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Docker Engine API'ye Unix soketi üzerinden minimal HTTP istemcisi.
// Resmi SDK (github.com/docker/docker) onlarca geçişli bağımlılık ve daha
// yüksek bir Go sürümü getirdiği, bizim ise yalnızca ~9 uca ihtiyacımız
// olduğu için bilinçli olarak kullanılmadı.

// API sürüm pazarlığı: ilk istekte /_ping'in API-Version başlığı okunur ve
// min(daemon, maxAPIVersion) kullanılır; ping başarısızsa veya başlık yoksa
// fallbackAPIVersion'a düşülür (bir sonraki istekte yeniden denenmez).
const (
	maxAPIVersion      = "1.45"
	fallbackAPIVersion = "1.41"
)

type apiError struct {
	Status  int
	Message string
}

func (e *apiError) Error() string { return fmt.Sprintf("docker API %d: %s", e.Status, e.Message) }

type client struct {
	sock string
	http *http.Client

	verMu      sync.Mutex
	ver        string // ör. "1.45"
	negotiated bool   // yalnızca başarılı pazarlıktan sonra true
}

func newClient(sock string) *client {
	return &client{
		sock: sock,
		http: &http.Client{Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", sock)
			},
			DisableKeepAlives: true,
		}},
	}
}

// ping sürümsüz /_ping'e gider; daemon'un API-Version başlığını döner.
func (c *client) ping(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", "http://docker/_ping", nil)
	if err != nil {
		return "", err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("docker API: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode >= 400 {
		return "", &apiError{Status: resp.StatusCode, Message: "ping"}
	}
	return resp.Header.Get("API-Version"), nil
}

// version pazarlık edilmiş API sürümünü döner. Pazarlık başarılı olana dek
// her çağrıda yeniden denenir (daemon sonradan ayağa kalkabilir); o zamana
// kadar fallbackAPIVersion kullanılır.
func (c *client) version(ctx context.Context) string {
	c.verMu.Lock()
	defer c.verMu.Unlock()
	if c.negotiated {
		return c.ver
	}
	pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	v, err := c.ping(pctx)
	if err != nil {
		return fallbackAPIVersion
	}
	c.ver = fallbackAPIVersion
	if v != "" {
		c.ver = minVersion(v, maxAPIVersion)
	}
	c.negotiated = true
	return c.ver
}

// minVersion "1.x" biçimli iki sürümün küçüğünü döner; a çözülemezse b.
func minVersion(a, b string) string {
	pa, oka := parseVersion(a)
	pb, _ := parseVersion(b)
	if !oka {
		return b
	}
	if pa[0] < pb[0] || (pa[0] == pb[0] && pa[1] < pb[1]) {
		return a
	}
	return b
}

func parseVersion(v string) ([2]int, bool) {
	maj, mn, ok := strings.Cut(strings.TrimSpace(v), ".")
	if !ok {
		return [2]int{}, false
	}
	x, err1 := strconv.Atoi(maj)
	y, err2 := strconv.Atoi(mn)
	if err1 != nil || err2 != nil {
		return [2]int{}, false
	}
	return [2]int{x, y}, true
}

func (c *client) url(ctx context.Context, p string, q url.Values) string {
	u := "http://docker/v" + c.version(ctx) + p
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	return u
}

// do JSON gövdeli bir istek yapar; out != nil ise yanıtı çözer. Durum >= 400 ise *apiError döner.
func (c *client) do(ctx context.Context, method, p string, q url.Values, in, out any) (int, error) {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return 0, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.url(ctx, p, q), body)
	if err != nil {
		return 0, err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, fmt.Errorf("docker API: %w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode >= 400 {
		var m struct {
			Message string `json:"message"`
		}
		msg := strings.TrimSpace(string(data))
		if json.Unmarshal(data, &m) == nil && m.Message != "" {
			msg = m.Message
		}
		return resp.StatusCode, &apiError{Status: resp.StatusCode, Message: msg}
	}
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return resp.StatusCode, fmt.Errorf("docker API yanıtı çözülemedi: %w", err)
		}
	}
	return resp.StatusCode, nil
}

// hijackConn akış uçlarından (exec start) sonra ham bağlantıdır; okuma
// tamponlu okuyucudan yapılır.
type hijackConn struct {
	net.Conn
	r *bufio.Reader
}

func (h *hijackConn) Read(b []byte) (int, error) { return h.r.Read(b) }

// hijack POST isteğini Upgrade: tcp ile gönderir ve ham akışı döner.
func (c *client) hijack(ctx context.Context, p string, in any) (*hijackConn, error) {
	b, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	u := c.url(ctx, p, nil)
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", c.sock)
	if err != nil {
		return nil, fmt.Errorf("docker API: %w", err)
	}
	// El sıkışma sırasında bağlam iptal edilirse bağlantıyı kapat (deadline olmasa da).
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	req, _ := http.NewRequestWithContext(ctx, "POST", u, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "tcp")
	if err := req.Write(conn); err != nil {
		conn.Close()
		return nil, err
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, req)
	if err != nil {
		conn.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("docker API: %w", err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols && resp.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
		conn.Close()
		return nil, &apiError{Status: resp.StatusCode, Message: strings.TrimSpace(string(data))}
	}
	if !stop() {
		// İptal tam el sıkışma bitince geldi; bağlantı kapandı.
		return nil, ctx.Err()
	}
	return &hijackConn{Conn: conn, r: br}, nil
}

// demux çoklanmış akışı (8 baytlık başlık: tür, 0,0,0, uzunluk) ayırır.
func demux(r io.Reader) (stdout, stderr []byte, err error) {
	var hdr [8]byte
	for {
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			if err == io.EOF {
				return stdout, stderr, nil
			}
			return stdout, stderr, err
		}
		n := int64(hdr[4])<<24 | int64(hdr[5])<<16 | int64(hdr[6])<<8 | int64(hdr[7])
		buf := make([]byte, n)
		if _, err := io.ReadFull(r, buf); err != nil {
			return stdout, stderr, err
		}
		if hdr[0] == 2 {
			stderr = append(stderr, buf...)
		} else {
			stdout = append(stdout, buf...)
		}
	}
}
