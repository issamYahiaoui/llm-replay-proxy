package domain

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// Redacted replaces every secret written to a tape.
const Redacted = "[scrubbed]"

// DefaultSecretHeaders are removed from every tape. Matching is case-insensitive.
var DefaultSecretHeaders = []string{
	"Authorization", "Proxy-Authorization", "X-Api-Key", "Api-Key", "X-Goog-Api-Key",
	"Cookie", "Set-Cookie", "OpenAI-Organization", "OpenAI-Project",
}

// DefaultSecretQueryParams are redacted in request query strings.
var DefaultSecretQueryParams = []string{"key", "api_key", "apikey", "access_token", "token"}

// secretPatterns catch provider keys that appear outside the known headers,
// for example echoed back in an error body.
var secretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`sk-[A-Za-z0-9_\-]{16,}`),
	regexp.MustCompile(`AIza[0-9A-Za-z_\-]{30,}`),
	regexp.MustCompile(`(?i)bearer\s+[A-Za-z0-9._\-]{12,}`),
}

// Scrubber removes secrets from a request/response pair before it reaches a
// tape, and private data when redaction rules are set.
type Scrubber struct {
	headers  map[string]bool
	params   map[string]bool
	redactor Redactor
}

// NewScrubber builds a scrubber for the default secret headers plus extra ones.
func NewScrubber(extraHeaders []string) Scrubber {
	s := Scrubber{headers: map[string]bool{}, params: map[string]bool{}}
	for _, h := range append(append([]string{}, DefaultSecretHeaders...), extraHeaders...) {
		if h = strings.TrimSpace(h); h != "" {
			s.headers[http.CanonicalHeaderKey(h)] = true
		}
	}
	for _, p := range DefaultSecretQueryParams {
		s.params[p] = true
	}
	return s
}

// WithRedaction returns a copy of s that also applies the given rules to
// request bodies. The proxy matches on the scrubbed request, so a redacted
// request still finds its tape on replay.
func (s Scrubber) WithRedaction(rules []RedactRule) Scrubber {
	s.redactor = NewRedactor(rules)
	return s
}

// Request returns a copy of r with secrets and private data redacted.
func (s Scrubber) Request(r Request) Request {
	out, _ := s.request(r)
	return out
}

func (s Scrubber) request(r Request) (Request, []string) {
	secrets := s.secretValues(r.Headers, r.Query)
	out := r
	out.Headers = s.headersCopy(r.Headers)
	out.Query = s.query(r.Query)
	body, matched := s.redactor.Body(r.Body)
	out.Body = redact(body, secrets)
	return out, matched
}

// Tape returns a copy of t with secrets and private data redacted from both
// sides. Header values and texts matched by a redaction rule in the request
// are also removed anywhere they reappear in the response.
func (s Scrubber) Tape(t Tape) Tape {
	secrets := s.secretValues(t.Request.Headers, t.Request.Query)
	out := t
	req, matched := s.request(t.Request)
	echoes := Echoes(matched)
	clean := func(b []byte) []byte { return replaceAll(redact(b, secrets), echoes, RedactedText) }
	out.Request = req
	out.Response.Headers = s.headersCopy(t.Response.Headers)
	if t.Response.Encoded() {
		// Replacing bytes inside compressed data would corrupt it. Callers
		// check the decoded body with CheckEncoded before saving.
		return out
	}
	out.Response.Body = clean(t.Response.Body)
	if t.Response.Chunks != nil {
		out.Response.Chunks = make([]Chunk, len(t.Response.Chunks))
		for i, c := range t.Response.Chunks {
			out.Response.Chunks[i] = Chunk{Delay: c.Delay, Data: clean(c.Data)}
		}
	}
	return out
}

// secretValues collects the literal secret values carried by a request, so
// they can be removed even where no pattern would catch them.
func (s Scrubber) secretValues(h http.Header, rawQuery string) [][]byte {
	var out [][]byte
	add := func(v string) {
		v = strings.TrimSpace(v)
		if lower := strings.ToLower(v); strings.HasPrefix(lower, "bearer ") || strings.HasPrefix(lower, "basic ") {
			v = strings.TrimSpace(v[strings.IndexByte(v, ' ')+1:])
		}
		if len(v) >= 8 {
			out = append(out, []byte(v))
		}
	}
	for k, vs := range h {
		if s.headers[http.CanonicalHeaderKey(k)] {
			for _, v := range vs {
				add(v)
			}
		}
	}
	if q, err := url.ParseQuery(rawQuery); err == nil {
		for k, vs := range q {
			if s.params[strings.ToLower(k)] {
				for _, v := range vs {
					add(v)
				}
			}
		}
	}
	return out
}

func (s Scrubber) headersCopy(h http.Header) http.Header {
	if h == nil {
		return nil
	}
	out := http.Header{}
	for k, vs := range h {
		if s.headers[http.CanonicalHeaderKey(k)] {
			continue
		}
		out[k] = append([]string(nil), vs...)
	}
	return out
}

func (s Scrubber) query(raw string) string {
	if raw == "" {
		return raw
	}
	q, err := url.ParseQuery(raw)
	if err != nil {
		return string(redact([]byte(raw), nil))
	}
	changed := false
	for k := range q {
		if s.params[strings.ToLower(k)] {
			q[k] = []string{Redacted}
			changed = true
		}
	}
	if !changed {
		return raw
	}
	return q.Encode()
}

func redact(b []byte, secrets [][]byte) []byte {
	if len(b) == 0 {
		return b
	}
	out := append([]byte(nil), b...)
	for _, sec := range secrets {
		out = bytes.ReplaceAll(out, sec, []byte(Redacted))
	}
	for _, re := range secretPatterns {
		out = re.ReplaceAll(out, []byte(Redacted))
	}
	return out
}

// Leaks lists where a tape still holds a secret that scrubbing would have
// removed: a secret header, an unredacted key query parameter, or a value
// shaped like a provider key in a body or chunk. It names the place, never the
// secret, so the result is safe to print.
func (s Scrubber) Leaks(t Tape) []string {
	var out []string
	out = append(out, s.headerLeaks("request", t.Request.Headers)...)
	out = append(out, s.queryLeaks(t.Request.Query)...)
	if hasSecretPattern(t.Request.Body) {
		out = append(out, "request body")
	}
	out = append(out, s.headerLeaks("response", t.Response.Headers)...)
	if t.Response.Encoded() {
		body, err := t.Response.Decoded()
		switch {
		case err != nil:
			out = append(out, "response body (cannot decode its Content-Encoding)")
		case hasSecretPattern(body):
			out = append(out, "response body (decoded)")
		}
		return out
	}
	if hasSecretPattern(t.Response.Body) {
		out = append(out, "response body")
	}
	for i, c := range t.Response.Chunks {
		if hasSecretPattern(c.Data) {
			out = append(out, fmt.Sprintf("response chunk %d", i))
		}
	}
	return out
}

// ErrEncodedSecret is returned by CheckEncoded when a compressed response
// holds a secret or private text that scrubbing would have removed.
var ErrEncodedSecret = errors.New("compressed response holds a secret or redacted text")

// CheckEncoded decodes a compressed response and reports whether scrubbing
// would change it. Tape keeps compressed bytes exactly as received, so it
// cannot remove a secret from them; the caller must not save such a tape.
// It returns nil for a response without a content coding.
func (s Scrubber) CheckEncoded(t Tape) error {
	if !t.Response.Encoded() {
		return nil
	}
	body, err := t.Response.Decoded()
	if err != nil {
		return err
	}
	plain := t
	plain.Response = Response{Headers: http.Header{}, Body: body}
	if !bytes.Equal(s.Tape(plain).Response.Body, body) {
		return ErrEncodedSecret
	}
	return nil
}

func (s Scrubber) headerLeaks(side string, h http.Header) []string {
	var out []string
	for k := range h {
		name := http.CanonicalHeaderKey(k)
		if s.headers[name] || slices.ContainsFunc(h[k], func(v string) bool { return hasSecretPattern([]byte(v)) }) {
			out = append(out, side+" header "+name)
		}
	}
	sort.Strings(out)
	return out
}

func (s Scrubber) queryLeaks(raw string) []string {
	if raw == "" {
		return nil
	}
	var out []string
	if q, err := url.ParseQuery(raw); err == nil {
		for k, vs := range q {
			if s.params[strings.ToLower(k)] && slices.ContainsFunc(vs, func(v string) bool { return v != Redacted }) {
				out = append(out, "request query parameter "+k)
			}
		}
		sort.Strings(out)
	}
	if len(out) == 0 && hasSecretPattern([]byte(raw)) {
		out = append(out, "request query")
	}
	return out
}

// PrivateLeaks names the redaction rules that still match the request body of
// a tape, for example one recorded before the rule was added.
func (s Scrubber) PrivateLeaks(t Tape) []string {
	return s.redactor.Leaks(t.Request.Body)
}

func hasSecretPattern(b []byte) bool {
	for _, re := range secretPatterns {
		if re.Match(b) {
			return true
		}
	}
	return false
}
