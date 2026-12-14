package domain_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/domain"
)

func TestEncodeDecodeRoundTripKeepsBytes(t *testing.T) {
	in := domain.Tape{
		Name:       "x",
		Sequence:   2,
		RecordedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		Request: domain.Request{
			Method: "POST", Path: "/v1/chat/completions", Query: "a=1",
			Headers: http.Header{"Content-Type": {"application/json"}},
			Body:    []byte(`{"model":"m","stream":true}`),
		},
		Response: domain.Response{
			Status:  200,
			Headers: http.Header{"Content-Type": {"text/event-stream"}},
			Latency: 1500 * time.Microsecond,
			Chunks: []domain.Chunk{
				{Delay: 3 * time.Millisecond, Data: []byte("data: {\"a\":\"é\"}\n\n")},
				{Delay: 250 * time.Microsecond, Data: []byte{0xff, 0xfe, 'x'}},
				{Delay: 0, Data: []byte("data: [DONE]\n\n")},
			},
		},
	}
	enc, err := domain.Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(enc), `"data_base64"`) {
		t.Fatalf("invalid UTF-8 chunk should be base64:\n%s", enc)
	}
	out, err := domain.Decode("x", enc)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Response.Chunks) != len(in.Response.Chunks) {
		t.Fatalf("chunks: got %d want %d", len(out.Response.Chunks), len(in.Response.Chunks))
	}
	for i := range in.Response.Chunks {
		if string(out.Response.Chunks[i].Data) != string(in.Response.Chunks[i].Data) {
			t.Errorf("chunk %d: got %q want %q", i, out.Response.Chunks[i].Data, in.Response.Chunks[i].Data)
		}
		if out.Response.Chunks[i].Delay != in.Response.Chunks[i].Delay {
			t.Errorf("chunk %d delay: got %v want %v", i, out.Response.Chunks[i].Delay, in.Response.Chunks[i].Delay)
		}
	}
	m := domain.NewMatcher(nil)
	if out.Sequence != 2 || out.Response.Latency != in.Response.Latency || m.Canonical(out.Request) != m.Canonical(in.Request) {
		t.Errorf("round trip changed tape: %+v", out)
	}
}

func TestDecodeNonStreamBodyAndBadVersion(t *testing.T) {
	in := domain.Tape{Request: domain.Request{Method: "GET", Path: "/"}, Response: domain.Response{Status: 200, Body: []byte("plain")}}
	enc, _ := domain.Encode(in)
	out, err := domain.Decode("t", enc)
	if err != nil || string(out.Response.Body) != "plain" || out.Response.Streamed() {
		t.Fatalf("got %+v, %v", out.Response, err)
	}
	if _, err := domain.Decode("t", []byte(`{"version":9}`)); err == nil {
		t.Fatal("want error for unknown version")
	}
	if _, err := domain.Decode("t", []byte(`not json`)); err == nil {
		t.Fatal("want error for invalid json")
	}
}

func TestEmptyStreamStaysAStream(t *testing.T) {
	in := domain.Tape{
		Request:  domain.Request{Method: "POST", Path: "/v1/chat/completions"},
		Response: domain.Response{Status: 200, Chunks: []domain.Chunk{}},
	}
	enc, err := domain.Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(enc), `"chunks": []`) {
		t.Fatalf("empty stream not written as chunks: []\n%s", enc)
	}
	out, err := domain.Decode("t", enc)
	if err != nil || !out.Response.Streamed() || len(out.Response.Chunks) != 0 {
		t.Fatalf("got %+v, %v", out.Response, err)
	}
}

func TestDecodeRejectsValuesThatCannotBeWrittenBack(t *testing.T) {
	for _, data := range []string{
		`{"version":1,"recorded_at":"9999-12-31T23:59:59-23:59"}`,
		`{"version":1,"recorded_at":"0000-01-01T00:00:00+01:00"}`,
		`{"version":1,"response":{"latency_ms":1e300}}`,
		`{"version":1,"response":{"chunks":[{"delay_ms":-1e20}]}}`,
	} {
		if _, err := domain.Decode("t", []byte(data)); !errors.Is(err, domain.ErrInvalidTape) {
			t.Errorf("%s: got %v, want ErrInvalidTape", data, err)
		}
	}
}

func TestMatcherIgnoresKeyOrderWhitespaceAndVolatileFields(t *testing.T) {
	m := domain.NewMatcher([]string{"user", "metadata", "messages.*.name"})
	a := domain.Request{Method: "post", Path: "/v1/x", Query: "b=2&a=1", Body: []byte(`{"model":"m","user":"u1","messages":[{"role":"user","name":"n1","content":"hi"}]}`)}
	b := domain.Request{Method: "POST", Path: "/v1/x", Query: "a=1&b=2", Body: []byte(`{ "messages":[{"content":"hi","role":"user","name":"n2"}], "model":"m", "user":"u2", "metadata":{"k":1} }`)}
	if m.Canonical(a) != m.Canonical(b) {
		t.Fatalf("want equal:\n%s\n---\n%s", m.Canonical(a), m.Canonical(b))
	}
	c := b
	c.Body = []byte(`{"model":"m2","messages":[{"content":"hi","role":"user"}]}`)
	if m.Fingerprint(a) == m.Fingerprint(c) {
		t.Fatal("different model should not match")
	}
}

func TestMatcherKeepsLargeNumbersAndNonJSONBodies(t *testing.T) {
	m := domain.NewMatcher(nil)
	a := domain.Request{Method: "POST", Path: "/", Body: []byte(`{"seed":12345678901234567890}`)}
	b := domain.Request{Method: "POST", Path: "/", Body: []byte(`{"seed":12345678901234567891}`)}
	if m.Canonical(a) == m.Canonical(b) {
		t.Fatal("numbers must not lose precision")
	}
	raw := domain.Request{Method: "POST", Path: "/", Body: []byte("plain text")}
	if !strings.Contains(m.Canonical(raw), "plain text") {
		t.Fatal("non-JSON body should be compared as text")
	}
}

func TestTapeNameIsReadableAndSequenced(t *testing.T) {
	m := domain.NewMatcher(nil)
	r := domain.Request{Method: "POST", Path: "/v1/chat/completions"}
	name := m.TapeName(r, 1)
	if !strings.HasPrefix(name, "post-v1-chat-completions-") {
		t.Fatalf("name %q", name)
	}
	if m.TapeName(r, 3) != name+"-3" {
		t.Fatalf("sequence name %q", m.TapeName(r, 3))
	}
}

func TestDiffShowsChangedLines(t *testing.T) {
	a := "POST /v1\n{\n  \"model\": \"a\",\n  \"t\": 0\n}"
	b := "POST /v1\n{\n  \"model\": \"b\",\n  \"t\": 0\n}"
	d := domain.Diff(a, b, 1)
	if !strings.Contains(d, `- "model": "a"`) && !strings.Contains(d, "-   \"model\": \"a\",") {
		t.Fatalf("diff missing removed line:\n%s", d)
	}
	if !strings.Contains(d, "+   \"model\": \"b\",") {
		t.Fatalf("diff missing added line:\n%s", d)
	}
	if strings.Contains(d, "POST /v1") {
		t.Fatalf("diff should trim far context:\n%s", d)
	}
}

func TestNearestPrefersSameEndpoint(t *testing.T) {
	want := "POST /v1/chat\n{\n  \"model\": \"x\"\n}"
	cands := []string{
		"POST /v1/embeddings\n{\n  \"model\": \"x\"\n}",
		"POST /v1/chat\n{\n  \"model\": \"y\"\n}",
	}
	if got := domain.Nearest(want, cands); got != 1 {
		t.Fatalf("nearest = %d", got)
	}
	if domain.Nearest(want, nil) != -1 {
		t.Fatal("no candidates should give -1")
	}
}

func TestTiming(t *testing.T) {
	cases := map[string]time.Duration{"instant": 0, "original": 10 * time.Millisecond, "scaled:0.5": 5 * time.Millisecond}
	for in, want := range cases {
		tm, err := domain.ParseTiming(in)
		if err != nil {
			t.Fatal(err)
		}
		if got := tm.Wait(10 * time.Millisecond); got != want {
			t.Errorf("%s: got %v want %v", in, got, want)
		}
	}
	for _, bad := range []string{"fast", "scaled:x", "scaled:-1"} {
		if _, err := domain.ParseTiming(bad); err == nil {
			t.Errorf("%s: want error", bad)
		}
	}
}

func TestReportText(t *testing.T) {
	r := domain.Report{Mode: "replay", Dir: "tapes", Used: map[string]int{"a": 2}, Unused: []string{"b"},
		Missing: []domain.Miss{{Method: "POST", Path: "/v1/x", Nearest: "a"}}}
	txt := r.Text()
	for _, want := range []string{"used      1", "a (2 hits)", "unused    1", "missing   1", "POST /v1/x  (nearest: a)", "FAILED"} {
		if !strings.Contains(txt, want) {
			t.Errorf("report missing %q:\n%s", want, txt)
		}
	}
}
