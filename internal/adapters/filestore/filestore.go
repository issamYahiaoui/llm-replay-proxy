// Package filestore keeps tapes as one JSON file per exchange in a directory.
package filestore

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/domain"
)

const ext = ".json"

// Store is a directory of tape files.
type Store struct {
	dir string
}

// New returns a store rooted at dir. The directory is created on first save.
func New(dir string) *Store { return &Store{dir: dir} }

// Location is the directory path.
func (s *Store) Location() string { return s.dir }

// List decodes every tape in the directory, sorted by name. A missing
// directory holds no tapes.
func (s *Store) List(_ context.Context) ([]domain.Tape, error) {
	entries, err := os.ReadDir(s.dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read tape dir: %w", err)
	}
	var tapes []domain.Tape
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ext) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.dir, e.Name()))
		if err != nil {
			return nil, fmt.Errorf("read tape: %w", err)
		}
		t, err := domain.Decode(strings.TrimSuffix(e.Name(), ext), data)
		if err != nil {
			return nil, err
		}
		tapes = append(tapes, t)
	}
	sort.Slice(tapes, func(i, j int) bool { return tapes[i].Name < tapes[j].Name })
	return tapes, nil
}

// Save writes a tape atomically, replacing any tape with the same name.
func (s *Store) Save(_ context.Context, t domain.Tape) error {
	data, err := domain.Encode(t)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return fmt.Errorf("create tape dir: %w", err)
	}
	tmp, err := os.CreateTemp(s.dir, ".tape-*")
	if err != nil {
		return fmt.Errorf("create temp tape: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write tape: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close tape: %w", err)
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return fmt.Errorf("chmod tape: %w", err)
	}
	if err := os.Rename(tmp.Name(), filepath.Join(s.dir, t.Name+ext)); err != nil {
		return fmt.Errorf("rename tape: %w", err)
	}
	return nil
}
