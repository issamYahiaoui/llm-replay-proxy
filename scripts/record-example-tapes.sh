#!/usr/bin/env bash
# Records examples/tapes from the deterministic fake LLM (cmd/fakellm).
# The same tapes are replayed by the Python, TypeScript and Go examples.
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p bin
go build -o bin/tape ./cmd/tape
go build -o bin/fakellm ./cmd/fakellm
rm -f examples/tapes/*.json

bin/fakellm --listen 127.0.0.1:9191 --delay 25ms &
FAKE=$!
bin/tape serve --mode record --listen 127.0.0.1:9192 --upstream http://127.0.0.1:9191 --tapes examples/tapes &
TAPE=$!
trap 'kill $FAKE $TAPE 2>/dev/null || true' EXIT
for _ in $(seq 50); do curl -fs http://127.0.0.1:9192/__tape/health >/dev/null && break; sleep 0.1; done

curl -fsS http://127.0.0.1:9192/v1/chat/completions \
  -H 'Content-Type: application/json' -H 'Authorization: Bearer sk-example-not-a-real-key-000000' \
  -d '{"model":"example-model","stream":true,"messages":[{"role":"user","content":"What does Tape do?"}]}' >/dev/null

kill -TERM $TAPE
wait $TAPE || true
ls -1 examples/tapes
