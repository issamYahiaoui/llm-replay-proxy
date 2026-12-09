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
// path. A missing directory holds no tapes.
func (s *Store) List(ctx context.Context) ([]domain.Tape, error) {
	files, err := s.Files(ctx)
	if err != nil {
		return nil, err
	}
	tapes := make([]domain.Tape, 0, len(files))
	for _, f := range files {
		t, err := domain.Decode(f.Name, f.Data)
		if err != nil {
			return nil, err
		}
		t.Request.Scope = domain.ScopeOf(f.Name)
		tapes = append(tapes, t)
	}
	return tapes, nil
}

// Files reads every tape file without decoding it, sorted by name.
// Directories that are not valid scope names, such as hidden ones, are
// skipped. A missing directory holds no files.
func (s *Store) Files(_ context.Context) ([]domain.TapeFile, error) {
	if _, err := os.Stat(s.dir); os.IsNotExist(err) {
		return nil, nil
	}
	var files []domain.TapeFile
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
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read tape: %w", err)
		}
		files = append(files, domain.TapeFile{Name: strings.TrimSuffix(rel, ext), Data: data})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	return files, nil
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
