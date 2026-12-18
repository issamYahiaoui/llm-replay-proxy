#!/usr/bin/env bash
# Builds release archives for each platform into dist/, plus checksums.txt.
#
# Two sets: tape_<version>_<os>_<arch> holds the default binary (no third-party
# modules), tape-otel_<version>_<os>_<arch> holds tape-otel, the same proxy
# built with the OpenTelemetry exporter (ADR 0006).
set -euo pipefail
cd "$(dirname "$0")/.."
version="${VERSION:?VERSION is required}"
ldflags="-s -w -X github.com/issamYahiaoui/llm-replay-proxy/internal/cli.Version=${version}"
mkdir -p dist
find dist -mindepth 1 -delete

# archive SET TAGS OS ARCH: build one binary named SET into dist/SET_<version>_OS_ARCH.tar.gz
archive() {
  local set="$1" tags="$2" os="$3" arch="$4" ext=""
  [ "$os" = windows ] && ext=".exe"
  local name="${set}_${version}_${os}_${arch}"
  mkdir -p "dist/${name}"
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath -tags "$tags" -ldflags "$ldflags" \
    -o "dist/${name}/${set}${ext}" ./cmd/tape
  cp LICENSE README.md "dist/${name}/"
  tar -C dist -czf "dist/${name}.tar.gz" "${name}"
  find "dist/${name}" -delete
}

for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64; do
  archive tape "" "${target%/*}" "${target#*/}"
  archive tape-otel otel "${target%/*}" "${target#*/}"
done
(cd dist && sha256sum ./*.tar.gz > checksums.txt)
ls -1 dist
