#!/usr/bin/env bash
# Fails if any commit subject in RANGE is not a conventional commit.
# Usage: scripts/check-commits.sh origin/main..HEAD
set -euo pipefail
range="${1:?usage: check-commits.sh <range>}"
pattern='^(feat|fix|docs|style|refactor|perf|test|build|ci|chore|revert)(\([a-z0-9._/-]+\))?!?: .+'
bad=0
while IFS= read -r subject; do
  case "$subject" in Merge\ *) continue ;; esac
  if ! [[ "$subject" =~ $pattern ]]; then
    echo "not a conventional commit: $subject"
    bad=1
  fi
done < <(git log --format=%s "$range")
exit $bad
