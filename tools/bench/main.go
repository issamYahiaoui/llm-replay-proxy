// Command bench measures the overhead Tape adds and its replay throughput.
//
// Every measurement runs against the in-process fake LLM (internal/fakellm)
// with a known fixed delay per chunk, so the provider's own time is constant
// and the difference between a direct call and a proxied call is the proxy.
// Requests are paired (direct, then proxied) so drift cancels out.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/adapters/filestore"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/adapters/upstream"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/api"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/application"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/domain"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/fakellm"
)

const (
	streamBody   = `{"model":"bench","stream":true,"messages":[{"role":"user","content":"bench"}]}`
	completeBody = `{"model":"bench","messages":[{"role":"user","content":"bench"}]}`
)

// Metric is one measured quantity with its raw samples in microseconds.
type Metric struct {
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Unit        string    `json:"unit"`
	P50         float64   `json:"p50"`
	P95         float64   `json:"p95"`
	Samples     []float64 `json:"samples"`
}

// Results is the file written to bench/results.json.
type Results struct {
	Commit     string            `json:"commit"`
	Date       string            `json:"date"`
	GoVersion  string            `json:"go_version"`
	Machine    string            `json:"machine"`
	Warmup     int               `json:"warmup"`
	Runs       int               `json:"runs"`
	ChunkDelay string            `json:"fake_chunk_delay"`
	Chunks     int               `json:"chunks_per_stream"`
	Metrics    []Metric          `json:"metrics"`
	Throughput map[string]any    `json:"replay_throughput"`
	Notes      map[string]string `json:"notes"`
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	runs := flag.Int("runs", 200, "measured runs per metric (at least 30)")
	warmup := flag.Int("warmup", 20, "warm-up runs per metric, discarded")
	out := flag.String("out", "bench/results.json", "output file")
	flag.Parse()
	if *runs < 30 {
		return errors.New("runs must be at least 30")
	}

	tapeDir, err := os.MkdirTemp("", "tape-bench-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tapeDir) }()

	const delay = 2 * time.Millisecond
	fake := httptest.NewServer(fakellm.Server{ChunkDelay: delay, Words: 10})
	defer fake.Close()
	client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 16, DisableCompression: true}}

	pass := proxyServer(application.ModePassthrough, fake.URL, tapeDir)
	defer pass.Close()
	rec := proxyServer(application.ModeRecord, fake.URL, tapeDir)
	defer rec.Close()

	chunks := len(readStream(client, fake.URL, streamBody))
	res := Results{
		Commit: gitCommit(), Date: time.Now().UTC().Format(time.RFC3339), GoVersion: runtime.Version(),
		Machine: machine(), Warmup: *warmup, Runs: *runs, ChunkDelay: delay.String(), Chunks: chunks,
		Notes: map[string]string{
			"method": "paired runs: direct call to the fake, then the same call through Tape; overhead = proxied - direct",
			"clock":  "Go monotonic clock (time.Since)",
		},
	}

	res.Metrics = append(res.Metrics,
		paired("request_overhead_passthrough", "Added latency per non-streamed request, passthrough mode", *warmup, *runs, 1,
			func() { post(client, fake.URL, completeBody) }, func() { post(client, pass.URL, completeBody) }),
		paired("chunk_overhead_passthrough", fmt.Sprintf("Added latency per stream chunk, passthrough mode (%d chunks)", chunks), *warmup, *runs, chunks,
			func() { readStream(client, fake.URL, streamBody) }, func() { readStream(client, pass.URL, streamBody) }),
		paired("chunk_overhead_record", fmt.Sprintf("Added latency per stream chunk, record mode incl. tape write (%d chunks)", chunks), *warmup, *runs, chunks,
			func() { readStream(client, fake.URL, streamBody) }, func() { readStream(client, rec.URL, streamBody) }),
	)

	replay := proxyServer(application.ModeReplay, "", tapeDir)
	defer replay.Close()
	latency, throughput := replayThroughput(client, replay.URL, *warmup, *runs*5)
	res.Metrics = append(res.Metrics, latency)
	res.Throughput = throughput

	data, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(*out, append(data, '\n'), 0o644); err != nil {
		return err
	}
	for _, m := range res.Metrics {
		fmt.Printf("%-30s p50 %8.1f %s  p95 %8.1f %s\n", m.Name, m.P50, m.Unit, m.P95, m.Unit)
	}
	fmt.Printf("%-30s %.0f req/s\n", "replay_throughput", throughput["requests_per_second"])
	return nil
}

func proxyServer(mode application.Mode, upstreamURL, dir string) *httptest.Server {
	cfg := application.Config{Mode: mode, Store: filestore.New(dir), Timing: domain.Instant()}
	if upstreamURL != "" {
		up, err := upstream.New(upstreamURL)
		if err != nil {
			log.Fatal(err)
		}
		cfg.Upstream = up
	}
	p := application.New(cfg)
	if mode == application.ModeReplay {
		if _, err := p.Load(context.Background()); err != nil {
			log.Fatal(err)
		}
	}
	return httptest.NewServer(api.New(p, slog.New(slog.NewTextHandler(io.Discard, nil))))
}

func paired(name, desc string, warmup, runs, perUnit int, direct, proxied func()) Metric {
	for range warmup {
		direct()
		proxied()
	}
	samples := make([]float64, 0, runs)
	for range runs {
		t0 := time.Now()
		direct()
		d := time.Since(t0)
		t1 := time.Now()
		proxied()
		p := time.Since(t1)
		samples = append(samples, float64((p-d).Microseconds())/float64(perUnit))
	}
	return summarise(name, desc, "µs", samples)
}

func replayThroughput(client *http.Client, url string, warmup, runs int) (Metric, map[string]any) {
	for range warmup {
		readStream(client, url, streamBody)
	}
	samples := make([]float64, 0, runs)
	start := time.Now()
	for range runs {
		t := time.Now()
		readStream(client, url, streamBody)
		samples = append(samples, float64(time.Since(t).Microseconds()))
	}
	total := time.Since(start)
	m := summarise("replay_stream_latency", "Full streamed response replayed with instant timing, one client", "µs", samples)
	return m, map[string]any{
		"requests":            runs,
		"seconds":             total.Seconds(),
		"requests_per_second": float64(runs) / total.Seconds(),
		"clients":             1,
	}
}

func summarise(name, desc, unit string, samples []float64) Metric {
	sorted := append([]float64(nil), samples...)
	sort.Float64s(sorted)
	return Metric{Name: name, Description: desc, Unit: unit, P50: percentile(sorted, 50), P95: percentile(sorted, 95), Samples: samples}
}

// percentile uses the nearest-rank method on sorted samples.
func percentile(sorted []float64, p int) float64 {
	if len(sorted) == 0 {
		return 0
	}
	rank := (p*len(sorted) + 99) / 100
	return sorted[max(rank-1, 0)]
}

func post(client *http.Client, url, body string) {
	resp, err := client.Post(url+"/v1/chat/completions", "application/json", strings.NewReader(body))
	if err != nil {
		log.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		log.Fatalf("status %d from %s", resp.StatusCode, url)
	}
}

func readStream(client *http.Client, url, body string) [][]byte {
	resp, err := client.Post(url+"/v1/chat/completions", "application/json", strings.NewReader(body))
	if err != nil {
		log.Fatal(err)
	}
	data, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		log.Fatalf("status %d from %s", resp.StatusCode, url)
	}
	if err != nil {
		log.Fatal(err)
	}
	return bytes.SplitAfter(bytes.TrimSuffix(data, []byte("\n\n")), []byte("\n\n"))
}

func gitCommit() string {
	out, err := exec.Command("git", "rev-parse", "--short", "HEAD").Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}

func machine() string {
	model := "unknown CPU"
	if data, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if name, ok := strings.CutPrefix(line, "model name"); ok {
				model = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(name), ":"))
				break
			}
		}
	}
	return fmt.Sprintf("%s/%s, %d CPUs, %s", runtime.GOOS, runtime.GOARCH, runtime.NumCPU(), model)
}
