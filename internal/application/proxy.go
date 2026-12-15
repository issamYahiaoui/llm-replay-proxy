package application

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/domain"
)

// Mode selects what the proxy does with each request.
type Mode string

// The proxy modes. ModeRecordMissing replays requests that have a tape and
// forwards and records only the ones that do not.
const (
	ModePassthrough   Mode = "passthrough"
	ModeRecord        Mode = "record"
	ModeReplay        Mode = "replay"
	ModeRecordMissing Mode = "record-missing"
)

// UsesTapes reports whether the mode reads existing tapes.
func (m Mode) UsesTapes() bool { return m == ModeReplay || m == ModeRecordMissing }

// UsesUpstream reports whether the mode may call the upstream provider.
func (m Mode) UsesUpstream() bool { return m != ModeReplay }

// ParseMode validates a mode name.
func ParseMode(s string) (Mode, error) {
	switch m := Mode(strings.ToLower(strings.TrimSpace(s))); m {
	case ModePassthrough, ModeRecord, ModeReplay, ModeRecordMissing:
		return m, nil
	default:
		return "", fmt.Errorf("mode %q: want passthrough, record, replay or record-missing", s)
	}
}

// NoTapeError is returned in replay mode when no tape matches a request.
type NoTapeError struct {
	Miss domain.Miss
}

func (e *NoTapeError) Error() string {
	msg := fmt.Sprintf("no tape matches %s %s", e.Miss.Method, e.Miss.Path)
	if e.Miss.Scope != "" {
		msg += fmt.Sprintf(" in scope %q", e.Miss.Scope)
	}
	if e.Miss.Nearest == "" {
		return msg + " (no tapes loaded)"
	}
	return fmt.Sprintf("%s\nnearest tape: %s\n--- tape\n+++ request\n%s", msg, e.Miss.Nearest, e.Miss.Diff)
}

// NoRouteError is returned when a request must go upstream but its path
// matches no route and there is no default upstream.
type NoRouteError struct {
	Path     string
	Prefixes []string
}

func (e *NoRouteError) Error() string {
	return fmt.Sprintf("no route for %s: routes are %s", e.Path, strings.Join(e.Prefixes, ", "))
}

// UpstreamError wraps a failure to reach the upstream provider.
type UpstreamError struct{ Err error }

func (e *UpstreamError) Error() string { return "upstream: " + e.Err.Error() }
func (e *UpstreamError) Unwrap() error { return e.Err }

// Config wires a Proxy.
type Config struct {
	Mode     Mode
	Upstream Upstream
	// Routes, when set, picks the upstream for each forwarded request by path
	// prefix and records the route on the tape. The Upstream adapter receives
	// the request with Route set and sends it accordingly.
	Routes        domain.Routes
	Store         TapeStore
	IgnoredFields []string
	SecretHeaders []string
	// RedactRules replace private data in request bodies on tape and in the
	// match key, so a redacted request still replays.
	RedactRules []domain.RedactRule
	Timing      domain.Timing
	Clock       Clock
	Sleeper     Sleeper
	// Telemetry is optional; nil turns tracing and metrics off.
	Telemetry Telemetry
}

// Proxy runs one of the modes over a tape store.
type Proxy struct {
	cfg      Config
	matcher  domain.Matcher
	scrubber domain.Scrubber

	mu        sync.Mutex
	index     map[string][]domain.Tape
	canonical []string
	names     []string
	hits      map[string]int
	used      map[string]int
	missing   []domain.Miss
	recorded  []string
	sequences map[string]int
	taken     map[string]bool
}

// New builds a proxy. Call Load before serving in replay or record-missing mode.
func New(cfg Config) *Proxy {
	if cfg.Timing == nil {
		cfg.Timing = domain.Instant()
	}
	if cfg.Clock == nil {
		cfg.Clock = SystemClock{}
	}
	if cfg.Sleeper == nil {
		cfg.Sleeper = SystemSleeper{}
	}
	return &Proxy{
		cfg:       cfg,
		matcher:   domain.NewMatcher(cfg.IgnoredFields),
		scrubber:  domain.NewScrubber(cfg.SecretHeaders).WithRedaction(cfg.RedactRules),
		index:     map[string][]domain.Tape{},
		hits:      map[string]int{},
		used:      map[string]int{},
		sequences: map[string]int{},
		taken:     map[string]bool{},
	}
}

// Mode returns the configured mode.
func (p *Proxy) Mode() Mode { return p.cfg.Mode }

// Load reads all tapes from the store and indexes them for replay.
func (p *Proxy) Load(ctx context.Context) (int, error) {
	tapes, err := p.cfg.Store.List(ctx)
	if err != nil {
		return 0, fmt.Errorf("load tapes: %w", err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, t := range tapes {
		key := p.matcher.Canonical(t.Request)
		p.index[key] = append(p.index[key], t)
		p.names = append(p.names, t.Name)
		p.taken[t.Name] = true
	}
	for key, list := range p.index {
		sort.Slice(list, func(i, j int) bool { return list[i].Sequence < list[j].Sequence })
		p.canonical = append(p.canonical, key)
	}
	sort.Strings(p.canonical)
	sort.Strings(p.names)
	return len(tapes), nil
}

// Handle serves one request according to the mode. If ctx comes from Begin,
// the call is observed for telemetry.
func (p *Proxy) Handle(ctx context.Context, req domain.Request, sink ResponseSink) error {
	if c := callFrom(ctx); c != nil {
		sink = observedSink{ResponseSink: sink, call: c}
	}
	switch p.cfg.Mode {
	case ModeReplay:
		return p.replay(ctx, req, sink)
	case ModeRecordMissing:
		return p.recordMissing(ctx, req, sink)
	case ModeRecord:
		return p.forward(ctx, req, sink, true)
	default:
		return p.forward(ctx, req, sink, false)
	}
}

// Report returns tape usage so far.
func (p *Proxy) Report() domain.Report {
	p.mu.Lock()
	defer p.mu.Unlock()
	r := domain.Report{
		Mode:     string(p.cfg.Mode),
		Dir:      p.cfg.Store.Location(),
		Used:     map[string]int{},
		Unused:   []string{},
		Missing:  append([]domain.Miss{}, p.missing...),
		Recorded: append([]string{}, p.recorded...),
	}
	for k, v := range p.used {
		r.Used[k] = v
	}
	if p.cfg.Mode.UsesTapes() {
		for _, n := range p.names {
			if p.used[n] == 0 {
				r.Unused = append(r.Unused, n)
			}
		}
	}
	return r
}

func (p *Proxy) replay(ctx context.Context, req domain.Request, sink ResponseSink) error {
	key := p.matcher.Canonical(p.scrubber.Request(req))
	tape, ok := p.take(key)
	if !ok {
		return p.miss(req, key)
	}
	return p.play(ctx, tape, sink)
}

// recordMissing replays a matching tape, or forwards the request and records
// it. The new tape joins the index, so a repeat of the request replays it.
func (p *Proxy) recordMissing(ctx context.Context, req domain.Request, sink ResponseSink) error {
	if tape, ok := p.take(p.matcher.Canonical(p.scrubber.Request(req))); ok {
		return p.play(ctx, tape, sink)
	}
	return p.forward(ctx, req, sink, true)
}

// play writes a tape's response to the sink with the configured timing.
func (p *Proxy) play(ctx context.Context, tape domain.Tape, sink ResponseSink) error {
	callFrom(ctx).setTape(tape.Name)
	if err := p.cfg.Sleeper.Sleep(ctx, p.cfg.Timing.Wait(tape.Response.Latency)); err != nil {
		return err
	}
	headers := replayHeaders(tape.Response)
	sink.Start(tape.Response.Status, headers)
	if !tape.Response.Streamed() {
		return sink.Write(tape.Response.Body)
	}
	for _, c := range tape.Response.Chunks {
		if err := p.cfg.Sleeper.Sleep(ctx, p.cfg.Timing.Wait(c.Delay)); err != nil {
			return err
		}
		if err := sink.Write(c.Data); err != nil {
			return err
		}
	}
	return nil
}

// take returns the tape for the next call with this key. Repeated calls walk
// the recorded sequence and then keep returning the last recording.
func (p *Proxy) take(key string) (domain.Tape, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	list := p.index[key]
	if len(list) == 0 {
		return domain.Tape{}, false
	}
	n := min(p.hits[key], len(list)-1)
	p.hits[key]++
	t := list[n]
	p.used[t.Name]++
	return t, true
}

func (p *Proxy) miss(req domain.Request, key string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	m := domain.Miss{Method: req.Method, Path: req.Path, Scope: req.Scope}
	if i := domain.Nearest(key, p.canonical); i >= 0 {
		nearest := p.index[p.canonical[i]][0]
		m.Nearest = nearest.Name
		m.Diff = domain.Diff(p.canonical[i], key, 2)
	}
	p.missing = append(p.missing, m)
	return &NoTapeError{Miss: m}
}

func (p *Proxy) forward(ctx context.Context, req domain.Request, sink ResponseSink, record bool) error {
	if p.cfg.Routes != nil {
		route, ok := p.cfg.Routes.Match(req.Path)
		if !ok {
			return &NoRouteError{Path: req.Path, Prefixes: p.cfg.Routes.Prefixes()}
		}
		req.Route = route.Prefix
	}
	start := p.cfg.Clock.Now()
	resp, err := p.cfg.Upstream.Send(ctx, req)
	if err != nil {
		return &UpstreamError{Err: err}
	}
	defer func() { _ = resp.Body.Close() }()
	headersAt := p.cfg.Clock.Now()
	out := domain.Response{
		Status:  resp.Status,
		Headers: stripHopHeaders(resp.Headers),
		Latency: headersAt.Sub(start),
	}
	sink.Start(resp.Status, out.Headers)
	if domain.IsEventStream(resp.Headers.Get("Content-Type")) {
		out.Chunks, err = p.relayChunks(resp.Body, sink, headersAt)
	} else {
		out.Body, err = io.ReadAll(resp.Body)
		if err == nil {
			err = sink.Write(out.Body)
		}
	}
	if err != nil {
		return err
	}
	if !record {
		return nil
	}
	return p.save(ctx, domain.Tape{RecordedAt: start, Request: tapeRequest(req), Response: out})
}

// relayChunks forwards every read from the upstream body as its own write
// and records it, so the tape holds the chunk boundaries the proxy received.
func (p *Proxy) relayChunks(body io.Reader, sink ResponseSink, last time.Time) ([]domain.Chunk, error) {
	chunks := []domain.Chunk{}
	buf := make([]byte, 64*1024)
	for {
		n, err := body.Read(buf)
		if n > 0 {
			now := p.cfg.Clock.Now()
			data := append([]byte(nil), buf[:n]...)
			chunks = append(chunks, domain.Chunk{Delay: now.Sub(last), Data: data})
			last = now
			if werr := sink.Write(data); werr != nil {
				return nil, werr
			}
		}
		if errors.Is(err, io.EOF) {
			return chunks, nil
		}
		if err != nil {
			return nil, &UpstreamError{Err: err}
		}
	}
}

func (p *Proxy) save(ctx context.Context, t domain.Tape) error {
	if err := p.scrubber.CheckEncoded(t); err != nil {
		return fmt.Errorf("tape not saved for %s %s: %w", t.Request.Method, t.Request.Path, err)
	}
	t = p.scrubber.Tape(t)
	fp := domain.ScopedName(t.Request.Scope, p.matcher.Fingerprint(t.Request))
	p.mu.Lock()
	// Skip names already on disk: a tape loaded in record-missing mode may
	// have been named under another --ignore setting. Never overwrite it.
	for t.Name == "" || p.taken[t.Name] {
		p.sequences[fp]++
		t.Sequence = p.sequences[fp]
		t.Name = p.matcher.TapeName(t.Request, t.Sequence)
	}
	p.taken[t.Name] = true
	p.recorded = append(p.recorded, t.Name)
	if p.cfg.Mode == ModeRecordMissing {
		p.indexRecorded(t)
	}
	p.mu.Unlock()
	callFrom(ctx).setTape(t.Name)
	if err := p.cfg.Store.Save(ctx, t); err != nil {
		return fmt.Errorf("save tape %s: %w", t.Name, err)
	}
	return nil
}

// indexRecorded makes a tape recorded in record-missing mode replayable for
// the rest of the run. It counts as served once, so a repeat replays it
// rather than reaching the upstream again. Callers hold p.mu.
func (p *Proxy) indexRecorded(t domain.Tape) {
	key := p.matcher.Canonical(t.Request)
	if len(p.index[key]) == 0 {
		i := sort.SearchStrings(p.canonical, key)
		p.canonical = append(p.canonical[:i], append([]string{key}, p.canonical[i:]...)...)
	}
	p.index[key] = append(p.index[key], t)
	p.hits[key]++
}

var hopHeaders = []string{
	"Connection", "Keep-Alive", "Proxy-Authenticate", "Proxy-Authorization",
	"Te", "Trailer", "Transfer-Encoding", "Upgrade", "Content-Length",
}

func stripHopHeaders(h http.Header) http.Header {
	out := h.Clone()
	if out == nil {
		out = http.Header{}
	}
	for _, k := range hopHeaders {
		out.Del(k)
	}
	return out
}

func tapeRequest(r domain.Request) domain.Request {
	out := r
	out.Headers = stripHopHeaders(r.Headers)
	out.Headers.Del("Accept-Encoding")
	return out
}

func replayHeaders(r domain.Response) http.Header {
	h := stripHopHeaders(r.Headers)
	h.Set("X-Tape-Replay", "1")
	return h
}
