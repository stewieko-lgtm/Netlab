package labzip

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
	"github.com/stewieko-lgtm/netlab/internal/version"
)

// ExportOpts dışa aktarma ayarlarıdır.
type ExportOpts struct {
	Topo  *model.Topology
	Disks bool
	// Porter disk dışa aktarır (nil ise disk eklenmez).
	Porter rt.DiskPorter
	// Image düğümün imaj bilgisini döner (nil olabilir). backingBase ExportDisk'in
	// döndürdüğü backing'in dosya adıdır (boş olabilir).
	Image func(n model.Node, backingBase string) ImageMeta
	// SnapshotCounts düğüm başına iç snapshot sayısıdır (yalnızca uyarı için).
	SnapshotCounts map[string]int
	Now            time.Time
}

type diskFile struct {
	node, path, vars string
	size             int64
	lazy             bool // true: Write sırasında porter.ExportDisk ile dışa aktarılır
}

// ErrNoSpace dışa aktarma geçici alanında yeterli boş yer olmadığında döner.
var ErrNoSpace = errors.New("geçici alanda yeterli boş yer yok")

// Bundle hazırlanmış dışa aktarmadır. Önce Prepare ile hata durumları HTTP
// başlığı yazılmadan yakalanır; sonra Write akışla yazar. Planlamayı destekleyen
// runtime'larda diskler Write sırasında tek tek dışa aktarılır ve her biri zip'e
// yazılır yazılmaz silinir (geçici alan tepesi en büyük tek düğümdür). Kapatılmalıdır.
type Bundle struct {
	ctx      context.Context
	porter   rt.DiskPorter
	lab      string
	manifest Manifest
	topo     []byte
	disks    []diskFile
	cleanups []func()
}

// Manifest hazırlanan manifest'in kopyasını döner.
func (b *Bundle) Manifest() Manifest { return b.manifest }

// Close geçici dosyaları siler.
func (b *Bundle) Close() {
	for _, c := range b.cleanups {
		c()
	}
	b.cleanups = nil
}

func noDisk(err error) bool {
	return errors.Is(err, rt.ErrNotFound) || errors.Is(err, rt.ErrUnsupported) || errors.Is(err, os.ErrNotExist)
}

// Prepare manifest'i kurar ve (Disks ise) VM disklerini doğrular. Porter
// rt.DiskExportPlanner uyguluyorsa diskler burada dışa aktarılmaz: yalnızca
// varlık/boyut denetlenir ve en büyük tek düğümün geçici alan ihtiyacı boş
// alanla karşılaştırılır (yetmezse ErrNoSpace). Aksi hâlde (eski porter'lar)
// diskler burada dışa aktarılır.
func Prepare(ctx context.Context, o ExportOpts) (*Bundle, error) {
	if o.Topo == nil {
		return nil, errors.New("labzip: topoloji yok")
	}
	if o.Now.IsZero() {
		o.Now = time.Now()
	}
	tj, err := json.MarshalIndent(o.Topo, "", " ")
	if err != nil {
		return nil, err
	}
	b := &Bundle{ctx: ctx, porter: o.Porter, lab: o.Topo.ID, topo: tj, manifest: Manifest{
		Format: FormatName, Version: FormatVersion, ExportedAt: o.Now.UTC(),
		NetlabVersion: version.Version, Lab: ManifestLab{ID: o.Topo.ID, Name: o.Topo.Name},
		Nodes: []NodeEntry{},
	}}
	fail := func(err error) (*Bundle, error) { b.Close(); return nil, err }
	planner, _ := o.Porter.(rt.DiskExportPlanner)
	var maxNeed int64
	for _, n := range o.Topo.Nodes {
		if n.Kind != model.KindVM {
			continue
		}
		e := NodeEntry{NodeID: n.ID, Kind: string(n.Kind), Template: n.Template}
		var backingBase, hint string
		if o.Disks && o.Porter != nil {
			var (
				df      diskFile
				backing string
				has     bool
				err     error
			)
			planned := false
			if planner != nil {
				var plan rt.DiskExportPlan
				plan, err = planner.PlanExport(ctx, o.Topo.ID, n.ID)
				switch {
				case err == nil:
					planned, has = true, true
					backing = plan.Backing
					hint = filepath.Base(plan.Source)
					if plan.Source == "" {
						hint = ""
					}
					df = diskFile{node: n.ID, lazy: true, size: plan.MaxBytes}
					if plan.HasVars {
						df.vars = "-"
					}
					if plan.MaxBytes > maxNeed {
						maxNeed = plan.MaxBytes
					}
				case errors.Is(err, rt.ErrPlanUnsupported):
					planner = nil
				}
			}
			if !planned && planner == nil {
				var path string
				var cleanup func()
				path, backing, cleanup, err = o.Porter.ExportDisk(ctx, o.Topo.ID, n.ID)
				if cleanup != nil {
					b.cleanups = append(b.cleanups, cleanup)
				}
				if err == nil {
					st, serr := os.Stat(path)
					if serr != nil {
						return fail(fmt.Errorf("düğüm %s: disk dosyası okunamadı: %w", n.ID, serr))
					}
					has = true
					df = diskFile{node: n.ID, path: path, size: st.Size()}
					if vp := VarsSibling(path); fileExists(vp) {
						df.vars = vp
					}
				}
			}
			switch {
			case has:
				d := DiskEntryName(n.ID)
				e.Disk = &d
				e.ISO = backing == ""
				if backing != "" {
					backingBase = filepath.Base(backing)
				}
				hint = firstNonEmpty(backingBase, hint)
				if df.vars != "" {
					v := VarsEntryName(n.ID)
					e.Vars = &v
				}
				b.disks = append(b.disks, df)
				if c := o.SnapshotCounts[n.ID]; c > 0 {
					b.manifest.Warnings = append(b.manifest.Warnings,
						fmt.Sprintf("düğüm %s: %d iç snapshot dışa aktarılmadı (disk görüntüsü snapshot taşımaz)", n.ID, c))
				}
			case noDisk(err):
			default:
				return fail(fmt.Errorf("düğüm %s: %w", n.ID, err))
			}
		}
		var im ImageMeta
		if o.Image != nil {
			im = o.Image(n, hint)
		}
		e.Image, e.ImageSHA256, e.ImageSize = im.File, im.SHA256, im.Size
		if e.Image == "" {
			e.Image = firstNonEmpty(backingBase, hint)
		}
		b.manifest.Nodes = append(b.manifest.Nodes, e)
	}
	if planner != nil && maxNeed > 0 {
		if free := planner.ExportFreeBytes(); free >= 0 && maxNeed > free {
			return fail(fmt.Errorf("%w: en büyük düğüm için ~%d MiB gerekli, %d MiB boş",
				ErrNoSpace, (maxNeed+(1<<20)-1)>>20, free>>20))
		}
	}
	return b, nil
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

// Write zip'i w'ye akışla yazar (diskler bellekte tutulmaz; Store, JSON Deflate).
// Sıra: lab.json, diskler, en sonda manifest.json. Yazım yarıda kesilirse zip'in
// merkezi dizini ve manifest'i olmaz; içe aktarma bunu "arşiv eksik/bozuk" diye reddeder.
func (b *Bundle) Write(w io.Writer) error {
	zw := zip.NewWriter(w)
	mod := b.manifest.ExportedAt
	putJSON := func(name string, data []byte) error {
		fw, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: mod})
		if err != nil {
			return err
		}
		_, err = fw.Write(data)
		return err
	}
	if err := putJSON(labName, b.topo); err != nil {
		return err
	}
	putFile := func(name, path string) error {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		fw, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store, Modified: mod})
		if err != nil {
			return err
		}
		_, err = io.Copy(fw, f)
		return err
	}
	for _, d := range b.disks {
		path, vars, cleanup := d.path, d.vars, func() {}
		if d.lazy {
			var err error
			var c func()
			path, _, c, err = b.porter.ExportDisk(b.ctx, b.lab, d.node)
			if c != nil {
				cleanup = c
			}
			if err != nil {
				cleanup()
				return fmt.Errorf("düğüm %s: disk dışa aktarılamadı: %w", d.node, err)
			}
			vars = ""
			if vp := VarsSibling(path); fileExists(vp) {
				vars = vp
			}
			if (vars != "") != (d.vars != "") {
				cleanup()
				return fmt.Errorf("düğüm %s: UEFI VARS dosyası planla uyuşmuyor", d.node)
			}
		}
		err := putFile(DiskEntryName(d.node), path)
		if err == nil && vars != "" {
			err = putFile(VarsEntryName(d.node), vars)
		}
		cleanup()
		if err != nil {
			return err
		}
	}
	mj, err := json.MarshalIndent(b.manifest, "", " ")
	if err != nil {
		return err
	}
	if err := putJSON(manifestName, mj); err != nil {
		return err
	}
	return zw.Close()
}
