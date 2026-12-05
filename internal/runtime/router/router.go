// Package router tür bazında birden çok runtime'a yönlendiren birleşik bir
// runtime sağlar (ör. pc/router -> docker, vm -> qemu).
package router

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sort"
	"strings"

	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

// Router rt.Runtime'ı uygular ve çağrıları ilgili runtime'a iletir.
type Router struct {
	byKind map[model.NodeKind]rt.Runtime
	byName map[string]rt.Runtime
	names  []string // sıralı tekil adlar
}

var (
	_ rt.Runtime         = (*Router)(nil)
	_ rt.InterfaceBinder = (*Router)(nil)
	_ rt.ReadyWaiter     = (*Router)(nil)
	_ rt.BootGate        = (*Router)(nil)
	_ rt.VNCDialer       = (*Router)(nil)
	_ rt.Persister       = (*Router)(nil)
	_ rt.Snapshotter     = (*Router)(nil)
	_ rt.UsageProber     = (*Router)(nil)
	_ rt.DiskPorter      = (*Router)(nil)
	_ rt.WarningSource   = (*Router)(nil)

	_ rt.DiskExportPlanner = (*Router)(nil)
	_ rt.ConfigMediaSetter = (*Router)(nil)
)

// New byKind eşlemesinden bir Router kurar. En az bir runtime gerekir; aynı
// Name() iki farklı nesne için kullanılamaz.
func New(byKind map[model.NodeKind]rt.Runtime) (*Router, error) {
	if len(byKind) == 0 {
		return nil, errors.New("router: en az bir runtime gerekli")
	}
	r := &Router{byKind: map[model.NodeKind]rt.Runtime{}, byName: map[string]rt.Runtime{}}
	for k, x := range byKind {
		if x == nil {
			return nil, fmt.Errorf("router: %q türü için runtime nil", k)
		}
		if prev, ok := r.byName[x.Name()]; ok && prev != x {
			return nil, fmt.Errorf("router: %q adı iki farklı runtime nesnesiyle kullanılamaz", x.Name())
		}
		r.byName[x.Name()] = x
		r.byKind[k] = x
	}
	for n := range r.byName {
		r.names = append(r.names, n)
	}
	sort.Strings(r.names)
	return r, nil
}

// Name tekil runtime adlarını sıralı olarak '+' ile birleştirir.
func (r *Router) Name() string { return strings.Join(r.names, "+") }

func (r *Router) Create(ctx context.Context, spec rt.NodeSpec) (rt.Handle, error) {
	x, ok := r.byKind[spec.Kind]
	if !ok {
		return rt.Handle{}, fmt.Errorf("%w: %s", rt.ErrUnsupportedKind, spec.Kind)
	}
	h, err := x.Create(ctx, spec)
	if err != nil {
		return h, err
	}
	h.Runtime = x.Name()
	return h, nil
}

// pick h.Runtime ile runtime seçer. Boşsa (eski kayıt) tek bir pc/router
// runtime'ı varsa ona yönlendirir, yoksa hata döner.
func (r *Router) pick(h rt.Handle) (rt.Runtime, error) {
	if h.Runtime != "" {
		if x, ok := r.byName[h.Runtime]; ok {
			return x, nil
		}
		return nil, fmt.Errorf("router: bilinmeyen runtime %q", h.Runtime)
	}
	var found rt.Runtime
	for _, k := range []model.NodeKind{model.KindPC, model.KindRouter} {
		if x, ok := r.byKind[k]; ok {
			if found != nil && found != x {
				return nil, errors.New("router: handle runtime adı boş ve pc/router için tek bir runtime yok")
			}
			found = x
		}
	}
	if found == nil {
		return nil, errors.New("router: handle runtime adı boş ve yönlendirilecek pc/router runtime'ı yok")
	}
	return found, nil
}

func (r *Router) Start(ctx context.Context, h rt.Handle) error {
	x, err := r.pick(h)
	if err != nil {
		return err
	}
	return x.Start(ctx, h)
}

func (r *Router) Stop(ctx context.Context, h rt.Handle) error {
	x, err := r.pick(h)
	if err != nil {
		return err
	}
	return x.Stop(ctx, h)
}

func (r *Router) Remove(ctx context.Context, h rt.Handle) error {
	x, err := r.pick(h)
	if err != nil {
		return err
	}
	return x.Remove(ctx, h)
}

func (r *Router) NetnsPath(ctx context.Context, h rt.Handle) (string, error) {
	x, err := r.pick(h)
	if err != nil {
		return "", err
	}
	return x.NetnsPath(ctx, h)
}

func (r *Router) Exec(ctx context.Context, h rt.Handle, cmd []string) ([]byte, []byte, int, error) {
	x, err := r.pick(h)
	if err != nil {
		return nil, nil, -1, err
	}
	return x.Exec(ctx, h, cmd)
}

func (r *Router) AttachPTY(ctx context.Context, h rt.Handle, cmd []string) (rt.PTY, error) {
	x, err := r.pick(h)
	if err != nil {
		return nil, err
	}
	return x.AttachPTY(ctx, h, cmd)
}

func (r *Router) List(ctx context.Context, labID string) ([]rt.Handle, error) {
	return r.collect(func(x rt.Runtime) ([]rt.Handle, error) { return x.List(ctx, labID) })
}

func (r *Router) ListAll(ctx context.Context) ([]rt.Handle, error) {
	return r.collect(func(x rt.Runtime) ([]rt.Handle, error) { return x.ListAll(ctx) })
}

func (r *Router) collect(f func(rt.Runtime) ([]rt.Handle, error)) ([]rt.Handle, error) {
	var out []rt.Handle
	for _, n := range r.names {
		x := r.byName[n]
		hs, err := f(x)
		if err != nil {
			return nil, fmt.Errorf("router: %s: %w", n, err)
		}
		for _, h := range hs {
			if h.Runtime == "" {
				h.Runtime = n
			}
			out = append(out, h)
		}
	}
	return out, nil
}

// BindInterface altta yatan runtime destekliyorsa iletir, yoksa no-op'tur.
func (r *Router) BindInterface(ctx context.Context, h rt.Handle, ifName string) error {
	x, err := r.pick(h)
	if err != nil {
		return err
	}
	if b, ok := x.(rt.InterfaceBinder); ok {
		return b.BindInterface(ctx, h, ifName)
	}
	return nil
}

// SetConfigMedia altta yatan runtime destekliyorsa iletir, yoksa rt.ErrUnsupported döner.
func (r *Router) SetConfigMedia(ctx context.Context, h rt.Handle, m *rt.ConfigMedia) error {
	x, err := r.pick(h)
	if err != nil {
		return err
	}
	if c, ok := x.(rt.ConfigMediaSetter); ok {
		return c.SetConfigMedia(ctx, h, m)
	}
	return rt.ErrUnsupported
}

// WaitReady altta yatan runtime destekliyorsa iletir, yoksa no-op'tur.
func (r *Router) WaitReady(ctx context.Context, h rt.Handle) error {
	x, err := r.pick(h)
	if err != nil {
		return err
	}
	if w, ok := x.(rt.ReadyWaiter); ok {
		return w.WaitReady(ctx, h)
	}
	return nil
}

// ResumeBoot altta yatan runtime destekliyorsa iletir, yoksa ErrUnsupported döner.
func (r *Router) ResumeBoot(ctx context.Context, h rt.Handle) error {
	x, err := r.pick(h)
	if err != nil {
		return err
	}
	if g, ok := x.(rt.BootGate); ok {
		return g.ResumeBoot(ctx, h)
	}
	return rt.ErrUnsupported
}

// DialVNC altta yatan runtime destekliyorsa iletir, yoksa ErrUnsupported döner.
func (r *Router) DialVNC(ctx context.Context, h rt.Handle) (net.Conn, error) {
	x, err := r.pick(h)
	if err != nil {
		return nil, err
	}
	if d, ok := x.(rt.VNCDialer); ok {
		return d.DialVNC(ctx, h)
	}
	return nil, rt.ErrUnsupported
}

// Release altta yatan runtime Persister ise ona iletir; değilse Remove'a düşer.
func (r *Router) Release(ctx context.Context, h rt.Handle) error {
	x, err := r.pick(h)
	if err != nil {
		return err
	}
	if p, ok := x.(rt.Persister); ok {
		return p.Release(ctx, h)
	}
	return x.Remove(ctx, h)
}

// persisters Persister uygulayan tüm runtime'ları ada göre sıralı döner.
func (r *Router) persisters() []namedPersister {
	var out []namedPersister
	for _, n := range r.names {
		if p, ok := r.byName[n].(rt.Persister); ok {
			out = append(out, namedPersister{n, p})
		}
	}
	return out
}

type namedPersister struct {
	name string
	p    rt.Persister
}

// ResetNode tüm Persister'lara dağıtılır. Hiçbiri uygulamıyorsa no-op'tur.
func (r *Router) ResetNode(ctx context.Context, labID, nodeID string) error {
	var errs []error
	for _, np := range r.persisters() {
		if err := np.p.ResetNode(ctx, labID, nodeID); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", np.name, err))
		}
	}
	return errors.Join(errs...)
}

// PurgeLab tüm Persister'lara dağıtılır. Hiçbiri uygulamıyorsa no-op'tur.
func (r *Router) PurgeLab(ctx context.Context, labID string) error {
	var errs []error
	for _, np := range r.persisters() {
		if err := np.p.PurgeLab(ctx, labID); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", np.name, err))
		}
	}
	return errors.Join(errs...)
}

// Persisted tüm Persister'ların sonuçlarını birleştirir (Runtime boşsa runtime adı doldurulur).
func (r *Router) Persisted(ctx context.Context, labID string) ([]rt.PersistInfo, error) {
	out := []rt.PersistInfo{}
	for _, np := range r.persisters() {
		infos, err := np.p.Persisted(ctx, labID)
		if err != nil {
			return nil, fmt.Errorf("router: %s: %w", np.name, err)
		}
		for _, i := range infos {
			if i.Runtime == "" {
				i.Runtime = np.name
			}
			out = append(out, i)
		}
	}
	return out, nil
}

// Usage altta yatan runtime UsageProber ise iletir, yoksa ErrUnsupported döner.
func (r *Router) Usage(ctx context.Context, h rt.Handle) (rt.Usage, error) {
	x, err := r.pick(h)
	if err != nil {
		return rt.Usage{}, err
	}
	if u, ok := x.(rt.UsageProber); ok {
		return u.Usage(ctx, h)
	}
	return rt.Usage{}, rt.ErrUnsupported
}

func (r *Router) vmSnapshotter() (rt.Snapshotter, error) {
	if s, ok := r.byKind[model.KindVM].(rt.Snapshotter); ok {
		return s, nil
	}
	return nil, rt.ErrUnsupported
}

func (r *Router) Snapshots(ctx context.Context, lab, node string) ([]rt.Snapshot, error) {
	s, err := r.vmSnapshotter()
	if err != nil {
		return nil, err
	}
	return s.Snapshots(ctx, lab, node)
}

func (r *Router) TakeSnapshot(ctx context.Context, lab, node, name string) error {
	s, err := r.vmSnapshotter()
	if err != nil {
		return err
	}
	return s.TakeSnapshot(ctx, lab, node, name)
}

func (r *Router) RevertSnapshot(ctx context.Context, lab, node, name string) error {
	s, err := r.vmSnapshotter()
	if err != nil {
		return err
	}
	return s.RevertSnapshot(ctx, lab, node, name)
}

func (r *Router) DeleteSnapshot(ctx context.Context, lab, node, name string) error {
	s, err := r.vmSnapshotter()
	if err != nil {
		return err
	}
	return s.DeleteSnapshot(ctx, lab, node, name)
}

func (r *Router) vmDiskPorter() (rt.DiskPorter, error) {
	if d, ok := r.byKind[model.KindVM].(rt.DiskPorter); ok {
		return d, nil
	}
	return nil, rt.ErrUnsupported
}

func (r *Router) ExportDisk(ctx context.Context, lab, node string) (string, string, func(), error) {
	d, err := r.vmDiskPorter()
	if err != nil {
		return "", "", nil, err
	}
	return d.ExportDisk(ctx, lab, node)
}

// PlanExport VM runtime'ı planlamayı desteklemiyorsa rt.ErrPlanUnsupported döner.
func (r *Router) PlanExport(ctx context.Context, lab, node string) (rt.DiskExportPlan, error) {
	if d, ok := r.byKind[model.KindVM].(rt.DiskExportPlanner); ok {
		return d.PlanExport(ctx, lab, node)
	}
	return rt.DiskExportPlan{}, rt.ErrPlanUnsupported
}

func (r *Router) ExportFreeBytes() int64 {
	if d, ok := r.byKind[model.KindVM].(rt.DiskExportPlanner); ok {
		return d.ExportFreeBytes()
	}
	return -1
}

func (r *Router) ImportDisk(ctx context.Context, lab, node, src, backingPath string) error {
	d, err := r.vmDiskPorter()
	if err != nil {
		return err
	}
	return d.ImportDisk(ctx, lab, node, src, backingPath)
}

// TakeWarnings uyarı kaynağı olan tüm alt runtime'lardan (ada göre sıralı) uyarıları toplar.
func (r *Router) TakeWarnings(labID, nodeID string) []string {
	var out []string
	for _, n := range r.names {
		if w, ok := r.byName[n].(rt.WarningSource); ok {
			out = append(out, w.TakeWarnings(labID, nodeID)...)
		}
	}
	return out
}
