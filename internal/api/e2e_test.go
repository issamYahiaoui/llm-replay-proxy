package api_test

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/adapters/filestore"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/adapters/upstream"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/api"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/application"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/domain"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/fakellm"
)

const seededKey = "sk-proj-SEEDEDe2eKEY0123456789abcdefgh"

func startProxy(t *testing.T, mode application.Mode, dir, upstreamURL string, timing domain.Timing) *httptest.Server {
	t.Helper()
	cfg := application.Config{Mode: mode, Store: filestore.New(dir), Timing: timing}
	if upstreamURL != "" {
		up, err := upstream.New(upstreamURL)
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

// readChunks returns the body as the client received it, one entry per Read.
func readChunks(t *testing.T, resp *http.Response) []string {
	t.Helper()
	defer func() { _ = resp.Body.Close() }()
	var out []string
	buf := make([]byte, 64*1024)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			out = append(out, string(buf[:n]))
		}
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}

func post(t *testing.T, url, path, body string) *http.Response {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, url+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+seededKey)
	req.Header.Set("X-Api-Key", seededKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

const chatBody = `{"model":"gpt-test","stream":true,"messages":[{"role":"user","content":"What does Tape do?"}]}`

// TestStreamReplaysWithIdenticalChunkBoundaries is the spec's first
// acceptance check: record a stream, replay it, byte-compare every chunk.
func TestStreamReplaysWithIdenticalChunkBoundaries(t *testing.T) {
	for _, tc := range []struct{ name, path string }{
		{"openai", "/v1/chat/completions"},
		{"anthropic", "/v1/messages"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := httptest.NewServer(fakellm.Server{ChunkDelay: 15 * time.Millisecond, Words: 6})
			defer fake.Close()
			dir := t.TempDir()

			direct := readChunks(t, post(t, fake.URL, tc.path, chatBody))
			recorder := startProxy(t, application.ModeRecord, dir, fake.URL, nil)
			recorded := readChunks(t, post(t, recorder.URL, tc.path, chatBody))
			assertSame(t, "record vs direct", recorded, direct)

			tapes, err := filestore.New(dir).List(t.Context())
			if err != nil || len(tapes) != 1 {
				t.Fatalf("tapes: %d, %v", len(tapes), err)
			}
			var onTape []string
			for _, c := range tapes[0].Response.Chunks {
				onTape = append(onTape, string(c.Data))
			}
			assertSame(t, "tape vs direct", onTape, direct)

			replayer := startProxy(t, application.ModeReplay, dir, "", domain.Original())
			replayed := readChunks(t, post(t, replayer.URL, tc.path, chatBody))
			assertSame(t, "replay vs tape", replayed, onTape)
		})
	}
}

func assertSame(t *testing.T, label string, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: %d chunks, want %d\ngot:  %q\nwant: %q", label, len(got), len(want), got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%s: chunk %d differs\ngot:  %q\nwant: %q", label, i, got[i], want[i])
		}
	}
}

func TestNoTapeContainsASeededSecret(t *testing.T) {
	fake := httptest.NewServer(fakellm.Server{Words: 3})
	defer fake.Close()
	dir := t.TempDir()
	rec := startProxy(t, application.ModeRecord, dir, fake.URL, nil)
	_ = readChunks(t, post(t, rec.URL, "/v1/chat/completions", chatBody))
	_ = readChunks(t, post(t, rec.URL, "/v1/chat/completions?key="+seededKey, `{"model":"gpt-test"}`))
	_ = readChunks(t, post(t, rec.URL, "/v1/messages", chatBody))

	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	if len(files) != 3 {
		t.Fatalf("want 3 tapes, got %d", len(files))
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "SEEDED") || strings.Contains(string(data), seededKey) {
			t.Errorf("%s contains the seeded key:\n%s", f, data)
		}
	}
}

func TestReplayMissReturns404WithDiff(t *testing.T) {
	fake := httptest.NewServer(fakellm.Server{Words: 2})
	defer fake.Close()
	dir := t.TempDir()
	rec := startProxy(t, application.ModeRecord, dir, fake.URL, nil)
	_ = readChunks(t, post(t, rec.URL, "/v1/chat/completions", chatBody))

	rep := startProxy(t, application.ModeReplay, dir, "", nil)
	resp := post(t, rep.URL, "/v1/chat/completions", strings.Replace(chatBody, "gpt-test", "gpt-other", 1))
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status %d", resp.StatusCode)
	}
	var body struct {
		Error struct{ Type, Message string } `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Type != "tape_no_match" || !strings.Contains(body.Error.Message, `+   "model": "gpt-other",`) {
		t.Fatalf("error body: %+v", body)
	}

	report, err := http.Get(rep.URL + api.ControlPrefix + "report?format=text")
	if err != nil {
		t.Fatal(err)
	}
	txt, _ := io.ReadAll(report.Body)
	_ = report.Body.Close()
	if !strings.Contains(string(txt), "missing   1") || !strings.Contains(string(txt), "unused    1") {
		t.Fatalf("report:\n%s", txt)
	}
}

func TestHealthAndUpstreamFailure(t *testing.T) {
	p := startProxy(t, application.ModePassthrough, t.TempDir(), "http://127.0.0.1:1", nil)
	resp, err := http.Get(p.URL + api.ControlPrefix + "health")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("health: %v %v", resp, err)
	}
	_ = resp.Body.Close()
	bad := post(t, p.URL, "/v1/x", "{}")
	_ = bad.Body.Close()
	if bad.StatusCode != http.StatusBadGateway {
		t.Fatalf("unreachable upstream: status %d", bad.StatusCode)
	}
}

// TestRecordMissingCallsUpstreamOnlyForTheUntapedRequest is the backlog
// acceptance check for record-missing: one taped and one untaped request make
// exactly one upstream call and write exactly one new tape.
func TestRecordMissingCallsUpstreamOnlyForTheUntapedRequest(t *testing.T) {
	var calls atomic.Int32
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fakellm.Server{Words: 4}.ServeHTTP(w, r)
	}))
	defer fake.Close()
	dir := t.TempDir()

	taped := `{"model":"gpt-test","stream":true,"messages":[{"role":"user","content":"taped"}]}`
	untaped := `{"model":"gpt-test","stream":true,"messages":[{"role":"user","content":"untaped"}]}`
	recorder := startProxy(t, application.ModeRecord, dir, fake.URL, nil)
	wantTaped := readChunks(t, post(t, recorder.URL, "/v1/chat/completions", taped))
	before := tapeFiles(t, dir)
	calls.Store(0)

	proxy := startProxy(t, application.ModeRecordMissing, dir, fake.URL, nil)
	gotTaped := readChunks(t, post(t, proxy.URL, "/v1/chat/completions", taped))
	// Chunk boundaries are covered above; here the bytes and the call count matter.
	if strings.Join(gotTaped, "") != strings.Join(wantTaped, "") {
		t.Errorf("taped request: got %q want %q", gotTaped, wantTaped)
	}
	first := readChunks(t, post(t, proxy.URL, "/v1/chat/completions", untaped))
	again := readChunks(t, post(t, proxy.URL, "/v1/chat/completions", untaped))
	if strings.Join(again, "") != strings.Join(first, "") {
		t.Errorf("repeat of the recorded miss: got %q want %q", again, first)
	}

	if n := calls.Load(); n != 1 {
		t.Errorf("upstream calls: %d, want 1", n)
	}
	after := tapeFiles(t, dir)
	if len(after) != len(before)+1 {
		t.Fatalf("tapes before %v, after %v: want exactly one new tape", before, after)
	}
	for name, data := range before {
		if after[name] != data {
			t.Errorf("existing tape %s was rewritten", name)
		}
	}
	for name, data := range after {
		if _, old := before[name]; !old && strings.Contains(data, seededKey) {
			t.Errorf("new tape %s holds the seeded key", name)
		}
	}
}

// tapeFiles maps each tape file in dir to its contents.
func tapeFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out[e.Name()] = string(data)
	}
	return out
}

// TestScopesReplayTheirOwnAnswers is the acceptance check for X-Tape-Scope:
// two scopes record different answers to the same request, and each replays
// its own. The header never reaches the upstream or a tape.
func TestScopesReplayTheirOwnAnswers(t *testing.T) {
	var calls atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(domain.ScopeHeader) != "" {
			t.Errorf("scope header forwarded upstream")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"answer":`+strconv.Itoa(int(calls.Add(1)))+`}`)
	}))
	defer up.Close()
	dir := t.TempDir()
	const body = `{"model":"m","messages":[{"role":"user","content":"same"}]}`

	rec := startProxy(t, application.ModeRecord, dir, up.URL, nil)
	for _, scope := range []string{"test_a", "suite/test_b"} {
		resp := postScoped(t, rec.URL, scope, body)
		_ = readChunks(t, resp)
	}
	for _, f := range []string{"test_a", filepath.Join("suite", "test_b")} {
		files, _ := filepath.Glob(filepath.Join(dir, f, "*.json"))
		if len(files) != 1 {
			t.Fatalf("scope %s: %d tapes", f, len(files))
		}
		data, _ := os.ReadFile(files[0])
		if strings.Contains(strings.ToLower(string(data)), "x-tape-scope") {
			t.Errorf("scope header recorded in %s", files[0])
		}
	}

	rep := startProxy(t, application.ModeReplay, dir, "", nil)
	for scope, want := range map[string]string{"test_a": `{"answer":1}`, "suite/test_b": `{"answer":2}`} {
		got := strings.Join(readChunks(t, postScoped(t, rep.URL, scope, body)), "")
		if got != want {
			t.Errorf("scope %s replayed %s, want %s", scope, got, want)
		}
	}

	// Another scope does not fall back to a neighbour's tape.
	miss := postScoped(t, rep.URL, "test_c", body)
	msg := strings.Join(readChunks(t, miss), "")
	if miss.StatusCode != http.StatusNotFound || !strings.Contains(msg, `in scope \"test_c\"`) || !strings.Contains(msg, `+ scope test_c`) {
		t.Fatalf("miss: %d %s", miss.StatusCode, msg)
	}

	bad := postScoped(t, rep.URL, "../up", body)
	_ = bad.Body.Close()
	if bad.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid scope: status %d", bad.StatusCode)
	}
}

func postScoped(t *testing.T, url, scope, body string) *http.Response {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, url+"/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(domain.ScopeHeader, scope)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}
