package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/images"
	"github.com/stewieko-lgtm/netlab/internal/model"
)

const (
	uploadChunkSize = 16 << 20
	// MaxChunkBytes tek PUT parçasının en büyük gövde boyutudur.
	MaxChunkBytes = 32 << 20
)

// imageDTO images.Image'ın API gösterimidir (camelCase).
type imageDTO struct {
	ID        string        `json:"id"`
	Name      string        `json:"name"`
	File      string        `json:"file"`
	Format    string        `json:"format"`
	Size      int64         `json:"size"`
	SHA256    string        `json:"sha256"`
	Template  string        `json:"template"`
	Version   string        `json:"version"`
	Status    images.Status `json:"status"`
	Error     string        `json:"error"`
	CreatedAt time.Time     `json:"createdAt"`
}

func toDTO(im images.Image) imageDTO {
	return imageDTO{ID: im.ID, Name: im.Name, File: im.File, Format: im.Format, Size: im.Size,
		SHA256: im.SHA256, Template: im.Template, Version: im.Version, Status: im.Status,
		Error: im.Error, CreatedAt: im.CreatedAt}
}

// lib kütüphane yoksa 503 yazar ve nil döner.
func (s *Server) lib(w http.ResponseWriter) *images.Library {
	if s.o.Images == nil {
		writeError(w, http.StatusServiceUnavailable, "imaj kütüphanesi yapılandırılmamış")
		return nil
	}
	return s.o.Images
}

// imgErr kütüphane hatasını HTTP yanıtına çevirir.
func (s *Server) imgErr(w http.ResponseWriter, err error) {
	var om *images.OffsetMismatch
	var iu *images.InUseError
	var mbe *http.MaxBytesError
	switch {
	case errors.As(err, &om):
		writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "offset": om.Have})
	case errors.As(err, &iu):
		if len(iu.Labs) == 0 && len(iu.Disks) > 0 {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error": "imaj kalıcı disklerde kullanımda; önce ilgili düğümlerin diskini sıfırlayın",
				"labs":  []string{}, "disks": iu.Disks})
			break
		}
		writeJSON(w, http.StatusConflict, map[string]any{"error": "imaj kullanımda", "labs": iu.Labs})
	case errors.As(err, &mbe):
		writeError(w, http.StatusRequestEntityTooLarge, "Parça çok büyük (en fazla 32 MiB).")
	case errors.Is(err, images.ErrNotFound), errors.Is(err, images.ErrBadID):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, images.ErrBadExt), errors.Is(err, images.ErrBadName):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, images.ErrNoSpace):
		writeError(w, http.StatusInsufficientStorage, err.Error())
	case errors.Is(err, images.ErrTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "Dosya izin verilen en büyük boyutu aşıyor.")
	case errors.Is(err, images.ErrTooManyUploads):
		writeError(w, http.StatusTooManyRequests, "Çok fazla açık yükleme oturumu var; birini bitirin ya da iptal edin.")
	case errors.Is(err, images.ErrBusy), errors.Is(err, images.ErrNotReady):
		writeError(w, http.StatusConflict, err.Error())
	default:
		s.log.Error("imaj işlemi başarısız", "err", err)
		writeError(w, http.StatusInternalServerError, "İşlem başarısız oldu.")
	}
}

// checkTemplate şablon doğrulaması yapar (Templates nil ya da id boşsa atlanır).
func (s *Server) checkTemplate(w http.ResponseWriter, id string) bool {
	id = strings.TrimSpace(id)
	if s.o.Templates == nil || id == "" {
		return true
	}
	if _, ok := s.o.Templates.Get(id); !ok {
		writeError(w, http.StatusBadRequest, "Bilinmeyen şablon: "+id)
		return false
	}
	return true
}

func (s *Server) handleNewUpload(w http.ResponseWriter, r *http.Request) {
	lib := s.lib(w)
	if lib == nil {
		return
	}
	var req struct {
		Name string `json:"name"`
		Size int64  `json:"size"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if s.o.MaxUploadBytes > 0 && req.Size > s.o.MaxUploadBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "Dosya çok büyük (en fazla "+strconv.FormatInt(s.o.MaxUploadBytes, 10)+" bayt).")
		return
	}
	u, err := lib.NewUpload(req.Name, req.Size)
	if err != nil {
		if errors.Is(err, images.ErrNoSpace) || errors.Is(err, images.ErrTooLarge) || errors.Is(err, images.ErrTooManyUploads) || errors.Is(err, images.ErrBadExt) || errors.Is(err, images.ErrBadName) {
			s.imgErr(w, err)
		} else {
			writeError(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	sg := u.Suggest
	if sg == nil {
		sg = []string{}
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": u.ID, "name": u.Name, "size": u.Size,
		"offset": u.Offset, "chunkSize": uploadChunkSize, "suggest": sg})
}

func (s *Server) handleGetUpload(w http.ResponseWriter, r *http.Request) {
	lib := s.lib(w)
	if lib == nil {
		return
	}
	u, err := lib.Offset(r.PathValue("id"))
	if err != nil {
		s.imgErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": u.ID, "name": u.Name, "size": u.Size, "offset": u.Offset})
}

func (s *Server) handlePutChunk(w http.ResponseWriter, r *http.Request) {
	lib := s.lib(w)
	if lib == nil {
		return
	}
	off, err := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if err != nil || off < 0 {
		writeError(w, http.StatusBadRequest, "Geçersiz offset.")
		return
	}
	if r.ContentLength > MaxChunkBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "Parça çok büyük (en fazla 32 MiB).")
		return
	}
	body := http.MaxBytesReader(w, r.Body, MaxChunkBytes)
	n, err := lib.WriteChunk(r.PathValue("id"), off, body)
	if err != nil {
		var om *images.OffsetMismatch
		var mbe *http.MaxBytesError
		if !errors.As(err, &om) && !errors.As(err, &mbe) &&
			!errors.Is(err, images.ErrNotFound) && !errors.Is(err, images.ErrBadID) {
			// boyut aşımı vb. istemci hataları kütüphanede düz hata olarak gelir
			if strings.Contains(err.Error(), "aşıldı") || strings.Contains(err.Error(), "çok büyük") {
				writeError(w, http.StatusRequestEntityTooLarge, err.Error())
				return
			}
		}
		s.imgErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"offset": n})
}

func (s *Server) handleCompleteUpload(w http.ResponseWriter, r *http.Request) {
	lib := s.lib(w)
	if lib == nil {
		return
	}
	var req struct {
		Template string `json:"template"`
		Version  string `json:"version"`
	}
	if r.ContentLength != 0 {
		if !decodeJSON(w, r, &req) {
			return
		}
	}
	if !s.checkTemplate(w, req.Template) {
		return
	}
	im, err := lib.Complete(r.PathValue("id"), req.Template, req.Version)
	if err != nil {
		if errors.Is(err, images.ErrNotFound) || errors.Is(err, images.ErrBadID) {
			s.imgErr(w, err)
		} else if strings.Contains(err.Error(), "tamamlanmadı") {
			writeError(w, http.StatusConflict, err.Error())
		} else {
			s.imgErr(w, err)
		}
		return
	}
	writeJSON(w, http.StatusAccepted, toDTO(im))
}

func (s *Server) handleAbortUpload(w http.ResponseWriter, r *http.Request) {
	lib := s.lib(w)
	if lib == nil {
		return
	}
	if err := lib.Abort(r.PathValue("id")); err != nil {
		s.imgErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListImages(w http.ResponseWriter, r *http.Request) {
	lib := s.lib(w)
	if lib == nil {
		return
	}
	list := lib.List()
	out := make([]imageDTO, 0, len(list))
	for _, im := range list {
		out = append(out, toDTO(im))
	}
	writeJSON(w, http.StatusOK, map[string]any{"images": out})
}

func (s *Server) handlePatchImage(w http.ResponseWriter, r *http.Request) {
	lib := s.lib(w)
	if lib == nil {
		return
	}
	var req struct {
		Template *string `json:"template"`
		Version  *string `json:"version"`
		Name     *string `json:"name"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Template != nil && !s.checkTemplate(w, *req.Template) {
		return
	}
	im, err := lib.Patch(r.PathValue("id"), req.Template, req.Version, req.Name)
	if err != nil {
		s.imgErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toDTO(im))
}

func (s *Server) handleDeleteImage(w http.ResponseWriter, r *http.Request) {
	lib := s.lib(w)
	if lib == nil {
		return
	}
	if err := lib.Delete(r.PathValue("id"), s.imageInUse); err != nil {
		s.imgErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// imageInUse imajı kullanan lab adlarını döndürür.
func (s *Server) imageInUse(id string) []string {
	if s.o.Store == nil || s.o.Images == nil {
		return nil
	}
	img, ok := s.o.Images.Get(id)
	if !ok {
		return nil
	}
	// şablon yedeği: bu şablonun başka ready imajı yoksa Image'ı boş düğümler bu imaja düşer
	tmplFallback := false
	if img.Template != "" {
		tmplFallback = true
		for _, o := range s.o.Images.List() {
			if o.ID != id && o.Template == img.Template && o.Status == images.StatusReady {
				tmplFallback = false
				break
			}
		}
	}
	sums, err := s.o.Store.List()
	if err != nil {
		s.log.Error("lab listesi okunamadı", "err", err)
		return nil
	}
	labs := []string{}
	for _, sm := range sums {
		t, err := s.o.Store.Load(sm.ID)
		if err != nil {
			continue
		}
		for _, n := range t.Nodes {
			if n.Kind != model.KindVM {
				continue
			}
			if n.Image == id || (n.Image == "" && tmplFallback && n.Template == img.Template) {
				labs = append(labs, t.Name)
				break
			}
		}
	}
	return labs
}
