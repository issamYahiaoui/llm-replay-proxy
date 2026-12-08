package api_test

import (
	"cmp"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/adapters/filestore"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/application"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/domain"
)

// realProviderEnv switches on TestRealProviders. Keys alone are not enough,
// so a developer with OPENAI_API_KEY in their shell never spends tokens by
// running `go test ./...`.
const realProviderEnv = "TAPE_REAL_PROVIDERS"

// provider describes one real API for TestRealProviders.
type provider struct {
	name, keyEnv, baseEnv, baseURL, modelEnv, model, path string
	body                                                  func(model string) string
	headers                                               func(key string) http.Header
	last                                                  string // the event that ends a stream
}

var realProviders = []provider{
	{
		name: "openai", keyEnv: "OPENAI_API_KEY",
		baseEnv: "OPENAI_BASE_URL", baseURL: "https://api.openai.com",
		modelEnv: "OPENAI_MODEL", model: "gpt-5.4-nano",
		path: "/v1/chat/completions",
		body: func(model string) string {
			return `{"model":"` + model + `","stream":true,"max_completion_tokens":200,` +
				`"messages":[{"role":"user","content":"Name three colours, one per line."}]}`
		},
		headers: func(key string) http.Header {
			return http.Header{"Authorization": {"Bearer " + key}}
		},
		last: "data: [DONE]",
	},
	{
		name: "anthropic", keyEnv: "ANTHROPIC_API_KEY",
		baseEnv: "ANTHROPIC_BASE_URL", baseURL: "https://api.anthropic.com",
		modelEnv: "ANTHROPIC_MODEL", model: "claude-haiku-5-5",
		path: "/v1/messages",
		body: func(model string) string {
			return `{"model":"` + model + `","stream":true,"max_tokens":64,` +
				`"messages":[{"role":"user","content":"Name three colours, one per line."}]}`
		},
		headers: func(key string) http.Header {
			return http.Header{"X-Api-Key": {key}, "Anthropic-Version": {"2023-06-01"}}
		},
		last: "event: message_stop",
	},
}

// gapTiming waits a fixed gap before every chunk, so each replayed chunk
// reaches the client as its own read even when the provider sent two events
// microseconds apart.
type gapTiming struct{ gap time.Duration }

func (g gapTiming) Wait(time.Duration) time.Duration { return g.gap }
func (g gapTiming) String() string                   { return "gap" }

// TestRealProviders records one real stream per provider through a routed
// proxy, then replays it and byte-compares every chunk against the tape. It
// runs only with TAPE_REAL_PROVIDERS=1 and skips each provider whose key is
// absent, so it never spends anything by accident.
func TestRealProviders(t *testing.T) {
	if os.Getenv(realProviderEnv) != "1" {
		t.Skip(realProviderEnv + "=1 not set: real providers are not called")
	}
	for _, p := range realProviders {
		t.Run(p.name, func(t *testing.T) {
			key := os.Getenv(p.keyEnv)
			if key == "" {
				t.Skip(p.keyEnv + " not set: " + p.name + " skipped, nothing spent")
			}
			recordAndReplayReal(t, p, key)
		})
	}
}

func recordAndReplayReal(t *testing.T, p provider, key string) {
	dir := t.TempDir()
	prefix := "/" + p.name
	base := strings.TrimSuffix(cmp.Or(os.Getenv(p.baseEnv), p.baseURL), "/")
	body := p.body(cmp.Or(os.Getenv(p.modelEnv), p.model))

	rec := startRoutedProxy(t, application.ModeRecord, dir, domain.Route{Prefix: prefix, Upstream: base})
	resp := postWith(t, rec.URL+prefix+p.path, body, p.headers(key))
	recorded := readChunks(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s answered %d: %s", p.name, resp.StatusCode, strings.Join(recorded, ""))
	}
	if !strings.Contains(strings.Join(recorded, ""), p.last) {
		t.Fatalf("stream did not end with %q", p.last)
	}

	tapes, err := filestore.New(dir).List(t.Context())
	if err != nil || len(tapes) != 1 {
		t.Fatalf("tapes: %d, %v", len(tapes), err)
	}
	var onTape []string
	for _, c := range tapes[0].Response.Chunks {
		onTape = append(onTape, string(c.Data))
	}
	if len(onTape) < 2 {
		t.Fatalf("expected a stream of several chunks, tape holds %d", len(onTape))
	}
	if strings.Join(onTape, "") != strings.Join(recorded, "") {
		t.Fatal("the tape's chunks do not add up to the bytes the client received")
	}
	for name, data := range tapeFiles(t, dir) {
		if strings.Contains(data, key) {
			t.Fatalf("tape file %s holds the provider key", name)
		}
	}

	rep := startProxy(t, application.ModeReplay, dir, "", gapTiming{gap: 20 * time.Millisecond})
	replayed := readChunks(t, postWith(t, rep.URL+prefix+p.path, body, p.headers("sk-not-a-real-key")))
	assertSame(t, "replay vs tape", replayed, onTape)
	t.Logf("%s: %d chunks, %d bytes recorded and replayed byte for byte",
		p.name, len(onTape), len(strings.Join(onTape, "")))
}

func postWith(t *testing.T, url, body string, h http.Header) *http.Response {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, url, strings.NewReader(body))
	req.Header = h
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}
