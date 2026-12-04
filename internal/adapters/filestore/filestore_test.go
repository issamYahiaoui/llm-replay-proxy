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

func TestScopedTapesLiveInSubdirectories(t *testing.T) {
	dir := t.TempDir()
	s := filestore.New(dir)
	for _, name := range []string{"get-x", "suite/test_a/get-x"} {
		scope := filepath.ToSlash(filepath.Dir(name))
		if scope == "." {
			scope = ""
		}
		tape := domain.Tape{Name: name, Sequence: 1, Request: domain.Request{Method: "GET", Path: "/x", Scope: scope},
			Response: domain.Response{Status: 200, Body: []byte(name)}}
		if err := s.Save(t.Context(), tape); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "suite", "test_a", "get-x.json")); err != nil {
		t.Fatalf("scoped tape not in its subdirectory: %v", err)
	}
	// Directories that cannot be a scope are not read, even with bad files inside.
	for _, d := range []string{".git", "not a scope"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, d, "bad.json"), []byte("{"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tapes, err := s.List(t.Context())
	if err != nil || len(tapes) != 2 {
		t.Fatalf("list: %+v %v", tapes, err)
	}
	if tapes[0].Request.Scope != "" || tapes[1].Name != "suite/test_a/get-x" || tapes[1].Request.Scope != "suite/test_a" {
		t.Fatalf("scopes: %q %q %q", tapes[0].Request.Scope, tapes[1].Name, tapes[1].Request.Scope)
	}
}

func TestSaveRefusesANameOutsideTheDirectory(t *testing.T) {
	tape := domain.Tape{Name: "../escape", Response: domain.Response{Status: 200}}
	if err := filestore.New(t.TempDir()).Save(t.Context(), tape); err == nil {
		t.Fatal("want error for a name that leaves the tape directory")
	}
}
