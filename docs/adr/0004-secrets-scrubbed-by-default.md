# 0004. Secrets are scrubbed by default, three ways

Status: accepted

## Context

Tapes are committed to repositories. One leaked key in a tape is a leaked key in git history.

## Decision

Before a tape is written, Tape:

1. drops known secret headers from both request and response (`Authorization`,
   `Proxy-Authorization`, `X-Api-Key`, `Api-Key`, `X-Goog-Api-Key`, `Cookie`, `Set-Cookie`,
   `OpenAI-Organization`, `OpenAI-Project`, plus any `--secret-headers`);
2. redacts secret query parameters (`key`, `api_key`, `apikey`, `access_token`, `token`);
3. replaces the literal values of those headers and parameters wherever they reappear in bodies or
   stream chunks, and anything shaped like a provider key (`sk-…`, `AIza…`, `Bearer …`).

The key still reaches the upstream in record and passthrough mode. Scrubbing cannot be turned off.

## Consequences

- Tests seed known keys and assert no tape contains them (`internal/domain/scrub_test.go`,
  `internal/api/e2e_test.go`).
- A response that legitimately contains text shaped like `sk-…` is redacted on tape. That trade
  is accepted.
- Amendment: `tape lint` applies the same rules to tapes already on disk, so a tape edited by hand
  or written by an older build is caught before it is committed. It reports where a secret is,
  never its value.
