# Short README demo (under 30 s). Rendered by demo/render.sh; do not record by hand.
Output assets/demo.gif

Require tape
Require fakellm
Require curl
Require jq

Set Shell "bash"
Set FontSize 18
Set Width 1200
Set Height 640
Set Padding 24
Set TypingSpeed 25ms
Set Theme "Builtin Dark"

Hide
Type "source demo/setup.sh && clear" Enter
Sleep 1s
Show

Type "# 1. Record: point your client at Tape, Tape forwards to the provider" Enter
Type "tape serve --mode record --upstream http://127.0.0.1:9090 2>/dev/null &" Enter
Sleep 500ms
Type "text" Enter
Sleep 2.5s
Type "kill %tape; ls tapes/" Enter
Sleep 1.5s

Type "# 2. Replay: same chunks, same bytes, no network, no key" Enter
Type "tape serve --mode replay 2>/dev/null &" Enter
Sleep 500ms
Type "OPENAI_API_KEY= text" Enter
Sleep 1.5s

Type "# 3. A request that changed fails loudly, with a diff" Enter
Type "ask changed.json | jq -r .error.message" Enter
Sleep 3s
Screenshot assets/demo.png
Sleep 1s
