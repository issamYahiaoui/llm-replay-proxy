package api_test

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/adapters/filestore"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/adapters/upstream"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/api"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/application"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/domain"
)

// gzipStream answers with a gzip-compressed event stream, flushing after
// each event, when the request accepts gzip; otherwise with plain events.
func gzipStream(events ...string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		var out io.Writer = w
		var zw *gzip.Writer
		if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			w.Header().Set("Content-Encoding", "gzip")
			zw = gzip.NewWriter(w)
			out = zw
		}
		f := w.(http.Flusher)
		for _, ev := range events {
			_, _ = fmt.Fprintf(out, "data: %s\n\n", ev)
			if zw != nil {
				_ = zw.Flush()
			}
			f.Flush()
			time.Sleep(15 * time.Millisecond)
		}
		if zw != nil {
			_ = zw.Close()
		}
	})
}

func startEncodingProxy(t *testing.T, mode application.Mode, dir, upstreamURL string, keep bool) *httptest.Server {
	t.Helper()
	cfg := application.Config{Mode: mode, Store: filestore.New(dir), Timing: domain.Original()}
	if upstreamURL != "" {
		var opts []upstream.Option
		if keep {
			opts = append(opts, upstream.KeepEncoding())
		}
		up, err := upstream.New(upstreamURL, opts...)
		if err != nil {
			t.Fatal(err)
		}
		cfg.Upstream = up
	}
	p := application.New(cfg)
	if mode.UsesTapes() {
		if _, err := p.Load(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	srv := httptest.NewServer(api.New(p, slog.New(slog.NewTextHandler(io.Discard, nil))))
	t.Cleanup(srv.Close)
	return srv
}

// postGzip sets Accept-Encoding itself, so Go's client hands back the
// compressed bytes instead of decompressing them.
func postGzip(t *testing.T, url string) *http.Response {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, url+"/v1/chat/completions", strings.NewReader(chatBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

// TestKeepEncodingReplaysIdenticalCompressedBytes records a gzip event
// stream with --keep-encoding and replays the same compressed bytes, chunk
// by chunk, with the same Content-Encoding.
func TestKeepEncodingReplaysIdenticalCompressedBytes(t *testing.T) {
	fake := httptest.NewServer(gzipStream("one", "two", "three", "four"))
	defer fake.Close()
	dir := t.TempDir()

	recorder := startEncodingProxy(t, application.ModeRecord, dir, fake.URL, true)
	resp := postGzip(t, recorder.URL)
	if resp.Header.Get("Content-Encoding") != "gzip" {
		t.Fatalf("record: Content-Encoding %q", resp.Header.Get("Content-Encoding"))
	}
	recorded := readChunks(t, resp)
	if len(recorded) < 2 {
		t.Fatalf("want several compressed chunks, got %d", len(recorded))
	}

	tapes, err := filestore.New(dir).List(t.Context())
	if err != nil || len(tapes) != 1 {
		t.Fatalf("tapes: %d, %v", len(tapes), err)
	}
	var onTape []string
	for _, c := range tapes[0].Response.Chunks {
		onTape = append(onTape, string(c.Data))
	}
	assertSame(t, "tape vs record", onTape, recorded)
	plain, err := tapes[0].Response.Decoded()
	if err != nil || !bytes.Contains(plain, []byte("data: four")) {
		t.Fatalf("decoded tape: %q, %v", plain, err)
	}

	replayer := startEncodingProxy(t, application.ModeReplay, dir, "", false)
	resp = postGzip(t, replayer.URL)
	if resp.Header.Get("Content-Encoding") != "gzip" {
		t.Fatalf("replay: Content-Encoding %q", resp.Header.Get("Content-Encoding"))
	}
	assertSame(t, "replay vs tape", readChunks(t, resp), onTape)
}

func TestWithoutKeepEncodingTheTapeIsPlain(t *testing.T) {
	fake := httptest.NewServer(gzipStream("one", "two"))
	defer fake.Close()
	dir := t.TempDir()
	recorder := startEncodingProxy(t, application.ModeRecord, dir, fake.URL, false)
	_ = readChunks(t, postGzip(t, recorder.URL))
	tapes, err := filestore.New(dir).List(t.Context())
	if err != nil || len(tapes) != 1 {
		t.Fatalf("tapes: %d, %v", len(tapes), err)
	}
	if tapes[0].Response.Encoded() || !bytes.Contains(tapes[0].Response.Bytes(), []byte("data: two")) {
		t.Fatalf("want a plain tape, got %q", tapes[0].Response.Bytes())
	}
}

func TestKeepEncodingNeverSavesACompressedSecret(t *testing.T) {
	fake := httptest.NewServer(gzipStream("leaked " + seededKey))
	defer fake.Close()
	dir := t.TempDir()
	recorder := startEncodingProxy(t, application.ModeRecord, dir, fake.URL, true)
	_ = readChunks(t, postGzip(t, recorder.URL))
	tapes, err := filestore.New(dir).List(t.Context())
	if err != nil || len(tapes) != 0 {
		t.Fatalf("want no tape, got %d, %v", len(tapes), err)
	}
}
