// Package fakellm is a deterministic stand-in for an OpenAI-compatible and an
// Anthropic-compatible API. It streams a fixed answer with a fixed delay per
// chunk, so tests, benchmarks and demos run without keys or network.
package fakellm

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Answer is the text every completion returns, one chunk per word.
const Answer = "Tape records the stream once and replays every chunk exactly as it arrived."

// Server is the fake API.
type Server struct {
	// ChunkDelay is the pause before each streamed chunk.
	ChunkDelay time.Duration
	// Words limits the answer length; 0 means the whole Answer.
	Words int
}

func (s Server) words() []string {
	w := strings.Fields(Answer)
	if s.Words > 0 && s.Words < len(w) {
		w = w[:s.Words]
	}
	return w
}

type chatRequest struct {
	Model  string `json:"model"`
	Stream bool   `json:"stream"`
}

func (s Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var req chatRequest
	if len(body) > 0 && json.Unmarshal(body, &req) != nil {
		http.Error(w, `{"error":{"message":"invalid json"}}`, http.StatusBadRequest)
		return
	}
	if req.Model == "" {
		req.Model = "fake-model"
	}
	switch r.URL.Path {
	case "/v1/chat/completions":
		if req.Stream {
			s.streamOpenAI(w, req.Model)
		} else {
			s.completeOpenAI(w, req.Model)
		}
	case "/v1/messages":
		s.streamAnthropic(w, req.Model)
	default:
		http.Error(w, `{"error":{"message":"not found"}}`, http.StatusNotFound)
	}
}

func (s Server) completeOpenAI(w http.ResponseWriter, model string) {
	time.Sleep(s.ChunkDelay)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id": "chatcmpl-tape-0001", "object": "chat.completion", "created": 1767225600, "model": model,
		"choices": []any{map[string]any{
			"index": 0, "finish_reason": "stop",
			"message": map[string]any{"role": "assistant", "content": strings.Join(s.words(), " ")},
		}},
		"usage": map[string]int{"prompt_tokens": 12, "completion_tokens": len(s.words()), "total_tokens": 12 + len(s.words())},
	})
}

func (s Server) streamOpenAI(w http.ResponseWriter, model string) {
	sse := startSSE(w)
	chunk := func(delta map[string]any, finish any) string {
		b, _ := json.Marshal(map[string]any{
			"id": "chatcmpl-tape-0001", "object": "chat.completion.chunk", "created": 1767225600, "model": model,
			"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}},
		})
		return "data: " + string(b) + "\n\n"
	}
	s.send(sse, chunk(map[string]any{"role": "assistant", "content": ""}, nil))
	for i, word := range s.words() {
		if i > 0 {
			word = " " + word
		}
		s.send(sse, chunk(map[string]any{"content": word}, nil))
	}
	s.send(sse, chunk(map[string]any{}, "stop"))
	s.send(sse, "data: [DONE]\n\n")
}

func (s Server) streamAnthropic(w http.ResponseWriter, model string) {
	sse := startSSE(w)
	event := func(name string, v any) string {
		b, _ := json.Marshal(v)
		return fmt.Sprintf("event: %s\ndata: %s\n\n", name, b)
	}
	s.send(sse, event("message_start", map[string]any{"type": "message_start", "message": map[string]any{
		"id": "msg_tape_0001", "type": "message", "role": "assistant", "model": model, "content": []any{},
		"usage": map[string]int{"input_tokens": 12, "output_tokens": 0},
	}}))
	s.send(sse, event("content_block_start", map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "text", "text": ""}}))
	for i, word := range s.words() {
		if i > 0 {
			word = " " + word
		}
		s.send(sse, event("content_block_delta", map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": word}}))
	}
	s.send(sse, event("content_block_stop", map[string]any{"type": "content_block_stop", "index": 0}))
	s.send(sse, event("message_delta", map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": "end_turn"}, "usage": map[string]int{"output_tokens": len(s.words())}}))
	s.send(sse, event("message_stop", map[string]any{"type": "message_stop"}))
}

type sseWriter struct {
	w http.ResponseWriter
	f http.Flusher
}

func startSSE(w http.ResponseWriter) sseWriter {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	f, _ := w.(http.Flusher)
	if f != nil {
		f.Flush()
	}
	return sseWriter{w: w, f: f}
}

func (s Server) send(sse sseWriter, data string) {
	time.Sleep(s.ChunkDelay)
	_, _ = io.WriteString(sse.w, data)
	if sse.f != nil {
		sse.f.Flush()
	}
}
