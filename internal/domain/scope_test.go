package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestParseScope(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"", ""},
		{"  ", ""},
		{"test_a", "test_a"},
		{"suite/test-b.v2", "suite/test-b.v2"},
		{"/suite/x/", "suite/x"},
	} {
		got, err := ParseScope(tc.in)
		if err != nil || got != tc.want {
			t.Errorf("ParseScope(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
	for _, in := range []string{"..", "a/../b", ".hidden", "a//b", "a b", `a\b`, "a/./b", strings.Repeat("a", MaxScopeLength+1)} {
		if _, err := ParseScope(in); !errors.Is(err, ErrInvalidScope) {
			t.Errorf("ParseScope(%q): want ErrInvalidScope, got %v", in, err)
		}
	}
}

func TestScopeIsPartOfTheMatchKeyButNotTheFingerprint(t *testing.T) {
	m := NewMatcher(nil)
	plain := Request{Method: "POST", Path: "/v1/chat/completions", Body: []byte(`{"model":"m"}`)}
	scoped := plain
	scoped.Scope = "test_a"
	if m.Canonical(plain) == m.Canonical(scoped) {
		t.Fatal("a scoped request must not match an unscoped tape")
	}
	if !strings.HasPrefix(m.Canonical(scoped), "scope test_a\n") {
		t.Fatalf("canonical: %q", m.Canonical(scoped))
	}
	if m.Fingerprint(plain) != m.Fingerprint(scoped) {
		t.Fatal("the same request should get the same file stem in every scope")
	}
	if got, want := m.TapeName(scoped, 2), "test_a/"+m.TapeName(plain, 2); got != want {
		t.Fatalf("TapeName = %q, want %q", got, want)
	}
}
