#!/usr/bin/env bash
# Renders the README demo and the walkthrough video from their VHS tapes.
# Needs vhs, ttyd, ffmpeg, curl and jq. CI runs this on every release.
set -euo pipefail
cd "$(dirname "$0")/.."
export TAPE_REPO="$PWD"
export PATH="$PWD/bin:$PATH"
export OPENAI_API_KEY="sk-demo-not-a-real-key-0000000000"
trap 'pkill -f "fakellm --listen 127.0.0.1:9090" || true; pkill -f "tape serve" || true' EXIT
vhs demo/demo.tape
pkill -f "fakellm --listen 127.0.0.1:9090" || true
pkill -f "tape serve" || true
vhs demo/walkthrough.tape
ls -la assets/demo.gif assets/demo.png docs/walkthrough.mp4
