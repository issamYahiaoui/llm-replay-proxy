# 0011. The GitHub Action uses release binaries

Status: accepted

## Context

The action built `tape` from source in every job: about 20 s, plus a Go setup on runners whose
project is not written in Go. Every release already attaches archives for Linux, macOS and
Windows with a `checksums.txt`. The action is used by a tag, so the checkout it runs from carries
a `VERSION` file naming exactly the release it belongs to.

## Decision

A new `binary` input chooses where the binary comes from:

- `auto` (default): download `tape_<VERSION>_<os>_<arch>.tar.gz` from the release `v<VERSION>`
  of the repository the action was used from, check its SHA-256 against that release's
  `checksums.txt`, and install it. If any step fails (no release, a private repository, no
  archive for the platform, a checksum that does not match) install nothing and build from
  source, setting up Go only if it is missing.
- `release`: the same download, but a failure fails the step instead of building.
- `source`: always build the referenced commit. This repository's own CI uses it, so a pull
  request is tested with its own code and not with the last release.

The download logic is a script (`scripts/install-release.sh`) tested in CI against fake
releases over `file://` URLs: a good archive, a missing archive, a missing release, a tampered
checksum and an archive missing from the checksum list. A CI job runs the action with
`binary: release` in a container without Go and fails if it takes 5 s or more.

The README pins the action to an exact release tag. The release job rewrites that pin
(`scripts/pin-action-version.sh`) in the release commit, so the documented tag always exists
and always has archives.

## Consequences

- A job using a release tag starts in about a second and needs neither Go nor a cache.
- With `auto`, a reference to an unreleased commit on `main` runs the binary of the last
  release named in `VERSION`, not that commit's code. Use `binary: source` to test unreleased
  changes.
- The checksum comes from the same release as the archive, so it guards against a corrupt or
  truncated download, not against a compromised release.
