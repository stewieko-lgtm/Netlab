// Package store topolojileri diskte JSON olarak saklar.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/model"
)

// ErrNotFound topoloji bulunamadığında döner.
var ErrNotFound = errors.New("topoloji bulunamadı")

// Store topolojileri Dir altında <id>.json olarak tutar.
type Store struct {
	Dir string
}

// Summary topolojinin özetidir.
type Summary struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (s *Store) path(id string) (string, error) {
	if !model.ValidID(id) {
		return "", fmt.Errorf("geçersiz topoloji kimliği %q", id)
	}
	return filepath.Join(s.Dir, id+".json"), nil
}

// Save topolojiyi doğrular, UpdatedAt'i günceller, Version'ı artırır ve atomik yazar.
// Yazma başarısız olursa t değişmeden kalır.
func (s *Store) Save(t *model.Topology) error {
	t.Normalize()
	if err := t.Validate(); err != nil {
		return fmt.Errorf("topoloji geçersiz: %w", err)
	}
	p, err := s.path(t.ID)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}

	c := *t
	now := time.Now().UTC()
	if c.CreatedAt.IsZero() {
		c.CreatedAt = now
	}
	c.UpdatedAt = now
	c.Version++
	data, err := json.MarshalIndent(&c, "", "  ")
	if err != nil {
		return err
	}

	f, err := os.CreateTemp(s.Dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp) // rename başarılıysa no-op
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		return err
	}
	*t = c
	return nil
}

// Load kimliğe göre topolojiyi okur.
func (s *Store) Load(id string) (*model.Topology, error) {
	p, err := s.path(id)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%q: %w", id, ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	var t model.Topology
	if err := json.Unmarshal(data, &t); err != nil {
		return nil, fmt.Errorf("%q okunamadı: %w", id, err)
	}
	if t.ID != id {
		return nil, fmt.Errorf("%q: dosyadaki kimlik %q dosya adıyla uyuşmuyor", id, t.ID)
	}
	t.Normalize()
	return &t, nil
}

// List tüm topolojilerin özetini en son güncellenen önce olacak şekilde döner.
func (s *Store) List() ([]Summary, error) {
	entries, err := os.ReadDir(s.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return []Summary{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []Summary{}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".json") {
			continue
		}
		id := strings.TrimSuffix(name, ".json")
		if !model.ValidID(id) {
			continue
		}
		t, err := s.Load(id)
		if err != nil {
			continue // bozuk dosya listeyi bozmasın
		}
		out = append(out, Summary{ID: t.ID, Name: t.Name, UpdatedAt: t.UpdatedAt})
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].UpdatedAt.Equal(out[j].UpdatedAt) {
			return out[i].UpdatedAt.After(out[j].UpdatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// Delete topolojiyi siler.
func (s *Store) Delete(id string) error {
	p, err := s.path(id)
	if err != nil {
		return err
	}
	if err := os.Remove(p); errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%q: %w", id, ErrNotFound)
	} else if err != nil {
		return err
	}
	return nil
}
