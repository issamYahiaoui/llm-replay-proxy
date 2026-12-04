package domain

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// DefaultIgnoredFields are request body fields left out of matching unless the
// user configures otherwise. They carry per-caller identifiers, not content.
var DefaultIgnoredFields = []string{"user", "metadata"}

// Matcher turns a request into a canonical form so that two requests that
// differ only in volatile fields, key order or whitespace compare equal.
type Matcher struct {
	ignored [][]string
}

// NewMatcher builds a matcher that ignores the given dotted body paths.
// A path segment of "*" matches any object key or array index.
func NewMatcher(ignoredFields []string) Matcher {
	m := Matcher{}
	for _, f := range ignoredFields {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		m.ignored = append(m.ignored, strings.Split(f, "."))
	}
	return m
}

// Canonical returns a stable, human-readable text form of the parts of a
// request that matter for matching: the scope, method, path, sorted query, and
// the body with ignored fields removed and keys sorted.
func (m Matcher) Canonical(r Request) string {
	var b strings.Builder
	if r.Scope != "" {
		fmt.Fprintf(&b, "scope %s\n", r.Scope)
	}
	fmt.Fprintf(&b, "%s %s\n", strings.ToUpper(r.Method), r.Path)
	if q := canonicalQuery(r.Query); q != "" {
		fmt.Fprintf(&b, "?%s\n", q)
	}
	b.WriteString(m.canonicalBody(r.Body))
	return b.String()
}

// Fingerprint is a short hash of the canonical form without the scope, so the
// same request gets the same file stem in every scope.
func (m Matcher) Fingerprint(r Request) string {
	r.Scope = ""
	sum := sha256.Sum256([]byte(m.Canonical(r)))
	return hex.EncodeToString(sum[:4])
}

// TapeName is the name of the n-th recording of a request: its scope, if
// any, then a file stem built from the method, path and fingerprint.
func (m Matcher) TapeName(r Request, sequence int) string {
	stem := strings.ToLower(r.Method) + "-" + slug(r.Path) + "-" + m.Fingerprint(r)
	if sequence > 1 {
		stem += "-" + strconv.Itoa(sequence)
	}
	return ScopedName(r.Scope, stem)
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

func slug(path string) string {
	s := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(path), "-"), "-")
	if len(s) > 60 {
		s = strings.Trim(s[:60], "-")
	}
	if s == "" {
		return "root"
	}
	return s
}

func canonicalQuery(raw string) string {
	values, err := url.ParseQuery(raw)
	if err != nil {
		return raw
	}
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		for _, v := range values[k] {
			parts = append(parts, url.QueryEscape(k)+"="+url.QueryEscape(v))
		}
	}
	return strings.Join(parts, "&")
}

func (m Matcher) canonicalBody(body []byte) string {
	if len(bytes.TrimSpace(body)) == 0 {
		return ""
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil || dec.More() {
		return string(body)
	}
	for _, path := range m.ignored {
		v = removePath(v, path)
	}
	out, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return string(body)
	}
	return string(out)
}

// removePath deletes the value at a dotted path, returning the updated value.
func removePath(v any, path []string) any {
	if len(path) == 0 {
		return v
	}
	head, rest := path[0], path[1:]
	switch node := v.(type) {
	case map[string]any:
		for k, child := range node {
			if head != "*" && head != k {
				continue
			}
			if len(rest) == 0 {
				delete(node, k)
			} else {
				node[k] = removePath(child, rest)
			}
		}
		return node
	case []any:
		out := node[:0:0]
		for i, child := range node {
			if head != "*" && head != strconv.Itoa(i) {
				out = append(out, child)
				continue
			}
			if len(rest) == 0 {
				continue
			}
			out = append(out, removePath(child, rest))
		}
		return out
	default:
		return v
	}
}
