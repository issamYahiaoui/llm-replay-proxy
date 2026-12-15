package upstream_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/adapters/upstream"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/domain"
)

func TestSendJoinsBasePathAndForwardsHeaders(t *testing.T) {
	var gotPath, gotQuery, gotAuth, gotEncoding string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.RawQuery
		gotAuth, gotEncoding = r.Header.Get("Authorization"), r.Header.Get("Accept-Encoding")
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()
	up, err := upstream.New(srv.URL + "/prefix/")
	if err != nil {
		t.Fatal(err)
	}
	resp, err := up.Send(t.Context(), domain.Request{
		Method: "POST", Path: "/v1/x", Query: "a=1",
		Headers: http.Header{"Authorization": {"Bearer k"}, "Accept-Encoding": {"gzip"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if string(body) != "ok" || gotPath != "/prefix/v1/x" || gotQuery != "a=1" || gotAuth != "Bearer k" {
		t.Fatalf("body %q path %q query %q auth %q", body, gotPath, gotQuery, gotAuth)
	}
	if gotEncoding == "gzip" {
		t.Fatal("proxy must ask upstream for identity encoding")
	}
}

func TestNewRejectsRelativeURL(t *testing.T) {
	if _, err := upstream.New("api.openai.com"); err == nil {
		t.Fatal("want error")
	}
}

func TestRouterStripsPrefixAndPicksUpstream(t *testing.T) {
	hit := map[string]string{}
	serve := func(name string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hit[name] = r.URL.Path
			_, _ = io.WriteString(w, name)
		}))
	}
	a, o := serve("anthropic"), serve("openai")
	defer a.Close()
	defer o.Close()
	routes, err := domain.NewRoutes(domain.Route{Prefix: "/anthropic", Upstream: a.URL}, domain.Route{Upstream: o.URL})
	if err != nil {
		t.Fatal(err)
	}
	rt, err := upstream.NewRouter(routes)
	if err != nil {
		t.Fatal(err)
	}
	for _, req := range []domain.Request{
		{Method: "POST", Route: "/anthropic", Path: "/anthropic/v1/messages"},
		{Method: "POST", Path: "/v1/chat/completions"},
	} {
		resp, err := rt.Send(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
	}
	if hit["anthropic"] != "/v1/messages" || hit["openai"] != "/v1/chat/completions" {
		t.Fatalf("paths: %v", hit)
	}
	if _, err := rt.Send(t.Context(), domain.Request{Method: "GET", Route: "/nope", Path: "/nope/x"}); err == nil {
		t.Fatal("unknown route: want error")
	}
}

func TestKeepEncodingForwardsOnlyReadableCodings(t *testing.T) {
	got := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got <- r.Header.Get("Accept-Encoding")
	}))
	defer srv.Close()
	for in, want := range map[string]string{"gzip, br": "gzip", "br, zstd": ""} {
		up, err := upstream.New(srv.URL, upstream.KeepEncoding())
		if err != nil {
			t.Fatal(err)
		}
		resp, err := up.Send(t.Context(), domain.Request{
			Method: "GET", Path: "/", Headers: http.Header{"Accept-Encoding": {in}},
		})
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if g := <-got; g != want {
			t.Fatalf("%q: upstream saw %q, want %q", in, g, want)
		}
	}
}
