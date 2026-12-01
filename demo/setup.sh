#!/usr/bin/env bash
# Prepares a scratch directory for the demo recordings and starts the fake LLM.
# Sourced (hidden) by the VHS tapes; never shown in the recording.
export PATH="$TAPE_REPO/bin:$PATH"
export PS1='$ '
DEMO_DIR="$(mktemp -d)"
cd "$DEMO_DIR" || exit 1
cat > request.json <<'JSON'
{"model":"gpt-demo","stream":true,"messages":[{"role":"user","content":"What does Tape do?"}]}
JSON
sed 's/gpt-demo/gpt-demo-2/' request.json > changed.json
fakellm --listen 127.0.0.1:9090 --delay 120ms >/dev/null 2>&1 &
ask() { curl -sN http://127.0.0.1:8787/v1/chat/completions -H "Authorization: Bearer $OPENAI_API_KEY" -d @"${1:-request.json}"; }
text() { ask "$@" | sed -n 's/^data: //p' | grep -v DONE | jq -j '.choices[0].delta.content // empty'; echo; }
