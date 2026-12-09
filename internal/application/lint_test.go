package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/application"
	"github.com/issamYahiaoui/llm-replay-proxy/internal/domain"
)

type fileList struct {
	files []domain.TapeFile
	err   error
}

func (f fileList) Files(context.Context) ([]domain.TapeFile, error) { return f.files, f.err }
func (fileList) Location() string                                   { return "mem" }

func TestLintReportsFindingsWithConfiguredRules(t *testing.T) {
	tape, err := domain.Encode(domain.Tape{Sequence: 1,
		Request:  domain.Request{Method: "GET", Path: "/v1/models", Headers: map[string][]string{"X-Team-Token": {"t"}}},
		Response: domain.Response{Status: 200, Body: []byte("{}")}})
	if err != nil {
		t.Fatal(err)
	}
	store := fileList{files: []domain.TapeFile{{Name: "a", Data: tape}, {Name: "b", Data: []byte("nope")}}}

	rep, err := application.Lint(t.Context(), store, application.LintConfig{})
	if err != nil || rep.Dir != "mem" || rep.Tapes != 2 || len(rep.Findings) != 1 || rep.Findings[0].Tape != "b" {
		t.Fatalf("default rules: %+v %v", rep, err)
	}
	rep, err = application.Lint(t.Context(), store, application.LintConfig{SecretHeaders: []string{"X-Team-Token"}})
	if err != nil || len(rep.Findings) != 2 || rep.Findings[0].Kind != domain.FindingSecret {
		t.Fatalf("extra secret header: %+v %v", rep, err)
	}
}

func TestLintReturnsStoreErrors(t *testing.T) {
	boom := errors.New("boom")
	if _, err := application.Lint(t.Context(), fileList{err: boom}, application.LintConfig{}); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
}
