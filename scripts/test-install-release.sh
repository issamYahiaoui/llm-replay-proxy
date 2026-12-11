#!/usr/bin/env bash
# Tests scripts/install-release.sh against fake releases served from file:// URLs.
set -euo pipefail
cd "$(dirname "$0")/.."
script="$PWD/scripts/install-release.sh"
version="$(tr -d '[:space:]' <VERSION)"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
failures=0

check() {
  local what="$1"
  shift
  if "$@"; then echo "ok   $what"; else echo "FAIL $what"; failures=$((failures + 1)); fi
}

# make_release DIR OS ARCH: a release with one archive whose binary prints its platform.
make_release() {
  local dir="$1/v${version}" os="$2" arch="$3" ext=""
  [ "$os" = windows ] && ext=".exe"
  local name="tape_${version}_${os}_${arch}"
  mkdir -p "$dir/$name"
  printf '#!/bin/sh\necho %s/%s\n' "$os" "$arch" >"$dir/$name/tape${ext}"
  chmod +x "$dir/$name/tape${ext}"
  tar -C "$dir" -czf "$dir/$name.tar.gz" "$name"
  rm -r "${dir:?}/$name"
  (cd "$dir" && sha256sum ./*.tar.gz >checksums.txt)
}

fails() { ! "$@"; }

run() { # run BASE OS ARCH DEST
  TAPE_RELEASE_BASE="file://$1" TAPE_OS="$2" TAPE_ARCH="$3" "$script" "$4" >/dev/null 2>&1
}

good="$work/good"
make_release "$good" linux amd64
make_release "$good" windows amd64
check "installs the matching archive" run "$good" linux amd64 "$work/out1"
check "installed binary is the archive's" test "$("$work/out1/tape")" = linux/amd64
check "windows archive installs tape.exe" run "$good" windows amd64 "$work/out2"
check "windows binary is executable" test -x "$work/out2/tape.exe"

check "no archive for the platform fails" fails run "$good" linux arm64 "$work/out3"
check "nothing installed when no archive" test ! -e "$work/out3/tape"

check "no release for the version fails" fails run "$work/none" linux amd64 "$work/out4"

tampered="$work/tampered"
make_release "$tampered" linux amd64
printf '%064d  ./tape_%s_linux_amd64.tar.gz\n' 0 "$version" >"$tampered/v${version}/checksums.txt"
check "checksum mismatch fails" fails run "$tampered" linux amd64 "$work/out5"
check "nothing installed on mismatch" test ! -e "$work/out5/tape"

unlisted="$work/unlisted"
make_release "$unlisted" linux amd64
: >"$unlisted/v${version}/checksums.txt"
check "archive missing from checksums fails" fails run "$unlisted" linux amd64 "$work/out6"

[ "$failures" -eq 0 ] || { echo "$failures check(s) failed"; exit 1; }
echo "all install-release checks passed"
