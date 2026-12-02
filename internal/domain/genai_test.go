package domain

import (
	"net/http"
	"reflect"
	"testing"
)

func TestDescribeCall(t *testing.T) {
	cases := []struct {
		name string
		req  Request
		want Call
	}{
		{"openai chat stream", Request{Path: "/v1/chat/completions", Body: []byte(`{"model":"gpt-4o-mini","stream":true}`)},
			Call{Operation: "chat", Provider: "openai", RequestModel: "gpt-4o-mini", Stream: true}},
		{"anthropic messages", Request{Path: "/v1/messages", Body: []byte(`{"model":"claude-haiku-5-5"}`)},
			Call{Operation: "chat", Provider: "anthropic", RequestModel: "claude-haiku-5-5"}},
		{"anthropic by header", Request{Path: "/custom", Headers: http.Header{"Anthropic-Version": {"2023-06-01"}}},
			Call{Operation: "chat", Provider: "anthropic"}},
		{"embeddings", Request{Path: "/v1/embeddings", Body: []byte(`{"model":"text-embedding-3-small"}`)},
			Call{Operation: "embeddings", Provider: "openai", RequestModel: "text-embedding-3-small"}},
		{"legacy completions", Request{Path: "/v1/completions", Body: []byte(`not json`)},
			Call{Operation: "text_completion", Provider: "openai"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := DescribeCall(c.req); got != c.want {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
	if n := (Call{Operation: "chat", RequestModel: "m"}).SpanName(); n != "chat m" {
		t.Fatalf("span name %q", n)
	}
	if n := (Call{Operation: "chat"}).SpanName(); n != "chat" {
		t.Fatalf("span name without model %q", n)
	}
}

// feedSplit feeds s in pieces of n bytes, so events straddle reads, and
// returns the index of the piece that completed the first output event.
func feedSplit(w *ResponseWatcher, s string, n int) int {
	first := -1
	for i := 0; i < len(s); i += n {
		if w.Feed([]byte(s[i:min(i+n, len(s))])) && first < 0 {
			first = i / n
		}
	}
	return first
}

func TestWatcherOpenAIStream(t *testing.T) {
	stream := "data: {\"id\":\"chatcmpl-1\",\"model\":\"gpt-4o-mini-2024\",\"choices\":[{\"delta\":{\"role\":\"assistant\",\"content\":\"\"}}]}\n\n" +
		"data: {\"id\":\"chatcmpl-1\",\"choices\":[{\"delta\":{\"content\":\"Hi\"}}]}\n\n" +
		"data: {\"id\":\"chatcmpl-1\",\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n" +
		"data: {\"id\":\"chatcmpl-1\",\"choices\":[],\"usage\":{\"prompt_tokens\":12,\"completion_tokens\":3,\"prompt_tokens_details\":{\"cached_tokens\":4}}}\n\n" +
		"data: [DONE]\n\n"
	w := NewResponseWatcher(true)
	first := feedSplit(w, stream, 7)
	firstEventEnd := len("data: {\"id\":\"chatcmpl-1\",\"model\":\"gpt-4o-mini-2024\",\"choices\":[{\"delta\":{\"role\":\"assistant\",\"content\":\"\"}}]}\n\n")
	if first <= firstEventEnd/7 {
		t.Fatalf("first output at piece %d; the role-only event must not count", first)
	}
	got := w.Result()
	want := CallResult{
		ResponseID: "chatcmpl-1", ResponseModel: "gpt-4o-mini-2024", FinishReasons: []string{"stop"},
		Usage: Usage{Input: 12, Output: 3, CacheRead: 4, Reported: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

func TestWatcherAnthropicStream(t *testing.T) {
	stream := "event: message_start\r\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"model\":\"claude-haiku-5-5\",\"usage\":{\"input_tokens\":10,\"cache_read_input_tokens\":5,\"cache_creation_input_tokens\":2,\"output_tokens\":1}}}\r\n\r\n" +
		"event: ping\r\ndata: {\"type\":\"ping\"}\r\n\r\n" +
		"event: content_block_delta\r\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"Hello\"}}\r\n\r\n" +
		"event: message_delta\r\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":9}}\r\n\r\n"
	w := NewResponseWatcher(true)
	if first := feedSplit(w, stream, len(stream)); first != 0 {
		t.Fatalf("one read holding the text delta must report first output, got %d", first)
	}
	got := w.Result()
	if got.ResponseID != "msg_1" || got.ResponseModel != "claude-haiku-5-5" || !reflect.DeepEqual(got.FinishReasons, []string{"end_turn"}) {
		t.Fatalf("got %+v", got)
	}
	if u := got.Usage; u.Input != 17 || u.Output != 9 || u.CacheRead != 5 || u.CacheWrite != 2 {
		t.Fatalf("usage %+v: input must include cached tokens", u)
	}
}

func TestWatcherReportsFirstOutputOnce(t *testing.T) {
	w := NewResponseWatcher(true)
	if !w.Feed([]byte("data: {\"type\":\"response.output_text.delta\",\"delta\":\"a\"}\n")) {
		t.Fatal("first delta not reported")
	}
	if w.Feed([]byte("data: {\"type\":\"response.output_text.delta\",\"delta\":\"b\"}\n")) {
		t.Fatal("second delta reported as first")
	}
	w.Feed([]byte("data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_1\",\"model\":\"gpt-5\",\"usage\":{\"input_tokens\":8,\"output_tokens\":2,\"input_tokens_details\":{\"cached_tokens\":3}}}}\n"))
	if u := w.Result().Usage; u.Input != 8 || u.Output != 2 || u.CacheRead != 3 {
		t.Fatalf("responses usage %+v: input already includes cached tokens", u)
	}
}

func TestWatcherPlainBody(t *testing.T) {
	w := NewResponseWatcher(false)
	body := `{"id":"msg_2","model":"claude-haiku-5-5","stop_reason":"max_tokens","usage":{"input_tokens":4,"output_tokens":6}}`
	if w.Feed([]byte(body[:10])) || w.Feed([]byte(body[10:])) {
		t.Fatal("a plain body has no chunks")
	}
	got := w.Result()
	if got.ResponseID != "msg_2" || got.FinishReasons[0] != "max_tokens" || got.Usage.Input != 4 || got.Usage.Output != 6 {
		t.Fatalf("got %+v", got)
	}
	if r := NewResponseWatcher(false).Result(); r.Usage.Reported {
		t.Fatal("empty body reported usage")
	}
}
