package images

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Upload devam eden bir yüklemenin durumudur.
type Upload struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Size      int64     `json:"size"`
	Offset    int64     `json:"offset"`
	CreatedAt time.Time `json:"created_at"`
	Suggest   []string  `json:"suggest,omitempty"`
}

// OffsetMismatch istemcinin offset'i sunucununkiyle uyuşmadığında döner.
type OffsetMismatch struct{ Have int64 }

func (e *OffsetMismatch) Error() string {
	return fmt.Sprintf("offset uyuşmuyor: sunucuda %d bayt var", e.Have)
}

var allowedExt = map[string]bool{"qcow2": true, "img": true, "iso": true, "ova": true, "vmdk": true, "raw": true}

func extOf(name string) string {
	return strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
}

// cleanBase dosya adını temizler: yol ayıracı yok, yalnızca [A-Za-z0-9._-+], ≤128.
func cleanBase(name string) (string, error) {
	name = strings.ReplaceAll(name, "\\", "/")
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	var b strings.Builder
	for _, r := range strings.TrimSpace(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-', r == '+':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	s := strings.TrimLeft(b.String(), ".")
	if s == "" {
		return "", ErrBadName
	}
	if len(s) > 128 {
		ext := filepath.Ext(s)
		if len(ext) > 16 {
			ext = ""
		}
		s = s[:128-len(ext)] + ext
	}
	return s, nil
}

func freeBytes(dir string) (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return uint64(st.Bavail) * uint64(st.Bsize), nil
}

func (l *Library) partPath(id string) string {
	return filepath.Join(l.uploadsDir(), id+".part")
}
func (l *Library) upMetaPath(id string) string {
	return filepath.Join(l.uploadsDir(), id+".json")
}

func (l *Library) uploadLock(id string) *sync.Mutex {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.locks == nil {
		l.locks = map[string]*sync.Mutex{}
	}
	m := l.locks[id]
	if m == nil {
		m = &sync.Mutex{}
		l.locks[id] = m
	}
	return m
}

func (l *Library) dropLock(id string) {
	l.mu.Lock()
	delete(l.locks, id)
	l.mu.Unlock()
}

func (l *Library) loadUpload(id string) (Upload, error) {
	if err := validID(id); err != nil {
		return Upload{}, err
	}
	data, err := os.ReadFile(l.upMetaPath(id))
	if err != nil {
		if os.IsNotExist(err) {
			return Upload{}, fmt.Errorf("yükleme bulunamadı: %w", ErrNotFound)
		}
		return Upload{}, err
	}
	var u Upload
	if err := json.Unmarshal(data, &u); err != nil {
		return Upload{}, err
	}
	return u, nil
}

// NewUpload yeni bir yükleme oturumu başlatır.
func (l *Library) NewUpload(name string, size int64) (Upload, error) {
	clean, err := cleanBase(name)
	if err != nil {
		return Upload{}, err
	}
	ext := extOf(clean)
	if !allowedExt[ext] {
		return Upload{}, ErrBadExt
	}
	if size <= 0 {
		return Upload{}, errors.New("geçersiz boyut")
	}
	if l.MaxUploadBytes > 0 && size > l.MaxUploadBytes {
		return Upload{}, ErrTooLarge
	}
	l.newMu.Lock()
	defer l.newMu.Unlock()
	pending, remaining := l.pendingUploads()
	if pending >= l.maxPending() {
		return Upload{}, fmt.Errorf("%w: %w", ErrBusy, ErrTooManyUploads)
	}
	need := uint64(size) + 1<<30
	if ext == "ova" {
		need = uint64(size)*2 + 1<<30
	}
	need += remaining
	free, err := freeBytes(l.Dir)
	if err != nil {
		return Upload{}, err
	}
	if free < need {
		return Upload{}, ErrNoSpace
	}
	id, err := newID()
	if err != nil {
		return Upload{}, err
	}
	u := Upload{ID: id, Name: clean, Size: size, CreatedAt: time.Now().UTC()}
	if l.Suggest != nil {
		u.Suggest = l.Suggest(clean)
	}
	if err := os.MkdirAll(l.uploadsDir(), 0o755); err != nil {
		return Upload{}, err
	}
	if err := writeJSON(l.upMetaPath(id), u); err != nil {
		return Upload{}, err
	}
	return u, nil
}

// pendingUploads açık yükleme sayısını ve kalan (Size-Offset) toplam baytı döndürür.
func (l *Library) pendingUploads() (n int, remaining uint64) {
	entries, err := os.ReadDir(l.uploadsDir())
	if err != nil {
		return 0, 0
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".json") {
			continue
		}
		id := strings.TrimSuffix(name, ".json")
		if validID(id) != nil {
			continue
		}
		u, err := l.loadUpload(id)
		if err != nil {
			continue
		}
		n++
		if u.Size > u.Offset {
			remaining += uint64(u.Size - u.Offset)
		}
	}
	return n, remaining
}

// Offset yüklemenin mevcut durumunu döndürür.
func (l *Library) Offset(id string) (Upload, error) {
	if err := validID(id); err != nil {
		return Upload{}, err
	}
	m := l.uploadLock(id)
	m.Lock()
	defer m.Unlock()
	return l.loadUpload(id)
}

// WriteChunk r'deki veriyi offset konumundan itibaren parça dosyasına ekler.
func (l *Library) WriteChunk(id string, offset int64, r io.Reader) (int64, error) {
	if err := validID(id); err != nil {
		return 0, err
	}
	m := l.uploadLock(id)
	m.Lock()
	defer m.Unlock()
	u, err := l.loadUpload(id)
	if err != nil {
		return 0, err
	}
	if offset != u.Offset {
		return u.Offset, &OffsetMismatch{Have: u.Offset}
	}
	f, err := os.OpenFile(l.partPath(id), os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		return u.Offset, err
	}
	defer f.Close()
	// önceki yarım yazımdan kalan fazlalığı at
	if err := f.Truncate(offset); err != nil {
		return u.Offset, err
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return u.Offset, err
	}
	limit := l.chunkMax()
	if rem := u.Size - offset; rem < limit {
		limit = rem
	}
	// bir fazla bayt oku: aşımı tespit etmek için
	n, copyErr := io.Copy(f, io.LimitReader(r, limit+1))
	if n > limit {
		f.Truncate(offset)
		if limit < l.chunkMax() {
			return u.Offset, errors.New("yükleme boyutu aşıldı")
		}
		return u.Offset, fmt.Errorf("parça çok büyük (en fazla %d bayt) veya boyut aşıldı", l.chunkMax())
	}
	if err := f.Sync(); err != nil && copyErr == nil {
		copyErr = err
	}
	if n > 0 {
		u.Offset = offset + n
		if err := writeJSON(l.upMetaPath(id), u); err != nil {
			return offset, err
		}
	}
	return u.Offset, copyErr
}

// Complete yüklemeyi tamamlar ve arka planda işlemeyi başlatır.
func (l *Library) Complete(id, template, version string) (Image, error) {
	if err := validID(id); err != nil {
		return Image{}, err
	}
	m := l.uploadLock(id)
	m.Lock()
	defer m.Unlock()
	u, err := l.loadUpload(id)
	if err != nil {
		return Image{}, err
	}
	if u.Offset != u.Size {
		return Image{}, fmt.Errorf("yükleme tamamlanmadı: %d/%d bayt", u.Offset, u.Size)
	}
	template = strings.TrimSpace(template)
	if template == "" && len(u.Suggest) > 0 {
		template = u.Suggest[0]
	}
	dir := l.imgDir(id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Image{}, err
	}
	if err := os.Rename(l.partPath(id), filepath.Join(dir, u.Name)); err != nil {
		os.RemoveAll(dir)
		return Image{}, err
	}
	img := Image{
		ID: id, Name: u.Name, File: u.Name, Size: u.Size,
		Template: template, Version: strings.TrimSpace(version),
		Status: StatusProcessing, CreatedAt: time.Now().UTC(),
	}
	l.mu.Lock()
	if l.images == nil {
		l.images = map[string]*Image{}
	}
	if l.saveHook != nil {
		err = l.saveHook(img)
	} else {
		err = l.save(img)
	}
	if err == nil {
		l.wg.Add(1)
	}
	l.mu.Unlock()
	if err != nil {
		// tutarlı duruma dön: dosyayı .part'a geri taşı, kayıt kalıntısını sil
		if rerr := os.Rename(filepath.Join(dir, u.Name), l.partPath(id)); rerr != nil {
			l.logf("yükleme geri alınamadı %s: %v", id, rerr)
		} else {
			os.Remove(dir)
		}
		os.Remove(l.metaPath(id))
		return Image{}, err
	}
	os.Remove(l.upMetaPath(id))
	go l.run(id)
	l.dropLock(id)
	return img, nil
}

// Abort yüklemeyi iptal eder.
func (l *Library) Abort(id string) error {
	if err := validID(id); err != nil {
		return err
	}
	m := l.uploadLock(id)
	m.Lock()
	defer m.Unlock()
	if _, err := l.loadUpload(id); err != nil {
		return err
	}
	os.Remove(l.partPath(id))
	err := os.Remove(l.upMetaPath(id))
	l.dropLock(id)
	return err
}

// CleanupStale maxAge'den eski yükleme parçalarını ve metalarını siler.
func (l *Library) CleanupStale(maxAge time.Duration) {
	entries, err := os.ReadDir(l.uploadsDir())
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-maxAge)
	stale := func(p string) bool { // yok ya da eski
		st, err := os.Stat(p)
		return err != nil || !st.ModTime().After(cutoff)
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || info.IsDir() || info.ModTime().After(cutoff) {
			continue
		}
		name := e.Name()
		id := strings.TrimSuffix(strings.TrimSuffix(name, ".json"), ".part")
		if validID(id) != nil {
			if strings.HasPrefix(name, ".tmp-") {
				os.Remove(filepath.Join(l.uploadsDir(), name))
			}
			continue
		}
		m := l.uploadLock(id)
		m.Lock()
		// kilit altında yeniden kontrol: bu arada WriteChunk dokunmuş olabilir
		if !stale(l.partPath(id)) || !stale(l.upMetaPath(id)) {
			m.Unlock()
			continue
		}
		r1, r2 := os.Remove(l.partPath(id)), os.Remove(l.upMetaPath(id))
		m.Unlock()
		l.dropLock(id)
		if r1 == nil || r2 == nil {
			l.logf("eski yükleme temizlendi: %s", id)
		}
	}
}
