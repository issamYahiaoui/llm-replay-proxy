// Package playground runs Tape's replay mode on bundled tapes for the browser
// playground. It is a transport like the CLI: it builds the same proxy and
// HTTP handler the binary serves, sends one request through them, and returns
// every chunk the handler wrote with the wait replay chose before it. Nothing
// it is given is stored or logged.
package playground

import (
	"bytes"
	"context"
	"embed"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/adapters/memstore"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/api"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/application"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/domain"
)

// Input limits. The playground runs in a visitor's browser tab, so these
// keep a pasted request small and a replay short.
const (
	MaxBodyBytes    = 64 << 10
	MaxPathBytes    = 2048
	MaxHeaders      = 32
	MaxIgnored      = 32
	MaxTimingFactor = 10
)

//go:embed tapes/*.json
var tapeFiles embed.FS

// Input is one request to replay.
type Input struct {
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
	// Timing is "instant", "original" or "scaled:<factor>".
	Timing string `json:"timing"`
	// Ignore lists body fields left out of matching; nil means the defaults.
	Ignore []string `json:"ignore"`
}

// Chunk is one write the handler made, after waiting WaitMS.
type Chunk struct {
	WaitMS float64 `json:"wait_ms"`
	Data   string  `json:"data"`
}

// Output is what the proxy answered.
type Output struct {
	Status       int           `json:"status"`
	Headers      http.Header   `json:"headers"`
	HeaderWaitMS float64       `json:"header_wait_ms"`
	Chunks       []Chunk       `json:"chunks"`
	Tape         string        `json:"tape,omitempty"`
	ChunkExact   bool          `json:"chunk_exact"`
	Report       domain.Report `json:"report"`
	ReportText   string        `json:"report_text"`
	// Error is set when the input was rejected before reaching the proxy.
	Error string `json:"error,omitempty"`
}

// TapeInfo describes a bundled tape.
type TapeInfo struct {
	Name     string `json:"name"`
	Method   string `json:"method"`
	Path     string `json:"path"`
	Streamed bool   `json:"streamed"`
	Chunks   int    `json:"chunks"`
	File     string `json:"file"`
}

var bundled = sync.OnceValues(loadTapes)

func loadTapes() ([]domain.Tape, error) {
	entries, err := tapeFiles.ReadDir("tapes")
	if err != nil {
		return nil, err
	}
	tapes := make([]domain.Tape, 0, len(entries))
	for _, e := range entries {
		data, err := tapeFiles.ReadFile(path.Join("tapes", e.Name()))
		if err != nil {
			return nil, err
		}
		t, err := domain.Decode(strings.TrimSuffix(e.Name(), ".json"), data)
		if err != nil {
			return nil, err
		}
		tapes = append(tapes, t)
	}
	sort.Slice(tapes, func(i, j int) bool { return tapes[i].Name < tapes[j].Name })
	return tapes, nil
}

// Tapes lists the bundled tapes with their file contents.
func Tapes() ([]TapeInfo, error) {
	tapes, err := bundled()
	if err != nil {
		return nil, err
	}
	out := make([]TapeInfo, len(tapes))
	for i, t := range tapes {
		file, err := tapeFiles.ReadFile(path.Join("tapes", t.Name+".json"))
		if err != nil {
			return nil, err
		}
		out[i] = TapeInfo{
			Name: t.Name, Method: t.Request.Method, Path: t.Request.Path,
			Streamed: t.Response.Streamed(), Chunks: len(t.Response.Chunks), File: string(file),
		}
	}
	return out, nil
}

// Replay sends one request through a replay-mode proxy over the bundled tapes.
func Replay(in Input) Output {
	req, timing, err := in.validate()
	if err != nil {
		return Output{Error: err.Error()}
	}
	tapes, err := bundled()
	if err != nil {
		return Output{Error: fmt.Sprintf("bundled tapes: %v", err)}
	}
	ignore := in.Ignore
	if ignore == nil {
		ignore = domain.DefaultIgnoredFields
	}
	sleeper := &waitRecorder{}
	proxy := application.New(application.Config{
		Mode:          application.ModeReplay,
		Store:         memstore.New(tapes...),
		IgnoredFields: ignore,
		Timing:        timing,
		Sleeper:       sleeper,
	})
	if _, err := proxy.Load(context.Background()); err != nil {
		return Output{Error: err.Error()}
	}
	w := &chunkRecorder{header: http.Header{}, waits: sleeper}
	api.New(proxy, slog.New(slog.DiscardHandler)).ServeHTTP(w, req)

	rep := proxy.Report()
	out := Output{
		Status: w.status, Headers: w.header, HeaderWaitMS: w.headerWaitMS,
		Chunks: w.chunks, Report: rep, ReportText: rep.Text(),
	}
	for name := range rep.Used {
		out.Tape = name
	}
	if t, ok := find(tapes, out.Tape); ok {
		out.ChunkExact = sameChunks(t.Response, w.chunks)
	}
	return out
}

func (in Input) validate() (*http.Request, domain.Timing, error) {
	method := strings.ToUpper(strings.TrimSpace(in.Method))
	if method == "" {
		method = http.MethodPost
	}
	switch {
	case !strings.HasPrefix(in.Path, "/"):
		return nil, nil, fmt.Errorf("path must start with /, got %q", in.Path)
	case len(in.Path) > MaxPathBytes:
		return nil, nil, fmt.Errorf("path is longer than %d bytes", MaxPathBytes)
	case len(in.Body) > MaxBodyBytes:
		return nil, nil, fmt.Errorf("body is %d bytes; the playground accepts up to %d", len(in.Body), MaxBodyBytes)
	case len(in.Headers) > MaxHeaders:
		return nil, nil, fmt.Errorf("%d headers; the playground accepts up to %d", len(in.Headers), MaxHeaders)
	case len(in.Ignore) > MaxIgnored:
		return nil, nil, fmt.Errorf("%d ignored fields; the playground accepts up to %d", len(in.Ignore), MaxIgnored)
	case strings.HasPrefix(in.Path, api.ControlPrefix):
		return nil, nil, fmt.Errorf("%s endpoints are not proxied; the playground shows the report below", api.ControlPrefix)
	}
	timing, err := domain.ParseTiming(in.Timing)
	if err != nil {
		return nil, nil, err
	}
	if f, ok := scaleFactor(timing); ok && f > MaxTimingFactor {
		return nil, nil, fmt.Errorf("timing %s: the playground allows a factor up to %d", timing, MaxTimingFactor)
	}
	req, err := http.NewRequest(method, "http://playground"+in.Path, strings.NewReader(in.Body))
	if err != nil {
		return nil, nil, fmt.Errorf("request: %w", err)
	}
	for k, v := range in.Headers {
		req.Header.Set(k, v)
	}
	return req, timing, nil
}

// scaleFactor reads the factor back from a timing's name.
func scaleFactor(t domain.Timing) (float64, bool) {
	var f float64
	if _, err := fmt.Sscanf(t.String(), "scaled:%g", &f); err != nil {
		return 0, false
	}
	return f, true
}

func find(tapes []domain.Tape, name string) (domain.Tape, bool) {
	for _, t := range tapes {
		if t.Name == name {
			return t, true
		}
	}
	return domain.Tape{}, false
}

// sameChunks reports whether the writes match the tape byte for byte: one
// write per recorded chunk for a stream, the whole body otherwise.
func sameChunks(r domain.Response, got []Chunk) bool {
	if !r.Streamed() {
		var all []byte
		for _, c := range got {
			all = append(all, c.Data...)
		}
		return bytes.Equal(all, r.Body)
	}
	if len(got) != len(r.Chunks) {
		return false
	}
	for i, c := range r.Chunks {
		if got[i].Data != string(c.Data) {
			return false
		}
	}
	return true
}

// waitRecorder is the proxy's Sleeper: it adds up the waits replay asks for
// instead of sleeping, so the page can play them back.
type waitRecorder struct{ pending time.Duration }

func (s *waitRecorder) Sleep(ctx context.Context, d time.Duration) error {
	s.pending += max(d, 0)
	return ctx.Err()
}

func (s *waitRecorder) take() float64 {
	d := s.pending
	s.pending = 0
	return float64(d.Microseconds()) / 1000
}

// chunkRecorder is the http.ResponseWriter: every Write is one chunk.
type chunkRecorder struct {
	header       http.Header
	status       int
	headerWaitMS float64
	chunks       []Chunk
	waits        *waitRecorder
}

func (w *chunkRecorder) Header() http.Header { return w.header }

func (w *chunkRecorder) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
		w.headerWaitMS = w.waits.take()
	}
}

func (w *chunkRecorder) Write(p []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	w.chunks = append(w.chunks, Chunk{WaitMS: w.waits.take(), Data: string(p)})
	return len(p), nil
}

// Flush is a no-op: each Write is already its own chunk.
func (w *chunkRecorder) Flush() {}

var (
	_ http.Flusher = (*chunkRecorder)(nil)
	_ io.Writer    = (*chunkRecorder)(nil)
)
