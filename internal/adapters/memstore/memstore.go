// Package memstore keeps tapes in memory. The browser playground uses it,
// where there is no file system to read a tape directory from.
package memstore

import (
	"context"
	"sort"
	"sync"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/domain"
)

// Store is an in-memory tape store.
type Store struct {
	mu    sync.Mutex
	tapes map[string]domain.Tape
}

// New returns a store holding the given tapes.
func New(tapes ...domain.Tape) *Store {
	s := &Store{tapes: map[string]domain.Tape{}}
	for _, t := range tapes {
		s.tapes[t.Name] = t
	}
	return s
}

// Location names the store in reports.
func (s *Store) Location() string { return "memory" }

// List returns every tape, sorted by name.
func (s *Store) List(_ context.Context) ([]domain.Tape, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]domain.Tape, 0, len(s.tapes))
	for _, t := range s.tapes {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Save stores a tape, replacing any tape with the same name.
func (s *Store) Save(_ context.Context, t domain.Tape) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tapes[t.Name] = t
	return nil
}
