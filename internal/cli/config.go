// Package cli is the command-line transport: config and the serve, report
// and lint commands.
package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/application"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/domain"
)

// Config is the validated serve configuration.
type Config struct {
	Mode     application.Mode
	Listen   string
	Upstream string
	// Routes holds every --route plus --upstream as the default route.
	Routes        domain.Routes
	Dir           string
	Timing        domain.Timing
	IgnoredFields []string
	SecretHeaders []string
	RedactRules   []domain.RedactRule
	ReportFile    string
	LogFormat     string
	// KeepEncoding lets the upstream answer gzip or deflate and keeps the
	// compressed bytes on tape and in replay.
	KeepEncoding bool
}

// env reads TAPE_<NAME>, falling back to def.
func env(getenv func(string) string, name, def string) string {
	if v := getenv("TAPE_" + name); v != "" {
		return v
	}
	return def
}

// envBool reads TAPE_<NAME> as a boolean; unset is false.
func envBool(getenv func(string) string, name string) (bool, error) {
	v := strings.TrimSpace(getenv("TAPE_" + name))
	if v == "" {
		return false, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("TAPE_%s %q: want true or false", name, v)
	}
	return b, nil
}

// ParseServe parses flags, with TAPE_* environment variables as defaults.
func ParseServe(args []string, getenv func(string) string, stderr io.Writer) (Config, error) {
	keepDefault, err := envBool(getenv, "KEEP_ENCODING")
	if err != nil {
		return Config{}, err
	}
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	mode := fs.String("mode", env(getenv, "MODE", "replay"), "replay, record, record-missing or passthrough (TAPE_MODE)")
	listen := fs.String("listen", env(getenv, "LISTEN", "127.0.0.1:8787"), "address to listen on (TAPE_LISTEN)")
	upstream := fs.String("upstream", env(getenv, "UPSTREAM", ""), "default upstream base URL, e.g. https://api.openai.com (TAPE_UPSTREAM)")
	routes := listFlag{specs: splitList(env(getenv, "ROUTES", ""))}
	fs.Var(&routes, "route", "PREFIX=URL: send paths under PREFIX to URL, prefix removed; repeatable (TAPE_ROUTES, comma-separated)")
	dir := fs.String("tapes", env(getenv, "TAPES", "tapes"), "tape directory (TAPE_TAPES)")
	timing := fs.String("timing", env(getenv, "TIMING", "instant"), "replay timing: instant, original or scaled:<factor> (TAPE_TIMING)")
	ignore := fs.String("ignore", env(getenv, "IGNORE", strings.Join(domain.DefaultIgnoredFields, ",")), "comma-separated request body fields left out of matching (TAPE_IGNORE)")
	secrets := fs.String("secret-headers", env(getenv, "SECRET_HEADERS", ""), "extra headers to scrub, comma-separated (TAPE_SECRET_HEADERS)")
	redact := redactFlag(fs, getenv)
	report := fs.String("report-file", env(getenv, "REPORT_FILE", ""), "write the JSON report here on shutdown (TAPE_REPORT_FILE)")
	keepEncoding := fs.Bool("keep-encoding", keepDefault, "forward Accept-Encoding (gzip, deflate) and keep compressed bytes on tape and in replay (TAPE_KEEP_ENCODING)")
	logFormat := fs.String("log", env(getenv, "LOG", "text"), "log format: text or json (TAPE_LOG)")
	if err := fs.Parse(args); err != nil {
		return Config{}, err
	}
	if fs.NArg() > 0 {
		return Config{}, fmt.Errorf("unexpected arguments: %v", fs.Args())
	}
	cfg, err := validate(*mode, *listen, *upstream, *dir, *timing, *ignore, *secrets, *report, *logFormat)
	if err != nil {
		return Config{}, err
	}
	cfg.KeepEncoding = *keepEncoding
	if cfg.Routes, err = buildRoutes(routes.specs, *upstream); err != nil {
		return Config{}, err
	}
	if cfg.RedactRules, err = domain.ParseRedactRules(redact.specs); err != nil {
		return Config{}, err
	}
	if cfg.Mode.UsesUpstream() && len(cfg.Routes) == 0 {
		return Config{}, fmt.Errorf("mode %s needs --upstream or --route (or TAPE_UPSTREAM, TAPE_ROUTES)", cfg.Mode)
	}
	return cfg, nil
}

// redactFlag registers the repeatable --redact flag. TAPE_REDACT holds one
// rule per line, since a pattern may contain commas.
func redactFlag(fs *flag.FlagSet, getenv func(string) string) *listFlag {
	l := &listFlag{specs: splitLines(env(getenv, "REDACT", ""))}
	fs.Var(l, "redact", "PATH=REGEX: replace matches in request body strings at PATH on tape and in matching; repeatable (TAPE_REDACT, one per line)")
	return l
}

// listFlag collects a repeated flag. The first flag replaces the
// environment default instead of adding to it, like any other flag.
type listFlag struct {
	specs []string
	set   bool
}

func (r *listFlag) String() string {
	if r == nil {
		return ""
	}
	return strings.Join(r.specs, ",")
}

func (r *listFlag) Set(v string) error {
	if !r.set {
		r.specs, r.set = nil, true
	}
	r.specs = append(r.specs, v)
	return nil
}

func buildRoutes(specs []string, upstream string) (domain.Routes, error) {
	var routes []domain.Route
	for _, s := range specs {
		r, err := domain.ParseRoute(s)
		if err != nil {
			return nil, err
		}
		routes = append(routes, r)
	}
	if upstream != "" {
		routes = append(routes, domain.Route{Upstream: upstream})
	}
	if len(routes) == 0 {
		return nil, nil
	}
	return domain.NewRoutes(routes...)
}

func validate(mode, listen, upstream, dir, timing, ignore, secrets, report, logFormat string) (Config, error) {
	m, err := application.ParseMode(mode)
	if err != nil {
		return Config{}, err
	}
	t, err := domain.ParseTiming(timing)
	if err != nil {
		return Config{}, err
	}
	if strings.TrimSpace(dir) == "" {
		return Config{}, errors.New("--tapes must not be empty")
	}
	if logFormat != "text" && logFormat != "json" {
		return Config{}, fmt.Errorf("log %q: want text or json", logFormat)
	}
	return Config{
		Mode: m, Listen: listen, Upstream: upstream, Dir: dir, Timing: t,
		IgnoredFields: splitList(ignore), SecretHeaders: splitList(secrets),
		ReportFile: report, LogFormat: logFormat,
	}, nil
}

func splitLines(s string) []string {
	var out []string
	for _, p := range strings.Split(s, "\n") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// Getenv is os.Getenv, exposed so main can pass it in.
var Getenv = os.Getenv
