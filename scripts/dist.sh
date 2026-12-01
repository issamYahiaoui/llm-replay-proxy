#!/usr/bin/env bash
# Builds release archives for each platform into dist/, plus checksums.txt.
set -euo pipefail
cd "$(dirname "$0")/.."
version="${VERSION:?VERSION is required}"
ldflags="-s -w -X github.com/issamYahiaoui/llm-replay-proxy/internal/cli.Version=${version}"
mkdir -p dist
find dist -mindepth 1 -delete
for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64; do
  os="${target%/*}"
  arch="${target#*/}"
  ext=""
  [ "$os" = windows ] && ext=".exe"
  name="tape_${version}_${os}_${arch}"
  mkdir -p "dist/${name}"
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath -ldflags "$ldflags" -o "dist/${name}/tape${ext}" ./cmd/tape
  cp LICENSE README.md "dist/${name}/"
  tar -C dist -czf "dist/${name}.tar.gz" "${name}"
  find "dist/${name}" -delete
done
(cd dist && sha256sum ./*.tar.gz > checksums.txt)
ls -1 dist
