// Package api is the HTTP transport: it turns an incoming request into a
// domain request, calls the proxy, and maps errors to responses.
package api

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"sync/atomic"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/application"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/domain"
)

// ControlPrefix is the path prefix of the proxy's own endpoints.
const ControlPrefix = "/__tape/"

// MaxBodyBytes bounds a proxied request body.
const MaxBodyBytes = 32 << 20

// Handler serves proxied traffic and the control endpoints.
type Handler struct {
	proxy *application.Proxy
	log   *slog.Logger
	seq   atomic.Uint64
}

// New returns the HTTP handler for a proxy.
func New(p *application.Proxy, log *slog.Logger) *Handler {
	return &Handler{proxy: p, log: log}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case ControlPrefix + "health":
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "mode": string(h.proxy.Mode())})
		return
	case ControlPrefix + "report":
		h.serveReport(w, r)
		return
	}
	h.serveProxy(w, r)
}

func (h *Handler) serveReport(w http.ResponseWriter, r *http.Request) {
	rep := h.proxy.Report()
	if r.URL.Query().Get("format") == "text" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, rep.Text())
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (h *Handler) serveProxy(w http.ResponseWriter, r *http.Request) {
	id := h.seq.Add(1)
	log := h.log.With("request_id", id, "method", r.Method, "path", r.URL.Path)
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxBodyBytes))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "tape_bad_request", err.Error())
		return
	}
	scope, err := domain.ParseScope(r.Header.Get(domain.ScopeHeader))
	if err != nil {
		writeError(w, http.StatusBadRequest, "tape_bad_scope", err.Error())
		return
	}
	headers := r.Header.Clone()
	headers.Del(domain.ScopeHeader)
	req := domain.Request{
		Method:  r.Method,
		Path:    r.URL.Path,
		Query:   r.URL.RawQuery,
		Headers: headers,
		Body:    body,
		Scope:   scope,
	}
	if scope != "" {
		log = log.With("scope", scope)
	}
	sink := &responseSink{w: w}
	ctx, call := h.proxy.Begin(r.Context(), req)
	err = h.proxy.Handle(ctx, req, sink)
	call.End(err)
	var noTape *application.NoTapeError
	var noRoute *application.NoRouteError
	var upErr *application.UpstreamError
	switch {
	case err == nil:
		log.InfoContext(ctx, "proxied", "status", sink.status)
	case errors.As(err, &noTape):
		log.ErrorContext(ctx, "no tape", "nearest", noTape.Miss.Nearest, "diff", noTape.Miss.Diff)
		// 404 rather than 5xx so provider SDKs fail at once instead of retrying.
		writeError(w, http.StatusNotFound, "tape_no_match", err.Error())
	case errors.As(err, &noRoute):
		log.ErrorContext(ctx, "no route", "routes", noRoute.Prefixes)
		writeError(w, http.StatusNotFound, "tape_no_route", err.Error())
	case sink.started:
		log.ErrorContext(ctx, "stream aborted", "error", err)
	case errors.As(err, &upErr):
		log.ErrorContext(ctx, "upstream failed", "error", err)
		writeError(w, http.StatusBadGateway, "tape_upstream_error", err.Error())
	default:
		log.ErrorContext(ctx, "proxy failed", "error", err)
		writeError(w, http.StatusInternalServerError, "tape_error", err.Error())
	}
}

// responseSink writes and flushes each chunk on its own.
type responseSink struct {
	w       http.ResponseWriter
	started bool
	status  int
}

func (s *responseSink) Start(status int, headers http.Header) {
	for k, vs := range headers {
		s.w.Header()[k] = append([]string(nil), vs...)
	}
	s.w.WriteHeader(status)
	s.started, s.status = true, status
	if f, ok := s.w.(http.Flusher); ok {
		f.Flush()
	}
}

func (s *responseSink) Write(p []byte) error {
	if _, err := s.w.Write(p); err != nil {
		return err
	}
	if f, ok := s.w.(http.Flusher); ok {
		f.Flush()
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

// writeError uses the error envelope OpenAI and Anthropic SDKs both surface.
func writeError(w http.ResponseWriter, status int, kind, msg string) {
	writeJSON(w, status, map[string]any{
		"type":  "error",
		"error": map[string]string{"type": kind, "message": msg},
	})
}
