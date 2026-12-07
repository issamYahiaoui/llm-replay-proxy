package api_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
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

func startRoutedProxy(t *testing.T, mode application.Mode, dir string, routes ...domain.Route) *httptest.Server {
	t.Helper()
	rs, err := domain.NewRoutes(routes...)
	if err != nil {
		t.Fatal(err)
	}
	router, err := upstream.NewRouter(rs)
	if err != nil {
		t.Fatal(err)
	}
	p := application.New(application.Config{Mode: mode, Store: filestore.New(dir), Upstream: router, Routes: rs})
	srv := httptest.NewServer(api.New(p, slog.New(slog.NewTextHandler(io.Discard, nil))))
	t.Cleanup(srv.Close)
	return srv
}

// countingFake serves fakellm and counts the paths it was asked for.
func countingFake(t *testing.T, paths *[]string, calls *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		*paths = append(*paths, r.URL.Path)
		fakellm.Server{ChunkDelay: 5 * time.Millisecond, Words: 5}.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestOneProxyRecordsAndReplaysTwoProviders is the acceptance check for
// --route: one proxy records an OpenAI and an Anthropic stream through two
// path prefixes, each tape names its route, and one replaying proxy serves
// both with the recorded chunk boundaries.
func TestOneProxyRecordsAndReplaysTwoProviders(t *testing.T) {
	var openaiPaths, anthropicPaths []string
	var openaiCalls, anthropicCalls atomic.Int32
	openai := countingFake(t, &openaiPaths, &openaiCalls)
	anthropic := countingFake(t, &anthropicPaths, &anthropicCalls)
	dir := t.TempDir()

	calls := []struct{ route, path string }{
		{"/openai", "/openai/v1/chat/completions"},
		{"/anthropic", "/anthropic/v1/messages"},
	}
	rec := startRoutedProxy(t, application.ModeRecord, dir,
		domain.Route{Prefix: "/openai", Upstream: openai.URL},
		domain.Route{Prefix: "/anthropic", Upstream: anthropic.URL})
	recorded := map[string][]string{}
	for _, c := range calls {
		recorded[c.path] = readChunks(t, post(t, rec.URL, c.path, chatBody))
	}
	if strings.Join(openaiPaths, ",") != "/v1/chat/completions" || strings.Join(anthropicPaths, ",") != "/v1/messages" {
		t.Fatalf("upstream paths: openai %v anthropic %v", openaiPaths, anthropicPaths)
	}

	tapes, err := filestore.New(dir).List(t.Context())
	if err != nil || len(tapes) != 2 {
		t.Fatalf("tapes: %d, %v", len(tapes), err)
	}
	for _, tp := range tapes {
		want := strings.SplitN(tp.Request.Path, "/", 3)[1]
		if tp.Request.Route != "/"+want {
			t.Errorf("tape %s: route %q for path %s", tp.Name, tp.Request.Route, tp.Request.Path)
		}
	}
	for name, data := range tapeFiles(t, dir) {
		if !strings.Contains(data, `"route": "/`) {
			t.Errorf("tape file %s does not record its route", name)
		}
		if strings.Contains(data, seededKey) {
			t.Errorf("tape file %s holds the seeded key", name)
		}
	}

	openaiCalls.Store(0)
	anthropicCalls.Store(0)
	// Original timing keeps the recorded gaps, so the client sees each chunk
	// as its own read; instant replay lets the client's reads merge them.
	rep := startProxy(t, application.ModeReplay, dir, "", domain.Original())
	for _, c := range calls {
		assertSame(t, "replay "+c.route, readChunks(t, post(t, rep.URL, c.path, chatBody)), recorded[c.path])
	}
	if openaiCalls.Load()+anthropicCalls.Load() != 0 {
		t.Fatal("replay reached an upstream")
	}
}

func TestRequestOutsideEveryRouteIs404(t *testing.T) {
	var paths []string
	var calls atomic.Int32
	fake := countingFake(t, &paths, &calls)
	proxy := startRoutedProxy(t, application.ModeRecord, t.TempDir(), domain.Route{Prefix: "/openai", Upstream: fake.URL})
	resp := post(t, proxy.URL, "/v1/chat/completions", chatBody)
	msg := strings.Join(readChunks(t, resp), "")
	if resp.StatusCode != http.StatusNotFound || !strings.Contains(msg, "tape_no_route") || !strings.Contains(msg, "/openai") {
		t.Fatalf("got %d %s", resp.StatusCode, msg)
	}
	if calls.Load() != 0 {
		t.Fatal("unrouted request reached an upstream")
	}
}
