#!/usr/bin/env bash
# Smoke-tests the deployed site: the page, the demo and the results must load.
set -euo pipefail
url="${1:?usage: smoke-site.sh <url> <version>}"
version="${2:?usage: smoke-site.sh <url> <version>}"
url="${url%/}"
echo "smoke testing $url (v$version)"
page=$(curl -fsS --retry 5 --retry-delay 3 --retry-all-errors "$url/")
grep -q "Tape" <<<"$page" || { echo "page does not mention Tape"; exit 1; }
grep -q "v$version" <<<"$page" || { echo "page is not version $version"; exit 1; }
for path in demo.gif walkthrough.mp4 results.json; do
  code=$(curl -s -o /dev/null -w '%{http_code}' "$url/$path")
  [ "$code" = 200 ] || { echo "$path returned $code"; exit 1; }
done
echo "smoke test passed"
