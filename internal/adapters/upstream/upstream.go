// Package upstream sends proxied requests to the real provider over HTTP.
package upstream

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/application"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/domain"
)

// HTTP forwards requests to a base URL.
type HTTP struct {
	base         *url.URL
	client       *http.Client
	keepEncoding bool
}

// Option configures an upstream.
type Option func(*HTTP)

// KeepEncoding forwards the client's Accept-Encoding, limited to the codings
// Tape can decode, so the upstream may answer compressed and the client gets
// the compressed bytes unchanged. See ADR 0012.
func KeepEncoding() Option { return func(h *HTTP) { h.keepEncoding = true } }

// New returns an upstream for baseURL, for example https://api.openai.com.
// A path on the base URL is prefixed to every request path.
func New(baseURL string, opts ...Option) (*HTTP, error) {
	u, err := url.Parse(baseURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("upstream %q: want an absolute http(s) URL", baseURL)
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	// Never decompress: by default the proxy asks for identity encoding so
	// tapes stay readable (ADR 0002); with KeepEncoding the bytes pass as-is.
	transport.DisableCompression = true
	h := &HTTP{base: u, client: &http.Client{Transport: transport}}
	for _, o := range opts {
		o(h)
	}
	return h, nil
}

// Send forwards r with its original headers, minus hop-by-hop ones.
func (h *HTTP) Send(ctx context.Context, r domain.Request) (*application.UpstreamResponse, error) {
	target := *h.base
	target.Path = strings.TrimSuffix(h.base.Path, "/") + r.Path
	target.RawPath = ""
	target.RawQuery = r.Query
	req, err := http.NewRequestWithContext(ctx, r.Method, target.String(), bytes.NewReader(r.Body))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	for k, vs := range r.Headers {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	accept := domain.ReadableAcceptEncoding(r.Headers.Values("Accept-Encoding"))
	for _, k := range []string{"Connection", "Keep-Alive", "Te", "Trailer", "Transfer-Encoding", "Upgrade", "Accept-Encoding", "Proxy-Authorization"} {
		req.Header.Del(k)
	}
	if h.keepEncoding && accept != "" {
		req.Header.Set("Accept-Encoding", accept)
	}
	req.Host = h.base.Host
	resp, err := h.client.Do(req)
	if err != nil {
		return nil, err
	}
	return &application.UpstreamResponse{Status: resp.StatusCode, Headers: resp.Header, Body: resp.Body}, nil
}

// Router sends each request to the upstream of its route. The proxy sets
// Request.Route; the router removes that prefix from the path before
// forwarding, so /anthropic/v1/messages reaches the Anthropic base URL as
// /v1/messages.
type Router struct {
	routes    domain.Routes
	upstreams map[string]*HTTP
}

// NewRouter builds one HTTP upstream per route, each with opts.
func NewRouter(routes domain.Routes, opts ...Option) (*Router, error) {
	r := &Router{routes: routes, upstreams: make(map[string]*HTTP, len(routes))}
	for _, rt := range routes {
		up, err := New(rt.Upstream, opts...)
		if err != nil {
			return nil, err
		}
		r.upstreams[rt.Prefix] = up
	}
	return r, nil
}

// Send forwards r to the upstream of r.Route.
func (r *Router) Send(ctx context.Context, req domain.Request) (*application.UpstreamResponse, error) {
	up, ok := r.upstreams[req.Route]
	if !ok {
		return nil, fmt.Errorf("no upstream for route %q", req.Route)
	}
	req.Path = domain.Route{Prefix: req.Route}.Strip(req.Path)
	return up.Send(ctx, req)
}
