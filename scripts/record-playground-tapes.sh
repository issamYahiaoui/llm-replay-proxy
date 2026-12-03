#!/usr/bin/env bash
# Records the tapes bundled into the browser playground from the
# deterministic fake LLM (cmd/fakellm): an OpenAI stream, an Anthropic
# stream and a non-streamed OpenAI completion.
set -euo pipefail
cd "$(dirname "$0")/.."
dir=internal/playground/tapes
mkdir -p bin
go build -o bin/tape ./cmd/tape
go build -o bin/fakellm ./cmd/fakellm
rm -f "$dir"/*.json

bin/fakellm --listen 127.0.0.1:9291 --delay 40ms &
FAKE=$!
bin/tape serve --mode record --listen 127.0.0.1:9292 --upstream http://127.0.0.1:9291 --tapes "$dir" &
TAPE=$!
trap 'kill $FAKE $TAPE 2>/dev/null || true' EXIT
for _ in $(seq 50); do curl -fs http://127.0.0.1:9292/__tape/health >/dev/null && break; sleep 0.1; done

curl -fsS http://127.0.0.1:9292/v1/chat/completions \
  -H 'Content-Type: application/json' -H 'Authorization: Bearer sk-playground-not-a-real-key-0000' \
  -d '{"model":"example-model","stream":true,"messages":[{"role":"user","content":"What does Tape do?"}]}' >/dev/null
curl -fsS http://127.0.0.1:9292/v1/messages \
  -H 'Content-Type: application/json' -H 'x-api-key: sk-ant-playground-not-a-real-key-0000' -H 'anthropic-version: 2023-06-01' \
  -d '{"model":"example-model","max_tokens":256,"stream":true,"messages":[{"role":"user","content":"What does Tape do?"}]}' >/dev/null
curl -fsS http://127.0.0.1:9292/v1/chat/completions \
  -H 'Content-Type: application/json' -H 'Authorization: Bearer sk-playground-not-a-real-key-0000' \
  -d '{"model":"example-model","messages":[{"role":"user","content":"Summarise Tape in one line."}]}' >/dev/null

kill -TERM $TAPE
wait $TAPE || true
ls -1 "$dir"
