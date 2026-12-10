package application

import (
	"context"
	"fmt"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/domain"
)

// TapeFiles reads tape files without decoding them, so one broken file does
// not hide the others.
type TapeFiles interface {
	Files(ctx context.Context) ([]domain.TapeFile, error)
	Location() string
}

// LintConfig selects the matching and scrubbing rules a lint run checks
// against. They should be the ones the proxy runs with.
type LintConfig struct {
	IgnoredFields []string
	SecretHeaders []string
	RedactRules   []domain.RedactRule
}

// Lint checks every tape file in the store: that it decodes, holds no secret
// or text a redaction rule matches,
// and is not a second tape for the same request.
func Lint(ctx context.Context, store TapeFiles, cfg LintConfig) (domain.LintReport, error) {
	files, err := store.Files(ctx)
	if err != nil {
		return domain.LintReport{}, fmt.Errorf("read tapes: %w", err)
	}
	linter := domain.NewLinter(domain.NewMatcher(cfg.IgnoredFields), domain.NewScrubber(cfg.SecretHeaders).WithRedaction(cfg.RedactRules))
	return domain.LintReport{
		Dir:      store.Location(),
		Tapes:    len(files),
		Findings: linter.Lint(files),
	}, nil
}
