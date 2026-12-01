package filestore_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/adapters/filestore"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/domain"
)

func TestSaveAndList(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "tapes")
	s := filestore.New(dir)
	if tapes, err := s.List(t.Context()); err != nil || len(tapes) != 0 {
		t.Fatalf("missing dir: %v %v", tapes, err)
	}
	for _, name := range []string{"b", "a"} {
		tape := domain.Tape{Name: name, Sequence: 1, Request: domain.Request{Method: "GET", Path: "/" + name},
			Response: domain.Response{Status: 200, Body: []byte(name)}}
		if err := s.Save(t.Context(), tape); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("ignored"), 0o644); err != nil {
		t.Fatal(err)
	}
	tapes, err := s.List(t.Context())
	if err != nil || len(tapes) != 2 || tapes[0].Name != "a" || string(tapes[1].Response.Body) != "b" {
		t.Fatalf("list: %+v %v", tapes, err)
	}
}

func TestListRejectsCorruptTape(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bad.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := filestore.New(dir).List(t.Context()); err == nil {
		t.Fatal("want error for corrupt tape")
	}
}
