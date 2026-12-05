package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/images"
	"github.com/stewieko-lgtm/netlab/internal/labzip"
	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
	"github.com/stewieko-lgtm/netlab/internal/store"
)

// registerLabZipRoutes lab dışa/içe aktarma (zip) uçlarını kaydeder.
// İçe aktarma gövdesi için limitBody istisnası server.go'dadır.
func (s *Server) registerLabZipRoutes(mux *http.ServeMux, a func(http.HandlerFunc) http.Handler) {
	mux.Handle("GET /api/labs/{id}/export", a(s.handleExportLab))
	mux.Handle("POST /api/labs/import", a(s.handleImportLab))
}

var unsafeNameRe = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// safeFileName dosya adı için yalnızca güvenli karakterleri bırakır.
func safeFileName(s string) string {
	s = strings.Trim(unsafeNameRe.ReplaceAllString(s, "-"), "-._")
	if len(s) > 60 {
		s = s[:60]
	}
	if s == "" {
		return "lab"
	}
	return s
}

func (s *Server) tmpDir() string {
	if s.o.TempDir != "" {
		return s.o.TempDir
	}
	return os.TempDir()
}

// imageMeta düğümün imajını kütüphanede arar (kimlikle, yoksa backing dosya adıyla).
func (s *Server) imageMeta(n model.Node, backingBase string) labzip.ImageMeta {
	lib := s.o.Images
	if lib == nil {
		return labzip.ImageMeta{File: backingBase}
	}
	if n.Image != "" {
		if im, ok := lib.Get(n.Image); ok {
			return labzip.ImageMeta{File: im.File, SHA256: im.SHA256, Size: im.Size}
		}
	}
	if backingBase != "" {
		for _, im := range lib.List() {
			if im.File == backingBase && im.Status == images.StatusReady {
				return labzip.ImageMeta{File: im.File, SHA256: im.SHA256, Size: im.Size}
			}
		}
	}
	return labzip.ImageMeta{File: backingBase}
}

func (s *Server) handleExportLab(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validLabID(w, id) {
		return
	}
	withDisks := false
	switch r.URL.Query().Get("disks") {
	case "", "0":
	case "1":
		withDisks = true
	default:
		writeError(w, http.StatusBadRequest, "disks parametresi 0 ya da 1 olmalı.")
		return
	}
	t, err := s.o.Store.Load(id)
	if err != nil {
		s.storeErr(w, "load", id, err)
		return
	}
	opts := labzip.ExportOpts{Topo: t, Image: s.imageMeta, Now: s.now()}
	if withDisks {
		unlock, err := s.o.Manager.LockIdle(id)
		if err != nil {
			writeError(w, http.StatusConflict, "Lab çalışıyor; diskleri dışa aktarmak için VM'leri durdurun.")
			return
		}
		defer unlock()
		if p, ok := s.o.Manager.DiskPorter(); ok {
			opts.Disks, opts.Porter = true, p
		}
		infos, _ := s.o.Manager.Disks(r.Context(), id)
		opts.SnapshotCounts = map[string]int{}
		for _, i := range infos {
			opts.SnapshotCounts[i.NodeID] = i.Snapshots
		}
	}
	b, err := labzip.Prepare(r.Context(), opts)
	if err != nil {
		if errors.Is(err, rt.ErrBusy) {
			writeError(w, http.StatusConflict, "Düğüm çalışıyor; diskleri dışa aktarmak için VM'leri durdurun.")
			return
		}
		if errors.Is(err, labzip.ErrNoSpace) {
			s.log.Warn("lab dışa aktarılamadı: geçici alan yetersiz", "lab", id, "err", err)
			writeError(w, http.StatusInsufficientStorage, "Sunucuda dışa aktarma için yeterli geçici disk alanı yok.")
			return
		}
		s.log.Error("lab dışa aktarılamadı", "lab", id, "err", err)
		writeError(w, http.StatusInternalServerError, "Dışa aktarma başarısız oldu; ayrıntı sunucu günlüğündedir.")
		return
	}
	defer b.Close()
	name := fmt.Sprintf("%s-%s.zip", safeFileName(t.Name), s.now().Format("20060102"))
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	if err := b.Write(&slidingDeadlineWriter{w: w, rc: http.NewResponseController(w)}); err != nil {
		// Başlık gitti. Yarım zip'in tam gibi görünmemesi için bağlantıyı kopar
		// (manifest zip'in sonunda olduğundan istemci eksik arşivi zaten reddeder).
		s.log.Warn("lab zip yazımı yarım kaldı", "lab", id, "err", err)
		panic(http.ErrAbortHandler)
	}
}

// exportWriteWindow yavaş istemciler için her yazımda yenilenen yazma süresidir.
const exportWriteWindow = 2 * time.Minute

// slidingDeadlineWriter her yazımdan önce yazma süre sınırını now+2dk'ya kaydırır
// (sunucunun WriteTimeout'u uzun akışı kesmesin, takılı istemci sonsuza dek tutmasın).
// Deadline desteklenmiyorsa yok sayılır.
type slidingDeadlineWriter struct {
	w    io.Writer
	rc   *http.ResponseController
	last time.Time
	off  bool
}

func (d *slidingDeadlineWriter) Write(p []byte) (int, error) {
	if !d.off {
		if now := time.Now(); now.Sub(d.last) > time.Second {
			if err := d.rc.SetWriteDeadline(now.Add(exportWriteWindow)); err != nil {
				d.off = true
			} else {
				d.last = now
			}
		}
	}
	return d.w.Write(p)
}

// Yükleme sırasında boş alan denetimi.
var (
	uploadCheckEvery int64 = 64 << 20
	uploadMinFree    int64 = 128 << 20
)

var errUploadNoSpace = errors.New("yükleme için boş alan kalmadı")

// freeBytesFn testlerde değiştirilebilir.
var freeBytesFn = labzip.FreeBytes

// copyUpload src'yi dst'ye kopyalar; her 64 MiB'da dir'deki boş alanı denetler,
// uploadMinFree altına düşerse errUploadNoSpace döner (MaxUploadBytes=0 iken de geçerli).
func copyUpload(dst io.Writer, src io.Reader, dir string) error {
	buf := make([]byte, 256<<10)
	var sinceCheck int64
	for {
		n, rerr := src.Read(buf)
		if n > 0 {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				if errors.Is(werr, syscall.ENOSPC) {
					return errUploadNoSpace
				}
				return werr
			}
			sinceCheck += int64(n)
			if sinceCheck >= uploadCheckEvery {
				sinceCheck = 0
				if freeBytesFn(dir) < uploadMinFree {
					return errUploadNoSpace
				}
			}
		}
		if rerr == io.EOF {
			return nil
		}
		if rerr != nil {
			return rerr
		}
	}
}

// libIndex images.Library'yi labzip.ImageIndex'e uyarlar.
type libIndex struct{ lib *images.Library }

func (x libIndex) Find(sha, file string, size int64) (labzip.ImageRef, bool) {
	var byName *images.Image
	list := x.lib.List()
	for i := range list {
		im := &list[i]
		if im.Status != images.StatusReady {
			continue
		}
		if sha != "" && im.SHA256 == sha {
			return x.ref(im)
		}
		if byName == nil && file != "" && im.File == file && im.Size == size {
			byName = im
		}
	}
	if byName != nil {
		return x.ref(byName)
	}
	return labzip.ImageRef{}, false
}

func (x libIndex) ref(im *images.Image) (labzip.ImageRef, bool) {
	p, f, err := x.lib.Resolve(im.ID)
	if err != nil {
		return labzip.ImageRef{}, false
	}
	return labzip.ImageRef{ID: im.ID, Path: p, Format: f}, true
}

func (s *Server) handleImportLab(w http.ResponseWriter, r *http.Request) {
	tdir := s.tmpDir()
	if err := os.MkdirAll(tdir, 0o755); err != nil {
		s.log.Error("geçici dizin oluşturulamadı", "err", err)
		writeError(w, http.StatusInternalServerError, "İçe aktarma başarısız oldu; ayrıntı sunucu günlüğündedir.")
		return
	}
	if r.ContentLength > 0 && r.ContentLength > labzip.FreeBytes(tdir) {
		writeError(w, http.StatusInsufficientStorage, "Diskte yeterli boş alan yok.")
		return
	}
	tmp, err := os.CreateTemp(tdir, "labzip-upload-*.zip")
	if err != nil {
		s.log.Error("geçici dosya oluşturulamadı", "err", err)
		writeError(w, http.StatusInternalServerError, "İçe aktarma başarısız oldu; ayrıntı sunucu günlüğündedir.")
		return
	}
	defer os.Remove(tmp.Name())
	err = copyUpload(tmp, r.Body, tdir)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.Is(err, errUploadNoSpace) {
			writeError(w, http.StatusInsufficientStorage, "Diskte yeterli boş alan yok.")
		} else if errors.As(err, &mbe) {
			writeError(w, http.StatusRequestEntityTooLarge, "Dosya çok büyük.")
		} else {
			writeError(w, http.StatusBadRequest, "Yükleme okunamadı.")
		}
		return
	}
	a, err := labzip.Open(tmp.Name(), labzip.Limits{MaxDisk: s.o.MaxUploadBytes, TmpDir: tdir})
	if err != nil {
		if errors.Is(err, labzip.ErrBadArchive) {
			writeError(w, http.StatusBadRequest, err.Error())
		} else {
			s.log.Error("lab arşivi açılamadı", "err", err)
			writeError(w, http.StatusInternalServerError, "İçe aktarma başarısız oldu; ayrıntı sunucu günlüğündedir.")
		}
		return
	}
	defer a.Close()
	if s.o.Images != nil {
		a.Resolve(libIndex{s.o.Images})
	} else {
		a.Resolve(nil)
	}

	t := a.Topology()
	id, ok := s.freshLabID(w)
	if !ok {
		return
	}
	defer s.locks.lock(id)()
	t.ID, t.Version = id, 0
	t.CreatedAt, t.UpdatedAt = time.Time{}, time.Time{}
	t.Name = s.uniqueName(t.Name)

	ctx := r.Context()
	rollback := func() {
		s.purgeLabData(id)
		_ = s.o.Store.Delete(id)
	}
	var porter rt.DiskPorter
	if p, ok := s.o.Manager.DiskPorter(); ok {
		porter = p
	}
	if err := a.ImportDisks(ctx, id, porter); err != nil {
		rollback()
		s.log.Error("lab diskleri içe aktarılamadı", "lab", id, "err", err)
		status := http.StatusInternalServerError
		if errors.Is(err, labzip.ErrBadArchive) {
			status = http.StatusBadRequest
		}
		writeError(w, status, "Diskler içe aktarılamadı; içe aktarma geri alındı: "+importReason(err))
		return
	}
	if err := s.o.Store.Save(t); err != nil {
		rollback()
		s.log.Error("içe aktarılan lab kaydedilemedi", "lab", id, "err", err)
		writeError(w, http.StatusInternalServerError, "Topoloji kaydedilemedi; içe aktarma geri alındı.")
		return
	}
	saved, err := s.o.Store.Load(id)
	if err != nil {
		saved = t
	}
	warnings := append(a.Manifest().Warnings[:len(a.Manifest().Warnings):len(a.Manifest().Warnings)], a.Warnings()...)
	if warnings == nil {
		warnings = []string{}
	}
	missing := a.Missing()
	if missing == nil {
		missing = []labzip.Missing{}
	}
	writeJSON(w, http.StatusCreated, map[string]any{"lab": saved, "warnings": warnings, "missingImages": missing})
}

// importReason kullanıcıya gösterilebilir kısa neden (yol içermez).
func importReason(err error) string {
	if errors.Is(err, labzip.ErrBadArchive) {
		return err.Error()
	}
	if errors.Is(err, rt.ErrBusy) {
		return "düğüm meşgul"
	}
	return "ayrıntı sunucu günlüğündedir"
}

// freshLabID depoda ve kalıcı veride kullanılmayan bir lab kimliği üretir.
func (s *Server) freshLabID(w http.ResponseWriter) (string, bool) {
	for i := 0; i < 20; i++ {
		id, err := newLabID()
		if err != nil {
			break
		}
		if _, err := s.o.Store.Load(id); !errors.Is(err, store.ErrNotFound) {
			continue
		}
		if d, _ := s.o.Manager.Disks(context.Background(), id); len(d) > 0 {
			continue
		}
		return id, true
	}
	writeError(w, http.StatusInternalServerError, "Kimlik üretilemedi.")
	return "", false
}

// uniqueName ad başka bir lab'da kullanılıyorsa "(içe aktarıldı)" ekler.
func (s *Server) uniqueName(name string) string {
	sums, err := s.o.Store.List()
	if err != nil {
		return name
	}
	for _, x := range sums {
		if x.Name == name {
			return name + " (içe aktarıldı)"
		}
	}
	return name
}
