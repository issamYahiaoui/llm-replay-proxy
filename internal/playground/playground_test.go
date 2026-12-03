package playground

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/domain"
)

const openAIBody = `{"model":"example-model","stream":true,"messages":[{"role":"user","content":"What does Tape do?"}]}`

func openAI(body string) Input {
	return Input{
		Method:  "POST",
		Path:    "/v1/chat/completions",
		Headers: map[string]string{"Content-Type": "application/json"},
		Body:    body,
		Timing:  "original",
	}
}

func TestReplayStreamIsChunkExact(t *testing.T) {
	out := Replay(openAI(openAIBody))
	if out.Error != "" || out.Status != http.StatusOK {
		t.Fatalf("status %d, error %q", out.Status, out.Error)
	}
	if !out.ChunkExact || out.Tape == "" {
		t.Fatalf("tape %q, chunk exact %v", out.Tape, out.ChunkExact)
	}
	tapes, err := bundled()
	if err != nil {
		t.Fatal(err)
	}
	tape, _ := find(tapes, out.Tape)
	if len(out.Chunks) != len(tape.Response.Chunks) {
		t.Fatalf("%d chunks, tape has %d", len(out.Chunks), len(tape.Response.Chunks))
	}
	for i, c := range tape.Response.Chunks {
		if out.Chunks[i].Data != string(c.Data) {
			t.Fatalf("chunk %d differs:\n%q\n%q", i, out.Chunks[i].Data, c.Data)
		}
		want := float64(c.Delay.Microseconds()) / 1000
		if out.Chunks[i].WaitMS != want {
			t.Fatalf("chunk %d waited %v ms, tape says %v", i, out.Chunks[i].WaitMS, want)
		}
	}
	if out.Headers.Get("X-Tape-Replay") != "1" || !domain.IsEventStream(out.Headers.Get("Content-Type")) {
		t.Fatalf("headers %v", out.Headers)
	}
	if len(out.Report.Missing) != 0 || !strings.Contains(out.ReportText, "result: ok") {
		t.Fatalf("report %s", out.ReportText)
	}
}

func TestTimingScalesAndInstantWaits(t *testing.T) {
	in := openAI(openAIBody)
	in.Timing = "instant"
	for _, c := range Replay(in).Chunks {
		if c.WaitMS != 0 {
			t.Fatalf("instant waited %v ms", c.WaitMS)
		}
	}
	in.Timing = "original"
	orig := Replay(in).Chunks[1].WaitMS
	in.Timing = "scaled:2"
	if got := Replay(in).Chunks[1].WaitMS; got < 2*orig-0.01 || got > 2*orig+0.01 {
		t.Fatalf("scaled:2 waited %v ms, original %v ms", got, orig)
	}
}

func TestIgnoredFieldStillMatches(t *testing.T) {
	body := `{"user":"visitor-42","model":"example-model","stream":true,"messages":[{"role":"user","content":"What does Tape do?"}]}`
	out := Replay(openAI(body))
	if out.Status != http.StatusOK || !out.ChunkExact {
		t.Fatalf("status %d, chunk exact %v", out.Status, out.ChunkExact)
	}
}

func TestChangedPromptMissesWithDiff(t *testing.T) {
	out := Replay(openAI(strings.Replace(openAIBody, "What does Tape do?", "What does Tape cost?", 1)))
	if out.Status != http.StatusNotFound || out.Tape != "" || out.ChunkExact {
		t.Fatalf("status %d, tape %q", out.Status, out.Tape)
	}
	if len(out.Report.Missing) != 1 {
		t.Fatalf("missing %+v", out.Report.Missing)
	}
	miss := out.Report.Missing[0]
	if !strings.Contains(miss.Diff, `-       "content": "What does Tape do?"`) ||
		!strings.Contains(miss.Diff, `+       "content": "What does Tape cost?"`) {
		t.Fatalf("diff:\n%s", miss.Diff)
	}
	var body struct {
		Error struct{ Type, Message string } `json:"error"`
	}
	if err := json.Unmarshal([]byte(out.Chunks[0].Data), &body); err != nil || body.Error.Type != "tape_no_match" {
		t.Fatalf("body %q: %v", out.Chunks[0].Data, err)
	}
}

func TestAnthropicAndNonStreamedTapes(t *testing.T) {
	anthropic := Input{
		Path: "/v1/messages",
		Body: `{"model":"example-model","max_tokens":256,"stream":true,"messages":[{"role":"user","content":"What does Tape do?"}]}`,
	}
	if out := Replay(anthropic); out.Status != http.StatusOK || !out.ChunkExact || len(out.Chunks) < 5 {
		t.Fatalf("anthropic: status %d, exact %v, %d chunks, %s", out.Status, out.ChunkExact, len(out.Chunks), out.Error)
	}
	plain := openAI(`{"model":"example-model","messages":[{"role":"user","content":"Summarise Tape in one line."}]}`)
	out := Replay(plain)
	if out.Status != http.StatusOK || !out.ChunkExact || len(out.Chunks) != 1 {
		t.Fatalf("non-streamed: status %d, exact %v, %d chunks", out.Status, out.ChunkExact, len(out.Chunks))
	}
}

func TestInvalidInputIsRejectedReadably(t *testing.T) {
	cases := map[string]Input{
		"path must start with /":    {Path: "v1/chat"},
		"accepts up to":             {Path: "/v1", Body: strings.Repeat("x", MaxBodyBytes+1)},
		"want instant, original":    {Path: "/v1", Timing: "slow"},
		"factor up to":              {Path: "/v1", Timing: "scaled:100"},
		"endpoints are not proxied": {Path: "/__tape/report"},
		"invalid method":            {Method: "BAD METHOD", Path: "/v1"},
	}
	for want, in := range cases {
		if out := Replay(in); !strings.Contains(out.Error, want) {
			t.Errorf("%+v: error %q, want %q", in, out.Error, want)
		}
	}
}

func TestBundledTapesHoldNoSecrets(t *testing.T) {
	infos, err := Tapes()
	if err != nil {
		t.Fatal(err)
	}
	if len(infos) != 3 {
		t.Fatalf("%d bundled tapes", len(infos))
	}
	for _, ti := range infos {
		lower := strings.ToLower(ti.File)
		for _, s := range []string{"sk-", "authorization", "x-api-key"} {
			if strings.Contains(lower, s) {
				t.Errorf("%s contains %q", ti.Name, s)
			}
		}
	}
}
