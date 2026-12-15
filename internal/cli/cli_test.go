package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/application"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/domain"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/fakellm"
)

func fakeEnv(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestParseServeDefaultsAndEnv(t *testing.T) {
	cfg, err := ParseServe(nil, fakeEnv(nil), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Mode != application.ModeReplay || cfg.Listen != "127.0.0.1:8787" || cfg.Dir != "tapes" || cfg.Timing.String() != "instant" {
		t.Fatalf("defaults: %+v", cfg)
	}
	if strings.Join(cfg.IgnoredFields, ",") != strings.Join(domain.DefaultIgnoredFields, ",") {
		t.Fatalf("ignored: %v", cfg.IgnoredFields)
	}
	cfg, err = ParseServe([]string{"--timing", "scaled:0.5"}, fakeEnv(map[string]string{
		"TAPE_MODE": "record", "TAPE_UPSTREAM": "https://api.openai.com", "TAPE_IGNORE": "user, seed",
	}), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Mode != application.ModeRecord || cfg.Timing.String() != "scaled:0.5" || len(cfg.IgnoredFields) != 2 {
		t.Fatalf("env: %+v", cfg)
	}
}

func TestParseServeRoutes(t *testing.T) {
	cfg, err := ParseServe([]string{"--mode", "record", "--route", "/anthropic=https://api.anthropic.com", "--route", "/openai=https://api.openai.com"}, fakeEnv(nil), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(cfg.Routes.Prefixes(), ","); got != "/anthropic,/openai" {
		t.Fatalf("routes without --upstream: %s", got)
	}
	cfg, err = ParseServe([]string{"--mode", "record"}, fakeEnv(map[string]string{
		"TAPE_ROUTES": "/anthropic=https://api.anthropic.com", "TAPE_UPSTREAM": "https://api.openai.com",
	}), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(cfg.Routes.Prefixes(), ","); got != "(default),/anthropic" {
		t.Fatalf("routes from env: %s", got)
	}
	// A --route flag replaces TAPE_ROUTES, as every flag replaces its variable.
	cfg, err = ParseServe([]string{"--route", "/b=https://b.example"}, fakeEnv(map[string]string{"TAPE_ROUTES": "/a=https://a.example"}), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(cfg.Routes.Prefixes(), ","); got != "/b" {
		t.Fatalf("flag over env: %s", got)
	}
}

func TestParseServeRedactRules(t *testing.T) {
	cfg, err := ParseServe([]string{"--redact", `messages.*.content=\S+@\S+`, "--redact", "system=a,b"}, fakeEnv(nil), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.RedactRules) != 2 || cfg.RedactRules[1].Spec != "system=a,b" {
		t.Fatalf("flags: %+v", cfg.RedactRules)
	}
	// TAPE_REDACT holds one rule per line, so a pattern may contain commas.
	cfg, err = ParseServe(nil, fakeEnv(map[string]string{"TAPE_REDACT": "a=x{1,3}\n\n b.c=y \n"}), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.RedactRules) != 2 || cfg.RedactRules[0].Spec != "a=x{1,3}" || cfg.RedactRules[1].Spec != "b.c=y" {
		t.Fatalf("env: %+v", cfg.RedactRules)
	}
}

func TestParseServeRejectsBadConfig(t *testing.T) {
	cases := [][]string{
		{"--mode", "record"},
		{"--mode", "record-missing"},
		{"--mode", "rewind"},
		{"--timing", "fast"},
		{"--tapes", " "},
		{"--log", "xml"},
		{"extra"},
		{"--mode", "record", "--route", "anthropic=https://api.anthropic.com"},
		{"--route", "/a=https://x", "--route", "/a=https://y"},
		{"--route", "/a=not-a-url"},
		{"--redact", "messages.*.content"},
		{"--redact", "messages=("},
	}
	for _, args := range cases {
		if _, err := ParseServe(args, fakeEnv(nil), io.Discard); err == nil {
			t.Errorf("%v: want error", args)
		}
	}
}

func TestMainCommands(t *testing.T) {
	var out, errb bytes.Buffer
	if code := Main([]string{"version"}, &out, &errb); code != 0 || strings.TrimSpace(out.String()) != Version {
		t.Fatalf("version: %d %q", code, out.String())
	}
	if code := Main(nil, &out, &errb); code != 2 {
		t.Fatalf("no args: %d", code)
	}
	if code := Main([]string{"nope"}, &out, &errb); code != 2 {
		t.Fatalf("unknown: %d", code)
	}
	if code := Main([]string{"serve", "--mode", "x"}, &out, &errb); code != 1 {
		t.Fatalf("bad serve: %d", code)
	}
}

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	return ln.Addr().String()
}

func waitHealthy(t *testing.T, base string) {
	t.Helper()
	for range 100 {
		if resp, err := http.Get(base + "/__tape/health"); err == nil {
			_ = resp.Body.Close()
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("proxy did not start")
}

// TestServeRecordReplayAndReport runs the real serve command end to end.
func TestServeRecordReplayAndReport(t *testing.T) {
	fake := httptest.NewServer(fakellm.Server{Words: 3})
	defer fake.Close()
	dir := filepath.Join(t.TempDir(), "tapes")
	reportFile := filepath.Join(t.TempDir(), "report.json")
	body := `{"model":"m","stream":true,"messages":[]}`

	run := func(mode string, extra ...string) (string, func() string) {
		addr := freeAddr(t)
		var stderr bytes.Buffer
		done := make(chan struct{})
		args := append([]string{"serve", "--mode", mode, "--listen", addr, "--tapes", dir, "--upstream", fake.URL}, extra...)
		go func() { Main(args, io.Discard, &stderr); close(done) }()
		base := "http://" + addr
		waitHealthy(t, base)
		return base, func() string {
			_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
			<-done
			return stderr.String()
		}
	}

	base, stop := run("record")
	resp, err := http.Post(base+"/v1/chat/completions", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if log := stop(); !strings.Contains(log, "recorded  1") {
		t.Fatalf("record report:\n%s", log)
	}

	base, stop = run("replay", "--report-file", reportFile)
	resp, err = http.Post(base+"/v1/chat/completions", "application/json", strings.NewReader(body))
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("replay: %v %v", resp, err)
	}
	_ = resp.Body.Close()
	var out bytes.Buffer
	if code := Main([]string{"report", "--url", base, "--strict"}, &out, io.Discard); code != 0 || !strings.Contains(out.String(), "result: ok") {
		t.Fatalf("report command: %d\n%s", code, out.String())
	}
	stop()
	data, err := os.ReadFile(reportFile)
	if err != nil {
		t.Fatal(err)
	}
	var rep domain.Report
	if err := json.Unmarshal(data, &rep); err != nil || len(rep.Used) != 1 {
		t.Fatalf("report file: %s %v", data, err)
	}
}

func TestParseServeKeepEncoding(t *testing.T) {
	cfg, err := ParseServe(nil, fakeEnv(nil), io.Discard)
	if err != nil || cfg.KeepEncoding {
		t.Fatalf("default must be off: %v %v", cfg.KeepEncoding, err)
	}
	cfg, err = ParseServe([]string{"--keep-encoding"}, fakeEnv(nil), io.Discard)
	if err != nil || !cfg.KeepEncoding {
		t.Fatalf("flag: %v %v", cfg.KeepEncoding, err)
	}
	cfg, err = ParseServe(nil, fakeEnv(map[string]string{"TAPE_KEEP_ENCODING": "true"}), io.Discard)
	if err != nil || !cfg.KeepEncoding {
		t.Fatalf("env: %v %v", cfg.KeepEncoding, err)
	}
	cfg, err = ParseServe([]string{"--keep-encoding=false"}, fakeEnv(map[string]string{"TAPE_KEEP_ENCODING": "1"}), io.Discard)
	if err != nil || cfg.KeepEncoding {
		t.Fatalf("flag overrides env: %v %v", cfg.KeepEncoding, err)
	}
	if _, err := ParseServe(nil, fakeEnv(map[string]string{"TAPE_KEEP_ENCODING": "yes please"}), io.Discard); err == nil {
		t.Fatal("want an error for an invalid TAPE_KEEP_ENCODING")
	}
}
