# 0003. Matching on a canonical request; misses fail with a diff

Status: accepted

## Context

A replay tool that falls back to "closest match" silently, or to the live API, lets a changed
prompt pass a test with a stale answer. A tool that matches on raw bytes breaks on key order and
per-run ids.

## Decision

- The match key is a canonical text: method, path, sorted query string, and the JSON body with
  sorted keys, numbers kept exact (`json.Number`), and configured fields removed. Fields are
  dotted paths with `*` for any key or index; the default is `user,metadata`. Headers are not
  part of the key.
- Secrets are scrubbed before the key is computed, both at record and at replay, so a key echoed
  in a body cannot cause a mismatch.
- The same request recorded several times is stored as a sequence (`-2`, `-3`). Replay walks the
  sequence and then repeats the last recording.
- A replay miss returns HTTP 404 (not 5xx, so SDKs do not retry) with an OpenAI- and
  Anthropic-style error body. Its message names the nearest tape (same endpoint first, then most
  shared lines) and a line diff between that tape's canonical form and the request. The miss is
  logged and counted in the report.

## Consequences

- Changing a prompt means re-recording. That is intended.
- Nearest-tape search is a longest-common-subsequence over lines, quadratic in body size. It runs
  only on a miss.
- Amendment: `record-missing` mode uses the same key: a hit replays, a miss is
  forwarded and recorded instead of failing. A request that already has a tape is never sent
  upstream, so the sequence rule above still applies. New tape names skip any name already on
  disk, so a tape named under another `--ignore` setting is never overwritten.
