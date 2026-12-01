# 0001. One Go binary, ports and adapters, no third-party modules

Status: accepted

## Context

Tape has to work in tests written in any language. The record-and-replay tools people use today
are libraries tied to one language and one HTTP client (vcrpy, pytest-recording), so each
language needs its own clone and its own tape format.

## Decision

- Tape is an HTTP reverse proxy shipped as one static Go binary (`cmd/tape`). Any client that
  lets you set a base URL can use it; nothing is installed into the test process.
- The code follows ports and adapters: `internal/domain` (tape format, matching, scrubbing,
  diff, timing strategy, no I/O), `internal/application` (the three modes, behind the
  `TapeStore`, `Upstream`, `Clock`, `Sleeper` and `ResponseSink` ports), `internal/adapters`
  (`filestore`, `upstream`), and two thin transports, `internal/api` (HTTP) and `internal/cli`.
- The module has no third-party dependencies. Everything uses the standard library, which
  keeps the binary small, the build reproducible and the supply chain empty.
- Timing is a strategy (`instant`, `original`, `scaled:<factor>`). The fake LLM in
  `internal/fakellm` is the deterministic fake for the `Upstream` port that tests, the
  benchmark and the demo share.

## Consequences

- A test must point its SDK at Tape instead of patching the HTTP client. All current OpenAI and
  Anthropic SDKs take a base URL, so this is a config change (contract C4).
- Without a third-party YAML or OpenTelemetry module, tapes are JSON and telemetry is limited to
  structured logs (see ADR 0005).
