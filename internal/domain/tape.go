// Package domain holds the tape format and the pure logic around it:
// request matching, secret scrubbing, diffs and replay timing. It does no I/O.
package domain

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

// FormatVersion is the tape file format version written by this build.
const FormatVersion = 1

// Request is an HTTP request as the proxy sees it, before or after scrubbing.
type Request struct {
	Method  string
	Path    string
	Query   string
	Headers http.Header
	Body    []byte
	// Scope is the tape scope (see ParseScope). It is not written into the
	// tape file: a tape's scope is the subdirectory it is stored in.
	Scope string
	// Route is the prefix of the route that sent the request upstream (see
	// Route). It is written to the tape but not used for matching: the
	// prefix is already part of Path.
	Route string
}

// Chunk is one read from an upstream response stream, with the time since the
// previous chunk (or since the response headers, for the first chunk).
type Chunk struct {
	Delay time.Duration
	Data  []byte
}

// Response is a recorded upstream response. Chunks is set for streamed
// responses (server-sent events) and Body otherwise.
type Response struct {
	Status  int
	Headers http.Header
	Latency time.Duration
	Body    []byte
	Chunks  []Chunk
}

// Streamed reports whether the response was captured chunk by chunk.
func (r Response) Streamed() bool { return r.Chunks != nil }

// Tape is one recorded exchange.
type Tape struct {
	Name       string
	Sequence   int
	RecordedAt time.Time
	Request    Request
	Response   Response
}

// IsEventStream reports whether a content type is a server-sent event stream.
func IsEventStream(contentType string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(contentType)), "text/event-stream")
}

// ErrInvalidTape is returned when a tape file cannot be decoded.
var ErrInvalidTape = errors.New("invalid tape")

// The file types below are the on-disk JSON shape. Bytes that are valid UTF-8
// are stored as strings so a tape stays readable; anything else is base64.

type tapeFile struct {
	Version    int          `json:"version"`
	Sequence   int          `json:"sequence"`
	RecordedAt time.Time    `json:"recorded_at"`
	Request    requestFile  `json:"request"`
	Response   responseFile `json:"response"`
}

type requestFile struct {
	Method     string          `json:"method"`
	Route      string          `json:"route,omitempty"`
	Path       string          `json:"path"`
	Query      string          `json:"query,omitempty"`
	Headers    http.Header     `json:"headers,omitempty"`
	Body       json.RawMessage `json:"body,omitempty"`
	BodyText   string          `json:"body_text,omitempty"`
	BodyBase64 string          `json:"body_base64,omitempty"`
}

type responseFile struct {
	Status     int         `json:"status"`
	Headers    http.Header `json:"headers,omitempty"`
	LatencyMS  float64     `json:"latency_ms"`
	Body       *string     `json:"body,omitempty"`
	BodyBase64 *string     `json:"body_base64,omitempty"`
	// omitzero, not omitempty: a stream that sent no chunks is written as
	// "chunks": [] so it still reads back as a stream.
	Chunks []chunkFile `json:"chunks,omitzero"`
}

type chunkFile struct {
	DelayMS    float64 `json:"delay_ms"`
	Data       string  `json:"data,omitempty"`
	DataBase64 string  `json:"data_base64,omitempty"`
}

// Encode renders a tape as indented JSON.
func Encode(t Tape) ([]byte, error) {
	f := tapeFile{
		Version:    FormatVersion,
		Sequence:   t.Sequence,
		RecordedAt: t.RecordedAt.UTC(),
		Request:    encodeRequest(t.Request),
		Response:   encodeResponse(t.Response),
	}
	out, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode tape: %w", err)
	}
	return append(out, '\n'), nil
}

// Decode parses a tape file. The name is taken from the caller.
func Decode(name string, data []byte) (Tape, error) {
	var f tapeFile
	if err := json.Unmarshal(data, &f); err != nil {
		return Tape{}, fmt.Errorf("%w %s: %w", ErrInvalidTape, name, err)
	}
	if f.Version != FormatVersion {
		return Tape{}, fmt.Errorf("%w %s: version %d, want %d", ErrInvalidTape, name, f.Version, FormatVersion)
	}
	if y := f.RecordedAt.UTC().Year(); y < 0 || y > 9999 {
		return Tape{}, fmt.Errorf("%w %s: recorded_at %s is outside years 0 to 9999 in UTC",
			ErrInvalidTape, name, f.RecordedAt.Format(time.RFC3339))
	}
	req, err := decodeRequest(f.Request)
	if err != nil {
		return Tape{}, fmt.Errorf("%w %s: %w", ErrInvalidTape, name, err)
	}
	resp, err := decodeResponse(f.Response)
	if err != nil {
		return Tape{}, fmt.Errorf("%w %s: %w", ErrInvalidTape, name, err)
	}
	seq := f.Sequence
	if seq < 1 {
		seq = 1
	}
	return Tape{Name: name, Sequence: seq, RecordedAt: f.RecordedAt, Request: req, Response: resp}, nil
}

func encodeRequest(r Request) requestFile {
	f := requestFile{Method: r.Method, Route: r.Route, Path: r.Path, Query: r.Query, Headers: r.Headers}
	switch {
	case len(r.Body) == 0:
	case json.Valid(r.Body):
		f.Body = json.RawMessage(r.Body)
	case utf8.Valid(r.Body):
		f.BodyText = string(r.Body)
	default:
		f.BodyBase64 = base64.StdEncoding.EncodeToString(r.Body)
	}
	return f
}

func decodeRequest(f requestFile) (Request, error) {
	r := Request{Method: f.Method, Route: f.Route, Path: f.Path, Query: f.Query, Headers: f.Headers}
	switch {
	case len(f.Body) > 0:
		r.Body = []byte(f.Body)
	case f.BodyText != "":
		r.Body = []byte(f.BodyText)
	case f.BodyBase64 != "":
		b, err := base64.StdEncoding.DecodeString(f.BodyBase64)
		if err != nil {
			return Request{}, fmt.Errorf("request body_base64: %w", err)
		}
		r.Body = b
	}
	return r, nil
}

func encodeResponse(r Response) responseFile {
	f := responseFile{Status: r.Status, Headers: r.Headers, LatencyMS: millis(r.Latency)}
	if r.Streamed() {
		f.Chunks = make([]chunkFile, len(r.Chunks))
		for i, c := range r.Chunks {
			f.Chunks[i] = chunkFile{DelayMS: millis(c.Delay)}
			if utf8.Valid(c.Data) {
				f.Chunks[i].Data = string(c.Data)
			} else {
				f.Chunks[i].DataBase64 = base64.StdEncoding.EncodeToString(c.Data)
			}
		}
		return f
	}
	if utf8.Valid(r.Body) {
		s := string(r.Body)
		f.Body = &s
	} else {
		s := base64.StdEncoding.EncodeToString(r.Body)
		f.BodyBase64 = &s
	}
	return f
}

func decodeResponse(f responseFile) (Response, error) {
	latency, err := fromMillis(f.LatencyMS)
	if err != nil {
		return Response{}, fmt.Errorf("response latency_ms: %w", err)
	}
	r := Response{Status: f.Status, Headers: f.Headers, Latency: latency}
	if f.Chunks != nil {
		r.Chunks = make([]Chunk, len(f.Chunks))
		for i, c := range f.Chunks {
			delay, err := fromMillis(c.DelayMS)
			if err != nil {
				return Response{}, fmt.Errorf("chunk %d delay_ms: %w", i, err)
			}
			data := []byte(c.Data)
			if c.DataBase64 != "" {
				b, err := base64.StdEncoding.DecodeString(c.DataBase64)
				if err != nil {
					return Response{}, fmt.Errorf("chunk %d data_base64: %w", i, err)
				}
				data = b
			}
			r.Chunks[i] = Chunk{Delay: delay, Data: data}
		}
		return r, nil
	}
	switch {
	case f.BodyBase64 != nil:
		b, err := base64.StdEncoding.DecodeString(*f.BodyBase64)
		if err != nil {
			return Response{}, fmt.Errorf("response body_base64: %w", err)
		}
		r.Body = b
	case f.Body != nil:
		r.Body = []byte(*f.Body)
	}
	return r, nil
}

// millis converts a duration to milliseconds rounded to the microsecond.
func millis(d time.Duration) float64 {
	return float64(d.Microseconds()) / 1000
}

// maxMillis bounds a delay or latency so it converts to a time.Duration
// without overflow. A day is far longer than any real response.
const maxMillis = float64(24 * time.Hour / time.Millisecond)

func fromMillis(ms float64) (time.Duration, error) {
	if ms < -maxMillis || ms > maxMillis {
		return 0, fmt.Errorf("%g ms is outside ±24 h", ms)
	}
	return time.Duration(ms * float64(time.Millisecond)).Round(time.Microsecond), nil
}
