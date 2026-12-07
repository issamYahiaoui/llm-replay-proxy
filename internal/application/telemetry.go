package application

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/domain"
)

// Telemetry is the port for traces and metrics of proxied calls. The default
// build has no implementation; the otel build tag adds an OpenTelemetry one.
type Telemetry interface {
	StartCall(ctx context.Context, info CallInfo) (context.Context, CallSpan)
}

// CallInfo is known when a call starts.
type CallInfo struct {
	domain.Call
	Mode  Mode
	Start time.Time
	// Upstream is the base URL of the route the request takes, when routes
	// are configured. Empty means the exporter's default upstream.
	Upstream string
}

// CallSpan records one call from start to end.
type CallSpan interface {
	// FirstChunk is called once, when the first stream event carrying output
	// has been sent to the client.
	FirstChunk(at time.Time)
	End(at time.Time, out CallOutcome)
}

// CallOutcome is known when a call ends. It never holds prompt or output
// content.
type CallOutcome struct {
	domain.CallResult
	Status    int
	ErrorType string // empty on success
	Tape      string // the tape replayed or recorded, if any
}

// Call is one observed call. A nil *Call is valid and does nothing.
type Call struct {
	span    CallSpan
	clock   Clock
	watcher *domain.ResponseWatcher
	status  int
	tape    string
}

type callKey struct{}

// Begin starts telemetry for one request when a Telemetry port is configured.
// Pass the returned context to Handle, then call End with Handle's error.
// The context also carries the trace for log lines written about the call.
func (p *Proxy) Begin(ctx context.Context, req domain.Request) (context.Context, *Call) {
	if p.cfg.Telemetry == nil {
		return ctx, nil
	}
	info := CallInfo{Call: domain.DescribeCall(req), Mode: p.cfg.Mode, Start: p.cfg.Clock.Now()}
	if route, ok := p.cfg.Routes.Match(req.Path); ok {
		info.Upstream = route.Upstream
	}
	ctx, span := p.cfg.Telemetry.StartCall(ctx, info)
	c := &Call{span: span, clock: p.cfg.Clock}
	return context.WithValue(ctx, callKey{}, c), c
}

// End finishes the call; err is what Handle returned.
func (c *Call) End(err error) {
	if c == nil {
		return
	}
	out := CallOutcome{Status: c.status, Tape: c.tape}
	if c.watcher != nil {
		out.CallResult = c.watcher.Result()
	}
	var noTape *NoTapeError
	var noRoute *NoRouteError
	var upErr *UpstreamError
	switch {
	case errors.As(err, &noTape):
		out.Status, out.ErrorType = http.StatusNotFound, "tape_no_match"
	case errors.As(err, &noRoute):
		out.Status, out.ErrorType = http.StatusNotFound, "tape_no_route"
	case errors.As(err, &upErr):
		out.ErrorType = "tape_upstream_error"
		if out.Status == 0 {
			out.Status = http.StatusBadGateway
		}
	case errors.Is(err, context.Canceled):
		out.ErrorType = "cancelled"
	case err != nil:
		out.ErrorType = "_OTHER"
	case out.Status >= 400:
		out.ErrorType = strconv.Itoa(out.Status)
	}
	c.span.End(c.clock.Now(), out)
}

func callFrom(ctx context.Context) *Call {
	c, _ := ctx.Value(callKey{}).(*Call)
	return c
}

func (c *Call) setTape(name string) {
	if c != nil {
		c.tape = name
	}
}

// observedSink feeds what the client receives to the call's watcher.
type observedSink struct {
	ResponseSink
	call *Call
}

func (s observedSink) Start(status int, headers http.Header) {
	s.call.status = status
	s.call.watcher = domain.NewResponseWatcher(domain.IsEventStream(headers.Get("Content-Type")))
	s.ResponseSink.Start(status, headers)
}

func (s observedSink) Write(p []byte) error {
	if err := s.ResponseSink.Write(p); err != nil {
		return err
	}
	if s.call.watcher.Feed(p) {
		s.call.span.FirstChunk(s.call.clock.Now())
	}
	return nil
}
