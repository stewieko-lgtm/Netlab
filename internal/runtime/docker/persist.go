package docker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

// Kalıcılık: Release konteyneri durdurur ama silmez; aynı adla yeniden Create
// edilince (netlab.spec etiketi eşleşiyorsa) aynı konteyner yeniden kullanılır,
// eşleşmiyorsa silinip yeniden oluşturulur ve uyarı üretilir.

var _ rt.Persister = (*Runtime)(nil)

// specHash NodeSpec'in konteyner oluşturmayı belirleyen alanlarının kararlı özetidir.
func specHash(image, hostname string, kind model.NodeKind, env []string) string {
	b, _ := json.Marshal(struct {
		V        int
		Image    string
		Hostname string
		Kind     model.NodeKind
		Env      []string // zaten sıralı
	}{1, image, hostname, kind, env})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func (r *Runtime) warn(labID, nodeID, format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	if r.Log != nil {
		r.Log("docker: %s/%s: %s", labID, nodeID, msg)
	}
	r.wmu.Lock()
	defer r.wmu.Unlock()
	if r.warnings == nil {
		r.warnings = map[string][]string{}
	}
	k := labID + "/" + nodeID
	r.warnings[k] = append(r.warnings[k], msg)
}

// TakeWarnings düğüm için biriken kalıcılık uyarılarını (ör. spec değişti, konteyner
// yeniden oluşturuldu) döner ve temizler.
func (r *Runtime) TakeWarnings(labID, nodeID string) []string {
	r.wmu.Lock()
	defer r.wmu.Unlock()
	k := labID + "/" + nodeID
	w := r.warnings[k]
	delete(r.warnings, k)
	return w
}

type inspectInfo struct {
	Id     string
	Config struct{ Labels map[string]string }
	State  struct{ Running bool }
}

// adopt create'in 409 (ad kullanımda) döndüğü durumda mevcut konteyneri inceler.
// ok=false: konteyner bulunamadı/çalışıyor; çağıran özgün 409 hatasını işler.
// Etiket eşleşirse mevcut ID döner; eşleşmezse silinip yeniden oluşturulur.
func (r *Runtime) adopt(ctx context.Context, spec rt.NodeSpec, req createReq, resp *struct{ Id string }) (id string, ok bool, err error) {
	name := containerName(spec.LabID, spec.NodeID)
	var info inspectInfo
	if _, ierr := r.c.do(ctx, "GET", "/containers/"+url.PathEscape(name)+"/json", nil, nil, &info); ierr != nil {
		return "", false, nil
	}
	if info.State.Running || info.Config.Labels[LabelLab] != spec.LabID || info.Config.Labels[LabelNode] != spec.NodeID {
		return "", false, nil // çalışan ya da bize ait olmayan: eski davranış (hata)
	}
	if info.Config.Labels[LabelSpec] == req.Labels[LabelSpec] {
		return info.Id, true, nil
	}
	r.warn(spec.LabID, spec.NodeID, "kalıcı konteynerin tanımı değişti (imaj/ortam/tür); konteyner silinip yeniden oluşturuldu, içindeki veriler kayboldu")
	if _, derr := r.c.do(ctx, "DELETE", "/containers/"+url.PathEscape(info.Id), url.Values{"force": {"true"}, "v": {"true"}}, nil, nil); derr != nil && !isStatus(derr, 404) {
		return "", true, fmt.Errorf("eski konteyner silinemedi: %w", derr)
	}
	if _, cerr := r.c.do(ctx, "POST", "/containers/create", url.Values{"name": {name}}, req, resp); cerr != nil {
		if isStatus(cerr, 404) {
			return "", true, imageNotFound(req.Image, cerr)
		}
		return "", true, fmt.Errorf("konteyner oluşturulamadı: %w", cerr)
	}
	return resp.Id, true, nil
}

// Release konteyneri durdurur, silmez (kalıcı veri korunur). Yoksa nil döner.
func (r *Runtime) Release(ctx context.Context, h rt.Handle) error {
	err := r.Stop(ctx, h)
	if errors.Is(err, rt.ErrNotFound) {
		return nil
	}
	return err
}

type listedContainer struct {
	Id      string
	State   string
	Created int64
	SizeRw  int64
	Labels  map[string]string
}

func (r *Runtime) listLab(ctx context.Context, labID string, size bool) ([]listedContainer, error) {
	f, _ := json.Marshal(map[string][]string{"label": {LabelLab + "=" + labID}})
	q := url.Values{"all": {"true"}, "filters": {string(f)}}
	if size {
		q.Set("size", "true")
	}
	var list []listedContainer
	if _, err := r.c.do(ctx, "GET", "/containers/json", q, nil, &list); err != nil {
		return nil, err
	}
	return list, nil
}

func (r *Runtime) removeContainer(ctx context.Context, id string) error {
	_, err := r.c.do(ctx, "DELETE", "/containers/"+url.PathEscape(id), url.Values{"force": {"true"}, "v": {"true"}}, nil, nil)
	if isStatus(err, 404) {
		return nil
	}
	return err
}

// ResetNode düğümün konteynerini siler; çalışıyorsa rt.ErrBusy döner.
func (r *Runtime) ResetNode(ctx context.Context, labID, nodeID string) error {
	var info inspectInfo
	_, err := r.c.do(ctx, "GET", "/containers/"+url.PathEscape(containerName(labID, nodeID))+"/json", nil, nil, &info)
	if isStatus(err, 404) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Config.Labels[LabelLab] != labID {
		return nil // bize ait değil
	}
	if info.State.Running {
		return rt.ErrBusy
	}
	return r.removeContainer(ctx, info.Id)
}

// PurgeLab lab'ın tüm konteynerlerini siler; çalışan varsa hiçbirini silmeden rt.ErrBusy döner.
func (r *Runtime) PurgeLab(ctx context.Context, labID string) error {
	list, err := r.listLab(ctx, labID, false)
	if err != nil {
		return err
	}
	for _, c := range list {
		if c.State == "running" || c.State == "restarting" || c.State == "paused" {
			return rt.ErrBusy
		}
	}
	var errs []error
	for _, c := range list {
		if err := r.removeContainer(ctx, c.Id); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Persisted lab'ın konteynerlerini boyutlarıyla (SizeRw: yazılabilir katman) listeler.
func (r *Runtime) Persisted(ctx context.Context, labID string) ([]rt.PersistInfo, error) {
	list, err := r.listLab(ctx, labID, true)
	if err != nil {
		return nil, err
	}
	out := make([]rt.PersistInfo, 0, len(list))
	for _, c := range list {
		out = append(out, rt.PersistInfo{NodeID: c.Labels[LabelNode], Runtime: "docker",
			SizeBytes: c.SizeRw, UpdatedAt: time.Unix(c.Created, 0)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].NodeID < out[j].NodeID })
	return out, nil
}
