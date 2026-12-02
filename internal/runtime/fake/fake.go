// Package fake bellekte çalışan, eşzamanlılık güvenli sahte bir runtime'dır
// (orkestrasyon/API testleri için). Gerçek süreç veya netns oluşturmaz.
package fake

import (
	"context"
	"fmt"
	"io"
	"sort"
	"sync"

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
	Spec   rt.NodeSpec // yalnızca Create
	Cmd    []string    // Exec/AttachPTY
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
}

type node struct {
	h     rt.Handle
	spec  rt.NodeSpec
	state State
}

// New boş bir sahte runtime döner.
func New() *Runtime { return &Runtime{nodes: map[string]*node{}} }

var _ rt.Runtime = (*Runtime)(nil)

func (r *Runtime) Name() string { return "fake" }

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
	if err := rt.ValidateSpec(spec); err != nil {
		return rt.Handle{}, err
	}
	if _, ok := r.nodes[h.ID]; ok {
		return rt.Handle{}, fmt.Errorf("fake: düğüm %s zaten var", h.ID)
	}
	r.nodes[h.ID] = &node{h: h, spec: spec, state: Created}
	return h, nil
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
