# Walkthrough video (1 to 3 minutes). Rendered by demo/render.sh; do not record by hand.
# Lines starting with "#" are typed on screen as captions.
Output docs/walkthrough.mp4

Require tape
Require fakellm
Require curl
Require jq

Set Shell "bash"
Set FontSize 20
Set Width 1280
Set Height 720
Set Padding 28
Set TypingSpeed 35ms
Set Theme "Builtin Dark"

Hide
Type "source demo/setup.sh && clear" Enter
Sleep 1s
Show

Type "# Tape: record real LLM API traffic once, replay it byte for byte in tests." Enter
Sleep 3s
Type "# A local fake LLM on :9090 stands in for the provider here, so no key is spent." Enter
Sleep 3s
Type "clear" Enter

Type "# Step 1. Record. Tape sits between your client and the provider." Enter
Sleep 2s
Type "tape serve --mode record --upstream http://127.0.0.1:9090 2>/dev/null &" Enter
Sleep 1s
Type "text   # a streamed chat completion through Tape" Enter
Sleep 3s
Type "ls tapes/" Enter
Sleep 2s
Type "# One readable JSON file per exchange. Every chunk keeps its bytes and its delay:" Enter
Sleep 2s
Type "jq -c '.response.chunks[1:3][] | {delay_ms, data}' tapes/*.json" Enter
Sleep 6s
Type "clear" Enter

Type "# Step 2. Secrets never reach a tape. The client sent a Bearer key:" Enter
Sleep 2s
Type "grep -c sk-demo tapes/*.json || echo 'no key on tape'" Enter
Sleep 3s
Type "jq '.request.headers | keys' tapes/*.json" Enter
Sleep 4s
Type "kill %tape; clear" Enter

Type "# Step 3. Replay. No network, no key, same chunk boundaries." Enter
Sleep 2s
Type "tape serve --mode replay 2>/dev/null &" Enter
Sleep 1s
Type "time OPENAI_API_KEY= text   # instant timing: as fast as the client reads" Enter
Sleep 3s
Type "kill %tape" Enter
Type "tape serve --mode replay --timing original 2>/dev/null &" Enter
Sleep 1s
Type "OPENAI_API_KEY= text   # original timing: the recorded pace" Enter
Sleep 4s
Type "clear" Enter

Type "# Step 4. A request that no longer matches fails loudly, with a diff." Enter
Sleep 2s
Type "ask changed.json | jq -r .error.message" Enter
Sleep 7s
Type "clear" Enter

Type "# Step 5. After the test run: which tapes were used, unused or missing." Enter
Sleep 2s
Type "tape report" Enter
Sleep 7s
Type "clear" Enter

Type "# In CI, the GitHub Action starts Tape in replay mode:" Enter
Type "#   - uses: issamYahiaoui/llm-replay-proxy@v0" Enter
Type "#     with: { tapes: tapes }" Enter
Type "# Then point OPENAI_BASE_URL (or any SDK base URL) at $TAPE_URL." Enter
Sleep 6s
