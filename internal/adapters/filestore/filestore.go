// Package filestore keeps tapes as one JSON file per exchange in a directory,
// with one subdirectory per tape scope.
package filestore

import (
	"context"
	"fmt"
	"io/fs"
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

// List decodes every tape in the directory and its scope subdirectories,
// sorted by name. A tape in a subdirectory belongs to the scope named by its
// path. Directories that are not valid scope names, such as hidden ones, are
// skipped. A missing directory holds no tapes.
func (s *Store) List(_ context.Context) ([]domain.Tape, error) {
	if _, err := os.Stat(s.dir); os.IsNotExist(err) {
		return nil, nil
	}
	var tapes []domain.Tape
	err := filepath.WalkDir(s.dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("read tape dir: %w", err)
		}
		rel, err := filepath.Rel(s.dir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if e.IsDir() {
			if rel == "." {
				return nil
			}
			if scope, err := domain.ParseScope(rel); err != nil || scope != rel {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(e.Name(), ext) {
			return nil
		}
		t, err := s.read(path, strings.TrimSuffix(rel, ext))
		if err != nil {
			return err
		}
		tapes = append(tapes, t)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(tapes, func(i, j int) bool { return tapes[i].Name < tapes[j].Name })
	return tapes, nil
}

func (s *Store) read(path, name string) (domain.Tape, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return domain.Tape{}, fmt.Errorf("read tape: %w", err)
	}
	t, err := domain.Decode(name, data)
	if err != nil {
		return domain.Tape{}, err
	}
	if i := strings.LastIndex(name, "/"); i >= 0 {
		t.Request.Scope = name[:i]
	}
	return t, nil
}

// Save writes a tape atomically, replacing any tape with the same name. A
// scoped tape goes into its scope's subdirectory.
func (s *Store) Save(_ context.Context, t domain.Tape) error {
	if !filepath.IsLocal(filepath.FromSlash(t.Name)) {
		return fmt.Errorf("tape name %q leaves the tape directory", t.Name)
	}
	data, err := domain.Encode(t)
	if err != nil {
		return err
	}
	target := filepath.Join(s.dir, filepath.FromSlash(t.Name)+ext)
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create tape dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".tape-*")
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
	if err := os.Rename(tmp.Name(), target); err != nil {
		return fmt.Errorf("rename tape: %w", err)
	}
	return nil
}
