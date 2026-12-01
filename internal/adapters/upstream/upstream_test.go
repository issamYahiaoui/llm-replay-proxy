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
