# 0006. OpenTelemetry export behind a build tag

Status: accepted. Supersedes the observability part of ADR 0005.

## Context

The goal is traces, metrics and logs carrying the trace id, with the OpenTelemetry
GenAI semantic conventions pinned to `open-telemetry/semantic-conventions-genai` v0.1.0, a local
`grafana/otel-lgtm` stack under a compose profile, and a dashboard in `ops/grafana/`. Tape's
default binary has no third-party modules (ADR 0001), and the OpenTelemetry Go SDK with its
OTLP exporters pulls in about twenty modules (protobuf, gRPC types, x/net).

## Decision

- **Port and adapter.** `application.Telemetry` is a port with one method per call start; a
  `CallSpan` gets the first output chunk and the outcome. `adapters/otlp` implements it with the
  OpenTelemetry Go SDK v1.47 and OTLP/HTTP exporters. Tape makes no LLM calls of its own and no
  SDK instruments it, so the adapter creates the spans itself.
- **Build tag.** The adapter and its wiring compile only with `-tags otel`. The default binary,
  release archives and `llm-replay-proxy:local` image link no third-party module; CI checks this
  with `go list -deps`. The `obs` compose profile builds the image with `TAGS=otel`.
- **Off by default.** Even the otel build exports nothing unless `OTEL_EXPORTER_OTLP_ENDPOINT`
  (or `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT`) is set and `OTEL_SDK_DISABLED` is not `true`. All
  other settings use the standard `OTEL_*` variables the SDK reads.
- **Conventions, pinned to v0.1.0.** One `CLIENT` span per proxied call named
  `{gen_ai.operation.name} {gen_ai.request.model}` (`chat gpt-4o-mini`), with
  `gen_ai.provider.name`, `gen_ai.request.model`, `gen_ai.request.stream`, `gen_ai.response.id`,
  `gen_ai.response.model`, `gen_ai.response.finish_reasons`, `gen_ai.usage.*`,
  `gen_ai.response.time_to_first_chunk`, `server.address`, `server.port` and `error.type`. Metrics:
  `gen_ai.client.inference.duration`, `gen_ai.client.inference.time_to_first_chunk` (both with the
  advised buckets) and the `gen_ai.client.inference.usage.*` token counters. Attribute names are
  constants in the adapter, not the SDK's `semconv` package, whose GenAI names follow a different
  release.
- **First chunk means first output event.** The conventions define a chunk as a provider stream
  event that carries output, not a TCP read. The domain's `ResponseWatcher` parses the SSE events
  Tape relays (OpenAI Chat Completions and Responses, Anthropic Messages) and reports the first
  one with text, tool-call or reasoning content. It also collects usage, response id, model and
  finish reasons. Input tokens include cached tokens, as the conventions require (Anthropic
  reports them apart, so they are added).
- **Tape's own attributes.** `tape.mode` (span and metrics) and `tape.name` (span) say whether a
  call was replayed or recorded and from which tape. A replay miss ends the span with
  `error.type = tape_no_match`; an upstream error status becomes `error.type` = the status code.
- **No content.** Prompts, completions, headers and tool definitions are never set on spans or
  metrics; the opt-in content attributes are not implemented. A test with a seeded prompt checks
  the raw OTLP bytes.
- **Logs.** The otel build wraps the `slog` handler so every log line about a call carries
  `trace_id` and `span_id`. Logs stay on stderr; they are not exported over OTLP.
- **Not measured.** Cost (Tape knows no prices) and tool error rate (Tape sees no tool runs).

## Consequences

- The default binary stays at zero runtime modules; the otel build has seven direct ones (all OpenTelemetry Go modules).
- Using telemetry means the otel build: the `tape-otel` release archives, the `-otel` image tags
  (ADR 0014), `-tags otel` from source, or the `obs` compose image.
- The span covers Tape's side of the call: in replay its duration is the chosen replay timing,
  not the provider's latency. The recorded latency is still on the tape.
- Moving to a newer conventions release means changing the constants and this ADR together.
