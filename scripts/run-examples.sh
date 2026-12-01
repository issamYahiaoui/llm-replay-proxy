#!/usr/bin/env bash
# Starts tape in replay mode on examples/tapes and runs the Python,
# TypeScript and Go examples against it. Fails if any request had no tape.
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p bin
go build -o bin/tape ./cmd/tape
export TAPE_URL=http://127.0.0.1:8787
bin/tape serve --mode replay --tapes examples/tapes --listen 127.0.0.1:8787 &
TAPE=$!
trap 'kill $TAPE 2>/dev/null || true' EXIT
for _ in $(seq 50); do curl -fs "$TAPE_URL/__tape/health" >/dev/null && break; sleep 0.1; done

echo "--- go";         (cd examples/go && go test -count=1 ./...)
echo "--- python";     (cd examples/python && uv run --quiet pytest -q)
echo "--- typescript"; (cd examples/typescript && pnpm install --silent && pnpm test)
echo "--- report";     bin/tape report --strict
