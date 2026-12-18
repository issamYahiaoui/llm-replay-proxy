// Command otlpsink is a minimal OTLP/HTTP trace receiver for smoke tests.
//
// It listens for protobuf trace exports, prints the name of every span it
// receives, and exits 0 as soon as a span with the wanted name arrives, or 1
// when the timeout passes first. It is not a collector: no storage, no
// metrics, no logs.
//
//	go run ./tools/otlpsink -listen 127.0.0.1:4318 -span "chat example-model"
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"

	coltracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"google.golang.org/protobuf/proto"
)

const maxBody = 4 << 20

func main() {
	listen := flag.String("listen", "127.0.0.1:4318", "address to listen on")
	span := flag.String("span", "", "exit 0 once a span with this name arrives (required)")
	timeout := flag.Duration("timeout", 30*time.Second, "give up after this long")
	ready := flag.String("ready-file", "", "write this file once listening")
	flag.Parse()
	if *span == "" {
		fmt.Fprintln(os.Stderr, "otlpsink: -span is required")
		os.Exit(2)
	}
	if err := run(*listen, *span, *timeout, *ready); err != nil {
		fmt.Fprintln(os.Stderr, "otlpsink:", err)
		os.Exit(1)
	}
}

func run(addr, want string, timeout time.Duration, readyFile string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	found := make(chan struct{})
	srv := &http.Server{Handler: newHandler(want, found, os.Stdout), ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	defer func() { _ = srv.Shutdown(context.Background()) }()
	if readyFile != "" {
		if err := os.WriteFile(readyFile, []byte(ln.Addr().String()), 0o600); err != nil {
			return err
		}
	}
	select {
	case <-found:
		return nil
	case <-time.After(timeout):
		return fmt.Errorf("no span named %q within %s", want, timeout)
	}
}

// newHandler accepts OTLP/HTTP protobuf trace exports and closes found the
// first time a span named want arrives.
func newHandler(want string, found chan struct{}, out io.Writer) http.Handler {
	closed := false
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/traces", func(w http.ResponseWriter, r *http.Request) {
		names, err := spanNames(http.MaxBytesReader(w, r.Body, maxBody))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		for _, name := range names {
			_, _ = fmt.Fprintln(out, "span:", name)
			if name == want && !closed {
				closed = true
				close(found)
			}
		}
		b, _ := proto.Marshal(&coltracepb.ExportTraceServiceResponse{})
		w.Header().Set("Content-Type", "application/x-protobuf")
		_, _ = w.Write(b)
	})
	// Metrics and logs are accepted and dropped so exporters do not log errors.
	mux.HandleFunc("POST /v1/metrics", discard)
	mux.HandleFunc("POST /v1/logs", discard)
	return serialized(mux)
}

func discard(_ http.ResponseWriter, r *http.Request) { _, _ = io.Copy(io.Discard, r.Body) }

func spanNames(body io.Reader) ([]string, error) {
	raw, err := io.ReadAll(body)
	if err != nil {
		return nil, err
	}
	var req coltracepb.ExportTraceServiceRequest
	if err := proto.Unmarshal(raw, &req); err != nil {
		return nil, errors.New("not an OTLP protobuf trace export")
	}
	var names []string
	for _, rs := range req.ResourceSpans {
		for _, ss := range rs.ScopeSpans {
			for _, s := range ss.Spans {
				names = append(names, s.Name)
			}
		}
	}
	return names, nil
}

// serialized runs one request at a time, which keeps the handler state simple.
func serialized(h http.Handler) http.Handler {
	sem := make(chan struct{}, 1)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sem <- struct{}{}
		defer func() { <-sem }()
		h.ServeHTTP(w, r)
	})
}
