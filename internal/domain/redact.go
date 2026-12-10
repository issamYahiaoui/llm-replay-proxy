package domain

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// RedactedText replaces every match of a redaction rule on a tape.
const RedactedText = "[redacted]"

// minEchoLen is the shortest matched text that is also removed from the
// response. Shorter matches are too likely to hit unrelated bytes.
const minEchoLen = 4

// RedactRule replaces matches of a pattern in the request body strings at a
// dotted path. A path segment of "*" matches any object key or array index,
// and a rule applies to every string at or below its path.
type RedactRule struct {
	Spec    string
	path    []string
	pattern *regexp.Regexp
}

// ParseRedactRule parses PATH=REGEX, for example messages.*.content=\S+@\S+.
// The path ends at the first "=", so the pattern may contain "=".
func ParseRedactRule(spec string) (RedactRule, error) {
	path, expr, ok := strings.Cut(strings.TrimSpace(spec), "=")
	path = strings.TrimSpace(path)
	if !ok || path == "" || expr == "" {
		return RedactRule{}, fmt.Errorf("redact %q: want PATH=REGEX, e.g. messages.*.content=\\S+@\\S+", spec)
	}
	segs := strings.Split(path, ".")
	for _, s := range segs {
		if s == "" {
			return RedactRule{}, fmt.Errorf("redact %q: empty segment in path %q", spec, path)
		}
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return RedactRule{}, fmt.Errorf("redact %q: %w", spec, err)
	}
	if re.MatchString("") {
		return RedactRule{}, fmt.Errorf("redact %q: the pattern matches empty text", spec)
	}
	return RedactRule{Spec: path + "=" + expr, path: segs, pattern: re}, nil
}

// ParseRedactRules parses each spec and joins every error.
func ParseRedactRules(specs []string) ([]RedactRule, error) {
	var rules []RedactRule
	var errs []error
	for _, s := range specs {
		r, err := ParseRedactRule(s)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		rules = append(rules, r)
	}
	return rules, errors.Join(errs...)
}

// Redactor applies redaction rules to JSON request bodies.
type Redactor struct {
	rules []RedactRule
}

// NewRedactor builds a redactor for the given rules.
func NewRedactor(rules []RedactRule) Redactor {
	return Redactor{rules: rules}
}

// Body returns body with every rule applied, and the distinct texts that were
// replaced. A body that is not JSON, or that no rule changes, is returned as
// it is. A changed body is re-encoded as compact JSON with keys sorted.
func (r Redactor) Body(body []byte) ([]byte, []string) {
	if len(r.rules) == 0 {
		return body, nil
	}
	v, ok := decodeJSON(body)
	if !ok {
		return body, nil
	}
	seen := map[string]bool{}
	var matched []string
	for _, rule := range r.rules {
		v = walkStrings(v, rule.path, func(s string) string {
			return rule.pattern.ReplaceAllStringFunc(s, func(m string) string {
				if !seen[m] {
					seen[m] = true
					matched = append(matched, m)
				}
				return RedactedText
			})
		})
	}
	if len(matched) == 0 {
		return body, nil
	}
	out, err := encodeJSON(v)
	if err != nil {
		return body, nil
	}
	return out, matched
}

// Leaks names the rules that would still change body, so a tape recorded
// before a rule was added can be found. It never returns the matched text.
func (r Redactor) Leaks(body []byte) []string {
	if len(r.rules) == 0 {
		return nil
	}
	v, ok := decodeJSON(body)
	if !ok {
		return nil
	}
	var out []string
	for _, rule := range r.rules {
		hit := false
		walkStrings(v, rule.path, func(s string) string {
			for _, m := range rule.pattern.FindAllString(s, -1) {
				hit = hit || m != RedactedText
			}
			return s
		})
		if hit {
			out = append(out, rule.Spec)
		}
	}
	return out
}

// Echoes returns the byte forms of matched texts to remove from a response:
// the text itself and, when it differs, its JSON-escaped form, so an answer
// that repeats the text in a JSON string loses it too.
func Echoes(matched []string) [][]byte {
	var out [][]byte
	for _, m := range matched {
		if len(m) < minEchoLen {
			continue
		}
		out = append(out, []byte(m))
		if enc, err := encodeJSON(m); err == nil {
			if esc := enc[1 : len(enc)-1]; !bytes.Equal(esc, []byte(m)) {
				out = append(out, esc)
			}
		}
	}
	return out
}

func replaceAll(b []byte, olds [][]byte, with string) []byte {
	if len(olds) == 0 || len(b) == 0 {
		return b
	}
	out := append([]byte(nil), b...)
	for _, o := range olds {
		out = bytes.ReplaceAll(out, o, []byte(with))
	}
	return out
}

func decodeJSON(body []byte) (any, bool) {
	if len(bytes.TrimSpace(body)) == 0 {
		return nil, false
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil || dec.More() {
		return nil, false
	}
	return v, true
}

func encodeJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// walkStrings calls fn on every string at or below path and stores its result.
func walkStrings(v any, path []string, fn func(string) string) any {
	if len(path) == 0 {
		return mapStrings(v, fn)
	}
	head, rest := path[0], path[1:]
	switch node := v.(type) {
	case map[string]any:
		for k, child := range node {
			if head == "*" || head == k {
				node[k] = walkStrings(child, rest, fn)
			}
		}
	case []any:
		for i, child := range node {
			if head == "*" || head == strconv.Itoa(i) {
				node[i] = walkStrings(child, rest, fn)
			}
		}
	}
	return v
}

func mapStrings(v any, fn func(string) string) any {
	switch node := v.(type) {
	case string:
		return fn(node)
	case map[string]any:
		for k, child := range node {
			node[k] = mapStrings(child, fn)
		}
	case []any:
		for i, child := range node {
			node[i] = mapStrings(child, fn)
		}
	}
	return v
}
