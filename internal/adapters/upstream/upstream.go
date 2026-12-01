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
	base   *url.URL
	client *http.Client
}

// New returns an upstream for baseURL, for example https://api.openai.com.
// A path on the base URL is prefixed to every request path.
func New(baseURL string) (*HTTP, error) {
	u, err := url.Parse(baseURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("upstream %q: want an absolute http(s) URL", baseURL)
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	// The proxy asks for identity encoding so tapes stay readable; see ADR 0002.
	transport.DisableCompression = true
	return &HTTP{base: u, client: &http.Client{Transport: transport}}, nil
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
	for _, k := range []string{"Connection", "Keep-Alive", "Te", "Trailer", "Transfer-Encoding", "Upgrade", "Accept-Encoding", "Proxy-Authorization"} {
		req.Header.Del(k)
	}
	req.Host = h.base.Host
	resp, err := h.client.Do(req)
	if err != nil {
		return nil, err
	}
	return &application.UpstreamResponse{Status: resp.StatusCode, Headers: resp.Header, Body: resp.Body}, nil
}
