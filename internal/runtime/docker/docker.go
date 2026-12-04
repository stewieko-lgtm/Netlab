// Package docker Docker Engine API (Unix soketi) üzerinden çalışan runtime'dır.
//
// Exec/PTY süreçleri iptal veya Close'da host'tan (exec inspect Pid) SIGKILL
// ile öldürülür; bu yüzden netlab daemon ile aynı host pid ad alanında ve
// root olarak çalışmalıdır.
//
// Konteynerler ağsız (NetworkMode none), privileged, init'li ve restart'sızdır;
// arayüzleri netplumb ekler. Ad "netlab-<lab>-<node>", etiketler netlab.lab ve
// netlab.node'dur. İmaj çekilmez; yerelde bulunmalıdır.
package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
	"github.com/stewieko-lgtm/netlab/internal/runtime/internal/proc"
)

const (
	DefaultSocket = "/var/run/docker.sock"
	LabelLab      = "netlab.lab"
	LabelNode     = "netlab.node"
	// LabelSpec NodeSpec'in kararlı sha256 özetidir (kalıcı konteynerin yeniden kullanımı için).
	LabelSpec = "netlab.spec"
)

// DefaultImages tür -> varsayılan imaj.
var DefaultImages = map[model.NodeKind]string{
	model.KindPC:     "netlab/alpine-pc:latest",
	model.KindRouter: "netlab/frr-router:latest",
}

// Runtime Docker runtime'ıdır.
type Runtime struct {
	c *client
	// stopTimeout Stop'ta SIGKILL öncesi bekleme (saniye).
	stopTimeout int
	// kill host pid'li süreç ağacını öldürür (testte değiştirilir).
	kill func(pid int) error
	// Log (nil olabilir) kalıcılık uyarılarını günlüğe yazar; ayrıca TakeWarnings ile alınabilir.
	Log func(format string, a ...any)

	wmu      sync.Mutex
	warnings map[string][]string // "lab/node" -> uyarılar
}

// New soket yolu ile bir Runtime döner (boşsa DefaultSocket). Bağlanmaz.
func New(socket string) *Runtime {
	if socket == "" {
		socket = DefaultSocket
	}
	return &Runtime{c: newClient(socket), stopTimeout: 2, kill: proc.KillTree}
}

var _ rt.Runtime = (*Runtime)(nil)

func (r *Runtime) Name() string { return "docker" }

// Ping daemon erişilebilir mi diye bakar.
func (r *Runtime) Ping(ctx context.Context) error {
	_, err := r.c.ping(ctx)
	return err
}

// HasImage imajın yerelde olup olmadığını söyler (404 -> false, nil).
func (r *Runtime) HasImage(ctx context.Context, img string) (bool, error) {
	_, err := r.c.do(ctx, "GET", "/images/"+img+"/json", nil, nil, nil)
	if isStatus(err, 404) {
		return false, nil
	}
	return err == nil, err
}

func isStatus(err error, codes ...int) bool {
	var ae *apiError
	if errors.As(err, &ae) {
		for _, c := range codes {
			if ae.Status == c {
				return true
			}
		}
	}
	return false
}

func containerName(labID, nodeID string) string { return "netlab-" + labID + "-" + nodeID }

type createReq struct {
	Image      string            `json:"Image"`
	Hostname   string            `json:"Hostname"`
	Env        []string          `json:"Env,omitempty"`
	Labels     map[string]string `json:"Labels"`
	Tty        bool              `json:"Tty"`
	OpenStdin  bool              `json:"OpenStdin"`
	HostConfig hostConfig        `json:"HostConfig"`
}

type hostConfig struct {
	NetworkMode   string        `json:"NetworkMode"`
	Privileged    bool          `json:"Privileged"`
	Init          bool          `json:"Init"`
	RestartPolicy restartPolicy `json:"RestartPolicy"`
}

type restartPolicy struct {
	Name string `json:"Name"`
}

// Create konteyneri oluşturur ama başlatmaz.
func (r *Runtime) Create(ctx context.Context, spec rt.NodeSpec) (rt.Handle, error) {
	if err := rt.ValidateSpec(spec); err != nil {
		return rt.Handle{}, err
	}
	img := spec.Image
	if img == "" {
		img = DefaultImages[spec.Kind]
	}
	host := spec.Hostname
	if host == "" {
		host = spec.NodeID
	}
	keys := make([]string, 0, len(spec.Env))
	for k := range spec.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var env []string
	for _, k := range keys {
		env = append(env, k+"="+spec.Env[k])
	}
	req := createReq{
		Image: img, Hostname: host, Env: env,
		Labels: map[string]string{LabelLab: spec.LabID, LabelNode: spec.NodeID, LabelSpec: specHash(img, host, spec.Kind, env)},
		// Ana süreç (imajın CMD'si) çalışmaya devam etmeli; stdin açık tutulur.
		Tty: true, OpenStdin: true,
		HostConfig: hostConfig{NetworkMode: "none", Privileged: true, Init: true, RestartPolicy: restartPolicy{Name: "no"}},
	}
	var resp struct{ Id string }
	_, err := r.c.do(ctx, "POST", "/containers/create", url.Values{"name": {containerName(spec.LabID, spec.NodeID)}}, req, &resp)
	if isStatus(err, 409) { // ad kullanımda: Release ile bırakılmış kalıcı konteyner olabilir
		if id, ok, rerr := r.adopt(ctx, spec, req, &resp); ok {
			if rerr != nil {
				return rt.Handle{}, rerr
			}
			return rt.Handle{LabID: spec.LabID, NodeID: spec.NodeID, ID: id}, nil
		}
	}
	if isStatus(err, 404) { // create'te 404: imaj yerelde yok
		return rt.Handle{}, imageNotFound(img, err)
	}
	if err != nil {
		return rt.Handle{}, fmt.Errorf("konteyner oluşturulamadı: %w", err)
	}
	return rt.Handle{LabID: spec.LabID, NodeID: spec.NodeID, ID: resp.Id}, nil
}

// imageNotFound eksik imaj için açık, Türkçe bir hata üretir.
func imageNotFound(img string, cause error) error {
	hint := "`docker pull " + img + "` ile çekin ya da imajı derleyin"
	for _, d := range DefaultImages {
		if d == img {
			hint = "`images/build.sh` çalıştırın"
			break
		}
	}
	return fmt.Errorf("%s imajı bulunamadı — %s: %w (%v)", img, hint, rt.ErrImageNotFound, cause)
}

func notFound(err error) error {
	if isStatus(err, 404) {
		return fmt.Errorf("%w: %v", rt.ErrNotFound, err)
	}
	return err
}

func (r *Runtime) Start(ctx context.Context, h rt.Handle) error {
	_, err := r.c.do(ctx, "POST", "/containers/"+url.PathEscape(h.ID)+"/start", nil, nil, nil)
	if isStatus(err, 304) { // zaten çalışıyor
		return nil
	}
	return notFound(err)
}

func (r *Runtime) Stop(ctx context.Context, h rt.Handle) error {
	_, err := r.c.do(ctx, "POST", "/containers/"+url.PathEscape(h.ID)+"/stop",
		url.Values{"t": {strconv.Itoa(r.stopTimeout)}}, nil, nil)
	if isStatus(err, 304) { // zaten durmuş
		return nil
	}
	return notFound(err)
}

// Remove konteyneri zorla siler; yoksa nil döner.
func (r *Runtime) Remove(ctx context.Context, h rt.Handle) error {
	_, err := r.c.do(ctx, "DELETE", "/containers/"+url.PathEscape(h.ID), url.Values{"force": {"true"}, "v": {"true"}}, nil, nil)
	if isStatus(err, 404) {
		return nil
	}
	return err
}

// NetnsPath konteynerin ana sürecinin /proc/<pid>/ns/net yolunu döner.
// DİKKAT: pid konteyner yeniden başlatılınca değişir; çağıran yolu hemen
// açmalı (netns.GetFromPath ile fd almalı) ve restart sonrası yeniden çözmelidir.
func (r *Runtime) NetnsPath(ctx context.Context, h rt.Handle) (string, error) {
	var info struct {
		State struct {
			Running bool
			Pid     int
		}
	}
	if _, err := r.c.do(ctx, "GET", "/containers/"+url.PathEscape(h.ID)+"/json", nil, nil, &info); err != nil {
		return "", notFound(err)
	}
	if !info.State.Running || info.State.Pid <= 0 {
		return "", fmt.Errorf("konteyner %s çalışmıyor", h.ID)
	}
	return "/proc/" + strconv.Itoa(info.State.Pid) + "/ns/net", nil
}

type execCreateReq struct {
	AttachStdin  bool     `json:"AttachStdin"`
	AttachStdout bool     `json:"AttachStdout"`
	AttachStderr bool     `json:"AttachStderr"`
	Tty          bool     `json:"Tty"`
	Cmd          []string `json:"Cmd"`
}

func (r *Runtime) execCreate(ctx context.Context, h rt.Handle, req execCreateReq) (string, error) {
	var resp struct{ Id string }
	if _, err := r.c.do(ctx, "POST", "/containers/"+url.PathEscape(h.ID)+"/exec", nil, req, &resp); err != nil {
		return "", notFound(err)
	}
	return resp.Id, nil
}

// Exec komutu tty'siz çalıştırır; stdout/stderr ayrıştırılır, çıkış kodu inspect'ten okunur.
func (r *Runtime) Exec(ctx context.Context, h rt.Handle, cmd []string) ([]byte, []byte, int, error) {
	if len(cmd) == 0 {
		return nil, nil, -1, errors.New("docker: boş komut")
	}
	id, err := r.execCreate(ctx, h, execCreateReq{AttachStdout: true, AttachStderr: true, Cmd: cmd})
	if err != nil {
		return nil, nil, -1, err
	}
	conn, err := r.c.hijack(ctx, "/exec/"+id+"/start", map[string]bool{"Detach": false, "Tty": false})
	if err != nil {
		_ = r.killExec(id)
		return nil, nil, -1, err
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	stdout, stderr, derr := demux(conn)
	stop()
	conn.Close()
	if ctx.Err() != nil {
		// Docker bağlantı kapanınca exec sürecini öldürmez; biz öldürürüz.
		_ = r.killExec(id)
		return stdout, stderr, -1, ctx.Err()
	}
	if derr != nil {
		_ = r.killExec(id)
		return stdout, stderr, -1, derr
	}
	// Akış kapandıktan hemen sonra inspect bazen hâlâ Running döner; kısa yokla.
	var ins execInspect
	for i := 0; i < execPollTries; i++ {
		if ins, err = r.inspectExec(ctx, id); err != nil {
			return stdout, stderr, -1, err
		}
		if !ins.Running {
			return stdout, stderr, ins.ExitCode, nil
		}
		select {
		case <-ctx.Done():
			_ = r.killExec(id)
			return stdout, stderr, -1, ctx.Err()
		case <-time.After(execPollInterval):
		}
	}
	return stdout, stderr, -1, fmt.Errorf("docker: exec %s akış bittiği hâlde çalışıyor", id)
}

const (
	execPollTries    = 10
	execPollInterval = 50 * time.Millisecond
)

type execInspect struct {
	ExitCode int
	Running  bool
	Pid      int // host pid ad alanındaki pid
}

func (r *Runtime) inspectExec(ctx context.Context, id string) (execInspect, error) {
	var ins execInspect
	_, err := r.c.do(ctx, "GET", "/exec/"+id+"/json", nil, nil, &ins)
	return ins, err
}

// killExec exec sürecini ve ağacını (torunlar, aynı grup/oturum) host'tan
// SIGKILL ile öldürür. Docker API'de exec'i öldüren bir uç yoktur; bağlantıyı
// kapatmak süreci sonlandırmaz. Çağıranın bağlamı iptal edilmiş olabileceği
// için kısa, bağımsız bir bağlam kullanılır.
func (r *Runtime) killExec(id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ins, err := r.inspectExec(ctx, id)
	if err != nil {
		return err
	}
	if !ins.Running || ins.Pid <= 1 {
		return nil
	}
	return r.kill(ins.Pid)
}

type ptyConn struct {
	*hijackConn
	r    *Runtime
	exec string
	once sync.Once
	err  error
}

// Close exec sürecini (ve arka plan işlerini) öldürür, sonra bağlantıyı kapatır.
// Bağlantıyı kapatmak tek başına kabuğu sonlandırmaz (Docker tty'yi kapatmaz).
func (p *ptyConn) Close() error {
	p.once.Do(func() {
		kerr := p.r.killExec(p.exec)
		p.err = errors.Join(kerr, p.hijackConn.Close())
	})
	return p.err
}

func (p *ptyConn) Resize(cols, rows uint16) error {
	_, err := p.r.c.do(context.Background(), "POST", "/exec/"+p.exec+"/resize",
		url.Values{"h": {strconv.Itoa(int(rows))}, "w": {strconv.Itoa(int(cols))}}, nil, nil)
	return err
}

// AttachPTY tty'li bir exec başlatır (cmd boşsa /bin/sh). Close süreç ağacını
// öldürür ve bağlantıyı kapatır.
func (r *Runtime) AttachPTY(ctx context.Context, h rt.Handle, cmd []string) (rt.PTY, error) {
	if len(cmd) == 0 {
		cmd = []string{"/bin/sh"}
	}
	id, err := r.execCreate(ctx, h, execCreateReq{AttachStdin: true, AttachStdout: true, AttachStderr: true, Tty: true, Cmd: cmd})
	if err != nil {
		return nil, err
	}
	conn, err := r.c.hijack(ctx, "/exec/"+id+"/start", map[string]bool{"Detach": false, "Tty": true})
	if err != nil {
		_ = r.killExec(id)
		return nil, err
	}
	return &ptyConn{hijackConn: conn, r: r, exec: id}, nil
}

// List etiketi netlab.lab=<labID> olan (durmuş dahil) konteynerleri döner.
func (r *Runtime) List(ctx context.Context, labID string) ([]rt.Handle, error) {
	return r.list(ctx, LabelLab+"="+labID)
}

// ListAll netlab etiketli (LabelLab anahtarı olan) tüm konteynerleri döner.
func (r *Runtime) ListAll(ctx context.Context) ([]rt.Handle, error) {
	return r.list(ctx, LabelLab)
}

func (r *Runtime) list(ctx context.Context, label string) ([]rt.Handle, error) {
	f, _ := json.Marshal(map[string][]string{"label": {label}})
	var list []struct {
		Id     string
		Labels map[string]string
	}
	if _, err := r.c.do(ctx, "GET", "/containers/json", url.Values{"all": {"true"}, "filters": {string(f)}}, nil, &list); err != nil {
		return nil, err
	}
	out := make([]rt.Handle, 0, len(list))
	for _, c := range list {
		out = append(out, rt.Handle{LabID: c.Labels[LabelLab], NodeID: c.Labels[LabelNode], ID: c.Id})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].NodeID < out[j].NodeID })
	return out, nil
}
