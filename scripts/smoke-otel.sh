#!/usr/bin/env bash
# Smoke test a tape-otel binary: run it in replay mode on the example tapes with
# OTLP export pointed at a local receiver (tools/otlpsink), replay one streamed
# request, and wait until the receiver gets the "chat example-model" span.
#
#   scripts/smoke-otel.sh BINARY_OR_ARCHIVE [EXPECTED_VERSION]
#
# BINARY_OR_ARCHIVE is a tape-otel binary or a tape-otel_*.tar.gz release archive
# for the host platform.
set -euo pipefail

target=${1:?usage: smoke-otel.sh BINARY_OR_ARCHIVE [EXPECTED_VERSION]}
want=${2:-}
root=$(cd "$(dirname "$0")/.." && pwd)
tape_port=${SMOKE_PORT:-8790}
otlp_port=${SMOKE_OTLP_PORT:-4319}
work=$(mktemp -d)
pids=()
cleanup() {
  for pid in "${pids[@]}"; do kill "$pid" 2>/dev/null || true; done
  rm -rf "$work"
}
trap cleanup EXIT

bin=$target
if [[ "$target" == *.tar.gz ]]; then
  tar -xzf "$target" -C "$work"
  bin=$(find "$work" -type f -name 'tape-otel*' | head -1)
  [ -n "$bin" ] || { echo "no tape-otel binary in $target" >&2; exit 1; }
fi

if [ -n "$want" ]; then
  got=$("$bin" version)
  [ "$got" = "$want" ] || { echo "tape-otel reports version '$got', want '$want'" >&2; exit 1; }
fi

(cd "$root" && go build -o "$work/otlpsink" ./tools/otlpsink)
"$work/otlpsink" -listen "127.0.0.1:$otlp_port" -span "chat example-model" -timeout 30s \
  -ready-file "$work/sink-ready" >"$work/sink.log" 2>&1 &
sink=$!
pids+=("$sink")
for _ in $(seq 100); do [ -f "$work/sink-ready" ] && break; sleep 0.1; done

OTEL_EXPORTER_OTLP_ENDPOINT="http://127.0.0.1:$otlp_port" OTEL_BSP_SCHEDULE_DELAY=200 \
  "$bin" serve --mode replay --tapes "$root/examples/tapes" --listen "127.0.0.1:$tape_port" \
  >"$work/tape.log" 2>&1 &
pids+=("$!")
for _ in $(seq 100); do
  curl -fs "http://127.0.0.1:$tape_port/__tape/health" >/dev/null && break
  sleep 0.1
done

body='{"model":"example-model","stream":true,"messages":[{"role":"user","content":"What does Tape do?"}]}'
if ! curl -fsS "http://127.0.0.1:$tape_port/v1/chat/completions" -d "$body" | grep -q '\[DONE\]'; then
  cat "$work/tape.log" >&2
  echo "tape-otel did not replay the example tape" >&2
  exit 1
fi

if ! wait "$sink"; then
  cat "$work/tape.log" "$work/sink.log" >&2
  echo "the local OTLP receiver got no 'chat example-model' span" >&2
  exit 1
fi
cat "$work/sink.log"
echo "ok: $target exports a span over OTLP"
