// Command stats generates the README "By the numbers" table.
//
// Size, test and dependency rows are measured here; performance rows come
// from bench/results.json, written by `make bench`. With --check it
// recomputes the deterministic rows and fails if bench/stats.json or the
// README table is out of date.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	readme      = "README.md"
	statsFile   = "bench/stats.json"
	resultsFile = "bench/results.json"
)

// Stats is the measured state of the repo, written to bench/stats.json.
type Stats struct {
	GoSourceLines int            `json:"go_source_lines"`
	GoSourceFiles int            `json:"go_source_files"`
	GoTestLines   int            `json:"go_test_lines"`
	ExampleLines  map[string]int `json:"example_lines"`
	Tests         int            `json:"tests"`
	Coverage      float64        `json:"coverage_percent"`
	TestSeconds   float64        `json:"test_wall_seconds"`
	DirectDeps    int            `json:"direct_runtime_dependencies"`
	OtelDeps      int            `json:"direct_runtime_dependencies_otel_build"`
	BinaryBytes   int64          `json:"binary_bytes"`
	BinaryTarget  string         `json:"binary_target"`
}

type benchResults struct {
	Commit     string         `json:"commit"`
	Date       string         `json:"date"`
	Machine    string         `json:"machine"`
	Runs       int            `json:"runs"`
	Warmup     int            `json:"warmup"`
	ChunkDelay string         `json:"fake_chunk_delay"`
	Chunks     int            `json:"chunks_per_stream"`
	Throughput map[string]any `json:"replay_throughput"`
	Metrics    []struct {
		Name string  `json:"name"`
		P50  float64 `json:"p50"`
		P95  float64 `json:"p95"`
	} `json:"metrics"`
}

func main() {
	check := flag.Bool("check", false, "fail if bench/stats.json or the README table is out of date")
	flag.Parse()
	if *check {
		if err := runCheck(); err != nil {
			log.Fatalf("stats out of date: %v\nrun `make stats` and commit the result", err)
		}
		fmt.Println("stats up to date")
		return
	}
	s, err := measure()
	if err != nil {
		log.Fatal(err)
	}
	data, _ := json.MarshalIndent(s, "", "  ")
	if err := os.WriteFile(statsFile, append(data, '\n'), 0o644); err != nil {
		log.Fatal(err)
	}
	if err := writeReadme(s); err != nil {
		log.Fatal(err)
	}
	fmt.Print(table(s, loadBench()))
}

func measure() (Stats, error) {
	var s Stats
	var err error
	if err = sizes(&s); err != nil {
		return s, err
	}
	if err = deps(&s); err != nil {
		return s, err
	}
	if err = testStats(&s); err != nil {
		return s, err
	}
	return s, binarySize(&s)
}

func runCheck() error {
	var committed Stats
	data, err := os.ReadFile(statsFile)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, &committed); err != nil {
		return err
	}
	var fresh Stats
	if err := sizes(&fresh); err != nil {
		return err
	}
	if err := deps(&fresh); err != nil {
		return err
	}
	if fresh.Tests, err = countTests(); err != nil {
		return err
	}
	if fresh.GoSourceLines != committed.GoSourceLines || fresh.GoTestLines != committed.GoTestLines ||
		fmt.Sprint(fresh.ExampleLines) != fmt.Sprint(committed.ExampleLines) {
		return fmt.Errorf("line counts changed: now %d source / %d test / examples %v", fresh.GoSourceLines, fresh.GoTestLines, fresh.ExampleLines)
	}
	if fresh.Tests != committed.Tests {
		return fmt.Errorf("test count changed: now %d, table says %d", fresh.Tests, committed.Tests)
	}
	if fresh.DirectDeps != committed.DirectDeps || fresh.OtelDeps != committed.OtelDeps {
		return fmt.Errorf("dependency count changed: now %d (otel build %d)", fresh.DirectDeps, fresh.OtelDeps)
	}
	for name, want := range blocks(committed, loadBench()) {
		current, err := readmeSection(name)
		if err != nil {
			return err
		}
		if strings.TrimSpace(current) != strings.TrimSpace(want) {
			return fmt.Errorf("README %s block does not match bench/stats.json and bench/results.json", name)
		}
	}
	return nil
}

type sccLang struct {
	Name  string `json:"Name"`
	Code  int    `json:"Code"`
	Count int    `json:"Count"`
}

func scc(args ...string) ([]sccLang, error) {
	bin := os.Getenv("SCC")
	if bin == "" {
		bin = "scc"
	}
	out, err := exec.Command(bin, append([]string{"--format", "json", "--no-cocomo"}, args...)...).Output()
	if err != nil {
		return nil, fmt.Errorf("scc (install: go install github.com/boyter/scc/v3@v3.5.0): %w", err)
	}
	var langs []sccLang
	return langs, json.Unmarshal(out, &langs)
}

func sizes(s *Stats) error {
	src, err := scc("--include-ext", "go", "-M", `_test\.go$`, "cmd", "internal", "tools")
	if err != nil {
		return err
	}
	all, err := scc("--include-ext", "go", "cmd", "internal", "tools")
	if err != nil {
		return err
	}
	for _, l := range src {
		s.GoSourceLines += l.Code
		s.GoSourceFiles += l.Count
	}
	for _, l := range all {
		s.GoTestLines += l.Code
	}
	s.GoTestLines -= s.GoSourceLines
	ex, err := scc("--include-ext", "go,py,ts", "-M", "node_modules", "-M", `\.venv`, "examples")
	if err != nil {
		return err
	}
	s.ExampleLines = map[string]int{}
	for _, l := range ex {
		s.ExampleLines[l.Name] = l.Code
	}
	return nil
}

func deps(s *Stats) error {
	var err error
	if s.DirectDeps, err = directDeps(""); err != nil {
		return err
	}
	s.OtelDeps, err = directDeps("otel")
	return err
}

// directDeps counts the modules whose packages the tape binary's own
// packages import directly, for a set of build tags.
func directDeps(tags string) (int, error) {
	out, err := exec.Command("go", "list", "-tags", tags, "-deps",
		"-f", `{{if .Module}}{{if .Module.Main}}{{range .Imports}}{{.}} {{end}}{{end}}{{end}}`, "./cmd/tape").Output()
	if err != nil {
		return 0, fmt.Errorf("go list imports: %w", err)
	}
	imports := strings.Fields(string(out))
	if len(imports) == 0 {
		return 0, nil
	}
	args := append([]string{"list", "-tags", tags, "-f", `{{with .Module}}{{if not .Main}}{{.Path}}{{end}}{{end}}`}, imports...)
	out, err = exec.Command("go", args...).Output()
	if err != nil {
		return 0, fmt.Errorf("go list modules: %w", err)
	}
	modules := map[string]bool{}
	for _, m := range strings.Fields(string(out)) {
		modules[m] = true
	}
	return len(modules), nil
}

func countTests() (int, error) {
	out, err := exec.Command("go", "test", "-tags", "otel", "-list", ".", "./...").Output()
	if err != nil {
		return 0, fmt.Errorf("go test -list: %w", err)
	}
	n := 0
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "Test") {
			n++
		}
	}
	return n, nil
}

func testStats(s *Stats) error {
	profile := filepath.Join(os.TempDir(), "tape-coverage.out")
	start := time.Now()
	cmd := exec.Command("go", "test", "-tags", "otel", "-count=1", "-coverpkg=./internal/...", "-coverprofile="+profile, "./...")
	cmd.Stderr = os.Stderr
	if out, err := cmd.Output(); err != nil {
		return fmt.Errorf("go test: %w\n%s", err, out)
	}
	s.TestSeconds = round(time.Since(start).Seconds(), 1)
	out, err := exec.Command("go", "tool", "cover", "-func="+profile).Output()
	if err != nil {
		return fmt.Errorf("go tool cover: %w", err)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	fields := strings.Fields(lines[len(lines)-1])
	pct, err := strconv.ParseFloat(strings.TrimSuffix(fields[len(fields)-1], "%"), 64)
	if err != nil {
		return fmt.Errorf("parse coverage: %w", err)
	}
	s.Coverage = pct
	s.Tests, err = countTests()
	return err
}

func binarySize(s *Stats) error {
	out := filepath.Join(os.TempDir(), "tape-size-bin")
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags", "-s -w", "-o", out, "./cmd/tape")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH=amd64")
	if b, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("build: %w\n%s", err, b)
	}
	fi, err := os.Stat(out)
	if err != nil {
		return err
	}
	s.BinaryBytes = fi.Size()
	s.BinaryTarget = "linux/amd64, " + runtime.Version()
	return nil
}

func loadBench() *benchResults {
	data, err := os.ReadFile(resultsFile)
	if err != nil {
		return nil
	}
	var b benchResults
	if json.Unmarshal(data, &b) != nil {
		return nil
	}
	return &b
}

func table(s Stats, b *benchResults) string {
	var t strings.Builder
	t.WriteString("| What | Number | How it was measured |\n|---|---|---|\n")
	fmt.Fprintf(&t, "| Go source | %s lines in %d files | `scc`, code lines in `cmd/ internal/ tools/`, tests excluded |\n", thousands(s.GoSourceLines), s.GoSourceFiles)
	fmt.Fprintf(&t, "| Go tests | %s lines | `scc`, code lines in `*_test.go` |\n", thousands(s.GoTestLines))
	fmt.Fprintf(&t, "| Examples | %s | `scc`, code lines in `examples/` |\n", exampleList(s.ExampleLines))
	fmt.Fprintf(&t, "| Tests | %d tests, %.1f%% statement coverage, %.1f s wall time | `go test -tags otel -coverpkg=./internal/... ./...` |\n", s.Tests, s.Coverage, s.TestSeconds)
	fmt.Fprintf(&t, "| Direct runtime dependencies | %d in the default binary, %d with `-tags otel` | modules imported by `./cmd/tape` and its packages (`go list -deps`) |\n", s.DirectDeps, s.OtelDeps)
	fmt.Fprintf(&t, "| Binary size | %.1f MB | `tape`, %s, `-trimpath -ldflags \"-s -w\"` |\n", float64(s.BinaryBytes)/1e6, s.BinaryTarget)
	if b == nil {
		t.WriteString("\nPerformance rows appear after `make bench`.\n")
		return t.String()
	}
	label := map[string]string{
		"request_overhead_passthrough": "Overhead per request (passthrough)",
		"chunk_overhead_passthrough":   "Overhead per stream chunk (passthrough)",
		"chunk_overhead_record":        "Overhead per stream chunk (record, incl. tape write)",
		"replay_stream_latency":        "Replay of a full stream (instant timing)",
	}
	for _, m := range b.Metrics {
		runs := b.Runs
		if n, ok := b.Throughput["requests"].(float64); ok && m.Name == "replay_stream_latency" {
			runs = int(n)
		}
		fmt.Fprintf(&t, "| %s | p50 %s, p95 %s | `make bench`, %d runs after %d warm-up |\n", label[m.Name], micros(m.P50), micros(m.P95), runs, b.Warmup)
	}
	if rps, ok := b.Throughput["requests_per_second"].(float64); ok {
		fmt.Fprintf(&t, "| Replay throughput | %s streamed responses/s, one client | `make bench`, %v sequential requests |\n", thousands(int(rps)), b.Throughput["requests"])
	}
	fmt.Fprintf(&t, "\nPerformance: %s, commit `%s`, %s. Overhead is the paired difference between a direct call and the same call through Tape, against the built-in fake LLM with a fixed %s delay per chunk (%d chunks per stream). Raw samples: [`bench/results.json`](bench/results.json).\n",
		b.Machine, b.Commit, b.Date[:10], b.ChunkDelay, b.Chunks)
	return t.String()
}

func micros(v float64) string {
	if v >= 1000 {
		return fmt.Sprintf("%.2f ms", v/1000)
	}
	return fmt.Sprintf("%.0f µs", v)
}

func exampleList(m map[string]int) string {
	var parts []string
	for _, lang := range []string{"Python", "TypeScript", "Go"} {
		if n, ok := m[lang]; ok {
			parts = append(parts, fmt.Sprintf("%s %d", lang, n))
		}
	}
	return strings.Join(parts, ", ") + " lines"
}

func thousands(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func round(v float64, places int) float64 {
	p := 1.0
	for range places {
		p *= 10
	}
	return float64(int(v*p+0.5)) / p
}

// blocks are the generated README sections, by marker name.
func blocks(s Stats, b *benchResults) map[string]string {
	return map[string]string{"STATS": table(s, b), "HEADLINE": headline(b)}
}

func headline(b *benchResults) string {
	if b == nil {
		return "Run `make bench` to measure the headline number.\n"
	}
	for _, m := range b.Metrics {
		if m.Name == "chunk_overhead_passthrough" {
			return fmt.Sprintf("**Tape adds %s per stream chunk at the median (p95 %s)** while relaying a live stream, measured over %d paired runs against a fake provider with a fixed delay. Reproduce with `make bench`.\n",
				micros(m.P50), micros(m.P95), b.Runs)
		}
	}
	return "Run `make bench` to measure the headline number.\n"
}

func markers(name string) (string, string) {
	return "<!-- " + name + ":START -->", "<!-- " + name + ":END -->"
}

func readmeSection(name string) (string, error) {
	data, err := os.ReadFile(readme)
	if err != nil {
		return "", err
	}
	startMarker, endMarker := markers(name)
	start := bytes.Index(data, []byte(startMarker))
	end := bytes.Index(data, []byte(endMarker))
	if start < 0 || end < start {
		return "", fmt.Errorf("README has no %s ... %s block", startMarker, endMarker)
	}
	return string(data[start+len(startMarker) : end]), nil
}

func writeReadme(s Stats) error {
	data, err := os.ReadFile(readme)
	if err != nil {
		return err
	}
	for name, content := range blocks(s, loadBench()) {
		startMarker, endMarker := markers(name)
		start := bytes.Index(data, []byte(startMarker))
		end := bytes.Index(data, []byte(endMarker))
		if start < 0 || end < start {
			return fmt.Errorf("README has no %s ... %s block", startMarker, endMarker)
		}
		var out bytes.Buffer
		out.Write(data[:start+len(startMarker)])
		out.WriteString("\n" + content)
		out.Write(data[end:])
		data = out.Bytes()
	}
	return os.WriteFile(readme, data, 0o644)
}
