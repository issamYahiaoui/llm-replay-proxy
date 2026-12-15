package domain

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Tape reads only the content codings below, so it can check a compressed
// response for secrets before it reaches a tape. The proxy offers the
// upstream no other coding when it keeps the encoding.
var readableCodings = map[string]bool{"gzip": true, "x-gzip": true, "deflate": true}

// MaxDecodedBody bounds how many bytes a compressed body may expand to when
// Tape decodes it, so a hand-made tape cannot exhaust memory.
const MaxDecodedBody = 64 << 20

// ErrUnreadableEncoding is returned for a content coding Tape cannot decode.
var ErrUnreadableEncoding = errors.New("unreadable content encoding")

// ContentCodings lists the codings in a Content-Encoding header, in the
// order they were applied, lower case and without "identity".
func ContentCodings(h http.Header) []string {
	var out []string
	for _, v := range h.Values("Content-Encoding") {
		for _, c := range strings.Split(v, ",") {
			if c = strings.ToLower(strings.TrimSpace(c)); c != "" && c != "identity" {
				out = append(out, c)
			}
		}
	}
	return out
}

// Encoded reports whether a response body is stored as compressed bytes.
func (r Response) Encoded() bool { return len(ContentCodings(r.Headers)) > 0 }

// Bytes returns the body as the client received it: the body, or every chunk
// joined for a stream.
func (r Response) Bytes() []byte {
	if !r.Streamed() {
		return r.Body
	}
	var b bytes.Buffer
	for _, c := range r.Chunks {
		b.Write(c.Data)
	}
	return b.Bytes()
}

// Decoded returns the response body with its content codings undone.
func (r Response) Decoded() ([]byte, error) {
	data := r.Bytes()
	codings := ContentCodings(r.Headers)
	for i := len(codings) - 1; i >= 0; i-- {
		var err error
		if data, err = decode(codings[i], data); err != nil {
			return nil, err
		}
	}
	return data, nil
}

func decode(coding string, data []byte) ([]byte, error) {
	if !readableCodings[coding] {
		return nil, fmt.Errorf("%w %q: Tape reads gzip and deflate", ErrUnreadableEncoding, coding)
	}
	var (
		r   io.ReadCloser
		err error
	)
	if coding == "deflate" {
		// HTTP deflate is zlib-wrapped, but some servers send raw deflate.
		if r, err = zlib.NewReader(bytes.NewReader(data)); err != nil {
			r = flate.NewReader(bytes.NewReader(data))
		}
	} else if r, err = gzip.NewReader(bytes.NewReader(data)); err != nil {
		return nil, fmt.Errorf("decode %s: %w", coding, err)
	}
	defer func() { _ = r.Close() }()
	out, err := io.ReadAll(io.LimitReader(r, MaxDecodedBody+1))
	if err != nil {
		return nil, fmt.Errorf("decode %s: %w", coding, err)
	}
	if len(out) > MaxDecodedBody {
		return nil, fmt.Errorf("decode %s: body expands beyond %d MiB", coding, MaxDecodedBody>>20)
	}
	return out, nil
}

// ReadableAcceptEncoding keeps the entries of a client's Accept-Encoding
// header that name a coding Tape can read (or identity), so the upstream
// never answers with one it cannot check for secrets. It returns "" when no
// entry is left, which means identity.
func ReadableAcceptEncoding(values []string) string {
	var keep []string
	for _, v := range values {
		for _, entry := range strings.Split(v, ",") {
			entry = strings.TrimSpace(entry)
			coding, _, _ := strings.Cut(entry, ";")
			coding = strings.ToLower(strings.TrimSpace(coding))
			if readableCodings[coding] || coding == "identity" {
				keep = append(keep, entry)
			}
		}
	}
	return strings.Join(keep, ", ")
}
