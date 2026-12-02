# 0005. Observability scope, releases and the Cloudflare site

Status: accepted. The observability part is superseded by [ADR 0006](0006-opentelemetry-behind-a-build-tag.md).

## Context

The series standard (4.7) asks for OpenTelemetry with the GenAI semantic conventions pinned to
`open-telemetry/semantic-conventions-genai` v0.1.0, and a Grafana dashboard per backend. Tape is a
test-time tool: it makes no LLM calls of its own in replay mode, and its value is being one small
binary with no dependencies (ADR 0001).

## Decision

- v1 emits structured logs (`--log json`) with a per-request id, mode, method, path and status,
  and a JSON report (`/__tape/report`, `--report-file`). It does not emit traces or metrics yet.
- OpenTelemetry export (spans named `chat {model}` from recorded traffic, pinned to GenAI
  semantic conventions v0.1.0, off unless an OTLP endpoint is set) and a Grafana dashboard are
  the first backlog item, and will be added behind a build tag or adapter so the default binary
  stays dependency-free.
- Releases: semantic-release on `main` after CI passes. The repo has no tags yet, so the release
  job seeds `v0.0.0` on the root commit and treats breaking changes as minor; versions stay
  below 1.0.0. Releases attach cross-compiled archives and checksums. Registry publishing is not
  configured: Go modules are fetched from the repo itself once it is public.
- Live surface: a static site on Cloudflare Workers static assets (`wrangler.jsonc`,
  `site/`), deployed by the release workflow and smoke-tested. The deploy is skipped with a
  notice when `CLOUDFLARE_API_TOKEN` or `CLOUDFLARE_ACCOUNT_ID` is missing.

## Consequences

- Until the backlog item lands, this repo does not meet 4.7 in full. The gap is stated in the
  README's "When not to use this" section and in `BACKLOG.md`.
