#!/usr/bin/env bash
# Points the README's `uses: issamYahiaoui/llm-replay-proxy@vX.Y.Z` lines at VERSION.
# Run by semantic-release before the release commit, so the documented tag always exists.
# Usage: scripts/pin-action-version.sh 0.11.0
set -euo pipefail
cd "$(dirname "$0")/.."
version="${1:?usage: pin-action-version.sh <version>}"
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "not a version: $version" >&2; exit 1; }
sed -E "s|(uses: issamYahiaoui/llm-replay-proxy@)v[0-9]+(\.[0-9]+){0,2}|\1v${version}|" README.md >README.md.tmp
mv README.md.tmp README.md
grep -q "llm-replay-proxy@v${version}" README.md || { echo "no action reference in README.md" >&2; exit 1; }
