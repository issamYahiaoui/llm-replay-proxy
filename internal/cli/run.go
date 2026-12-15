package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/adapters/filestore"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/adapters/upstream"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/api"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/application"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/domain"
)

// Version is set at build time with -ldflags.
var Version = "dev"

const usage = `tape: record LLM API traffic once, replay it byte for byte.

Usage:
  tape serve  [flags]   run the proxy (tape serve -h for flags)
  tape report [--url URL] [--strict]
                        print the report of a running proxy
  tape lint [flags] [DIR]
                        check a tape directory for broken files, secrets and
                        duplicates; exits 1 on any finding (tape lint -h)
  tape version          print the version
`

// Main runs the CLI and returns the process exit code.
func Main(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = io.WriteString(stderr, usage)
		return 2
	}
	var err error
	switch args[0] {
	case "serve":
		err = serve(args[1:], stderr)
	case "report":
		err = report(args[1:], stdout, stderr)
	case "lint":
		err = lint(args[1:], stdout, stderr)
	case "version", "--version":
		_, _ = fmt.Fprintln(stdout, Version)
	case "help", "-h", "--help":
		_, _ = io.WriteString(stdout, usage)
	default:
		_, _ = fmt.Fprintf(stderr, "unknown command %q\n\n%s", args[0], usage)
		return 2
	}
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "tape:", err)
		return 1
	}
	return 0
}

func serve(args []string, stderr io.Writer) error {
	cfg, err := ParseServe(args, Getenv, stderr)
	if err != nil {
		return err
	}
	log := newLogger(cfg.LogFormat, stderr)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	tel, err := startTelemetry(ctx, cfg, Getenv, log)
	if err != nil {
		return err
	}
	defer flushTelemetry(tel, log)
	log = slog.New(tel.wrapLog(log.Handler()))

	proxy, err := buildProxy(ctx, cfg, tel.port, log)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	srv := &http.Server{Handler: api.New(proxy, log), ReadHeaderTimeout: 10 * time.Second}
	log.Info("tape listening", "addr", ln.Addr().String(), "mode", cfg.Mode, "tapes", cfg.Dir, "upstream", cfg.Upstream, "routes", routeNames(cfg.Routes), "timing", cfg.Timing.String(), "redact_rules", len(cfg.RedactRules), "keep_encoding", cfg.KeepEncoding)

	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	return finish(proxy.Report(), cfg.ReportFile, stderr)
}

func routeNames(rs domain.Routes) []string {
	var out []string
	for _, r := range rs {
		if r.Prefix != "" {
			out = append(out, r.Prefix+"="+r.Upstream)
		}
	}
	return out
}

func flushTelemetry(tel telemetry, log *slog.Logger) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := tel.shutdown(ctx); err != nil {
		log.Warn("telemetry flush failed", "error", err)
	}
}

func buildProxy(ctx context.Context, cfg Config, tel application.Telemetry, log *slog.Logger) (*application.Proxy, error) {
	pc := application.Config{
		Telemetry:     tel,
		Mode:          cfg.Mode,
		Store:         filestore.New(cfg.Dir),
		IgnoredFields: cfg.IgnoredFields,
		SecretHeaders: cfg.SecretHeaders,
		RedactRules:   cfg.RedactRules,
		Timing:        cfg.Timing,
	}
	if cfg.Mode.UsesUpstream() {
		var opts []upstream.Option
		if cfg.KeepEncoding {
			opts = append(opts, upstream.KeepEncoding())
		}
		up, err := upstream.NewRouter(cfg.Routes, opts...)
		if err != nil {
			return nil, err
		}
		pc.Upstream, pc.Routes = up, cfg.Routes
	}
	proxy := application.New(pc)
	if cfg.Mode.UsesTapes() {
		n, err := proxy.Load(ctx)
		if err != nil {
			return nil, err
		}
		log.Info("tapes loaded", "count", n)
	}
	return proxy, nil
}

func finish(rep domain.Report, reportFile string, stderr io.Writer) error {
	_, _ = io.WriteString(stderr, rep.Text())
	if reportFile == "" {
		return nil
	}
	data, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(reportFile, append(data, '\n'), 0o644)
}

func report(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("report", flag.ContinueOnError)
	fs.SetOutput(stderr)
	url := fs.String("url", env(Getenv, "URL", "http://127.0.0.1:8787"), "base URL of a running proxy (TAPE_URL)")
	strict := fs.Bool("strict", false, "exit non-zero if any request had no tape")
	if err := fs.Parse(args); err != nil {
		return err
	}
	resp, err := http.Get(*url + api.ControlPrefix + "report")
	if err != nil {
		return fmt.Errorf("fetch report: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	var rep domain.Report
	if err := json.NewDecoder(resp.Body).Decode(&rep); err != nil {
		return fmt.Errorf("decode report: %w", err)
	}
	_, _ = io.WriteString(stdout, rep.Text())
	if *strict && !rep.OK() {
		return fmt.Errorf("%d request(s) had no tape", len(rep.Missing))
	}
	return nil
}

func newLogger(format string, w io.Writer) *slog.Logger {
	if format == "json" {
		return slog.New(slog.NewJSONHandler(w, nil))
	}
	return slog.New(slog.NewTextHandler(w, nil))
}
