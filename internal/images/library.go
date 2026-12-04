// Package images: imaj kütüphanesi ve parçalı/devam ettirilebilir yükleme çekirdeği.
package images

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Status imajın işlenme durumudur.
type Status string

const (
	StatusProcessing Status = "processing"
	StatusReady      Status = "ready"
	StatusError      Status = "error"
)

// Image kütüphanedeki bir imajın kaydıdır.
type Image struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	File      string    `json:"file"`
	Format    string    `json:"format"`
	Size      int64     `json:"size"`
	SHA256    string    `json:"sha256"`
	Template  string    `json:"template"`
	Version   string    `json:"version"`
	Status    Status    `json:"status"`
	Error     string    `json:"error,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

var (
	ErrNotFound = errors.New("imaj bulunamadı")
	ErrBadID    = errors.New("geçersiz kimlik")
	ErrBadName  = errors.New("geçersiz dosya adı")
	ErrBadExt   = errors.New("desteklenmeyen uzantı (qcow2, img, iso, ova, vmdk, raw)")
	ErrNoSpace  = errors.New("diskte yeterli boş alan yok")
	ErrNotReady = errors.New("imaj hazır değil")
	ErrBusy     = errors.New("imaj işleniyor")
	// ErrTooLarge yükleme boyutu Library.MaxUploadBytes'ı aştığında döner.
	ErrTooLarge = errors.New("dosya izin verilen en büyük boyutu aşıyor")
	// ErrTooManyUploads eşzamanlı açık yükleme sayısı Library.MaxPending'i aştığında döner.
	ErrTooManyUploads = errors.New("çok fazla açık yükleme oturumu")
)

// InUseError imaj laboratuvarlarda kullanıldığında Delete'ten döner.
// Labs imajı düğümlerinde kullanan lab adlarıdır; Disks imajı backing olarak
// kullanan kalıcı diskleri ("lab/düğüm") listeler.
type InUseError struct{ Labs, Disks []string }

func (e *InUseError) Error() string {
	if len(e.Labs) == 0 && len(e.Disks) > 0 {
		return "imaj kalıcı disklerde kullanımda: " + strings.Join(e.Disks, ", ")
	}
	return "imaj kullanımda: " + strings.Join(e.Labs, ", ")
}

// Library imaj kütüphanesidir. Kullanmadan önce Init çağrılmalıdır.
type Library struct {
	Dir      string
	QemuImg  string
	Suggest  func(filename string) []string
	Log      func(format string, a ...any)
	ChunkMax int64
	// MaxUploadBytes tek yüklemenin üst sınırıdır (0 ⇒ sınırsız).
	MaxUploadBytes int64
	// MaxImageBytes OVA'dan çıkarılan vmdk'nin üst sınırıdır (0 ⇒ 4×ova boyutu).
	MaxImageBytes int64
	// MaxPending eşzamanlı açık (tamamlanmamış) yükleme sayısıdır (0 ⇒ 8).
	MaxPending int
	// DiskInUse (nil olabilir) verilen imaj dosyasını backing olarak kullanan
	// kalıcı diskleri ("lab/düğüm") döner; doluysa Delete *InUseError döner.
	DiskInUse func(imagePath string) []string

	mu     sync.Mutex
	newMu  sync.Mutex // NewUpload'ta sayım+oluşturma atomikliği
	images map[string]*Image
	locks  map[string]*sync.Mutex
	wg     sync.WaitGroup
	// saveHook nil değilse Complete'te kayıt yazımı yerine kullanılır (test).
	saveHook func(Image) error
}

var idRe = regexp.MustCompile(`^[0-9a-f]{16}$`)

func validID(id string) error {
	if !idRe.MatchString(id) {
		return ErrBadID
	}
	return nil
}

func newID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (l *Library) qemu() string {
	if l.QemuImg == "" {
		return "qemu-img"
	}
	return l.QemuImg
}

func (l *Library) chunkMax() int64 {
	if l.ChunkMax <= 0 {
		return 32 << 20
	}
	return l.ChunkMax
}

func (l *Library) maxImageBytes(ovaSize int64) int64 {
	if l.MaxImageBytes > 0 {
		return l.MaxImageBytes
	}
	return 4 * ovaSize
}

func (l *Library) maxPending() int {
	if l.MaxPending <= 0 {
		return 8
	}
	return l.MaxPending
}

func (l *Library) logf(format string, a ...any) {
	if l.Log != nil {
		l.Log(format, a...)
	}
}

func (l *Library) uploadsDir() string { return filepath.Join(l.Dir, ".uploads") }
func (l *Library) metaPath(id string) string {
	return filepath.Join(l.Dir, id+".json")
}
func (l *Library) imgDir(id string) string { return filepath.Join(l.Dir, id) }

// writeJSON atomik yazar (tmp + fsync + rename).
func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp, 0o644)
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// Init dizinleri oluşturur ve yarım kalmış kayıtları error durumuna alır.
func (l *Library) Init() error {
	if l.Dir == "" {
		return errors.New("imaj dizini belirtilmedi")
	}
	if err := os.MkdirAll(l.uploadsDir(), 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(l.Dir)
	if err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.images = map[string]*Image{}
	l.locks = map[string]*sync.Mutex{}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".json") {
			continue
		}
		if validID(strings.TrimSuffix(name, ".json")) != nil {
			continue
		}
		data, err := os.ReadFile(filepath.Join(l.Dir, name))
		if err != nil {
			l.logf("imaj meta okunamadı %s: %v", name, err)
			continue
		}
		var img Image
		if err := json.Unmarshal(data, &img); err != nil || img.ID != strings.TrimSuffix(name, ".json") {
			l.logf("imaj meta bozuk %s", name)
			continue
		}
		if img.Status == StatusProcessing {
			img.Status = StatusError
			img.Error = "sunucu yeniden başladı"
			if err := writeJSON(l.metaPath(img.ID), img); err != nil {
				l.logf("imaj meta yazılamadı %s: %v", img.ID, err)
			}
		}
		c := img
		l.images[img.ID] = &c
	}
	l.cleanOrphans(entries)
	return nil
}

// cleanOrphans meta'sı olmayan imaj dizinlerini ve .tmp-* artıklarını siler.
// l.mu tutulurken (Init içinde) çağrılır.
func (l *Library) cleanOrphans(entries []os.DirEntry) {
	for _, e := range entries {
		name := e.Name()
		switch {
		case e.IsDir() && validID(name) == nil:
			if _, ok := l.images[name]; ok {
				continue
			}
			if _, err := os.Stat(l.metaPath(name)); err == nil {
				continue // meta var ama bozuk: veriyi silme
			}
			if err := os.RemoveAll(l.imgDir(name)); err != nil {
				l.logf("yetim imaj dizini silinemedi %s: %v", name, err)
			} else {
				l.logf("yetim imaj dizini temizlendi: %s", name)
			}
		case !e.IsDir() && strings.HasPrefix(name, ".tmp-"):
			if os.Remove(filepath.Join(l.Dir, name)) == nil {
				l.logf("geçici dosya temizlendi: %s", name)
			}
		}
	}
	if ups, err := os.ReadDir(l.uploadsDir()); err == nil {
		for _, e := range ups {
			if !e.IsDir() && strings.HasPrefix(e.Name(), ".tmp-") {
				if os.Remove(filepath.Join(l.uploadsDir(), e.Name())) == nil {
					l.logf("geçici dosya temizlendi: .uploads/%s", e.Name())
				}
			}
		}
	}
}

// List imajları yeni olan önde döndürür.
func (l *Library) List() []Image {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]Image, 0, len(l.images))
	for _, im := range l.images {
		out = append(out, *im)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out
}

// Get tek imajı döndürür.
func (l *Library) Get(id string) (Image, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	im, ok := l.images[id]
	if !ok {
		return Image{}, false
	}
	return *im, true
}

// save kaydı belleğe ve diske yazar. l.mu tutulurken çağrılmalı.
func (l *Library) save(img Image) error {
	if err := writeJSON(l.metaPath(img.ID), img); err != nil {
		return err
	}
	c := img
	l.images[img.ID] = &c
	return nil
}

// update kaydı mutasyonla günceller.
func (l *Library) update(id string, fn func(*Image)) (Image, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	im, ok := l.images[id]
	if !ok {
		return Image{}, ErrNotFound
	}
	c := *im
	fn(&c)
	if err := l.save(c); err != nil {
		return Image{}, err
	}
	return c, nil
}

// Patch verilen (nil olmayan) alanları günceller.
func (l *Library) Patch(id string, template, version, name *string) (Image, error) {
	if err := validID(id); err != nil {
		return Image{}, err
	}
	var nm string
	if name != nil {
		var err error
		nm, err = cleanBase(*name)
		if err != nil {
			return Image{}, err
		}
	}
	return l.update(id, func(im *Image) {
		if template != nil {
			im.Template = strings.TrimSpace(*template)
		}
		if version != nil {
			im.Version = strings.TrimSpace(*version)
		}
		if name != nil {
			im.Name = nm
		}
	})
}

// Delete imajı siler; inUse boş değilse *InUseError döner.
func (l *Library) Delete(id string, inUse func(id string) []string) error {
	if err := validID(id); err != nil {
		return err
	}
	img, ok := l.Get(id)
	if !ok {
		return ErrNotFound
	}
	if img.Status == StatusProcessing {
		return ErrBusy
	}
	if inUse != nil {
		if labs := inUse(id); len(labs) > 0 {
			return &InUseError{Labs: labs}
		}
	}
	if l.DiskInUse != nil && img.File != "" {
		if disks := l.DiskInUse(filepath.Join(l.imgDir(id), img.File)); len(disks) > 0 {
			return &InUseError{Disks: disks}
		}
	}
	l.mu.Lock()
	delete(l.images, id)
	l.mu.Unlock()
	if err := os.Remove(l.metaPath(id)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return os.RemoveAll(l.imgDir(id))
}

// Resolve hazır imajın dosya yolunu ve biçimini döndürür.
func (l *Library) Resolve(id string) (path, format string, err error) {
	if err := validID(id); err != nil {
		return "", "", err
	}
	img, ok := l.Get(id)
	if !ok {
		return "", "", ErrNotFound
	}
	if img.Status != StatusReady {
		return "", "", fmt.Errorf("%w (durum: %s)", ErrNotReady, img.Status)
	}
	return filepath.Join(l.imgDir(id), img.File), img.Format, nil
}

// Wait arka plan işlerinin bitmesini bekler (testler için).
func (l *Library) Wait() { l.wg.Wait() }
