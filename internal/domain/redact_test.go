package domain_test

import (
	"strings"
	"testing"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/domain"
)

const seedEmail = "jane.doe+seed@example.com"

var emailRule = `messages.*.content=[\w.+-]+@[\w-]+\.[\w.]+`

func mustRules(t *testing.T, specs ...string) []domain.RedactRule {
	t.Helper()
	rules, err := domain.ParseRedactRules(specs)
	if err != nil {
		t.Fatal(err)
	}
	return rules
}

func TestParseRedactRule(t *testing.T) {
	r, err := domain.ParseRedactRule(" messages.*.content = a=b ")
	if err != nil {
		t.Fatal(err)
	}
	if r.Spec != "messages.*.content= a=b" {
		t.Errorf("spec %q: the path ends at the first =", r.Spec)
	}
	for _, bad := range []string{"", "messages", "=x", "messages=", "a..b=x", "a=(", "a=x*"} {
		if _, err := domain.ParseRedactRule(bad); err == nil {
			t.Errorf("%q: want error", bad)
		}
	}
	if _, err := domain.ParseRedactRules([]string{"a=(", "b="}); err == nil || !strings.Contains(err.Error(), `"b="`) {
		t.Errorf("errors are joined: %v", err)
	}
}

func TestRedactorBody(t *testing.T) {
	red := domain.NewRedactor(mustRules(t, emailRule))
	body := []byte(`{"model":"m","messages":[{"role":"user","content":"mail ` + seedEmail + ` & x@y.io <ok>"},` +
		`{"role":"system","content":[{"type":"text","text":"cc ` + seedEmail + `"}]}],"user":"` + seedEmail + `","n":1.50}`)
	out, matched := red.Body(body)
	got := string(out)
	if strings.Count(got, seedEmail) != 1 || !strings.Contains(got, `"user":"`+seedEmail+`"`) {
		t.Errorf("only strings under the path change, all strings below it: %s", got)
	}
	want := `"content":"mail [redacted] & [redacted] <ok>"`
	if !strings.Contains(got, want) || !strings.Contains(got, `"text":"cc [redacted]"`) {
		t.Errorf("got %s, want %s and the nested text redacted", got, want)
	}
	if !strings.Contains(got, `"n":1.50`) {
		t.Errorf("numbers keep their text: %s", got)
	}
	if len(matched) != 2 || matched[0] != seedEmail {
		t.Errorf("matched %q", matched)
	}
	again, m2 := red.Body(out)
	if string(again) != got || len(m2) != 0 {
		t.Errorf("redaction is stable: %s", again)
	}
}

func TestRedactorLeavesUnmatchedAndNonJSONBodies(t *testing.T) {
	red := domain.NewRedactor(mustRules(t, emailRule))
	for _, body := range []string{`{ "messages": [ {"content": "hi"} ] }`, "not json " + seedEmail, ""} {
		out, matched := red.Body([]byte(body))
		if string(out) != body || matched != nil {
			t.Errorf("%q changed to %q", body, out)
		}
	}
}

func TestRedactorIndexPath(t *testing.T) {
	red := domain.NewRedactor(mustRules(t, `messages.1.content=secret\d+`))
	out, _ := red.Body([]byte(`{"messages":[{"content":"secret1"},{"content":"secret2"}]}`))
	if string(out) != `{"messages":[{"content":"secret1"},{"content":"[redacted]"}]}` {
		t.Errorf("index path: %s", out)
	}
}

func TestRedactorLeaks(t *testing.T) {
	red := domain.NewRedactor(mustRules(t, emailRule, `system=Jane`, `messages.*.content=\[redacted\]`))
	leaks := red.Leaks([]byte(`{"system":"Jane","messages":[{"content":"[redacted] ` + seedEmail + `"}]}`))
	if strings.Join(leaks, "|") != emailRule+"|system=Jane" {
		t.Errorf("leaks %q; the placeholder itself is not a leak", leaks)
	}
}

func TestScrubberRedactsTapeAndEchoes(t *testing.T) {
	s := domain.NewScrubber(nil).WithRedaction(mustRules(t, emailRule))
	tape := domain.Tape{
		Request: domain.Request{Method: "POST", Path: "/v1/chat/completions",
			Body: []byte(`{"messages":[{"content":"write to ` + seedEmail + `"}]}`)},
		Response: domain.Response{Status: 200, Chunks: []domain.Chunk{
			{Data: []byte(`data: {"delta":"Sure, ` + seedEmail + `"}` + "\n\n")},
			{Data: []byte("data: [DONE]\n\n")},
		}},
	}
	out := s.Tape(tape)
	enc, err := domain.Encode(out)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(enc), "jane.doe") {
		t.Fatalf("email on tape:\n%s", enc)
	}
	if len(out.Response.Chunks) != 2 || string(out.Response.Chunks[0].Data) != `data: {"delta":"Sure, [redacted]"}`+"\n\n" {
		t.Errorf("chunks: %q", out.Response.Chunks)
	}
	m := domain.NewMatcher(nil)
	if m.Canonical(s.Request(tape.Request)) != m.Canonical(out.Request) {
		t.Error("the live request must match its redacted tape")
	}
	if got := s.PrivateLeaks(out); got != nil {
		t.Errorf("redacted tape still leaks: %q", got)
	}
	if got := s.PrivateLeaks(tape); len(got) != 1 {
		t.Errorf("raw tape leaks: %q", got)
	}
}

func TestEchoesSkipShortMatchesAndAddEscapedForm(t *testing.T) {
	got := domain.Echoes([]string{"ab", `a "b" c`})
	if len(got) != 2 || string(got[0]) != `a "b" c` || string(got[1]) != `a \"b\" c` {
		t.Errorf("echoes %q", got)
	}
}
