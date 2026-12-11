#!/usr/bin/env bash
# Installs the released tape binary that matches this checkout's VERSION into a directory.
# Used by action.yml; exits non-zero (and installs nothing) when no verified archive is found,
# so the action can fall back to building from source.
#
# Usage: scripts/install-release.sh <dest-dir>
# Environment:
#   TAPE_RELEASE_REPO  owner/name to download from (default issamYahiaoui/llm-replay-proxy)
#   TAPE_RELEASE_BASE  base URL of the release downloads (default: GitHub releases of the repo)
#   TAPE_OS, TAPE_ARCH override the detected platform (linux|darwin|windows, amd64|arm64)
set -euo pipefail

dest="${1:?usage: install-release.sh <dest-dir>}"
root="$(cd "$(dirname "$0")/.." && pwd)"
repo="${TAPE_RELEASE_REPO:-issamYahiaoui/llm-replay-proxy}"
base="${TAPE_RELEASE_BASE:-https://github.com/${repo}/releases/download}"

fail() {
  echo "install-release: $*" >&2
  exit 1
}

detect_os() {
  case "$(uname -s)" in
    Linux) echo linux ;;
    Darwin) echo darwin ;;
    MINGW* | MSYS* | CYGWIN*) echo windows ;;
    *) echo unknown ;;
  esac
}

detect_arch() {
  case "$(uname -m)" in
    x86_64 | amd64) echo amd64 ;;
    aarch64 | arm64) echo arm64 ;;
    *) echo unknown ;;
  esac
}

sha256() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | cut -d' ' -f1
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | cut -d' ' -f1
  else
    fail "neither sha256sum nor shasum is available"
  fi
}

[ -r "$root/VERSION" ] || fail "no VERSION file in $root"
version="$(tr -d '[:space:]' <"$root/VERSION")"
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || fail "VERSION is not a release version: '$version'"

os="${TAPE_OS:-$(detect_os)}"
arch="${TAPE_ARCH:-$(detect_arch)}"
ext=""
[ "$os" = windows ] && ext=".exe"
name="tape_${version}_${os}_${arch}"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

fetch() {
  curl -fsSL --retry 2 --connect-timeout 5 --max-time 60 -o "$2" "$1" 2>/dev/null
}

fetch "$base/v${version}/checksums.txt" "$work/checksums.txt" ||
  fail "no checksums.txt for v${version} at $base"
fetch "$base/v${version}/${name}.tar.gz" "$work/${name}.tar.gz" ||
  fail "no ${name}.tar.gz in release v${version}"

want="$(awk -v f="${name}.tar.gz" '{ sub(/^\.\//, "", $2) } $2 == f { print $1 }' "$work/checksums.txt")"
[ -n "$want" ] || fail "${name}.tar.gz is not listed in checksums.txt"
got="$(sha256 "$work/${name}.tar.gz")"
[ "$want" = "$got" ] || fail "checksum mismatch for ${name}.tar.gz"

tar -xzf "$work/${name}.tar.gz" -C "$work"
[ -f "$work/${name}/tape${ext}" ] || fail "archive has no ${name}/tape${ext}"
mkdir -p "$dest"
install -m 0755 "$work/${name}/tape${ext}" "$dest/tape${ext}"
echo "installed tape ${version} (${os}/${arch}) from release v${version}"
