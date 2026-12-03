#!/usr/bin/env bash
# Assembles the static site served on Cloudflare into site/dist.
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p site/dist
find site/dist -mindepth 1 -delete
cp site/index.html site/playground.html site/404.html site/ink.css site/tape.css site/theme.js site/ink.js site/dist/
cp -r site/fonts site/dist/fonts
# The playground runs the real proxy compiled to WebAssembly.
GOOS=js GOARCH=wasm CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o site/dist/tape.wasm ./cmd/playground
cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" site/dist/
cp assets/logo-light.svg site/dist/
for f in assets/demo.gif assets/demo.png docs/walkthrough.mp4 bench/results.json bench/stats.json; do
  if [ -f "$f" ]; then cp "$f" site/dist/; fi
done
sed -i "s/__VERSION__/$(cat VERSION)/g" site/dist/index.html
ls -1 site/dist
