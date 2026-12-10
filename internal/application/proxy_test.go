package application_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/application"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/domain"
)

type memStore struct {
	mu    sync.Mutex
	tapes map[string]domain.Tape
}

func newMemStore() *memStore { return &memStore{tapes: map[string]domain.Tape{}} }

func (m *memStore) List(context.Context) ([]domain.Tape, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.Tape
	for _, t := range m.tapes {
		out = append(out, t)
	}
	return out, nil
}

func (m *memStore) Save(_ context.Context, t domain.Tape) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tapes[t.Name] = t
	return nil
}

func (m *memStore) Location() string { return "mem" }

// chunkReader returns one scripted chunk per Read, like a network stream.
type chunkReader struct{ chunks [][]byte }

func (c *chunkReader) Read(p []byte) (int, error) {
	if len(c.chunks) == 0 {
		return 0, io.EOF
	}
	n := copy(p, c.chunks[0])
	c.chunks = c.chunks[1:]
	return n, nil
}

func (c *chunkReader) Close() error { return nil }

// fakeUpstream answers every request with scripted chunks.
type fakeUpstream struct {
	chunks   []string
	stream   bool
	calls    int
	lastAuth string
	body     func(call int) string
}

func (f *fakeUpstream) Send(_ context.Context, r domain.Request) (*application.UpstreamResponse, error) {
	f.calls++
	f.lastAuth = r.Headers.Get("Authorization")
	if !f.stream {
		return &application.UpstreamResponse{Status: 200, Headers: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(f.body(f.calls)))}, nil
	}
	cs := make([][]byte, len(f.chunks))
	for i, c := range f.chunks {
		cs[i] = []byte(c)
	}
	return &application.UpstreamResponse{Status: 200, Headers: http.Header{"Content-Type": {"text/event-stream"}, "Content-Length": {"999"}},
		Body: &chunkReader{chunks: cs}}, nil
}

type captureSink struct {
	status  int
	headers http.Header
	writes  [][]byte
}

func (c *captureSink) Start(status int, h http.Header) { c.status, c.headers = status, h }
func (c *captureSink) Write(p []byte) error {
	c.writes = append(c.writes, append([]byte(nil), p...))
	return nil
}

// stepClock advances 5ms on every reading.
type stepClock struct{ t time.Time }

func (c *stepClock) Now() time.Time { c.t = c.t.Add(5 * time.Millisecond); return c.t }

type recordingSleeper struct{ waits []time.Duration }

func (r *recordingSleeper) Sleep(_ context.Context, d time.Duration) error {
	r.waits = append(r.waits, d)
	return nil
}

var streamChunks = []string{
	"data: {\"delta\":\"Hel\"}\n\n",
	"data: {\"delta\":\"lo\"}\n\ndata: {\"del",
	"ta\":\"!\"}\n\n",
	"data: [DONE]\n\n",
}

func chatRequest(model string) domain.Request {
	return domain.Request{
		Method: "POST", Path: "/v1/chat/completions",
		Headers: http.Header{"Authorization": {"Bearer sk-test-SEEDED-0123456789abcdef"}, "Content-Type": {"application/json"}},
		Body:    []byte(`{"model":"` + model + `","stream":true,"messages":[{"role":"user","content":"hi"}]}`),
	}
}

func TestRecordThenReplayKeepsChunkBoundaries(t *testing.T) {
	store := newMemStore()
	up := &fakeUpstream{chunks: streamChunks, stream: true}
	rec := application.New(application.Config{Mode: application.ModeRecord, Upstream: up, Store: store, Clock: &stepClock{}})

	live := &captureSink{}
	if err := rec.Handle(context.Background(), chatRequest("m"), live); err != nil {
		t.Fatal(err)
	}
	if up.lastAuth == "" {
		t.Fatal("record mode must forward the API key upstream")
	}
	assertWrites(t, "record", live.writes, streamChunks)
	if live.headers.Get("Content-Length") != "" {
		t.Error("hop and length headers must not be forwarded")
	}

	sleeper := &recordingSleeper{}
	rep := application.New(application.Config{Mode: application.ModeReplay, Store: store, Timing: domain.Original(), Sleeper: sleeper})
	if _, err := rep.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	replayed := &captureSink{}
	if err := rep.Handle(context.Background(), chatRequest("m"), replayed); err != nil {
		t.Fatal(err)
	}
	assertWrites(t, "replay", replayed.writes, streamChunks)
	if replayed.status != 200 || replayed.headers.Get("X-Tape-Replay") != "1" {
		t.Errorf("status %d headers %v", replayed.status, replayed.headers)
	}
	// stepClock: latency 5ms, then 5ms between each chunk.
	if len(sleeper.waits) != len(streamChunks)+1 || sleeper.waits[0] != 5*time.Millisecond || sleeper.waits[1] != 5*time.Millisecond {
		t.Errorf("original timing waits: %v", sleeper.waits)
	}
	r := rep.Report()
	if len(r.Used) != 1 || len(r.Unused) != 0 || !r.OK() {
		t.Errorf("report: %+v", r)
	}
}

func assertWrites(t *testing.T, label string, got [][]byte, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: %d writes, want %d: %q", label, len(got), len(want), got)
	}
	for i := range want {
		if !bytes.Equal(got[i], []byte(want[i])) {
			t.Errorf("%s chunk %d: got %q want %q", label, i, got[i], want[i])
		}
	}
}

func TestRecordedTapeHasNoSecret(t *testing.T) {
	store := newMemStore()
	rec := application.New(application.Config{Mode: application.ModeRecord, Upstream: &fakeUpstream{chunks: streamChunks, stream: true}, Store: store})
	if err := rec.Handle(context.Background(), chatRequest("m"), &captureSink{}); err != nil {
		t.Fatal(err)
	}
	tapes, _ := store.List(context.Background())
	enc, _ := domain.Encode(tapes[0])
	if strings.Contains(string(enc), "SEEDED") {
		t.Fatalf("secret in tape:\n%s", enc)
	}
}

func TestRepeatedRequestsReplayInSequence(t *testing.T) {
	store := newMemStore()
	up := &fakeUpstream{body: func(call int) string { return `{"n":` + string(rune('0'+call)) + `}` }}
	rec := application.New(application.Config{Mode: application.ModeRecord, Upstream: up, Store: store})
	req := domain.Request{Method: "POST", Path: "/v1/x", Body: []byte(`{"a":1}`)}
	for range 2 {
		if err := rec.Handle(context.Background(), req, &captureSink{}); err != nil {
			t.Fatal(err)
		}
	}
	rep := application.New(application.Config{Mode: application.ModeReplay, Store: store})
	if _, err := rep.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	var got []string
	for range 3 {
		s := &captureSink{}
		if err := rep.Handle(context.Background(), req, s); err != nil {
			t.Fatal(err)
		}
		got = append(got, string(bytes.Join(s.writes, nil)))
	}
	want := []string{`{"n":1}`, `{"n":2}`, `{"n":2}`}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("call %d: got %s want %s", i, got[i], want[i])
		}
	}
}

func TestReplayMissFailsWithDiffAgainstNearestTape(t *testing.T) {
	store := newMemStore()
	rec := application.New(application.Config{Mode: application.ModeRecord, Upstream: &fakeUpstream{chunks: streamChunks, stream: true}, Store: store})
	_ = rec.Handle(context.Background(), chatRequest("model-a"), &captureSink{})

	rep := application.New(application.Config{Mode: application.ModeReplay, Store: store})
	if _, err := rep.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	err := rep.Handle(context.Background(), chatRequest("model-b"), &captureSink{})
	var miss *application.NoTapeError
	if !errors.As(err, &miss) {
		t.Fatalf("want NoTapeError, got %v", err)
	}
	msg := err.Error()
	for _, want := range []string{"no tape matches POST /v1/chat/completions", "nearest tape: post-v1-chat-completions-", `-   "model": "model-a",`, `+   "model": "model-b",`} {
		if !strings.Contains(msg, want) {
			t.Errorf("error missing %q:\n%s", want, msg)
		}
	}
	r := rep.Report()
	if r.OK() || len(r.Missing) != 1 || len(r.Unused) != 1 {
		t.Errorf("report: %+v", r)
	}
}

func TestPassthroughDoesNotRecord(t *testing.T) {
	store := newMemStore()
	p := application.New(application.Config{Mode: application.ModePassthrough, Upstream: &fakeUpstream{chunks: streamChunks, stream: true}, Store: store})
	sink := &captureSink{}
	if err := p.Handle(context.Background(), chatRequest("m"), sink); err != nil {
		t.Fatal(err)
	}
	assertWrites(t, "passthrough", sink.writes, streamChunks)
	if tapes, _ := store.List(context.Background()); len(tapes) != 0 {
		t.Fatalf("passthrough saved %d tapes", len(tapes))
	}
}

func TestParseMode(t *testing.T) {
	if m, err := application.ParseMode(" Record "); err != nil || m != application.ModeRecord {
		t.Fatalf("got %v %v", m, err)
	}
	if m, err := application.ParseMode("record-missing"); err != nil || m != application.ModeRecordMissing {
		t.Fatalf("got %v %v", m, err)
	}
	if _, err := application.ParseMode("rewind"); err == nil {
		t.Fatal("want error")
	}
}

func TestRecordMissingReplaysHitsAndRecordsOnlyMisses(t *testing.T) {
	store := newMemStore()
	up := &fakeUpstream{body: func(call int) string { return `{"n":` + string(rune('0'+call)) + `}` }}
	rec := application.New(application.Config{Mode: application.ModeRecord, Upstream: up, Store: store})
	taped := domain.Request{Method: "POST", Path: "/v1/x", Body: []byte(`{"a":1}`)}
	unusedReq := domain.Request{Method: "POST", Path: "/v1/x", Body: []byte(`{"a":9}`)}
	for _, r := range []domain.Request{taped, unusedReq} {
		if err := rec.Handle(context.Background(), r, &captureSink{}); err != nil {
			t.Fatal(err)
		}
	}

	up.calls = 0
	p := application.New(application.Config{Mode: application.ModeRecordMissing, Upstream: up, Store: store})
	if _, err := p.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	untaped := domain.Request{Method: "POST", Path: "/v1/x", Body: []byte(`{"a":2}`)}
	var got []string
	for _, r := range []domain.Request{taped, untaped, untaped} {
		s := &captureSink{}
		if err := p.Handle(context.Background(), r, s); err != nil {
			t.Fatal(err)
		}
		got = append(got, string(bytes.Join(s.writes, nil)))
	}
	want := []string{`{"n":1}`, `{"n":1}`, `{"n":1}`}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("call %d: got %s want %s", i, got[i], want[i])
		}
	}
	if up.calls != 1 {
		t.Errorf("upstream calls: %d, want 1", up.calls)
	}
	if tapes, _ := store.List(context.Background()); len(tapes) != 3 {
		t.Errorf("tapes: %d, want 3", len(tapes))
	}
	r := p.Report()
	if r.Mode != "record-missing" || len(r.Recorded) != 1 || len(r.Unused) != 1 || !r.OK() {
		t.Errorf("report: %+v", r)
	}
	if r.Used[r.Recorded[0]] != 1 {
		t.Errorf("the repeat should replay the new tape: used %v", r.Used)
	}
}

func TestRecordMissingNeverOverwritesALoadedTape(t *testing.T) {
	store := newMemStore()
	m := domain.NewMatcher(nil)
	req := domain.Request{Method: "POST", Path: "/v1/x", Body: []byte(`{"a":1}`)}
	// A tape named under an older --ignore setting can carry the name a new
	// recording of req would get, while holding a different request.
	old := domain.Tape{Name: m.TapeName(req, 1), Sequence: 1,
		Request:  domain.Request{Method: "POST", Path: "/v1/x", Body: []byte(`{"a":1,"user":"u"}`)},
		Response: domain.Response{Status: 200, Body: []byte(`{"old":true}`)}}
	_ = store.Save(context.Background(), old)

	p := application.New(application.Config{Mode: application.ModeRecordMissing, Store: store,
		Upstream: &fakeUpstream{body: func(int) string { return `{"new":true}` }}})
	if _, err := p.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := p.Handle(context.Background(), req, &captureSink{}); err != nil {
		t.Fatal(err)
	}
	if r := p.Report(); len(r.Recorded) != 1 || r.Recorded[0] != m.TapeName(req, 2) {
		t.Errorf("recorded %v, want %s", r.Recorded, m.TapeName(req, 2))
	}
	tapes, _ := store.List(context.Background())
	if len(tapes) != 2 || string(store.tapes[old.Name].Response.Body) != `{"old":true}` {
		t.Errorf("loaded tape overwritten: %d tapes", len(tapes))
	}
}

func TestRedactedEmailNeverReachesATapeAndStillReplays(t *testing.T) {
	const email = "jane.doe+seed@example.com"
	rules, err := domain.ParseRedactRules([]string{`messages.*.content=[\w.+-]+@[\w-]+\.[\w.]+`})
	if err != nil {
		t.Fatal(err)
	}
	req := func() domain.Request {
		return domain.Request{Method: "POST", Path: "/v1/chat/completions",
			Headers: http.Header{"Content-Type": {"application/json"}},
			Body:    []byte(`{"model":"m","messages":[{"role":"user","content":"email ` + email + ` please"}]}`)}
	}
	echo := []string{"data: {\"delta\":\"Done: " + email + "\"}\n\n", "data: [DONE]\n\n"}
	store := newMemStore()
	up := &fakeUpstream{chunks: echo, stream: true}
	rec := application.New(application.Config{Mode: application.ModeRecord, Upstream: up, Store: store, RedactRules: rules})
	live := &captureSink{}
	if err := rec.Handle(context.Background(), req(), live); err != nil {
		t.Fatal(err)
	}
	assertWrites(t, "record keeps the live answer", live.writes, echo)
	tapes, _ := store.List(context.Background())
	enc, _ := domain.Encode(tapes[0])
	if len(tapes) != 1 || strings.Contains(string(enc), "jane.doe") {
		t.Fatalf("email on tape:\n%s", enc)
	}

	rep := application.New(application.Config{Mode: application.ModeReplay, Store: store, RedactRules: rules})
	if _, err := rep.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := rep.Handle(context.Background(), req(), &captureSink{}); err != nil {
		t.Fatalf("redacted request must replay: %v", err)
	}
	other := req()
	other.Body = []byte(strings.Replace(string(other.Body), email, "someone@else.org", 1))
	if err := rep.Handle(context.Background(), other, &captureSink{}); err != nil {
		t.Fatalf("any address matches the redacted tape: %v", err)
	}
	other.Body = []byte(strings.Replace(string(other.Body), "please", "now", 1))
	var miss *application.NoTapeError
	if err := rep.Handle(context.Background(), other, &captureSink{}); !errors.As(err, &miss) || strings.Contains(err.Error(), "else.org") {
		t.Fatalf("a changed prompt still misses, and the diff shows no address: %v", err)
	}
}
