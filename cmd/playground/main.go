//go:build js && wasm

// Command playground is Tape's replay mode compiled to WebAssembly for the
// browser playground. It exposes two functions on globalThis.tapePlayground:
// tapes() returns the bundled tapes, and replay(json) sends one request
// through the real proxy and handler. Both return JSON strings.
package main

import (
	"encoding/json"
	"syscall/js"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/playground"
)

func main() {
	api := js.Global().Get("Object").New()
	api.Set("tapes", js.FuncOf(func(js.Value, []js.Value) any {
		tapes, err := playground.Tapes()
		if err != nil {
			return encode(map[string]string{"error": err.Error()})
		}
		return encode(tapes)
	}))
	api.Set("replay", js.FuncOf(func(_ js.Value, args []js.Value) any {
		var in playground.Input
		if len(args) != 1 || args[0].Type() != js.TypeString {
			return encode(playground.Output{Error: "replay takes one JSON string"})
		}
		if err := json.Unmarshal([]byte(args[0].String()), &in); err != nil {
			return encode(playground.Output{Error: "input: " + err.Error()})
		}
		return encode(playground.Replay(in))
	}))
	js.Global().Set("tapePlayground", api)
	js.Global().Call("dispatchEvent", js.Global().Get("Event").New("tape-playground-ready"))
	select {}
}

func encode(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return `{"error":"encode result"}`
	}
	return string(b)
}
