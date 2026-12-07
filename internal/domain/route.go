package domain

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

// ErrInvalidRoute is returned for a route that cannot be parsed.
var ErrInvalidRoute = errors.New("invalid route")

// Route sends requests whose path starts with Prefix to Upstream. The prefix
// is removed before forwarding: with the route /anthropic=https://api.anthropic.com
// a request for /anthropic/v1/messages goes to https://api.anthropic.com/v1/messages.
// The empty prefix matches every path and is the default upstream.
type Route struct {
	Prefix   string
	Upstream string
}

// Routes is a set of routes, longest prefix first.
type Routes []Route

var routeSegment = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)

// ParseRoute parses PREFIX=URL, for example /anthropic=https://api.anthropic.com.
// The prefix is one or more path segments of letters, digits, ".", "_" and
// "-"; a trailing slash is dropped. The URL must be absolute http(s).
func ParseRoute(s string) (Route, error) {
	prefix, upstream, ok := strings.Cut(strings.TrimSpace(s), "=")
	if !ok {
		return Route{}, fmt.Errorf("%w %q: want PREFIX=URL, e.g. /anthropic=https://api.anthropic.com", ErrInvalidRoute, s)
	}
	p, err := parsePrefix(prefix)
	if err != nil {
		return Route{}, err
	}
	upstream = strings.TrimSpace(upstream)
	if err := checkUpstream(upstream); err != nil {
		return Route{}, err
	}
	return Route{Prefix: p, Upstream: upstream}, nil
}

func parsePrefix(s string) (string, error) {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "/") {
		return "", fmt.Errorf("%w: prefix %q must start with /", ErrInvalidRoute, s)
	}
	s = strings.TrimSuffix(s, "/")
	if s == "" {
		return "", fmt.Errorf("%w: prefix / matches every path; use --upstream for the default upstream", ErrInvalidRoute)
	}
	for _, seg := range strings.Split(s[1:], "/") {
		if !routeSegment.MatchString(seg) {
			return "", fmt.Errorf("%w: prefix %q: use segments of letters, digits, '.', '_' and '-', none starting with '.'", ErrInvalidRoute, s)
		}
	}
	if s == "/__tape" || strings.HasPrefix(s, "/__tape/") {
		return "", fmt.Errorf("%w: prefix %q is reserved for the proxy's own endpoints", ErrInvalidRoute, s)
	}
	return s, nil
}

func checkUpstream(s string) error {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%w: upstream %q: want an absolute http(s) URL", ErrInvalidRoute, s)
	}
	return nil
}

// NewRoutes validates a set of routes: no prefix twice, and at most one
// default (empty prefix). The result is ordered longest prefix first.
func NewRoutes(routes ...Route) (Routes, error) {
	seen := map[string]bool{}
	out := make(Routes, 0, len(routes))
	for _, r := range routes {
		if seen[r.Prefix] {
			return nil, fmt.Errorf("%w: prefix %q given twice", ErrInvalidRoute, displayPrefix(r.Prefix))
		}
		seen[r.Prefix] = true
		if err := checkUpstream(r.Upstream); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool { return len(out[i].Prefix) > len(out[j].Prefix) })
	return out, nil
}

// Match returns the route for a request path: the longest prefix that equals
// the path or is followed by "/" in it, else the default route.
func (rs Routes) Match(path string) (Route, bool) {
	for _, r := range rs {
		if r.Prefix == "" || path == r.Prefix || strings.HasPrefix(path, r.Prefix+"/") {
			return r, true
		}
	}
	return Route{}, false
}

// Prefixes lists the configured prefixes for error messages.
func (rs Routes) Prefixes() []string {
	out := make([]string, 0, len(rs))
	for _, r := range rs {
		out = append(out, displayPrefix(r.Prefix))
	}
	sort.Strings(out)
	return out
}

// Strip removes the route prefix from a request path.
func (r Route) Strip(path string) string {
	rest := strings.TrimPrefix(path, r.Prefix)
	if rest == "" {
		return "/"
	}
	return rest
}

func displayPrefix(p string) string {
	if p == "" {
		return "(default)"
	}
	return p
}
