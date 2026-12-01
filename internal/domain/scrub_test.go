package domain_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/domain"
)

// Seeded secrets: none of these may survive scrubbing.
const (
	seedOpenAI    = "sk-proj-SEEDEDopenaiKEY0123456789abcdef"
	seedAnthropic = "sk-ant-api03-SEEDEDanthropicKEY0123456789"
	seedCustom    = "custom-seeded-token-42xyz"
	seedQuery     = "AIzaSEEDEDgoogleKEY012345678901234567890"
)

func seededTape() domain.Tape {
	return domain.Tape{
		Request: domain.Request{
			Method: "POST", Path: "/v1/chat/completions", Query: "key=" + seedQuery + "&x=1",
			Headers: http.Header{
				"Authorization":   {"Bearer " + seedOpenAI},
				"X-Api-Key":       {seedAnthropic},
				"X-Custom-Secret": {seedCustom},
				"Content-Type":    {"application/json"},
			},
			Body: []byte(`{"model":"m","note":"key is ` + seedOpenAI + `"}`),
		},
		Response: domain.Response{
			Status:  401,
			Headers: http.Header{"Set-Cookie": {"session=" + seedCustom}, "Content-Type": {"text/event-stream"}},
			Chunks: []domain.Chunk{
				{Data: []byte(`data: {"error":"Incorrect API key provided: ` + seedOpenAI + `"}` + "\n\n")},
				{Data: []byte("data: echo " + seedCustom + "\n\n")},
			},
		},
	}
}

func TestScrubberRemovesSeededSecrets(t *testing.T) {
	s := domain.NewScrubber([]string{"X-Custom-Secret"})
	out := s.Tape(seededTape())
	enc, err := domain.Encode(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, seed := range []string{seedOpenAI, seedAnthropic, seedCustom, seedQuery, "SEEDED"} {
		if strings.Contains(string(enc), seed) {
			t.Errorf("tape still contains %q:\n%s", seed, enc)
		}
	}
	if out.Request.Headers.Get("Content-Type") != "application/json" {
		t.Error("non-secret headers must be kept")
	}
	if !strings.Contains(out.Request.Query, "x=1") {
		t.Errorf("non-secret query params must be kept: %q", out.Request.Query)
	}
}

func TestScrubberDoesNotMutateInput(t *testing.T) {
	in := seededTape()
	_ = domain.NewScrubber(nil).Tape(in)
	if in.Request.Headers.Get("Authorization") == "" || !strings.Contains(string(in.Response.Chunks[0].Data), seedOpenAI) {
		t.Fatal("scrubbing changed the original tape")
	}
}
