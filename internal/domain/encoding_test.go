package domain_test

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"errors"
	"net/http"
	"testing"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/domain"
)

func gzipped(t *testing.T, s string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	_, _ = w.Write([]byte(s))
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestContentCodings(t *testing.T) {
	h := http.Header{"Content-Encoding": {"Identity, GZIP", " deflate"}}
	got := domain.ContentCodings(h)
	if len(got) != 2 || got[0] != "gzip" || got[1] != "deflate" {
		t.Fatalf("got %q", got)
	}
	if (domain.Response{Headers: http.Header{"Content-Encoding": {"identity"}}}).Encoded() {
		t.Fatal("identity is not an encoding")
	}
}

func TestDecodedUndoesGzipAcrossChunks(t *testing.T) {
	z := gzipped(t, "data: hello\n\n")
	r := domain.Response{
		Headers: http.Header{"Content-Encoding": {"gzip"}},
		Chunks:  []domain.Chunk{{Data: z[:5]}, {Data: z[5:]}},
	}
	if !bytes.Equal(r.Bytes(), z) {
		t.Fatal("Bytes must join the chunks")
	}
	got, err := r.Decoded()
	if err != nil || string(got) != "data: hello\n\n" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestDecodedReadsZlibAndRawDeflate(t *testing.T) {
	var zl, raw bytes.Buffer
	zw := zlib.NewWriter(&zl)
	_, _ = zw.Write([]byte("zlib body"))
	_ = zw.Close()
	fw, _ := flate.NewWriter(&raw, flate.DefaultCompression)
	_, _ = fw.Write([]byte("raw body"))
	_ = fw.Close()
	for want, body := range map[string][]byte{"zlib body": zl.Bytes(), "raw body": raw.Bytes()} {
		r := domain.Response{Headers: http.Header{"Content-Encoding": {"deflate"}}, Body: body}
		if got, err := r.Decoded(); err != nil || string(got) != want {
			t.Fatalf("got %q, %v, want %q", got, err, want)
		}
	}
}

func TestDecodedRejectsUnreadableCodingAndBadData(t *testing.T) {
	r := domain.Response{Headers: http.Header{"Content-Encoding": {"br"}}, Body: []byte{1, 2}}
	if _, err := r.Decoded(); !errors.Is(err, domain.ErrUnreadableEncoding) {
		t.Fatalf("br: %v", err)
	}
	r.Headers.Set("Content-Encoding", "gzip")
	if _, err := r.Decoded(); err == nil {
		t.Fatal("corrupt gzip must fail")
	}
}

func TestDecodedCapsExpansion(t *testing.T) {
	big := gzipped(t, string(make([]byte, domain.MaxDecodedBody+1)))
	r := domain.Response{Headers: http.Header{"Content-Encoding": {"gzip"}}, Body: big}
	if _, err := r.Decoded(); err == nil {
		t.Fatal("want an error beyond the cap")
	}
}

func TestReadableAcceptEncoding(t *testing.T) {
	for in, want := range map[string]string{
		"gzip, deflate, br, zstd": "gzip, deflate",
		"br;q=1.0, GZIP;q=0.5":    "GZIP;q=0.5",
		"br, zstd":                "",
		"identity":                "identity",
		"":                        "",
	} {
		if got := domain.ReadableAcceptEncoding([]string{in}); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestScrubberLeavesCompressedBytesAndChecksThem(t *testing.T) {
	s := domain.NewScrubber(nil)
	clean := gzipped(t, `{"text":"hi"}`)
	tape := domain.Tape{Response: domain.Response{
		Headers: http.Header{"Content-Encoding": {"gzip"}}, Body: clean,
	}}
	if got := s.Tape(tape).Response.Body; !bytes.Equal(got, clean) {
		t.Fatal("scrubbing must not touch compressed bytes")
	}
	if err := s.CheckEncoded(tape); err != nil {
		t.Fatalf("clean body: %v", err)
	}
	if leaks := s.Leaks(tape); len(leaks) != 0 {
		t.Fatalf("clean body leaks: %v", leaks)
	}

	tape.Response.Body = gzipped(t, `{"text":"`+seedOpenAI+`"}`)
	if err := s.CheckEncoded(tape); !errors.Is(err, domain.ErrEncodedSecret) {
		t.Fatalf("secret in gzip: %v", err)
	}
	if leaks := s.Leaks(tape); len(leaks) != 1 || leaks[0] != "response body (decoded)" {
		t.Fatalf("leaks: %v", leaks)
	}

	tape.Response.Body = []byte("not gzip")
	if leaks := s.Leaks(tape); len(leaks) != 1 {
		t.Fatalf("undecodable body must be a finding: %v", leaks)
	}
}

func TestCheckEncodedFindsEchoedRedactedText(t *testing.T) {
	rules, err := domain.ParseRedactRules([]string{`messages.*.content=\S+@\S+`})
	if err != nil {
		t.Fatal(err)
	}
	s := domain.NewScrubber(nil).WithRedaction(rules)
	tape := domain.Tape{
		Request: domain.Request{Body: []byte(`{"messages":[{"content":"ada@example.com"}]}`)},
		Response: domain.Response{
			Headers: http.Header{"Content-Encoding": {"gzip"}},
			Body:    gzipped(t, `{"text":"hello ada@example.com"}`),
		},
	}
	if err := s.CheckEncoded(tape); !errors.Is(err, domain.ErrEncodedSecret) {
		t.Fatalf("echoed email: %v", err)
	}
}
