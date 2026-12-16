#!/usr/bin/env bash
# Smoke test a built Tape image: start it in replay mode on the example tapes,
# replay one streamed request and check the version it reports.
#
#   scripts/smoke-image.sh IMAGE [EXPECTED_VERSION] [PLATFORM]
#
# PLATFORM (for example linux/arm64) runs a foreign-architecture image under
# emulation; leave it empty for the host's own.
set -euo pipefail

image=${1:?usage: smoke-image.sh IMAGE [EXPECTED_VERSION] [PLATFORM]}
want=${2:-}
platform=${3:-}
port=${SMOKE_PORT:-8787}
name="tape-smoke-$$"
root=$(cd "$(dirname "$0")/.." && pwd)

run=(docker run --rm)
[ -n "$platform" ] && run+=(--platform "$platform")

cleanup() { docker rm -f "$name" >/dev/null 2>&1 || true; }
trap cleanup EXIT

if [ -n "$want" ]; then
  got=$("${run[@]}" "$image" version)
  if [ "$got" != "$want" ]; then
    echo "image reports version '$got', want '$want'" >&2
    exit 1
  fi
fi

"${run[@]}" -d --name "$name" -p "127.0.0.1:$port:8787" \
  -v "$root/examples/tapes:/tapes:ro" "$image" serve --mode replay >/dev/null

for _ in $(seq 100); do
  curl -fs "http://127.0.0.1:$port/__tape/health" >/dev/null && break
  sleep 0.2
done

body='{"model":"example-model","stream":true,"messages":[{"role":"user","content":"What does Tape do?"}]}'
if ! curl -fsS "http://127.0.0.1:$port/v1/chat/completions" -d "$body" | grep -q '\[DONE\]'; then
  docker logs "$name" >&2 || true
  echo "the image did not replay the example tape" >&2
  exit 1
fi
echo "ok: $image${platform:+ ($platform)} replays the example tape"
