package domain_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/domain"
)

// Tapes are files people edit by hand, so the decoder and the matcher must
// return an error or a value for any input, never panic. CI runs each target
// for a fixed time with `go test -fuzz`; a plain `go test` replays the seeds
// below and every crasher committed under testdata/fuzz.

// addTapeSeeds adds the committed example and playground tapes as seeds.
func addTapeSeeds(f *testing.F, add func(data []byte)) {
	f.Helper()
	for _, dir := range []string{"../../examples/tapes", "../playground/tapes"} {
		paths, err := filepath.Glob(filepath.Join(dir, "*.json"))
		if err != nil {
			f.Fatal(err)
		}
		for _, p := range paths {
			data, err := os.ReadFile(p)
			if err != nil {
				f.Fatal(err)
			}
			add(data)
		}
	}
}

func FuzzDecode(f *testing.F) {
	addTapeSeeds(f, func(data []byte) { f.Add(data) })
	for _, s := range []string{
		``, `null`, `{}`, `{"version":1}`,
		`{"version":1,"response":{"chunks":[{"delay_ms":-1,"data_base64":"AA=="}]}}`,
		`{"version":1,"request":{"body_base64":"!"}}`,
	} {
		f.Add([]byte(s))
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		tape, err := domain.Decode("fuzz", data)
		if err != nil {
			return
		}
		// Anything Decode accepts must survive a rewrite unchanged, because
		// the proxy rewrites tapes when it records over them.
		out, err := domain.Encode(tape)
		if err != nil {
			t.Fatalf("decoded tape does not encode: %v", err)
		}
		again, err := domain.Decode("fuzz", out)
		if err != nil {
			t.Fatalf("encoded tape does not decode: %v\n%s", err, out)
		}
		// Request bodies are kept for matching only and their JSON whitespace
		// is not preserved, so they are compared in canonical form.
		var m domain.Matcher
		if m.Canonical(tape.Request) != m.Canonical(again.Request) {
			t.Fatalf("round trip changed the request\nfirst:  %q\nsecond: %q",
				m.Canonical(tape.Request), m.Canonical(again.Request))
		}
		if !reflect.DeepEqual(normalize(tape), normalize(again)) {
			t.Fatalf("round trip changed the tape\nfirst:  %#v\nsecond: %#v", tape, again)
		}
	})
}

// normalize clears differences that do not change what a tape replays: an
// empty body or header set is the same whether it is nil or empty.
// The request body is compared separately, in canonical form.
func normalize(t domain.Tape) domain.Tape {
	t.Request.Body = nil
	if len(t.Response.Body) == 0 {
		t.Response.Body = nil
	}
	if len(t.Request.Headers) == 0 {
		t.Request.Headers = nil
	}
	if len(t.Response.Headers) == 0 {
		t.Response.Headers = nil
	}
	chunks := make([]domain.Chunk, len(t.Response.Chunks))
	for i, c := range t.Response.Chunks {
		if len(c.Data) == 0 {
			c.Data = nil
		}
		chunks[i] = c
	}
	if t.Response.Chunks != nil {
		t.Response.Chunks = chunks
	}
	return t
}

func FuzzMatcherCanonical(f *testing.F) {
	addTapeSeeds(f, func(data []byte) {
		tape, err := domain.Decode("seed", data)
		if err != nil {
			f.Fatal(err)
		}
		r := tape.Request
		f.Add(r.Method, r.Path, r.Query, r.Body, "", "user,metadata")
	})
	f.Add("post", "/", "b=2&a=1&a=0", []byte(`{"b":[1,{"x":2}],"a":"<&>"}`), "s/t", "*.1,b.*.x")
	f.Add("GET", "", "%zz;&=", []byte(`{"a":1} {"b":2}`), "", "*")
	f.Add("", "", "", []byte("\xff\xfe"), "", "")
	f.Add("POST", "/v1", "", []byte(`[[[[[[[[[[1]]]]]]]]]]`), "", "*.*.*.*.*.*.*.*.*.*")

	f.Fuzz(func(t *testing.T, method, path, query string, body []byte, scope, ignored string) {
		m := domain.NewMatcher(strings.Split(ignored, ","))
		r := domain.Request{Method: method, Path: path, Query: query, Body: body, Scope: scope}

		// Canonical may edit a decoded copy of the body, never the caller's bytes.
		before := append([]byte(nil), body...)
		first := m.Canonical(r)
		if string(body) != string(before) {
			t.Fatalf("Canonical changed the request body")
		}
		if second := m.Canonical(r); first != second {
			t.Fatalf("Canonical is not deterministic\nfirst:  %q\nsecond: %q", first, second)
		}
		// The name a tape is stored under must not depend on its scope.
		unscoped := r
		unscoped.Scope = ""
		if m.Fingerprint(r) != m.Fingerprint(unscoped) {
			t.Fatalf("Fingerprint depends on the scope")
		}
		_ = m.TapeName(r, 2)
	})
}
