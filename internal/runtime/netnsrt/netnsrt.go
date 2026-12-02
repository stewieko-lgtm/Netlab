// Package netnsrt Docker'sız geliştirme/test runtime'ıdır: her düğüm isimli
// bir ağ ad alanıdır (/run/netns/<ad>). Root gerekir.
//
// Sınırlamalar: yalnızca ağ ns'i izole edilir; dosya sistemi, süreç ağacı ve
// hostname host ile ortaktır. Hostname ayrı UTS ns gerektirdiğinden
// NodeSpec.Hostname ve Env yok sayılır (Exec/PTY sürecine Env aktarılmaz).
// Image da yok sayılır. Start/Stop no-op'tur (netns Create'ten Remove'a kadar
// vardır); Stop yalnızca düğümde açılmış PTY oturumlarını sonlandırır.
//
// Ad: netplumb.Namer önekli ("nl"+8hex lab öneki) + "n" + 4 hex düğüm özeti,
// toplam 15 karakter; böylece List/artık temizliği lab önekiyle çalışır.
// Düğüm kimliği (NodeID) bellekte tutulur; süreç yeniden başladıktan sonra
// List ile bulunan eski düğümlerde NodeID boş döner (ID = netns adı yeterlidir).
package netnsrt

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
	"github.com/stewieko-lgtm/netlab/internal/netplumb"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
	"github.com/stewieko-lgtm/netlab/internal/runtime/internal/proc"
	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netns"
	"golang.org/x/sys/unix"
)

const nsDir = "/run/netns"

// Runtime netns tabanlı runtime'dır.
type Runtime struct {
	mu       sync.Mutex
	nodeIDs  map[string]string // netns adı -> NodeID
	sessions map[string]map[*ptySession]struct{}
	nsenter  string
}

// New Runtime döner; nsenter yoksa hata verir.
func New() (*Runtime, error) {
	p, err := exec.LookPath("nsenter")
	if err != nil {
		return nil, fmt.Errorf("netnsrt: nsenter bulunamadı: %w", err)
	}
	return &Runtime{nodeIDs: map[string]string{}, sessions: map[string]map[*ptySession]struct{}{}, nsenter: p}, nil
}

var _ rt.Runtime = (*Runtime)(nil)

func (r *Runtime) Name() string { return "netns" }

func nsName(labID, nodeID string, salt int) string {
	in := labID + "/" + nodeID
	if salt > 0 {
		in = fmt.Sprintf("%s/%d", in, salt)
	}
	sum := sha256.Sum256([]byte(in))
	return netplumb.NewNamer(labID).Prefix() + "n" + hex.EncodeToString(sum[:2])
}

func path(name string) string { return nsDir + "/" + name }

func (r *Runtime) Create(ctx context.Context, spec rt.NodeSpec) (rt.Handle, error) {
	if err := rt.ValidateSpec(spec); err != nil {
		return rt.Handle{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	// Aynı (lab,node) için tekrar Create'i reddet; özet çakışmasında tuz artır.
	var name string
	for salt := 0; ; salt++ {
		name = nsName(spec.LabID, spec.NodeID, salt)
		if n, used := r.nodeIDs[name]; used {
			if n == spec.NodeID {
				return rt.Handle{}, fmt.Errorf("netnsrt: düğüm %s/%s zaten var", spec.LabID, spec.NodeID)
			}
			continue
		}
		if _, err := os.Stat(path(name)); err == nil {
			continue // başka süreç/eski artık; başka ad seç
		}
		break
	}
	if err := newNamedNS(name); err != nil {
		return rt.Handle{}, err
	}
	r.nodeIDs[name] = spec.NodeID
	return rt.Handle{LabID: spec.LabID, NodeID: spec.NodeID, ID: name}, nil
}

// newNamedNS isimli netns oluşturur ve lo'yu up yapar. NewNamed çağıran iş
// parçacığının ns'ini değiştirdiği için ayrı goroutine'de çalışır; ns geri
// alınamazsa iş parçacığı kilitli bırakılır (goroutine bitince sonlanır).
func newNamedNS(name string) error {
	var err error
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread()
		orig, e := netns.Get()
		if e != nil {
			err = e
			runtime.UnlockOSThread()
			return
		}
		defer orig.Close()
		h, e := netns.NewNamed(name)
		if e != nil {
			err = fmt.Errorf("netnsrt: netns %s oluşturulamadı: %w", name, e)
		} else {
			h.Close()
		}
		if netns.Set(orig) == nil {
			runtime.UnlockOSThread()
		}
	}()
	<-done
	if err != nil {
		return err
	}
	if err := loUp(name); err != nil {
		_ = netns.DeleteNamed(name)
		return err
	}
	return nil
}

func loUp(name string) error {
	ns, err := netns.GetFromName(name)
	if err != nil {
		return err
	}
	defer ns.Close()
	h, err := netlink.NewHandleAt(ns)
	if err != nil {
		return err
	}
	defer h.Close()
	lo, err := h.LinkByName("lo")
	if err != nil {
		return fmt.Errorf("netnsrt: lo bulunamadı: %w", err)
	}
	if err := h.LinkSetUp(lo); err != nil {
		return fmt.Errorf("netnsrt: lo up yapılamadı: %w", err)
	}
	return nil
}

func (r *Runtime) exists(h rt.Handle) error {
	if _, err := os.Stat(path(h.ID)); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return rt.ErrNotFound
		}
		return err
	}
	return nil
}

// Start no-op'tur (düğüm varlığını doğrular).
func (r *Runtime) Start(ctx context.Context, h rt.Handle) error { return r.exists(h) }

// Stop düğümdeki PTY oturumlarını sonlandırır; netns kalır.
func (r *Runtime) Stop(ctx context.Context, h rt.Handle) error {
	if err := r.exists(h); err != nil {
		return err
	}
	r.killSessions(h.ID)
	return nil
}

func (r *Runtime) Remove(ctx context.Context, h rt.Handle) error {
	if !strings.HasPrefix(h.ID, netplumb.NamePrefix) || strings.ContainsAny(h.ID, "/ ") {
		return fmt.Errorf("netnsrt: geçersiz ID %q", h.ID)
	}
	r.killSessions(h.ID)
	err := netns.DeleteNamed(h.ID)
	r.mu.Lock()
	delete(r.nodeIDs, h.ID)
	r.mu.Unlock()
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("netnsrt: %s silinemedi: %w", h.ID, err)
	}
	return nil
}

func (r *Runtime) NetnsPath(ctx context.Context, h rt.Handle) (string, error) {
	if err := r.exists(h); err != nil {
		return "", err
	}
	return path(h.ID), nil
}

// Exec komutu düğümün netns'inde çalıştırır. Bağlam iptalinde komut, süreç
// grubu ve torunları öldürülür; dönüş en geç execWaitDelay sonra olur.
// Normal çıkışta arka plan işleri öldürülmez (docker exec gibi); bunlar
// stdout/stderr borularını açık tutarsa Exec execWaitDelay sonra, komutun
// çıkış koduyla döner.
func (r *Runtime) Exec(ctx context.Context, h rt.Handle, cmd []string) ([]byte, []byte, int, error) {
	if len(cmd) == 0 {
		return nil, nil, -1, errors.New("netnsrt: boş komut")
	}
	if err := r.exists(h); err != nil {
		return nil, nil, -1, err
	}
	// nsenter komutu exec ettiği için süreç = komut. Kendi süreç grubunda
	// başlatılır; bağlam iptalinde grup ve tüm torunlar öldürülür (yalnızca
	// kökü öldürmek, stdout borusunu tutan çocuklar yüzünden Wait'i askıda bırakır).
	c := exec.CommandContext(ctx, r.nsenter, append([]string{"--net=" + path(h.ID), "--"}, cmd...)...)
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.Cancel = func() error { return proc.KillTree(c.Process.Pid) }
	// Komut bittiği hâlde boruları tutan arka plan işleri için üst sınır.
	c.WaitDelay = execWaitDelay
	var so, se bytes.Buffer
	c.Stdout, c.Stderr = &so, &se
	err := c.Run()
	if ctx.Err() != nil {
		return so.Bytes(), se.Bytes(), -1, ctx.Err()
	}
	if errors.Is(err, exec.ErrWaitDelay) && c.ProcessState != nil {
		// Komut çıktı, borular arka plan işinde açık kaldı: çıkış kodu geçerli.
		return so.Bytes(), se.Bytes(), c.ProcessState.ExitCode(), nil
	}
	var ee *exec.ExitError
	switch {
	case err == nil:
		return so.Bytes(), se.Bytes(), 0, nil
	case errors.As(err, &ee):
		return so.Bytes(), se.Bytes(), ee.ExitCode(), nil
	}
	return so.Bytes(), se.Bytes(), -1, err
}

// execWaitDelay Exec'te iptal/çıkış sonrası boruları bekleme üst sınırı.
const execWaitDelay = 2 * time.Second

type ptySession struct {
	r    *Runtime
	id   string
	f    *os.File
	cmd  *exec.Cmd
	sid  int // oturum kimliği (= kabuğun pid'i; pty.Start Setsid yapar)
	once sync.Once
	done chan struct{}

	// reapMu, kök süreç biçilmeden (Wait) önce Close'un pid'i güvenle
	// hedeflemesini sağlar: biçilmemiş (zombi dahil) pid yeniden kullanılamaz.
	reapMu sync.Mutex
	reaped bool
}

func (r *Runtime) AttachPTY(ctx context.Context, h rt.Handle, cmd []string) (rt.PTY, error) {
	if err := r.exists(h); err != nil {
		return nil, err
	}
	if len(cmd) == 0 {
		cmd = []string{"/bin/sh"}
	}
	// Bağlam yalnızca başlatma içindir; oturum Close ile biter.
	c := exec.Command(r.nsenter, append([]string{"--net=" + path(h.ID), "--"}, cmd...)...)
	c.Env = append(os.Environ(), "TERM=xterm-256color")
	f, err := pty.StartWithSize(c, &pty.Winsize{Cols: 80, Rows: 24})
	if err != nil {
		return nil, fmt.Errorf("netnsrt: PTY başlatılamadı: %w", err)
	}
	s := &ptySession{r: r, id: h.ID, f: f, cmd: c, sid: c.Process.Pid, done: make(chan struct{})}
	go s.reap()
	r.mu.Lock()
	if r.sessions[h.ID] == nil {
		r.sessions[h.ID] = map[*ptySession]struct{}{}
	}
	r.sessions[h.ID][s] = struct{}{}
	r.mu.Unlock()
	return s, nil
}

func (s *ptySession) Read(b []byte) (int, error)  { return s.f.Read(b) }
func (s *ptySession) Write(b []byte) (int, error) { return s.f.Write(b) }

func (s *ptySession) Resize(cols, rows uint16) error {
	return pty.Setsize(s.f, &pty.Winsize{Cols: cols, Rows: rows})
}

// reap kök sürecin çıkışını biçmeden bekler (WNOWAIT), sonra reapMu altında biçer.
func (s *ptySession) reap() {
	defer close(s.done)
	var info unix.Siginfo
	for {
		err := unix.Waitid(unix.P_PID, s.cmd.Process.Pid, &info, unix.WEXITED|unix.WNOWAIT, nil)
		if err != unix.EINTR {
			break
		}
	}
	s.reapMu.Lock()
	_ = s.cmd.Wait()
	s.reaped = true
	s.reapMu.Unlock()
}

// Close oturumdaki tüm süreçleri (pty.Start Setsid ile yeni oturum açar; kabuk
// oturum lideridir, arka plan işleri dahil) öldürür, master'ı kapatır ve bekler.
// Kabuk henüz biçilmemişse kök pid'in ağacı hedeflenir (pid yeniden kullanılamaz);
// kabuk kendiliğinden çıkıp biçildiyse yalnızca oturumda kalan üyeler (sid) öldürülür.
func (s *ptySession) Close() error {
	var err error
	s.once.Do(func() {
		s.reapMu.Lock()
		if !s.reaped {
			_ = proc.KillTree(s.sid)
		} else {
			_ = proc.KillSession(s.sid)
		}
		s.reapMu.Unlock()
		err = s.f.Close()
		<-s.done
		s.r.mu.Lock()
		delete(s.r.sessions[s.id], s)
		if len(s.r.sessions[s.id]) == 0 {
			delete(s.r.sessions, s.id)
		}
		s.r.mu.Unlock()
	})
	return err
}

func (r *Runtime) killSessions(id string) {
	r.mu.Lock()
	var ss []*ptySession
	for s := range r.sessions[id] {
		ss = append(ss, s)
	}
	r.mu.Unlock()
	for _, s := range ss {
		_ = s.Close()
	}
}

// List lab önekli (nl+hash+"n"...) tüm netns'leri döner; başka süreç tarafından
// oluşturulmuş olsalar bile (artık temizliği).
func (r *Runtime) List(ctx context.Context, labID string) ([]rt.Handle, error) {
	return r.list(labID, netplumb.NewNamer(labID).Prefix()+"n")
}

var nsNameRe = regexp.MustCompile(`^nl[0-9a-f]{8}n[0-9a-f]{4}$`)

// ListAll netlab biçimli (nl+8hex+"n"+4hex) tüm netns'leri döner. Lab kimliği
// ad içinde saklanmadığından Handle.LabID boştur (NodeID hâlâ bellekten gelir).
func (r *Runtime) ListAll(ctx context.Context) ([]rt.Handle, error) {
	return r.list("", "")
}

func (r *Runtime) list(labID, pre string) ([]rt.Handle, error) {
	ents, err := os.ReadDir(nsDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []rt.Handle
	for _, e := range ents {
		if (pre != "" && strings.HasPrefix(e.Name(), pre)) || (pre == "" && nsNameRe.MatchString(e.Name())) {
			out = append(out, rt.Handle{LabID: labID, NodeID: r.nodeIDs[e.Name()], ID: e.Name()})
		}
	}
	return out, nil
}
