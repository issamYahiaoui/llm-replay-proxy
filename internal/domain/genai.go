package domain

import (
	"bytes"
	"encoding/json"
	"strings"
)

// Call describes one proxied LLM call in the terms of the OpenTelemetry GenAI
// semantic conventions. It is derived from the request alone and never holds
// prompt content.
type Call struct {
	Operation    string // gen_ai.operation.name: chat, text_completion, embeddings
	Provider     string // gen_ai.provider.name: openai or anthropic
	RequestModel string // gen_ai.request.model, empty if the body names none
	Stream       bool   // gen_ai.request.stream
}

// SpanName is "{operation} {model}", or the operation alone without a model.
func (c Call) SpanName() string {
	if c.RequestModel == "" {
		return c.Operation
	}
	return c.Operation + " " + c.RequestModel
}

// Usage is the token usage a provider reported. Input includes cached tokens,
// as the conventions require.
type Usage struct {
	Input, Output, CacheRead, CacheWrite int
	Reported                             bool
	cachedApart                          bool // Anthropic counts cached tokens apart from input
}

// CallResult is what the response said about the call.
type CallResult struct {
	ResponseID    string
	ResponseModel string
	FinishReasons []string
	Usage         Usage
}

// DescribeCall reads the operation, provider, model and stream flag of a
// request. Unknown paths are reported as chat, the common case for a proxy
// in front of an LLM API.
func DescribeCall(r Request) Call {
	c := Call{Operation: "chat", Provider: "openai"}
	switch {
	case strings.HasSuffix(r.Path, "/embeddings"):
		c.Operation = "embeddings"
	case strings.HasSuffix(r.Path, "/completions") && !strings.HasSuffix(r.Path, "/chat/completions"):
		c.Operation = "text_completion"
	}
	if strings.HasSuffix(r.Path, "/messages") || r.Headers.Get("Anthropic-Version") != "" {
		c.Provider = "anthropic"
	}
	var body struct {
		Model  string `json:"model"`
		Stream bool   `json:"stream"`
	}
	if json.Unmarshal(r.Body, &body) == nil {
		c.RequestModel, c.Stream = body.Model, body.Stream
	}
	return c
}

// maxWatchedBody bounds how much of a non-streamed body is kept for parsing.
const maxWatchedBody = 4 << 20

// ResponseWatcher reads a response as it is relayed. For a server-sent event
// stream it reports the first event that carries output, which is where the
// conventions place the first chunk, and collects usage from the events. For
// any other body it parses the JSON at the end.
type ResponseWatcher struct {
	stream    bool
	pending   []byte
	body      []byte
	sawOutput bool
	result    CallResult
}

// NewResponseWatcher starts watching a streamed or a plain response.
func NewResponseWatcher(stream bool) *ResponseWatcher {
	return &ResponseWatcher{stream: stream}
}

// Feed reads the next bytes and reports whether they completed the first
// event carrying output.
func (w *ResponseWatcher) Feed(p []byte) bool {
	if !w.stream {
		if len(w.body)+len(p) <= maxWatchedBody {
			w.body = append(w.body, p...)
		}
		return false
	}
	w.pending = append(w.pending, p...)
	first := false
	for {
		i := bytes.IndexByte(w.pending, '\n')
		if i < 0 {
			break
		}
		line := bytes.TrimRight(w.pending[:i], "\r")
		w.pending = w.pending[i+1:]
		if w.readLine(line) && !w.sawOutput {
			w.sawOutput, first = true, true
		}
	}
	if len(w.pending) > maxWatchedBody {
		w.pending = nil
	}
	return first
}

// Result returns what the response reported.
func (w *ResponseWatcher) Result() CallResult {
	if !w.stream {
		var ev event
		if json.Unmarshal(w.body, &ev) == nil {
			w.result.observe(ev)
		}
	}
	return w.result
}

// readLine handles one SSE line and reports whether it carried output.
func (w *ResponseWatcher) readLine(line []byte) bool {
	data, ok := bytes.CutPrefix(line, []byte("data:"))
	if !ok {
		return false
	}
	data = bytes.TrimSpace(data)
	var ev event
	if len(data) == 0 || data[0] != '{' || json.Unmarshal(data, &ev) != nil {
		return false
	}
	w.result.observe(ev)
	return ev.carriesOutput()
}

// event is the union of the OpenAI Chat Completions, OpenAI Responses and
// Anthropic Messages payloads, streamed or not, as far as telemetry needs.
type event struct {
	Type       string          `json:"type"`
	ID         string          `json:"id"`
	Model      string          `json:"model"`
	StopReason string          `json:"stop_reason"`
	Usage      *usage          `json:"usage"`
	Choices    []choice        `json:"choices"`
	Delta      json.RawMessage `json:"delta"`
	Message    *event          `json:"message"`
	Response   *event          `json:"response"`
}

type choice struct {
	FinishReason string `json:"finish_reason"`
	Delta        *struct {
		Content          string            `json:"content"`
		Refusal          string            `json:"refusal"`
		ReasoningContent string            `json:"reasoning_content"`
		ToolCalls        []json.RawMessage `json:"tool_calls"`
	} `json:"delta"`
}

type usage struct {
	PromptTokens     *int `json:"prompt_tokens"`
	CompletionTokens *int `json:"completion_tokens"`
	InputTokens      *int `json:"input_tokens"`
	OutputTokens     *int `json:"output_tokens"`
	CacheRead        *int `json:"cache_read_input_tokens"`
	CacheCreation    *int `json:"cache_creation_input_tokens"`
	PromptDetails    *struct {
		Cached *int `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
	InputDetails *struct {
		Cached *int `json:"cached_tokens"`
	} `json:"input_tokens_details"`
}

// anthropicDelta is the object form of "delta" in Anthropic stream events.
type anthropicDelta struct {
	Text        string `json:"text"`
	PartialJSON string `json:"partial_json"`
	Thinking    string `json:"thinking"`
	StopReason  string `json:"stop_reason"`
}

func (ev event) carriesOutput() bool {
	for _, c := range ev.Choices {
		if d := c.Delta; d != nil && (d.Content != "" || d.Refusal != "" || d.ReasoningContent != "" || len(d.ToolCalls) > 0) {
			return true
		}
	}
	if len(ev.Delta) == 0 {
		return false
	}
	var text string
	if json.Unmarshal(ev.Delta, &text) == nil {
		return text != "" // OpenAI Responses: response.*.delta events
	}
	var d anthropicDelta
	return json.Unmarshal(ev.Delta, &d) == nil && (d.Text != "" || d.PartialJSON != "" || d.Thinking != "")
}

// observe merges what one payload says into the result. Later values win,
// which matches how providers send cumulative usage at the end of a stream.
func (r *CallResult) observe(ev event) {
	for _, nested := range []*event{ev.Message, ev.Response} {
		if nested != nil {
			r.observe(*nested)
		}
	}
	if ev.ID != "" {
		r.ResponseID = ev.ID
	}
	if ev.Model != "" {
		r.ResponseModel = ev.Model
	}
	for _, c := range ev.Choices {
		if c.FinishReason != "" {
			r.FinishReasons = append(r.FinishReasons, c.FinishReason)
		}
	}
	stop := ev.StopReason
	var d anthropicDelta
	if len(ev.Delta) > 0 && ev.Delta[0] == '{' && json.Unmarshal(ev.Delta, &d) == nil && d.StopReason != "" {
		stop = d.StopReason
	}
	if stop != "" {
		r.FinishReasons = []string{stop}
	}
	if ev.Usage != nil {
		r.Usage.merge(*ev.Usage)
	}
}

func (u *Usage) merge(in usage) {
	set := func(dst *int, src *int) {
		if src != nil {
			*dst = *src
			u.Reported = true
		}
	}
	set(&u.Input, in.PromptTokens)
	set(&u.Output, in.CompletionTokens)
	set(&u.Output, in.OutputTokens)
	if in.PromptDetails != nil {
		set(&u.CacheRead, in.PromptDetails.Cached)
	}
	if in.InputDetails != nil {
		set(&u.CacheRead, in.InputDetails.Cached)
	}
	if in.CacheRead != nil || in.CacheCreation != nil {
		u.cachedApart = true
	}
	set(&u.CacheRead, in.CacheRead)
	set(&u.CacheWrite, in.CacheCreation)
	if in.InputTokens != nil {
		u.Input, u.Reported = *in.InputTokens, true
		if u.cachedApart {
			u.Input += u.CacheRead + u.CacheWrite
		}
	}
}
