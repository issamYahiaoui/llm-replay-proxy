#!/usr/bin/env bash
# Fails if the default tape binary links any module besides this one (ADR 0001, 0006).
set -euo pipefail
mods=$(go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}}{{end}}{{end}}' ./cmd/tape | sort -u)
if [ -n "$mods" ]; then
  echo "the default binary links third-party modules:"
  echo "$mods"
  exit 1
fi
echo "default binary: no third-party modules"
