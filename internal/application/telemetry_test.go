package application_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/application"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/domain"
)

type fakeSpan struct {
	info        application.CallInfo
	firstChunks int
	ended       bool
	out         application.CallOutcome
}

func (s *fakeSpan) FirstChunk(time.Time) { s.firstChunks++ }
func (s *fakeSpan) End(_ time.Time, out application.CallOutcome) {
	s.ended, s.out = true, out
}

type fakeTelemetry struct{ spans []*fakeSpan }

func (f *fakeTelemetry) StartCall(ctx context.Context, info application.CallInfo) (context.Context, application.CallSpan) {
	s := &fakeSpan{info: info}
	f.spans = append(f.spans, s)
	return ctx, s
}

const sseChat = `{"model":"gpt-4o-mini","stream":true,"messages":[{"role":"user","content":"hi"}]}`

func TestTelemetryObservesRecordAndReplay(t *testing.T) {
	up := &fakeUpstream{stream: true, chunks: []string{
		"data: {\"id\":\"c1\",\"model\":\"gpt-4o-mini-2024\",\"choices\":[{\"delta\":{\"role\":\"assistant\"}}]}\n\n",
		"data: {\"id\":\"c1\",\"choices\":[{\"delta\":{\"content\":\"Hel\"}}]}\n\n",
		"data: {\"id\":\"c1\",\"choices\":[{\"delta\":{\"content\":\"lo\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":5,\"completion_tokens\":2}}\n\n",
		"data: [DONE]\n\n",
	}}
	store := newMemStore()
	tel := &fakeTelemetry{}
	req := domain.Request{Method: "POST", Path: "/v1/chat/completions", Headers: http.Header{}, Body: []byte(sseChat)}

	rec := application.New(application.Config{Mode: application.ModeRecord, Upstream: up, Store: store, Telemetry: tel})
	run(t, rec, req)

	play := application.New(application.Config{Mode: application.ModeReplay, Store: store, Telemetry: tel})
	if _, err := play.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	run(t, play, req)

	if len(tel.spans) != 2 {
		t.Fatalf("want one span per call, got %d", len(tel.spans))
	}
	for i, s := range tel.spans {
		if s.info.SpanName() != "chat gpt-4o-mini" || s.info.Provider != "openai" || !s.info.Stream {
			t.Fatalf("span %d info %+v", i, s.info)
		}
		if s.firstChunks != 1 || !s.ended {
			t.Fatalf("span %d: first chunks %d, ended %v", i, s.firstChunks, s.ended)
		}
		o := s.out
		if o.Status != 200 || o.ErrorType != "" || o.Tape == "" || o.ResponseModel != "gpt-4o-mini-2024" ||
			o.Usage.Input != 5 || o.Usage.Output != 2 || o.FinishReasons[0] != "stop" {
			t.Fatalf("span %d outcome %+v", i, o)
		}
	}
	if tel.spans[0].info.Mode != application.ModeRecord || tel.spans[1].info.Mode != application.ModeReplay {
		t.Fatal("modes not reported")
	}
}

func TestTelemetryReportsMissAsError(t *testing.T) {
	tel := &fakeTelemetry{}
	p := application.New(application.Config{Mode: application.ModeReplay, Store: newMemStore(), Telemetry: tel})
	req := domain.Request{Method: "POST", Path: "/v1/messages", Headers: http.Header{}, Body: []byte(`{"model":"claude-haiku-5-5"}`)}
	ctx, call := p.Begin(context.Background(), req)
	err := p.Handle(ctx, req, &captureSink{})
	call.End(err)
	var noTape *application.NoTapeError
	if !errors.As(err, &noTape) {
		t.Fatalf("want a miss, got %v", err)
	}
	if o := tel.spans[0].out; o.Status != 404 || o.ErrorType != "tape_no_match" || tel.spans[0].firstChunks != 0 {
		t.Fatalf("outcome %+v", o)
	}
}

func TestTelemetryUpstreamStatusIsErrorType(t *testing.T) {
	tel := &fakeTelemetry{}
	up := &fakeUpstream{body: func(int) string { return `{"error":{"message":"rate limited"}}` }}
	p := application.New(application.Config{Mode: application.ModePassthrough, Upstream: statusUpstream{up, 429}, Store: newMemStore(), Telemetry: tel})
	run(t, p, domain.Request{Method: "POST", Path: "/v1/chat/completions", Headers: http.Header{}, Body: []byte(`{"model":"m"}`)})
	if o := tel.spans[0].out; o.Status != 429 || o.ErrorType != "429" {
		t.Fatalf("outcome %+v", o)
	}
}

func TestNoTelemetryMeansNoCall(t *testing.T) {
	p := application.New(application.Config{Mode: application.ModeReplay, Store: newMemStore()})
	ctx := context.Background()
	got, call := p.Begin(ctx, domain.Request{})
	if call != nil || got != ctx {
		t.Fatal("Begin without a Telemetry port must be a no-op")
	}
	call.End(nil) // nil-safe
}

// statusUpstream overrides the status of another upstream's response.
type statusUpstream struct {
	*fakeUpstream
	status int
}

func (s statusUpstream) Send(ctx context.Context, r domain.Request) (*application.UpstreamResponse, error) {
	resp, err := s.fakeUpstream.Send(ctx, r)
	if err == nil {
		resp.Status = s.status
	}
	return resp, err
}

func run(t *testing.T, p *application.Proxy, req domain.Request) {
	t.Helper()
	ctx, call := p.Begin(context.Background(), req)
	err := p.Handle(ctx, req, &captureSink{})
	call.End(err)
	if err != nil {
		t.Fatal(err)
	}
}
