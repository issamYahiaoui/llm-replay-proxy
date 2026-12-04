#!/usr/bin/env bash
# Smoke-tests the deployed site: the page, the demo and the results must load.
set -euo pipefail
url="${1:?usage: smoke-site.sh <url> <version>}"
version="${2:?usage: smoke-site.sh <url> <version>}"
url="${url%/}"
echo "smoke testing $url (v$version)"
# A new workers.dev route can answer 404 for a minute or two after the first
# deploy, and the edge can serve the previous version for a few seconds after
# an upload, so wait up to 3 minutes for the page of this version.
page=""
for attempt in $(seq 1 36); do
  if page=$(curl -fsS "$url/" 2>/dev/null) && grep -q "v$version" <<<"$page"; then break; fi
  echo "attempt $attempt: $url/ not serving v$version yet"
  sleep 5
done
[ -n "$page" ] || { echo "$url/ did not answer 200 within 3 minutes"; exit 1; }
grep -q "Tape" <<<"$page" || { echo "page does not mention Tape"; exit 1; }
grep -q "v$version" <<<"$page" || { echo "page is not version $version"; exit 1; }
for path in demo.gif walkthrough.mp4 results.json playground tape.wasm wasm_exec.js ink.css tape.css theme.js ink.js fonts/dm-sans-400.woff2 fonts/outfit-500.woff2 fonts/jetbrains-mono-400.woff2; do
  code=$(curl -s -o /dev/null -w '%{http_code}' "$url/$path")
  [ "$code" = 200 ] || { echo "$path returned $code"; exit 1; }
done
grep -q "tape-playground-ready" <(curl -fsS "$url/playground") || { echo "playground page is not the Tape playground"; exit 1; }
echo "smoke test passed"
