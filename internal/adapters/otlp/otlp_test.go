//go:build otel

package otlp_test

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	colmetricpb "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	coltracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/adapters/filestore"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/adapters/otlp"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/adapters/upstream"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/api"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/application"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/domain"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/fakellm"
)

const prompt = "PROMPT-MUST-NOT-LEAVE-4b1d"

// receiver is an in-process OTLP/HTTP collector.
type receiver struct {
	mu      sync.Mutex
	raw     bytes.Buffer
	spans   []*tracepb.Span
	metrics map[string]bool
}

func (rx *receiver) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	rx.mu.Lock()
	defer rx.mu.Unlock()
	rx.raw.Write(body)
	switch r.URL.Path {
	case "/v1/traces":
		var req coltracepb.ExportTraceServiceRequest
		if err := proto.Unmarshal(body, &req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		for _, rs := range req.ResourceSpans {
			for _, ss := range rs.ScopeSpans {
				rx.spans = append(rx.spans, ss.Spans...)
			}
		}
		reply(w, &coltracepb.ExportTraceServiceResponse{})
	case "/v1/metrics":
		var req colmetricpb.ExportMetricsServiceRequest
		if err := proto.Unmarshal(body, &req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		for _, rm := range req.ResourceMetrics {
			for _, sm := range rm.ScopeMetrics {
				for _, m := range sm.Metrics {
					rx.metrics[m.Name] = true
				}
			}
		}
		reply(w, &colmetricpb.ExportMetricsServiceResponse{})
	default:
		http.NotFound(w, r)
	}
}

func reply(w http.ResponseWriter, m proto.Message) {
	b, _ := proto.Marshal(m)
	w.Header().Set("Content-Type", "application/x-protobuf")
	_, _ = w.Write(b)
}

func attrs(s *tracepb.Span) map[string]*commonpb.AnyValue {
	out := map[string]*commonpb.AnyValue{}
	for _, kv := range s.Attributes {
		out[kv.Key] = kv.Value
	}
	return out
}

func TestOneSpanPerRequestWithoutPrompts(t *testing.T) {
	rx := &receiver{metrics: map[string]bool{}}
	collector := httptest.NewServer(rx)
	defer collector.Close()
	llm := httptest.NewServer(fakellm.Server{Words: 4})
	defer llm.Close()
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", collector.URL)

	exp, err := otlp.New(t.Context(), otlp.Options{ServiceVersion: "test", Upstream: llm.URL})
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	log := slog.New(otlp.LogHandler(slog.NewJSONHandler(&logs, nil)))
	dir := t.TempDir()

	up, err := upstream.New(llm.URL)
	if err != nil {
		t.Fatal(err)
	}
	rec := application.New(application.Config{Mode: application.ModeRecord, Upstream: up, Store: filestore.New(dir), Telemetry: exp})
	recSrv := httptest.NewServer(api.New(rec, log))
	defer recSrv.Close()
	post(t, recSrv.URL+"/v1/chat/completions", `{"model":"fake-gpt","stream":true,"messages":[{"role":"user","content":"`+prompt+`"}]}`)
	post(t, recSrv.URL+"/v1/messages", `{"model":"fake-claude","stream":true,"messages":[{"role":"user","content":"`+prompt+`"}]}`)

	play := application.New(application.Config{Mode: application.ModeReplay, Store: filestore.New(dir), Telemetry: exp})
	if _, err := play.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	playSrv := httptest.NewServer(api.New(play, log))
	defer playSrv.Close()
	post(t, playSrv.URL+"/v1/chat/completions", `{"model":"fake-gpt","stream":true,"messages":[{"role":"user","content":"`+prompt+`"}]}`)

	if err := exp.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	rx.mu.Lock()
	defer rx.mu.Unlock()

	if len(rx.spans) != 3 {
		t.Fatalf("want one span per request (3), got %d", len(rx.spans))
	}
	wantNames := []string{"chat fake-gpt", "chat fake-claude", "chat fake-gpt"}
	wantModes := []string{"record", "record", "replay"}
	for i, s := range rx.spans {
		a := attrs(s)
		if s.Name != wantNames[i] || s.Kind != tracepb.Span_SPAN_KIND_CLIENT {
			t.Errorf("span %d: name %q kind %v", i, s.Name, s.Kind)
		}
		if a["gen_ai.request.model"].GetStringValue() == "" || a["gen_ai.operation.name"].GetStringValue() != "chat" {
			t.Errorf("span %d lacks gen_ai.request.model or operation: %v", i, a)
		}
		if a["tape.mode"].GetStringValue() != wantModes[i] || a["tape.name"].GetStringValue() == "" {
			t.Errorf("span %d: tape attributes %v", i, a)
		}
		if a["gen_ai.response.time_to_first_chunk"] == nil || a["server.address"].GetStringValue() != "127.0.0.1" {
			t.Errorf("span %d: missing time to first chunk or server.address: %v", i, a)
		}
	}
	if a := attrs(rx.spans[1]); a["gen_ai.provider.name"].GetStringValue() != "anthropic" ||
		a["gen_ai.usage.input_tokens"].GetIntValue() != 12 || a["gen_ai.usage.output_tokens"].GetIntValue() != 4 {
		t.Errorf("anthropic span attributes %v", a)
	}

	if bytes.Contains(rx.raw.Bytes(), []byte(prompt)) {
		t.Fatal("a prompt reached the telemetry export")
	}
	if bytes.Contains(rx.raw.Bytes(), []byte("records the stream")) {
		t.Fatal("completion text reached the telemetry export")
	}
	for _, m := range []string{"gen_ai.client.inference.duration", "gen_ai.client.inference.time_to_first_chunk", "gen_ai.client.inference.usage.input_tokens"} {
		if !rx.metrics[m] {
			t.Errorf("metric %s not exported; got %v", m, rx.metrics)
		}
	}

	firstTrace := hex.EncodeToString(rx.spans[0].TraceId)
	line, _, _ := strings.Cut(logs.String(), "\n")
	var entry map[string]any
	if err := json.Unmarshal([]byte(line), &entry); err != nil {
		t.Fatal(err)
	}
	if entry["trace_id"] != firstTrace {
		t.Fatalf("log line %s does not carry trace %s", line, firstTrace)
	}
}

func post(t *testing.T, url, body string) {
	t.Helper()
	resp, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s: status %d", url, resp.StatusCode)
	}
}

// TestRoutedCallReportsItsRouteServer checks that with --route each span
// carries the address of the upstream its request was routed to.
func TestRoutedCallReportsItsRouteServer(t *testing.T) {
	rx := &receiver{metrics: map[string]bool{}}
	collector := httptest.NewServer(rx)
	defer collector.Close()
	llm := httptest.NewServer(fakellm.Server{Words: 2})
	defer llm.Close()
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", collector.URL)

	exp, err := otlp.New(t.Context(), otlp.Options{ServiceVersion: "test"})
	if err != nil {
		t.Fatal(err)
	}
	// The same server under another host name, so the attribute shows which URL was used.
	routed := strings.Replace(llm.URL, "127.0.0.1", "localhost", 1)
	routes, err := domain.NewRoutes(domain.Route{Prefix: "/anthropic", Upstream: routed})
	if err != nil {
		t.Fatal(err)
	}
	router, err := upstream.NewRouter(routes)
	if err != nil {
		t.Fatal(err)
	}
	p := application.New(application.Config{Mode: application.ModePassthrough, Upstream: router, Routes: routes, Store: filestore.New(t.TempDir()), Telemetry: exp})
	srv := httptest.NewServer(api.New(p, slog.New(slog.NewTextHandler(io.Discard, nil))))
	defer srv.Close()
	post(t, srv.URL+"/anthropic/v1/messages", `{"model":"fake-claude","stream":true,"messages":[{"role":"user","content":"hi"}]}`)

	if err := exp.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	rx.mu.Lock()
	defer rx.mu.Unlock()
	if len(rx.spans) != 1 {
		t.Fatalf("spans: %d", len(rx.spans))
	}
	if a := attrs(rx.spans[0]); a["server.address"].GetStringValue() != "localhost" || a["server.port"].GetIntValue() == 0 {
		t.Fatalf("server attributes: %v", a)
	}
}
