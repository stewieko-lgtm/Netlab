package trace

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vishvananda/netns"
	"golang.org/x/sys/unix"

	"github.com/stewieko-lgtm/netlab/internal/lab"
	"github.com/stewieko-lgtm/netlab/internal/model"
)

// Yakalama sınırları.
const (
	MaxCaptureSessions = 8
	MaxCaptureBytes    = int64(1) << 30 // oturum başına varsayılan ve üst sınır
	MaxCaptureSeconds  = 3600
	CaptureQuotaBytes  = int64(2) << 30 // tüm yakalama dosyaları toplamı
	// SummaryPerSecond canlı özet akışının oturum başına en çok mesaj hızıdır.
	SummaryPerSecond = 50
)

// Yakalama durumları ve durma nedenleri.
const (
	CaptureRunning = "running"
	CaptureStopped = "stopped"

	ReasonUser       = "user"
	ReasonMaxBytes   = "maxBytes"
	ReasonMaxSeconds = "maxSeconds"
	ReasonLabStopped = "lab-stopped"
	ReasonError      = "error"
)

// Hatalar (API durum koduna çevrilir).
var (
	ErrCaptureNotFound = errors.New("yakalama bulunamadı")
	ErrTooManySessions = errors.New("eşzamanlı yakalama sınırına (8) ulaşıldı")
	ErrQuotaExceeded   = errors.New("yakalama disk kotası (2 GiB) doldu; eski yakalamaları silin")
	ErrCaptureClosed   = errors.New("yakalama yöneticisi kapatılmış")
)

// Capture bir yakalama oturumunun dışa görünen hâlidir.
type Capture struct {
	ID        string     `json:"id"`
	LinkID    string     `json:"linkId"`
	Status    string     `json:"status"`
	Bytes     int64      `json:"bytes"` // pcap dosyasının o anki boyutu (başlık dahil)
	Packets   int64      `json:"packets"`
	StartedAt time.Time  `json:"startedAt"`
	EndedAt   *time.Time `json:"endedAt,omitempty"`
	Reason    string     `json:"reason,omitempty"`
}

// Summary tek çerçevenin canlı özetidir (/ws/capture mesajı).
type Summary struct {
	T     string `json:"t"` // RFC 3339 (ns)
	Len   int    `json:"len"`
	Src   string `json:"src"`
	Dst   string `json:"dst"`
	Proto string `json:"proto"`
	Info  string `json:"info"`
}

// PacketSource çerçeve kaynağıdır (üretimde AF_PACKET soketi; testte sahte).
// Run, Close çağrılana ya da hata olana kadar çerçeveleri handle'a verir;
// frame yalnızca çağrı süresince geçerlidir. Close Run'ı sonlandırır (nil döner).
type PacketSource interface {
	Run(handle func(frame []byte, ts time.Time)) error
	Close() error
}

// CaptureOptions CaptureManager ayarlarıdır.
type CaptureOptions struct {
	Dir     string // yakalama kökü: <Dir>/<lab>/<id>.pcap (genelde <DataDir>/captures)
	Resolve func(labID, linkID, end string) (ns, ifname string, err error)
	Open    func(ns, ifname string) (PacketSource, error) // nil ise AF_PACKET
	Now     func() time.Time
	Log     *slog.Logger

	// Sınırlar (0 = varsayılan).
	MaxSessions int
	MaxBytes    int64
	MaxSeconds  int
	Quota       int64
	// ErrGrace kaynak beklenmedik biçimde kapanınca "lab-stopped" sinyali için
	// beklenen süredir (lab yıkılırken arayüz, durma olayından önce yok olur). 0 = 2 sn.
	ErrGrace time.Duration
}

// CaptureManager yakalama oturumlarını yönetir. Eşzamanlılık güvenlidir.
type CaptureManager struct {
	o   CaptureOptions
	log *slog.Logger

	used    atomic.Int64 // diskteki tüm yakalamaların toplam baytı
	dropped atomic.Uint64

	mu      sync.Mutex
	caps    map[string]map[string]*capSession // lab -> id -> oturum
	active  int                               // çalışan oturum + pcap-stream sayısı
	streams map[*streamHandle]struct{}
	closed  bool
	wg      sync.WaitGroup
}

type streamHandle struct {
	labID  string
	cancel context.CancelFunc
}

type capSession struct {
	m        *CaptureManager
	labID    string
	path     string
	maxBytes int64
	src      PacketSource
	file     *os.File
	pw       *PcapWriter
	done     chan struct{}
	stopped  chan struct{} // finish ilk kez çağrılınca kapanır

	bytes   atomic.Int64
	packets atomic.Int64

	mu      sync.Mutex
	info    Capture // Status/EndedAt/Reason (Bytes/Packets atomiklerden)
	stopReq string  // ilk durma nedeni
	subs    map[int]chan Summary
	nextSub int
	lim     limiter
}

// NewCaptureManager yöneticiyi oluşturur ve Dir altındaki eski dosyaları
// durmuş yakalama olarak yükler (kotaya sayılırlar).
func NewCaptureManager(o CaptureOptions) *CaptureManager {
	if o.MaxSessions <= 0 {
		o.MaxSessions = MaxCaptureSessions
	}
	if o.MaxBytes <= 0 || o.MaxBytes > MaxCaptureBytes {
		o.MaxBytes = MaxCaptureBytes
	}
	if o.MaxSeconds <= 0 || o.MaxSeconds > MaxCaptureSeconds {
		o.MaxSeconds = MaxCaptureSeconds
	}
	if o.Quota <= 0 {
		o.Quota = CaptureQuotaBytes
	}
	if o.ErrGrace <= 0 {
		o.ErrGrace = 2 * time.Second
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Open == nil {
		o.Open = openRawSource
	}
	m := &CaptureManager{o: o, log: o.Log, caps: map[string]map[string]*capSession{}, streams: map[*streamHandle]struct{}{}}
	if m.log == nil {
		m.log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	m.loadExisting()
	return m
}

// loadExisting önceki çalışmadan kalan .pcap dosyalarını durmuş olarak kaydeder.
func (m *CaptureManager) loadExisting() {
	labs, _ := os.ReadDir(m.o.Dir)
	for _, ld := range labs {
		if !ld.IsDir() || !model.ValidID(ld.Name()) {
			continue
		}
		files, _ := os.ReadDir(filepath.Join(m.o.Dir, ld.Name()))
		for _, f := range files {
			id, ok := trimSuffix(f.Name(), ".pcap")
			if f.IsDir() || !ok || !model.ValidID(id) {
				continue
			}
			fi, err := f.Info()
			if err != nil {
				continue
			}
			end := fi.ModTime()
			s := &capSession{m: m, labID: ld.Name(), path: filepath.Join(m.o.Dir, ld.Name(), f.Name()),
				done: make(chan struct{}), stopped: make(chan struct{}), stopReq: ReasonLabStopped, subs: map[int]chan Summary{},
				info: Capture{ID: id, Status: CaptureStopped, StartedAt: end, EndedAt: &end, Reason: ReasonLabStopped}}
			close(s.done)
			close(s.stopped)
			s.bytes.Store(fi.Size())
			m.used.Add(fi.Size())
			if m.caps[s.labID] == nil {
				m.caps[s.labID] = map[string]*capSession{}
			}
			m.caps[s.labID][id] = s
		}
	}
}

func trimSuffix(s, suf string) (string, bool) {
	if len(s) > len(suf) && s[len(s)-len(suf):] == suf {
		return s[:len(s)-len(suf)], true
	}
	return "", false
}

func (s *capSession) snapshot() Capture {
	s.mu.Lock()
	c := s.info
	s.mu.Unlock()
	c.Bytes, c.Packets = s.bytes.Load(), s.packets.Load()
	return c
}

func randomID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "c" + hex.EncodeToString(b[:]) // 9 karakter, ValidID
}

// clampLimits istenen sınırları varsayılan/üst sınıra çeker.
func (m *CaptureManager) clampLimits(maxBytes int64, maxSeconds int) (int64, int) {
	if maxBytes <= 0 || maxBytes > m.o.MaxBytes {
		maxBytes = m.o.MaxBytes
	}
	if maxSeconds <= 0 || maxSeconds > m.o.MaxSeconds {
		maxSeconds = m.o.MaxSeconds
	}
	return maxBytes, maxSeconds
}

// reserve eşzamanlılık yuvası ayırır.
func (m *CaptureManager) reserve() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrCaptureClosed
	}
	if m.active >= m.o.MaxSessions {
		return ErrTooManySessions
	}
	m.active++
	return nil
}

func (m *CaptureManager) release() {
	m.mu.Lock()
	m.active--
	m.mu.Unlock()
}

// Start yeni bir diske yazan yakalama başlatır. Sınır/çözümleme hataları
// doğrudan döner (ErrTooManySessions, ErrQuotaExceeded, Resolve hatası).
func (m *CaptureManager) Start(labID, linkID, end string, maxBytes int64, maxSeconds int) (Capture, error) {
	maxBytes, maxSeconds = m.clampLimits(maxBytes, maxSeconds)
	if m.used.Load() >= m.o.Quota {
		return Capture{}, ErrQuotaExceeded
	}
	ns, ifname, err := m.o.Resolve(labID, linkID, end)
	if err != nil {
		return Capture{}, err
	}
	if err := m.reserve(); err != nil {
		return Capture{}, err
	}
	ok := false
	defer func() {
		if !ok {
			m.release()
		}
	}()
	src, err := m.o.Open(ns, ifname)
	if err != nil {
		return Capture{}, err
	}
	dir := filepath.Join(m.o.Dir, labID)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		src.Close()
		return Capture{}, fmt.Errorf("yakalama dizini: %w", err)
	}
	m.mu.Lock()
	id := randomID()
	for m.caps[labID][id] != nil {
		id = randomID()
	}
	m.mu.Unlock()
	path := filepath.Join(dir, id+".pcap")
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		src.Close()
		return Capture{}, fmt.Errorf("pcap dosyası: %w", err)
	}
	pw, err := NewPcapWriter(f)
	if err != nil {
		src.Close()
		f.Close()
		os.Remove(path)
		return Capture{}, fmt.Errorf("pcap başlığı: %w", err)
	}
	s := &capSession{m: m, labID: labID, path: path, maxBytes: maxBytes, src: src, file: f, pw: pw,
		done: make(chan struct{}), stopped: make(chan struct{}), subs: map[int]chan Summary{}, lim: limiter{max: SummaryPerSecond},
		info: Capture{ID: id, LinkID: linkID, Status: CaptureRunning, StartedAt: m.o.Now()}}
	s.bytes.Store(PcapHeaderLen)
	m.used.Add(PcapHeaderLen)

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		src.Close()
		f.Close()
		os.Remove(path)
		m.used.Add(-PcapHeaderLen)
		return Capture{}, ErrCaptureClosed
	}
	if m.caps[labID] == nil {
		m.caps[labID] = map[string]*capSession{}
	}
	m.caps[labID][id] = s
	m.wg.Add(1)
	m.mu.Unlock()
	ok = true

	go s.run(time.Duration(maxSeconds) * time.Second)
	return s.snapshot(), nil
}

// finish durma nedenini (ilki geçerli) kaydeder ve kaynağı kapatır.
func (s *capSession) finish(reason string) {
	s.mu.Lock()
	if s.stopReq == "" {
		s.stopReq = reason
		close(s.stopped)
	}
	s.mu.Unlock()
	if s.src != nil { // diskten yüklenen oturumların kaynağı yoktur
		_ = s.src.Close()
	}
}

// setStopLocked (s.mu tutulurken) ilk durma nedenini kaydeder.
func (s *capSession) setStopLocked(reason string) {
	if s.stopReq == "" {
		s.stopReq = reason
		close(s.stopped)
	}
}

func (s *capSession) handle(frame []byte, ts time.Time) {
	s.mu.Lock()
	if s.stopReq != "" {
		s.mu.Unlock()
		return
	}
	need := int64(PcapRecordSize(frame))
	if s.bytes.Load()+need > s.maxBytes {
		s.setStopLocked(ReasonMaxBytes)
		s.mu.Unlock()
		go s.src.Close()
		return
	}
	if s.m.used.Load()+need > s.m.o.Quota {
		s.setStopLocked(ReasonMaxBytes) // kota doldu
		s.mu.Unlock()
		go s.src.Close()
		return
	}
	n, err := s.pw.WritePacket(ts, frame)
	s.bytes.Add(int64(n))
	s.m.used.Add(int64(n))
	if err != nil {
		s.setStopLocked(ReasonError)
		s.mu.Unlock()
		s.m.log.Warn("pcap yazılamadı", "lab", s.labID, "capture", s.info.ID, "err", err)
		go s.src.Close()
		return
	}
	s.packets.Add(1)
	if len(s.subs) > 0 {
		if s.lim.allow(ts) {
			sum := Summarize(frame, ts)
			for _, ch := range s.subs {
				select {
				case ch <- sum:
				default:
					s.m.dropped.Add(1)
				}
			}
		} else {
			s.m.dropped.Add(1)
		}
	}
	s.mu.Unlock()
}

func (s *capSession) run(maxDur time.Duration) {
	defer s.m.wg.Done()
	timer := time.AfterFunc(maxDur, func() { s.finish(ReasonMaxSeconds) })
	err := s.src.Run(s.handle)
	timer.Stop()
	_ = s.src.Close()
	s.mu.Lock()
	if s.stopReq == "" { // beklenmedik kapanış: lab-stopped sinyaline kısa süre tanı
		s.mu.Unlock()
		select {
		case <-s.stopped:
		case <-time.After(s.m.o.ErrGrace):
		}
		s.mu.Lock()
	}
	reason := s.stopReq
	if reason == "" {
		reason = ReasonError // kaynak kendiliğinden kapandı/koptu
		if err != nil {
			s.m.log.Warn("yakalama durdu", "lab", s.labID, "capture", s.info.ID, "err", err)
		}
	}
	end := s.m.o.Now()
	s.info.Status, s.info.EndedAt, s.info.Reason = CaptureStopped, &end, reason
	_ = s.file.Close()
	for id, ch := range s.subs {
		close(ch)
		delete(s.subs, id)
	}
	s.mu.Unlock()
	s.m.release()
	close(s.done)
}

func (m *CaptureManager) get(labID, id string) *capSession {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.caps[labID][id]
}

// List lab'ın yakalamalarını başlangıç zamanına göre (eskiden yeniye) döner.
func (m *CaptureManager) List(labID string) []Capture {
	m.mu.Lock()
	ss := make([]*capSession, 0, len(m.caps[labID]))
	for _, s := range m.caps[labID] {
		ss = append(ss, s)
	}
	m.mu.Unlock()
	out := make([]Capture, 0, len(ss))
	for _, s := range ss {
		out = append(out, s.snapshot())
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].StartedAt.Equal(out[j].StartedAt) {
			return out[i].StartedAt.Before(out[j].StartedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Get tek yakalamayı döner.
func (m *CaptureManager) Get(labID, id string) (Capture, bool) {
	s := m.get(labID, id)
	if s == nil {
		return Capture{}, false
	}
	return s.snapshot(), true
}

// Stop yakalamayı "user" nedeniyle durdurur ve bitmesini bekler. Zaten
// durmuşsa son hâlini döner.
func (m *CaptureManager) Stop(labID, id string) (Capture, error) {
	s := m.get(labID, id)
	if s == nil {
		return Capture{}, ErrCaptureNotFound
	}
	s.finish(ReasonUser)
	<-s.done
	return s.snapshot(), nil
}

// Delete yakalamayı (çalışıyorsa önce durdurup) dosyasıyla siler.
func (m *CaptureManager) Delete(labID, id string) error {
	s := m.get(labID, id)
	if s == nil {
		return ErrCaptureNotFound
	}
	s.finish(ReasonUser)
	<-s.done
	m.mu.Lock()
	delete(m.caps[labID], id)
	if len(m.caps[labID]) == 0 {
		delete(m.caps, labID)
	}
	m.mu.Unlock()
	m.used.Add(-s.bytes.Load())
	if err := os.Remove(s.path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// OpenPcap o ana kadar yazılan pcap'i okumak için açar; boyut ve okuyucu döner
// (running iken de tutarlı bir önek: yalnızca tam kayıtlar).
func (m *CaptureManager) OpenPcap(labID, id string) (io.ReadCloser, int64, error) {
	s := m.get(labID, id)
	if s == nil {
		return nil, 0, ErrCaptureNotFound
	}
	s.mu.Lock() // yazma (handle) bu kilidi tutar: bytes tam kayıt sınırında
	size := s.bytes.Load()
	f, err := os.Open(s.path)
	s.mu.Unlock()
	if err != nil {
		return nil, 0, err
	}
	return &limitedFile{Reader: io.LimitReader(f, size), f: f}, size, nil
}

type limitedFile struct {
	io.Reader
	f *os.File
}

func (l *limitedFile) Close() error { return l.f.Close() }

// Subscribe oturumun canlı özet akışına abone olur (≤50 mesaj/sn; fazlası
// atılır). Oturum bitince kanal kapanır. Durmuş oturumda kapalı kanal döner.
func (m *CaptureManager) Subscribe(labID, id string) (<-chan Summary, func(), error) {
	s := m.get(labID, id)
	if s == nil {
		return nil, nil, ErrCaptureNotFound
	}
	ch := make(chan Summary, 64)
	s.mu.Lock()
	if s.info.Status != CaptureRunning {
		s.mu.Unlock()
		close(ch)
		return ch, func() {}, nil
	}
	n := s.nextSub
	s.nextSub++
	s.subs[n] = ch
	s.mu.Unlock()
	return ch, func() {
		s.mu.Lock()
		if c, ok := s.subs[n]; ok {
			delete(s.subs, n)
			close(c)
		}
		s.mu.Unlock()
	}, nil
}

// SummaryDropped hız sınırı ve yavaş abone yüzünden atılan özet sayısıdır.
func (m *CaptureManager) SummaryDropped() uint64 { return m.dropped.Load() }

// StopLab lab'ın çalışan yakalamalarını ve pcap-stream'lerini reason ile durdurur.
func (m *CaptureManager) StopLab(labID, reason string) {
	m.mu.Lock()
	var ss []*capSession
	for _, s := range m.caps[labID] {
		ss = append(ss, s)
	}
	var hs []*streamHandle
	for h := range m.streams {
		if h.labID == labID {
			hs = append(hs, h)
		}
	}
	m.mu.Unlock()
	for _, h := range hs {
		h.cancel()
	}
	for _, s := range ss {
		s.finish(reason)
	}
	for _, s := range ss {
		<-s.done
	}
}

// DeleteLab lab'ın tüm yakalamalarını durdurur ve dosyalarıyla siler.
func (m *CaptureManager) DeleteLab(labID string) {
	m.StopLab(labID, ReasonLabStopped)
	m.mu.Lock()
	ss := m.caps[labID]
	delete(m.caps, labID)
	m.mu.Unlock()
	for _, s := range ss {
		m.used.Add(-s.bytes.Load())
	}
	_ = os.RemoveAll(filepath.Join(m.o.Dir, labID))
}

// Close tüm oturumları durdurur ve bitmelerini bekler. Dosyalar kalır.
func (m *CaptureManager) Close() {
	m.mu.Lock()
	m.closed = true
	var ss []*capSession
	for _, l := range m.caps {
		for _, s := range l {
			ss = append(ss, s)
		}
	}
	for h := range m.streams {
		h.cancel()
	}
	m.mu.Unlock()
	for _, s := range ss {
		s.finish(ReasonLabStopped)
	}
	m.wg.Wait()
}

// Stream diske yazmadan pcap'i w'ye akıtır (pcap-stream). Çözümleme ve sınır
// hataları hiçbir şey yazılmadan döner; başarıyla açılınca onStart çağrılır
// (başlıkları yazmak için), sonra pcap başlığı ve kayıtlar w'ye yazılır.
// ctx iptal olunca, maxSeconds dolunca, lab durunca ya da yazma hatasında döner.
func (m *CaptureManager) Stream(ctx context.Context, labID, linkID, end string, maxSeconds int, w io.Writer, onStart func()) error {
	_, maxSeconds = m.clampLimits(0, maxSeconds)
	ns, ifname, err := m.o.Resolve(labID, linkID, end)
	if err != nil {
		return err
	}
	if err := m.reserve(); err != nil {
		return err
	}
	defer m.release()
	src, err := m.o.Open(ns, ifname)
	if err != nil {
		return err
	}
	defer src.Close()

	sctx, cancel := context.WithTimeout(ctx, time.Duration(maxSeconds)*time.Second)
	defer cancel()
	h := &streamHandle{labID: labID, cancel: cancel}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return ErrCaptureClosed
	}
	m.streams[h] = struct{}{}
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.streams, h)
		m.mu.Unlock()
	}()

	if onStart != nil {
		onStart()
	}
	pw, err := NewPcapWriter(w)
	if err != nil {
		return err
	}
	stopWatch := context.AfterFunc(sctx, func() { _ = src.Close() })
	defer stopWatch()
	var werr error
	rerr := src.Run(func(frame []byte, ts time.Time) {
		if werr != nil {
			return
		}
		if _, werr = pw.WritePacket(ts, frame); werr != nil {
			go src.Close()
		}
	})
	if werr != nil {
		return werr
	}
	return rerr
}

// AttachCaptures lab durma/yıkılma olaylarında o lab'ın yakalamalarını
// "lab-stopped" ile durdurur. Dönen stop aboneliği bırakır.
func AttachCaptures(m *lab.Manager, cm *CaptureManager) (stop func()) {
	ch, cancel := m.Subscribe()
	done := make(chan struct{})
	quit := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-quit:
				return
			case ev, ok := <-ch:
				if !ok {
					return
				}
				if ev.Type != lab.EventLabStatus {
					continue
				}
				switch lab.Status(ev.Status) {
				case lab.StatusStopped, lab.StatusError:
					cm.StopLab(ev.LabID, ReasonLabStopped)
				}
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			close(quit)
			cancel()
			<-done
		})
	}
}

// ---- canlı özet ----

// Summarize çerçeveyi tek satırlık özete çevirir.
func Summarize(frame []byte, ts time.Time) Summary {
	s := Summary{T: ts.UTC().Format(time.RFC3339Nano), Len: len(frame)}
	if len(frame) < ethHdrLen {
		s.Proto, s.Info = "?", "kısa çerçeve"
		return s
	}
	dstMAC, srcMAC := net.HardwareAddr(frame[0:6]).String(), net.HardwareAddr(frame[6:12]).String()
	et := binary.BigEndian.Uint16(frame[12:14])
	payload := frame[ethHdrLen:]
	if et == 0x8100 && len(frame) >= 18 { // 802.1Q
		et, payload = binary.BigEndian.Uint16(frame[16:18]), frame[18:]
	}
	switch et {
	case etherIPv4:
		ip, ok := parseIPv4(payload)
		if !ok {
			break
		}
		s.Src, s.Dst = ip.src.String(), ip.dst.String()
		s.Proto, s.Info = l4Summary(ip.proto, ip.payload, ip.frag)
		if ev, ok := parseFrame(frame); ok && ev.Proto == ProtoICMP {
			s.Info = fmt.Sprintf("%s id=%d seq=%d ttl=%d", ev.Type, ev.ID, ev.Seq, ev.TTL)
		}
		return s
	case 0x86dd:
		if len(payload) < 40 || payload[0]>>4 != 6 {
			break
		}
		s.Src, s.Dst = netip.AddrFrom16([16]byte(payload[8:24])).String(), netip.AddrFrom16([16]byte(payload[24:40])).String()
		s.Proto, s.Info = l4Summary(payload[6], payload[40:], false)
		return s
	case 0x0806:
		s.Src, s.Dst, s.Proto = srcMAC, dstMAC, "arp"
		if len(payload) >= 28 {
			spa, tpa := netip.AddrFrom4([4]byte(payload[14:18])), netip.AddrFrom4([4]byte(payload[24:28]))
			if binary.BigEndian.Uint16(payload[6:8]) == 1 {
				s.Info = fmt.Sprintf("who has %s? tell %s", tpa, spa)
			} else {
				s.Info = fmt.Sprintf("%s is at %s", spa, net.HardwareAddr(payload[8:14]))
			}
		}
		return s
	}
	s.Src, s.Dst, s.Proto = srcMAC, dstMAC, fmt.Sprintf("0x%04x", et)
	return s
}

func l4Summary(proto uint8, p []byte, frag bool) (name, info string) {
	switch {
	case frag:
		return "ip", "parça"
	case proto == ipProtoUDP && len(p) >= 8:
		return "udp", fmt.Sprintf("%d > %d len=%d", binary.BigEndian.Uint16(p[0:2]), binary.BigEndian.Uint16(p[2:4]), len(p)-8)
	case proto == 6 && len(p) >= 14:
		fl := p[13]
		var fs string
		for i, n := range []string{"F", "S", "R", "P", "A", "U"} {
			if fl&(1<<i) != 0 {
				fs += n
			}
		}
		return "tcp", fmt.Sprintf("%d > %d [%s]", binary.BigEndian.Uint16(p[0:2]), binary.BigEndian.Uint16(p[2:4]), fs)
	case proto == ipProtoICMP:
		if len(p) >= 2 {
			return "icmp", fmt.Sprintf("type=%d code=%d", p[0], p[1])
		}
		return "icmp", ""
	case proto == 58:
		if len(p) >= 1 {
			return "icmp6", fmt.Sprintf("type=%d", p[0])
		}
		return "icmp6", ""
	}
	return "ip", fmt.Sprintf("proto=%d", proto)
}

// ---- AF_PACKET kaynağı ----

type rawSource struct {
	f    *os.File
	once sync.Once
}

// openRawSource netns içinde filtresiz AF_PACKET/SOCK_RAW/ETH_P_ALL soketi açar.
func openRawSource(netnsPath, ifname string) (PacketSource, error) {
	type res struct {
		f   *os.File
		err error
	}
	ch := make(chan res, 1)
	go func() {
		// Thread kilitli kalır; ad alanı geri alınamazsa thread atılır (Unlock yok).
		runtime.LockOSThread()
		f, restored, err := openRawInNetns(netnsPath, ifname)
		if restored {
			runtime.UnlockOSThread()
		}
		ch <- res{f, err}
	}()
	r := <-ch
	if r.err != nil {
		return nil, r.err
	}
	return &rawSource{f: r.f}, nil
}

func openRawInNetns(netnsPath, ifname string) (f *os.File, restored bool, err error) {
	if netnsPath == "" || netnsPath == lab.HostNetns {
		f, err = newRawPacketSocket(ifname)
		return f, true, err
	}
	orig, err := netns.Get()
	if err != nil {
		return nil, true, fmt.Errorf("mevcut netns alınamadı: %w", err)
	}
	defer orig.Close()
	target, err := netns.GetFromPath(netnsPath)
	if err != nil {
		return nil, true, fmt.Errorf("netns %s açılamadı: %w", netnsPath, err)
	}
	defer target.Close()
	if err := netns.Set(target); err != nil {
		return nil, true, fmt.Errorf("netns %s'e geçilemedi: %w", netnsPath, err)
	}
	f, err = newRawPacketSocket(ifname)
	if rerr := netns.Set(orig); rerr != nil {
		if f != nil {
			f.Close()
		}
		return nil, false, errors.Join(err, fmt.Errorf("orijinal netns'e dönülemedi: %w", rerr))
	}
	return f, true, err
}

func newRawPacketSocket(ifname string) (*os.File, error) {
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_RAW|unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("AF_PACKET soketi: %w", err)
	}
	fail := func(what string, err error) (*os.File, error) {
		unix.Close(fd)
		return nil, fmt.Errorf("%s (%s): %w", what, ifname, err)
	}
	if err := unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_TIMESTAMPNS, 1); err != nil {
		return fail("SO_TIMESTAMPNS", err)
	}
	ifc, err := net.InterfaceByName(ifname)
	if err != nil {
		return fail("arayüz bulunamadı", err)
	}
	if err := unix.Bind(fd, &unix.SockaddrLinklayer{Protocol: htons(unix.ETH_P_ALL), Ifindex: ifc.Index}); err != nil {
		return fail("bind", err)
	}
	return os.NewFile(uintptr(fd), "netlab-capture-"+ifname), nil
}

func (r *rawSource) Close() error {
	var err error
	r.once.Do(func() { err = r.f.Close() })
	return err
}

func (r *rawSource) Run(handle func(frame []byte, ts time.Time)) error {
	rc, err := r.f.SyscallConn()
	if err != nil {
		return err
	}
	buf := make([]byte, PcapSnapLen)
	oob := make([]byte, 128)
	for {
		var (
			n, oobn int
			rerr    error
		)
		err := rc.Read(func(fd uintptr) bool {
			n, oobn, _, _, rerr = unix.Recvmsg(int(fd), buf, oob, 0)
			return rerr != unix.EAGAIN
		})
		if err != nil {
			return nil // soket kapandı
		}
		if rerr != nil {
			if rerr == unix.EINTR || rerr == unix.ENOBUFS {
				continue
			}
			return fmt.Errorf("okuma durdu: %w", rerr)
		}
		ts := kernelTimestamp(oob[:oobn])
		if ts.IsZero() {
			ts = time.Now()
		}
		handle(buf[:n], ts) // giden (PACKET_OUTGOING) ve gelen çerçevelerin ikisi de
	}
}
