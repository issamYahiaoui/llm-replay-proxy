package memstore

import (
	"context"
	"testing"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/domain"
)

func TestListIsSortedAndSaveReplaces(t *testing.T) {
	s := New(domain.Tape{Name: "b"}, domain.Tape{Name: "a"})
	if err := s.Save(context.Background(), domain.Tape{Name: "a", Sequence: 2}); err != nil {
		t.Fatal(err)
	}
	got, err := s.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Name != "a" || got[1].Name != "b" || got[0].Sequence != 2 {
		t.Fatalf("List = %+v", got)
	}
	if s.Location() != "memory" {
		t.Fatalf("Location = %q", s.Location())
	}
}
