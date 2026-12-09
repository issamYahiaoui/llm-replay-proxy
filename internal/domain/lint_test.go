package domain_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/domain"
)

func lintTape(t *testing.T, mutate func(*domain.Tape)) []byte {
	t.Helper()
	tp := domain.Tape{
		Sequence:   1,
		RecordedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		Request: domain.Request{
			Method: "POST", Path: "/v1/chat/completions",
			Headers: http.Header{"Content-Type": {"application/json"}},
			Body:    []byte(`{"model":"m","messages":[{"role":"user","content":"hi"}]}`),
		},
		Response: domain.Response{
			Status:  200,
			Headers: http.Header{"Content-Type": {"text/event-stream"}},
			Chunks:  []domain.Chunk{{Data: []byte("data: {\"x\":1}\n\n")}, {Data: []byte("data: [DONE]\n\n")}},
		},
	}
	if mutate != nil {
		mutate(&tp)
	}
	data, err := domain.Encode(tp)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func defaultLinter() domain.Linter {
	return domain.NewLinter(domain.NewMatcher(domain.DefaultIgnoredFields), domain.NewScrubber(nil))
}

func TestLintCleanTapesHaveNoFindings(t *testing.T) {
	files := []domain.TapeFile{
		{Name: "a", Data: lintTape(t, nil)},
		{Name: "a-2", Data: lintTape(t, func(tp *domain.Tape) { tp.Sequence = 2 })},
		{Name: "scope/a", Data: lintTape(t, nil)},
		{Name: "other/deeper/a", Data: lintTape(t, nil)},
		{Name: "b", Data: lintTape(t, func(tp *domain.Tape) { tp.Request.Path = "/v1/embeddings" })},
		{Name: "c", Data: lintTape(t, func(tp *domain.Tape) { tp.Request.Query = "key=" + domain.Redacted })},
	}
	if got := defaultLinter().Lint(files); len(got) != 0 {
		t.Fatalf("findings: %+v", got)
	}
}

func TestLintFindsEachLeak(t *testing.T) {
	cases := map[string]struct {
		mutate func(*domain.Tape)
		where  string
	}{
		"auth header":       {func(tp *domain.Tape) { tp.Request.Headers.Set("Authorization", "Bearer x") }, "request header Authorization"},
		"key in any header": {func(tp *domain.Tape) { tp.Request.Headers.Set("X-Custom", seedOpenAI) }, "request header X-Custom"},
		"set-cookie":        {func(tp *domain.Tape) { tp.Response.Headers.Set("Set-Cookie", "s=1") }, "response header Set-Cookie"},
		"query param":       {func(tp *domain.Tape) { tp.Request.Query = "api_key=abc" }, "request query parameter api_key"},
		"key in query":      {func(tp *domain.Tape) { tp.Request.Query = "q=" + seedOpenAI }, "request query"},
		"request body":      {func(tp *domain.Tape) { tp.Request.Body = []byte(`{"k":"` + seedAnthropic + `"}`) }, "request body"},
		"response body": {func(tp *domain.Tape) {
			tp.Response.Chunks = nil
			tp.Response.Body = []byte("Bearer abcdefghijklmnop")
		}, "response body"},
		"chunk": {func(tp *domain.Tape) { tp.Response.Chunks[1].Data = []byte(seedOpenAI) }, "response chunk 1"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got := defaultLinter().Lint([]domain.TapeFile{{Name: "t", Data: lintTape(t, c.mutate)}})
			if len(got) != 1 || got[0].Kind != domain.FindingSecret || got[0].Detail != "secret in "+c.where {
				t.Fatalf("findings: %+v, want one secret in %s", got, c.where)
			}
			if strings.Contains(got[0].Detail, "SEEDED") {
				t.Fatalf("detail leaks the secret: %s", got[0].Detail)
			}
		})
	}
}

func TestLintExtraSecretHeaders(t *testing.T) {
	data := lintTape(t, func(tp *domain.Tape) { tp.Request.Headers.Set("X-Team-Token", "t") })
	if got := defaultLinter().Lint([]domain.TapeFile{{Name: "t", Data: data}}); len(got) != 0 {
		t.Fatalf("default: %+v", got)
	}
	l := domain.NewLinter(domain.NewMatcher(nil), domain.NewScrubber([]string{"x-team-token"}))
	if got := l.Lint([]domain.TapeFile{{Name: "t", Data: data}}); len(got) != 1 {
		t.Fatalf("with the header configured: %+v", got)
	}
}

func TestLintScrubbedTapeIsClean(t *testing.T) {
	// A tape the proxy writes must always pass lint.
	tp := domain.Tape{Sequence: 1, Request: domain.Request{
		Method: "POST", Path: "/v1/x", Query: "key=" + seedOpenAI,
		Headers: http.Header{"Authorization": {"Bearer " + seedOpenAI}},
		Body:    []byte(`{"echo":"` + seedOpenAI + `"}`),
	}, Response: domain.Response{Status: 401, Body: []byte(`{"error":"bad key ` + seedOpenAI + `"}`)}}
	data, err := domain.Encode(domain.NewScrubber(nil).Tape(tp))
	if err != nil {
		t.Fatal(err)
	}
	if got := defaultLinter().Lint([]domain.TapeFile{{Name: "t", Data: data}}); len(got) != 0 {
		t.Fatalf("findings: %+v", got)
	}
}

func TestLintInvalidFiles(t *testing.T) {
	files := []domain.TapeFile{
		{Name: "not-json", Data: []byte("{")},
		{Name: "old-version", Data: []byte(`{"version": 99}`)},
		{Name: "bad-base64", Data: []byte(`{"version":1,"request":{"method":"GET","path":"/","body_base64":"%%%"},"response":{"status":200}}`)},
		{Name: "ok", Data: lintTape(t, nil)},
	}
	got := defaultLinter().Lint(files)
	if len(got) != 3 {
		t.Fatalf("findings: %+v", got)
	}
	for _, f := range got {
		if f.Kind != domain.FindingInvalid || strings.Contains(f.Detail, domain.ErrInvalidTape.Error()) {
			t.Fatalf("finding: %+v", f)
		}
	}
	if got[1].Tape != "not-json" || !strings.Contains(got[2].Detail, "version 99") {
		t.Fatalf("order or detail: %+v", got)
	}
}

func TestLintDuplicates(t *testing.T) {
	reordered := func(tp *domain.Tape) {
		tp.Request.Body = []byte(`{"messages":[{"content":"hi","role":"user"}],"user":"u-1","model":"m"}`)
	}
	files := []domain.TapeFile{
		{Name: "z-copy", Data: lintTape(t, reordered)},
		{Name: "a", Data: lintTape(t, nil)},
		{Name: "m-copy", Data: lintTape(t, nil)},
		{Name: "s/a", Data: lintTape(t, nil)},
	}
	got := defaultLinter().Lint(files)
	if len(got) != 2 {
		t.Fatalf("findings: %+v", got)
	}
	for i, name := range []string{"m-copy", "z-copy"} {
		if got[i].Tape != name || got[i].Kind != domain.FindingDuplicate || got[i].Detail != "same request and sequence 1 as a" {
			t.Fatalf("finding %d: %+v", i, got[i])
		}
	}
}

func TestLintReportText(t *testing.T) {
	rep := domain.LintReport{Dir: "tapes", Tapes: 2, Findings: []domain.Finding{{Tape: "a", Kind: domain.FindingSecret, Detail: "secret in request body"}}}
	want := "tape lint: dir=tapes tapes=2 findings=1\n  secret    a: secret in request body\n"
	if rep.Text() != want || rep.OK() {
		t.Fatalf("text %q ok %v", rep.Text(), rep.OK())
	}
	if !(domain.LintReport{}).OK() {
		t.Fatal("empty report not OK")
	}
}

func TestScopeOf(t *testing.T) {
	for name, want := range map[string]string{"a": "", "s/a": "s", "s/t/a": "s/t"} {
		if got := domain.ScopeOf(name); got != want {
			t.Fatalf("ScopeOf(%q) = %q, want %q", name, got, want)
		}
	}
}
