package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestParseRoute(t *testing.T) {
	r, err := ParseRoute(" /anthropic/ = https://api.anthropic.com ")
	if err != nil {
		t.Fatal(err)
	}
	if r.Prefix != "/anthropic" || r.Upstream != "https://api.anthropic.com" {
		t.Fatalf("got %+v", r)
	}
	for _, bad := range []string{
		"/anthropic", "anthropic=https://x", "/=https://x", "/a b=https://x", "/.hidden=https://x",
		"/a/../b=https://x", "/__tape=https://x", "/__tape/x=https://x", "/a=api.example.com", "/a=ftp://x",
	} {
		if _, err := ParseRoute(bad); !errors.Is(err, ErrInvalidRoute) {
			t.Errorf("%q: got %v, want ErrInvalidRoute", bad, err)
		}
	}
}

func TestRoutesMatchLongestPrefixOnSegmentBoundary(t *testing.T) {
	rs, err := NewRoutes(
		Route{Prefix: "/anthropic", Upstream: "https://a"},
		Route{Upstream: "https://default"},
		Route{Prefix: "/anthropic/beta", Upstream: "https://b"},
	)
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"/anthropic/v1/messages":      "/anthropic",
		"/anthropic":                  "/anthropic",
		"/anthropic/beta/v1/messages": "/anthropic/beta",
		"/anthropicx/v1/messages":     "",
		"/v1/chat/completions":        "",
	} {
		got, ok := rs.Match(path)
		if !ok || got.Prefix != want {
			t.Errorf("%s: got %q %v, want %q", path, got.Prefix, ok, want)
		}
	}
	if got := strings.Join(rs.Prefixes(), ","); got != "(default),/anthropic,/anthropic/beta" {
		t.Errorf("prefixes: %s", got)
	}
}

func TestRoutesWithoutDefaultMiss(t *testing.T) {
	rs, err := NewRoutes(Route{Prefix: "/openai", Upstream: "https://o"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := rs.Match("/v1/chat/completions"); ok {
		t.Fatal("want no match without a default route")
	}
	var none Routes
	if _, ok := none.Match("/x"); ok {
		t.Fatal("nil routes must not match")
	}
}

func TestNewRoutesRejectsDuplicates(t *testing.T) {
	_, err := NewRoutes(Route{Prefix: "/a", Upstream: "https://x"}, Route{Prefix: "/a", Upstream: "https://y"})
	if !errors.Is(err, ErrInvalidRoute) {
		t.Fatalf("got %v", err)
	}
	_, err = NewRoutes(Route{Upstream: "https://x"}, Route{Upstream: "https://y"})
	if !errors.Is(err, ErrInvalidRoute) {
		t.Fatalf("two defaults: got %v", err)
	}
}

func TestRouteStrip(t *testing.T) {
	r := Route{Prefix: "/anthropic"}
	for in, want := range map[string]string{"/anthropic/v1/messages": "/v1/messages", "/anthropic": "/", "/v1/x": "/v1/x"} {
		if got := r.Strip(in); got != want {
			t.Errorf("%s: got %s want %s", in, got, want)
		}
	}
	if got := (Route{}).Strip("/v1/x"); got != "/v1/x" {
		t.Errorf("default route: %s", got)
	}
}

func TestTapeKeepsRoute(t *testing.T) {
	tape := Tape{Sequence: 1, Request: Request{Method: "POST", Route: "/anthropic", Path: "/anthropic/v1/messages"}, Response: Response{Status: 200, Body: []byte("{}")}}
	data, err := Encode(tape)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"route": "/anthropic"`) {
		t.Fatalf("route not written:\n%s", data)
	}
	back, err := Decode("x", data)
	if err != nil || back.Request.Route != "/anthropic" {
		t.Fatalf("decode: %+v %v", back.Request, err)
	}
	plain, _ := Encode(Tape{Sequence: 1, Request: Request{Method: "GET", Path: "/v1/models"}, Response: Response{Status: 200}})
	if strings.Contains(string(plain), `"route"`) {
		t.Fatalf("route written without a route:\n%s", plain)
	}
}
