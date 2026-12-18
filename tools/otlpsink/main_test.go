package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	coltracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"
)

func export(t *testing.T, names ...string) []byte {
	t.Helper()
	var spans []*tracepb.Span
	for _, n := range names {
		spans = append(spans, &tracepb.Span{Name: n})
	}
	b, err := proto.Marshal(&coltracepb.ExportTraceServiceRequest{
		ResourceSpans: []*tracepb.ResourceSpans{{ScopeSpans: []*tracepb.ScopeSpans{{Spans: spans}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func post(t *testing.T, h http.Handler, path string, body []byte) int {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body)))
	return rec.Code
}

func TestSignalsOnTheWantedSpanOnly(t *testing.T) {
	found := make(chan struct{})
	var out bytes.Buffer
	h := newHandler("chat example-model", found, &out)

	if code := post(t, h, "/v1/traces", export(t, "other")); code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	select {
	case <-found:
		t.Fatal("signalled on the wrong span")
	default:
	}

	// Twice, to check the channel is closed only once.
	for range 2 {
		if code := post(t, h, "/v1/traces", export(t, "chat example-model")); code != http.StatusOK {
			t.Fatalf("status %d", code)
		}
	}
	select {
	case <-found:
	default:
		t.Fatal("wanted span not signalled")
	}
	if !strings.Contains(out.String(), "span: other\n") {
		t.Fatalf("output %q does not list the spans", out.String())
	}
}

func TestRejectsABodyThatIsNotOTLP(t *testing.T) {
	h := newHandler("x", make(chan struct{}), &bytes.Buffer{})
	if code := post(t, h, "/v1/traces", []byte("\xff\xff not protobuf")); code != http.StatusBadRequest {
		t.Fatalf("status %d, want 400", code)
	}
	if code := post(t, h, "/v1/metrics", []byte("anything")); code != http.StatusOK {
		t.Fatalf("metrics status %d, want 200", code)
	}
}
