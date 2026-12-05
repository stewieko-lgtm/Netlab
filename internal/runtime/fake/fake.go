// Package fake bellekte çalışan, eşzamanlılık güvenli sahte bir runtime'dır
// (orkestrasyon/API testleri için). Gerçek süreç veya netns oluşturmaz.
package fake

import (
	"context"
	"fmt"
	"io"
	"net"
	"sort"
	"sync"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

// State düğümün sahte durumudur.
type State string

const (
	Created State = "created"
	Running State = "running"
	Stopped State = "stopped"
)

// Call bir arayüz çağrısının kaydıdır.
type Call struct {
	Method string
	Handle rt.Handle
	Spec   rt.NodeSpec     // yalnızca Create
	Cmd    []string        // Exec/AttachPTY
	Media  *rt.ConfigMedia // yalnızca SetConfigMedia
}

// ExecFunc Exec yanıtını üretir; nil ise stdout/stderr boş, exit 0 döner.
type ExecFunc func(h rt.Handle, cmd []string) (stdout, stderr []byte, exit int, err error)

// Runtime sahte runtime'dır.
//
// DİKKAT: ExecFunc ve Fail alanları kilitsizdir; yalnızca Runtime başka
// goroutine'lerden kullanılmaya başlamadan önce doğrudan atanabilir. Kullanım
// sırasında değiştirmek için SetExecFunc / SetFail kullanın.
type Runtime struct {
	// ExecFunc Exec yanıtı.
	ExecFunc ExecFunc
	// Fail "Method" (ör. "Start") veya "Method:nodeID" (ör. "Start:pc1") için enjekte edilen hata.
	Fail map[string]error

	mu    sync.Mutex
	nodes map[string]*node // anahtar: Handle.ID
	calls []Call

	name       string
	vm         bool // vm türü kabul edilir
	readyDelay time.Duration
	readyErr   error
	resumeDly  time.Duration
	resumeErr  error
	binds      map[string][]string // Handle.ID -> bağlanan arayüzler
	vncPeers   []net.Conn
	usage      map[string]rt.Usage // Handle.ID -> SetUsage ile verilen değer
	warnings   map[string][]string // "lab/node" -> AddWarning ile verilen uyarılar
}

// Option New için seçenektir.
type Option func(*Runtime)

// WithName Name() değerini değiştirir (varsayılan "fake").
func WithName(n string) Option { return func(r *Runtime) { r.name = n } }

// WithKinds kabul edilen ek türleri belirler; model.KindVM verilirse vm
// düğümleri (VM spec doğrulanarak) kabul edilir. pc/router her zaman kabul edilir.
func WithKinds(kinds ...model.NodeKind) Option {
	return func(r *Runtime) {
		for _, k := range kinds {
			if k == model.KindVM {
				r.vm = true
			}
		}
	}
}

// WithReady WaitReady için gecikme ve hata ayarlar.
func WithReady(delay time.Duration, err error) Option {
	return func(r *Runtime) { r.readyDelay, r.readyErr = delay, err }
}

// WithResume ResumeBoot için gecikme ve hata ayarlar.
func WithResume(delay time.Duration, err error) Option {
	return func(r *Runtime) { r.resumeDly, r.resumeErr = delay, err }
}

type node struct {
	h     rt.Handle
	spec  rt.NodeSpec
	state State
}

// New boş bir sahte runtime döner.
func New(opts ...Option) *Runtime {
	r := &Runtime{nodes: map[string]*node{}, name: "fake", binds: map[string][]string{}}
	for _, o := range opts {
		o(r)
	}
	return r
}

var (
	_ rt.Runtime         = (*Runtime)(nil)
	_ rt.InterfaceBinder = (*Runtime)(nil)
	_ rt.ReadyWaiter     = (*Runtime)(nil)
	_ rt.BootGate        = (*Runtime)(nil)
	_ rt.VNCDialer       = (*Runtime)(nil)
	_ rt.UsageProber     = (*Runtime)(nil)
	_ rt.WarningSource   = (*Runtime)(nil)
)

func (r *Runtime) Name() string { return r.name }

// begin çağrıyı kaydeder ve enjekte edilmiş hatayı döner. r.mu kilitli dönülür.
func (r *Runtime) begin(c Call) error {
	r.mu.Lock()
	r.calls = append(r.calls, c)
	if e, ok := r.Fail[c.Method+":"+c.Handle.NodeID]; ok && c.Handle.NodeID != "" {
		return e
	}
	if e, ok := r.Fail[c.Method]; ok {
		return e
	}
	return nil
}

func id(labID, nodeID string) string { return "fake-" + labID + "-" + nodeID }

func (r *Runtime) Create(ctx context.Context, spec rt.NodeSpec) (rt.Handle, error) {
	h := rt.Handle{LabID: spec.LabID, NodeID: spec.NodeID, ID: id(spec.LabID, spec.NodeID)}
	err := r.begin(Call{Method: "Create", Handle: h, Spec: spec})
	defer r.mu.Unlock()
	if err != nil {
		return rt.Handle{}, err
	}
	validate := rt.ValidateSpec
	if r.vm {
		validate = rt.ValidateSpecVM
	}
	if err := validate(spec); err != nil {
		return rt.Handle{}, err
	}
	if _, ok := r.nodes[h.ID]; ok {
		return rt.Handle{}, fmt.Errorf("fake: düğüm %s zaten var", h.ID)
	}
	r.nodes[h.ID] = &node{h: h, spec: spec, state: Created}
	return h, nil
}

// SetConfigMedia day-0 medyasını doğrular ve çağrıyı kaydeder (rt.ConfigMediaSetter).
func (r *Runtime) SetConfigMedia(ctx context.Context, h rt.Handle, m *rt.ConfigMedia) error {
	var cp *rt.ConfigMedia
	if m != nil {
		c := *m
		cp = &c
	}
	err := r.begin(Call{Method: "SetConfigMedia", Handle: h, Media: cp})
	defer r.mu.Unlock()
	if err != nil {
		return err
	}
	if cp != nil {
		if err := rt.ValidateConfigMedia(cp); err != nil {
			return err
		}
	}
	if _, ok := r.nodes[h.ID]; !ok {
		return rt.ErrNotFound
	}
	return nil
}

func (r *Runtime) setState(method string, h rt.Handle, st State) error {
	err := r.begin(Call{Method: method, Handle: h})
	defer r.mu.Unlock()
	if err != nil {
		return err
	}
	n, ok := r.nodes[h.ID]
	if !ok {
		return rt.ErrNotFound
	}
	n.state = st
	return nil
}

func (r *Runtime) Start(ctx context.Context, h rt.Handle) error {
	return r.setState("Start", h, Running)
}

func (r *Runtime) Stop(ctx context.Context, h rt.Handle) error {
	return r.setState("Stop", h, Stopped)
}

func (r *Runtime) Remove(ctx context.Context, h rt.Handle) error {
	err := r.begin(Call{Method: "Remove", Handle: h})
	defer r.mu.Unlock()
	if err != nil {
		return err
	}
	delete(r.nodes, h.ID)
	return nil
}

// NetnsPath "/run/netns/<ID>" döner; düğüm çalışmıyorsa hata verir.
func (r *Runtime) NetnsPath(ctx context.Context, h rt.Handle) (string, error) {
	err := r.begin(Call{Method: "NetnsPath", Handle: h})
	defer r.mu.Unlock()
	if err != nil {
		return "", err
	}
	n, ok := r.nodes[h.ID]
	if !ok {
		return "", rt.ErrNotFound
	}
	if n.state != Running {
		return "", fmt.Errorf("fake: düğüm %s çalışmıyor (%s)", h.ID, n.state)
	}
	return "/run/netns/" + h.ID, nil
}

func (r *Runtime) Exec(ctx context.Context, h rt.Handle, cmd []string) ([]byte, []byte, int, error) {
	err := r.begin(Call{Method: "Exec", Handle: h, Cmd: append([]string(nil), cmd...)})
	_, ok := r.nodes[h.ID]
	f := r.ExecFunc
	r.mu.Unlock()
	if err != nil {
		return nil, nil, -1, err
	}
	if !ok {
		return nil, nil, -1, rt.ErrNotFound
	}
	if f == nil {
		return nil, nil, 0, nil
	}
	return f(h, cmd)
}

// AttachPTY yankı yapan bellek içi bir PTY döner: yazılan her şey okunur.
// Resize çağrıları PTY.Sizes ile görülebilir.
func (r *Runtime) AttachPTY(ctx context.Context, h rt.Handle, cmd []string) (rt.PTY, error) {
	err := r.begin(Call{Method: "AttachPTY", Handle: h, Cmd: append([]string(nil), cmd...)})
	_, ok := r.nodes[h.ID]
	r.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, rt.ErrNotFound
	}
	pr, pw := io.Pipe()
	return &PTY{pr: pr, pw: pw}, nil
}

func (r *Runtime) List(ctx context.Context, labID string) ([]rt.Handle, error) {
	err := r.begin(Call{Method: "List", Handle: rt.Handle{LabID: labID}})
	defer r.mu.Unlock()
	if err != nil {
		return nil, err
	}
	var out []rt.Handle
	for _, n := range r.nodes {
		if n.h.LabID == labID {
			out = append(out, n.h)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// ListAll tüm sahte düğümleri döner.
func (r *Runtime) ListAll(ctx context.Context) ([]rt.Handle, error) {
	err := r.begin(Call{Method: "ListAll"})
	defer r.mu.Unlock()
	if err != nil {
		return nil, err
	}
	var out []rt.Handle
	for _, n := range r.nodes {
		out = append(out, n.h)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// BindInterface çağrıyı kaydeder; düğüm yoksa ErrNotFound döner.
func (r *Runtime) BindInterface(ctx context.Context, h rt.Handle, ifName string) error {
	err := r.begin(Call{Method: "BindInterface", Handle: h, Cmd: []string{ifName}})
	defer r.mu.Unlock()
	if err != nil {
		return err
	}
	if _, ok := r.nodes[h.ID]; !ok {
		return rt.ErrNotFound
	}
	r.binds[h.ID] = append(r.binds[h.ID], ifName)
	return nil
}

// Binds h için BindInterface ile bağlanan arayüz adlarını sırayla döner.
func (r *Runtime) Binds(h rt.Handle) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.binds[h.ID]...)
}

// WaitReady WithReady ile ayarlanan gecikmeyi bekler, sonra ayarlı hatayı döner.
func (r *Runtime) WaitReady(ctx context.Context, h rt.Handle) error {
	err := r.begin(Call{Method: "WaitReady", Handle: h})
	_, ok := r.nodes[h.ID]
	d, rerr := r.readyDelay, r.readyErr
	r.mu.Unlock()
	if err != nil {
		return err
	}
	if !ok {
		return rt.ErrNotFound
	}
	if d > 0 {
		select {
		case <-time.After(d):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return rerr
}

// ResumeBoot WithResume ile ayarlanan gecikmeyi bekler, sonra ayarlı hatayı döner.
func (r *Runtime) ResumeBoot(ctx context.Context, h rt.Handle) error {
	err := r.begin(Call{Method: "ResumeBoot", Handle: h})
	_, ok := r.nodes[h.ID]
	d, rerr := r.resumeDly, r.resumeErr
	r.mu.Unlock()
	if err != nil {
		return err
	}
	if !ok {
		return rt.ErrNotFound
	}
	if d > 0 {
		select {
		case <-time.After(d):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return rerr
}

// DialVNC net.Pipe'ın bir ucunu döner; diğer ucu Calls'tan değil VNCPeer ile alınır.
func (r *Runtime) DialVNC(ctx context.Context, h rt.Handle) (net.Conn, error) {
	err := r.begin(Call{Method: "DialVNC", Handle: h})
	_, ok := r.nodes[h.ID]
	r.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, rt.ErrNotFound
	}
	a, b := net.Pipe()
	r.mu.Lock()
	r.vncPeers = append(r.vncPeers, b)
	r.mu.Unlock()
	return a, nil
}

// VNCPeer son DialVNC çağrısının karşı ucunu döner (yoksa nil).
func (r *Runtime) VNCPeer() net.Conn {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.vncPeers) == 0 {
		return nil
	}
	return r.vncPeers[len(r.vncPeers)-1]
}

// SetExecFunc ExecFunc'ı eşzamanlılık güvenli biçimde değiştirir.
func (r *Runtime) SetExecFunc(f ExecFunc) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ExecFunc = f
}

// SetFail key ("Method" veya "Method:nodeID") için hata enjekte eder; err nil ise kaldırır.
func (r *Runtime) SetFail(key string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err == nil {
		delete(r.Fail, key)
		return
	}
	if r.Fail == nil {
		r.Fail = map[string]error{}
	}
	r.Fail[key] = err
}

// Calls çağrı kaydının kopyasını döner (sırayla).
func (r *Runtime) Calls() []Call {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Call(nil), r.calls...)
}

// CallsTo yalnızca verilen yöntemin çağrılarını döner.
func (r *Runtime) CallsTo(method string) []Call {
	var out []Call
	for _, c := range r.Calls() {
		if c.Method == method {
			out = append(out, c)
		}
	}
	return out
}

// State düğümün durumunu döner; düğüm yoksa ok=false.
func (r *Runtime) State(h rt.Handle) (State, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n, ok := r.nodes[h.ID]
	if !ok {
		return "", false
	}
	return n.state, true
}

// PTY bellek içi yankı PTY'sidir.
type PTY struct {
	pr *io.PipeReader
	pw *io.PipeWriter

	mu    sync.Mutex
	sizes [][2]uint16
}

func (p *PTY) Read(b []byte) (int, error)  { return p.pr.Read(b) }
func (p *PTY) Write(b []byte) (int, error) { return p.pw.Write(b) }
func (p *PTY) Close() error {
	p.pw.Close()
	return p.pr.Close()
}

func (p *PTY) Resize(cols, rows uint16) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sizes = append(p.sizes, [2]uint16{cols, rows})
	return nil
}

// Sizes Resize çağrılarını ({cols, rows}) sırayla döner.
func (p *PTY) Sizes() [][2]uint16 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([][2]uint16(nil), p.sizes...)
}

// SetUsage h için Usage'in döneceği değeri ayarlar.
func (r *Runtime) SetUsage(h rt.Handle, u rt.Usage) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.usage == nil {
		r.usage = map[string]rt.Usage{}
	}
	r.usage[h.ID] = u
}

// Usage SetUsage ile verilen değeri (yoksa sıfır değeri) döner; düğüm yoksa ErrNotFound.
func (r *Runtime) Usage(ctx context.Context, h rt.Handle) (rt.Usage, error) {
	err := r.begin(Call{Method: "Usage", Handle: h})
	defer r.mu.Unlock()
	if err != nil {
		return rt.Usage{}, err
	}
	if _, ok := r.nodes[h.ID]; !ok {
		return rt.Usage{}, rt.ErrNotFound
	}
	return r.usage[h.ID], nil
}

// AddWarning (lab, düğüm) için bir sonraki TakeWarnings'te dönecek uyarı ekler.
func (r *Runtime) AddWarning(labID, nodeID, msg string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.warnings == nil {
		r.warnings = map[string][]string{}
	}
	k := labID + "/" + nodeID
	r.warnings[k] = append(r.warnings[k], msg)
}

// TakeWarnings AddWarning ile eklenen uyarıları döner ve temizler.
func (r *Runtime) TakeWarnings(labID, nodeID string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	k := labID + "/" + nodeID
	w := r.warnings[k]
	delete(r.warnings, k)
	return w
}
