// Package example replays examples/tapes with nothing but net/http.
// Start the proxy first: tape serve --mode replay --tapes examples/tapes
package example

import (
	"bufio"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
)

const answer = "Tape records the stream once and replays every chunk exactly as it arrived."

func tapeURL() string {
	if u := os.Getenv("TAPE_URL"); u != "" {
		return u
	}
	return "http://127.0.0.1:8787"
}

func TestStreamedAnswerReplaysFromTape(t *testing.T) {
	body := `{"model":"example-model","stream":true,"messages":[{"role":"user","content":"What does Tape do?"}]}`
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, tapeURL()+"/v1/chat/completions", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer sk-replay-only")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}

	var deltas []string
	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		data, ok := strings.CutPrefix(scanner.Text(), "data: ")
		if !ok || data == "[DONE]" {
			continue
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			t.Fatal(err)
		}
		deltas = append(deltas, chunk.Choices[0].Delta.Content)
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(deltas, ""); got != answer {
		t.Fatalf("got %q want %q", got, answer)
	}
	if want := len(strings.Fields(answer)) + 2; len(deltas) != want {
		t.Fatalf("got %d chunks want %d", len(deltas), want)
	}
}
