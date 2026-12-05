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
	"syscall"

	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

// Güvenlik sınırları (zip bomb / zip-slip).
const (
	MaxJSONBytes   = 8 << 20
	MaxVarsBytes   = 64 << 20
	MaxEntries     = 4096
	maxWarnings    = 50
	freeSpaceSlack = 64 << 20
)

// Limits içe aktarma sınırlarıdır; sıfır değerler varsayılanı seçer.
type Limits struct {
	// MaxDisk tek disk girişinin açılmış üst sınırıdır (0 = yalnızca boş alan).
	MaxDisk int64
	// TmpDir disklerin açıldığı geçici dizinin kökü (boş ise os.TempDir).
	TmpDir string
	// FreeBytes boş alanı sınırlamak için testlerde verilir (0 = statfs).
	FreeBytes int64
}

// Archive doğrulanmış, açılmaya hazır lab arşividir. Kapatılmalıdır.
type Archive struct {
	zr       *zip.ReadCloser
	manifest Manifest
	topo     *model.Topology
	files    map[string]*zip.File // yalnızca izin verilen girişler
	nodes    map[string]*NodeEntry
	refs     map[string]ImageRef
	missing  []Missing
	warnings []string
	lim      Limits
	tmp      string
	budget   int64 // açılabilecek kalan toplam bayt
}

// Manifest arşivin manifest'idir.
func (a *Archive) Manifest() Manifest { return a.manifest }

// Topology içe aktarılacak topolojidir (çağıran kimlik/ad değiştirebilir).
func (a *Archive) Topology() *model.Topology { return a.topo }

// Warnings şimdiye kadarki uyarılardır.
func (a *Archive) Warnings() []string { return append([]string{}, a.warnings...) }

// Missing imajı bulunamayan düğümlerdir.
func (a *Archive) Missing() []Missing { return append([]Missing{}, a.missing...) }

// Close zip'i kapatır ve geçici dizini siler.
func (a *Archive) Close() {
	if a.zr != nil {
		a.zr.Close()
	}
	if a.tmp != "" {
		os.RemoveAll(a.tmp)
	}
}

func (a *Archive) warn(format string, args ...any) {
	if len(a.warnings) < maxWarnings {
		a.warnings = append(a.warnings, fmt.Sprintf(format, args...))
	} else if len(a.warnings) == maxWarnings {
		a.warnings = append(a.warnings, "… başka uyarılar atlandı")
	}
}

func bad(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrBadArchive, fmt.Sprintf(format, args...))
}

// FreeBytes dizinin bulunduğu dosya sisteminde kullanılabilir bayttır.
func FreeBytes(dir string) int64 {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0
	}
	return int64(st.Bavail) * int64(st.Bsize)
}

// allowedName giriş adının beklenen yollardan biri olup olmadığını söyler.
// Ad olduğu gibi (temizlenmeden) eşleşmelidir; böylece "..", mutlak yol ve
// ters bölü içeren adlar reddedilir.
func allowedName(name string) (kind, node string) {
	switch name {
	case manifestName:
		return "manifest", ""
	case labName:
		return "lab", ""
	}
	if len(name) > len(disksPrefix) && name[:len(disksPrefix)] == disksPrefix {
		rest := name[len(disksPrefix):]
		for _, ext := range []struct{ suf, kind string }{{diskExt, "disk"}, {varsExt, "vars"}} {
			if len(rest) > len(ext.suf) && rest[len(rest)-len(ext.suf):] == ext.suf {
				id := rest[:len(rest)-len(ext.suf)]
				if model.ValidID(id) {
					return ext.kind, id
				}
			}
		}
	}
	return "", ""
}

// Open zip dosyasını doğrular; manifest ve topolojiyi okur.
func Open(path string, lim Limits) (*Archive, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, bad("arşiv eksik/bozuk (zip okunamadı: %v)", err)
	}
	a := &Archive{zr: zr, lim: lim, files: map[string]*zip.File{}, nodes: map[string]*NodeEntry{},
		refs: map[string]ImageRef{}}
	ok := false
	defer func() {
		if !ok {
			a.Close()
		}
	}()
	if len(zr.File) > MaxEntries {
		return nil, bad("çok fazla giriş (%d > %d)", len(zr.File), MaxEntries)
	}
	free := lim.FreeBytes
	if free <= 0 {
		dir := lim.TmpDir
		if dir == "" {
			dir = os.TempDir()
		}
		free = FreeBytes(dir)
	}
	a.budget = free - freeSpaceSlack
	var declared int64
	ignored := 0
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		kind, _ := allowedName(f.Name)
		if kind == "" {
			ignored++
			a.warn("beklenmeyen giriş yok sayıldı: %q", printable(f.Name))
			continue
		}
		if f.Mode()&os.ModeSymlink != 0 || !f.Mode().IsRegular() {
			return nil, bad("%q düzenli dosya değil (symlink/özel dosya)", f.Name)
		}
		if _, dup := a.files[f.Name]; dup {
			return nil, bad("%q birden fazla kez var", f.Name)
		}
		if err := a.checkSize(f, kind); err != nil {
			return nil, err
		}
		declared += int64(f.UncompressedSize64)
		a.files[f.Name] = f
	}
	if declared > a.budget {
		return nil, bad("açılmış boyut (%d bayt) boş alanı aşıyor", declared)
	}
	if err := a.readManifest(); err != nil {
		return nil, err
	}
	if err := a.readTopology(); err != nil {
		return nil, err
	}
	if err := a.crossCheck(); err != nil {
		return nil, err
	}
	ok = true
	return a, nil
}

func printable(s string) string {
	if len(s) > 80 {
		s = s[:80] + "…"
	}
	return fmt.Sprintf("%.80s", s)
}

func (a *Archive) maxFor(kind string) int64 {
	switch kind {
	case "manifest", "lab":
		return MaxJSONBytes
	case "vars":
		return MaxVarsBytes
	}
	if a.lim.MaxDisk > 0 {
		return a.lim.MaxDisk
	}
	return a.budget
}

func (a *Archive) checkSize(f *zip.File, kind string) error {
	if m := a.maxFor(kind); f.UncompressedSize64 > uint64(m) {
		return bad("%q çok büyük (%d bayt; sınır %d)", f.Name, f.UncompressedSize64, m)
	}
	return nil
}

// readLimited girişi en fazla max bayt olacak şekilde okur (başlıktaki boyuta güvenmez).
func readLimited(f *zip.File, max int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, bad("%q açılamadı: %v", f.Name, err)
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, max+1))
	if err != nil {
		return nil, bad("%q okunamadı: %v", f.Name, err)
	}
	if int64(len(b)) > max {
		return nil, bad("%q açılmış boyutu %d bayt sınırını aşıyor", f.Name, max)
	}
	return b, nil
}

func (a *Archive) readManifest() error {
	f := a.files[manifestName]
	if f == nil {
		return bad("arşiv eksik/bozuk: manifest.json yok")
	}
	b, err := readLimited(f, MaxJSONBytes)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, &a.manifest); err != nil {
		return bad("manifest.json bozuk: %v", err)
	}
	m := &a.manifest
	if m.Format != FormatName {
		return bad("manifest biçimi %q (beklenen %q)", m.Format, FormatName)
	}
	if m.Version != FormatVersion {
		return bad("desteklenmeyen arşiv sürümü %d (desteklenen: %d)", m.Version, FormatVersion)
	}
	for i := range m.Nodes {
		e := &m.Nodes[i]
		if !model.ValidID(e.NodeID) {
			return bad("manifest: düğüm kimliği %q geçersiz", e.NodeID)
		}
		if _, dup := a.nodes[e.NodeID]; dup {
			return bad("manifest: düğüm %q tekrar ediyor", e.NodeID)
		}
		if e.Disk != nil && *e.Disk != DiskEntryName(e.NodeID) {
			return bad("manifest: düğüm %q için beklenmeyen disk yolu %q", e.NodeID, printable(*e.Disk))
		}
		if e.Disk != nil && a.files[*e.Disk] == nil {
			return bad("manifest: %q arşivde yok", *e.Disk)
		}
		a.nodes[e.NodeID] = e
	}
	return nil
}

func (a *Archive) readTopology() error {
	f := a.files[labName]
	if f == nil {
		return bad("lab.json yok")
	}
	b, err := readLimited(f, MaxJSONBytes)
	if err != nil {
		return err
	}
	var t model.Topology
	if err := json.Unmarshal(b, &t); err != nil {
		return bad("lab.json bozuk: %v", err)
	}
	t.Normalize()
	if err := t.Validate(); err != nil {
		return bad("topoloji geçersiz: %v", err)
	}
	a.topo = &t
	return nil
}

func (a *Archive) crossCheck() error {
	vm := map[string]bool{}
	for _, n := range a.topo.Nodes {
		if n.Kind == model.KindVM {
			vm[n.ID] = true
		}
	}
	for id := range a.nodes {
		if !vm[id] {
			return bad("manifest: %q topolojide VM düğümü değil", id)
		}
	}
	for name := range a.files {
		if k, node := allowedName(name); (k == "disk" || k == "vars") && !vm[node] {
			delete(a.files, name)
			a.warn("topolojide VM olmayan düğümün diski yok sayıldı: %q", name)
		}
	}
	return nil
}

// Resolve her VM düğümünün imajını yerel kütüphanede bulur (sha256, yoksa
// ad+boyut); bulunanların Node.Image'ını yerel kimliğe çevirir, bulunamayanları
// Missing'e ekler.
func (a *Archive) Resolve(idx ImageIndex) {
	for i := range a.topo.Nodes {
		n := &a.topo.Nodes[i]
		e := a.nodes[n.ID]
		if n.Kind != model.KindVM || e == nil {
			continue
		}
		if e.Image == "" && e.ImageSHA256 == "" {
			if e.Disk != nil && !e.ISO {
				a.missing = append(a.missing, Missing{n.ID, e.Template, "", "arşivde imaj bilgisi yok; disk içe aktarılmadı"})
			}
			continue
		}
		var ref ImageRef
		found := false
		if idx != nil {
			ref, found = idx.Find(e.ImageSHA256, e.Image, e.ImageSize)
		}
		if !found {
			reason := "imaj kütüphanede bulunamadı; önce yükleyin"
			if e.Disk != nil && !e.ISO {
				reason += " (düğüm diski içe aktarılmadı)"
			}
			a.missing = append(a.missing, Missing{n.ID, e.Template, e.Image, reason})
			continue
		}
		a.refs[n.ID] = ref
		n.Image = ref.ID
	}
}

// extract girişi dst'ye yazar; açılmış boyutu sınırlar ve bütçeden düşer.
func (a *Archive) extract(f *zip.File, dst string, max int64) error {
	rc, err := f.Open()
	if err != nil {
		return bad("%q açılamadı: %v", f.Name, err)
	}
	defer rc.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if max > a.budget {
		max = a.budget
	}
	n, err := io.Copy(out, io.LimitReader(rc, max+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return bad("%q açılamadı: %v", f.Name, err)
	}
	if n > max {
		return bad("%q açılmış boyutu sınırı aşıyor", f.Name)
	}
	a.budget -= n
	return nil
}

// ImportDisks arşivdeki diskleri porter ile labID altına yerleştirir. Hata
// dönerse çağıran labID'nin kalıcı verisini temizlemelidir.
func (a *Archive) ImportDisks(ctx context.Context, labID string, porter rt.DiskPorter) error {
	var withDisk []NodeEntry
	for _, n := range a.topo.Nodes {
		if e := a.nodes[n.ID]; e != nil && e.Disk != nil {
			withDisk = append(withDisk, *e)
		}
	}
	if len(withDisk) == 0 {
		return nil
	}
	if porter == nil {
		a.warn("runtime disk içe aktarmayı desteklemiyor; diskler atlandı")
		return nil
	}
	if a.tmp == "" {
		dir := a.lim.TmpDir
		if dir != "" {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return err
			}
		}
		tmp, err := os.MkdirTemp(dir, "labzip-import-")
		if err != nil {
			return err
		}
		a.tmp = tmp
	}
	for _, e := range withDisk {
		if err := ctx.Err(); err != nil {
			return err
		}
		ref, haveRef := a.refs[e.NodeID]
		if !haveRef && !e.ISO {
			a.warn("düğüm %s: imaj bulunamadığından disk içe aktarılmadı", e.NodeID)
			continue
		}
		src := filepath.Join(a.tmp, e.NodeID+diskExt)
		if err := a.extract(a.files[DiskEntryName(e.NodeID)], src, a.maxFor("disk")); err != nil {
			return err
		}
		if vf := a.files[VarsEntryName(e.NodeID)]; vf != nil {
			if err := a.extract(vf, VarsSibling(src), MaxVarsBytes); err != nil {
				return err
			}
		}
		err := porter.ImportDisk(ctx, labID, e.NodeID, src, ref.Path)
		os.Remove(src)
		os.Remove(VarsSibling(src))
		if errors.Is(err, rt.ErrUnsupported) {
			a.warn("düğüm %s: runtime disk içe aktarmayı desteklemiyor", e.NodeID)
			continue
		}
		if err != nil {
			return fmt.Errorf("düğüm %s: disk içe aktarılamadı: %w", e.NodeID, err)
		}
		if !haveRef {
			a.warn("düğüm %s: ISO imajı kütüphanede yok; kurulum ISO'su gerekirse yükleyin", e.NodeID)
		}
	}
	return nil
}
