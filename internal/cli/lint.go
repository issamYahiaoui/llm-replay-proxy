package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/adapters/filestore"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/application"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/domain"
)

// lint checks a tape directory and fails if it has any finding. The
// directory comes from --tapes or a single argument.
func lint(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("lint", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("tapes", env(Getenv, "TAPES", "tapes"), "tape directory (TAPE_TAPES)")
	ignore := fs.String("ignore", env(Getenv, "IGNORE", strings.Join(domain.DefaultIgnoredFields, ",")), "comma-separated request body fields left out of matching (TAPE_IGNORE)")
	secrets := fs.String("secret-headers", env(Getenv, "SECRET_HEADERS", ""), "extra headers that count as secrets, comma-separated (TAPE_SECRET_HEADERS)")
	redact := redactFlag(fs, Getenv)
	asJSON := fs.Bool("json", false, "print the report as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	switch fs.NArg() {
	case 0:
	case 1:
		*dir = fs.Arg(0)
	default:
		return fmt.Errorf("lint takes one tape directory, got %v", fs.Args())
	}
	if info, err := os.Stat(*dir); err != nil || !info.IsDir() {
		return fmt.Errorf("tape directory %q not found", *dir)
	}
	rules, err := domain.ParseRedactRules(redact.specs)
	if err != nil {
		return err
	}
	rep, err := application.Lint(context.Background(), filestore.New(*dir), application.LintConfig{
		IgnoredFields: splitList(*ignore), SecretHeaders: splitList(*secrets),
		RedactRules: rules,
	})
	if err != nil {
		return err
	}
	if err := writeLint(rep, *asJSON, stdout); err != nil {
		return err
	}
	if !rep.OK() {
		return fmt.Errorf("%d finding(s) in %s", len(rep.Findings), rep.Dir)
	}
	return nil
}

func writeLint(rep domain.LintReport, asJSON bool, w io.Writer) error {
	if !asJSON {
		_, err := io.WriteString(w, rep.Text())
		return err
	}
	if rep.Findings == nil {
		rep.Findings = []domain.Finding{}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(rep)
}
