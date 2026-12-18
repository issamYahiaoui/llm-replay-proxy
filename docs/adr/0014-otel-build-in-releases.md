# 0014. Release archives and an image with the otel build

Status: accepted. Updates the consequences of ADR 0006 and ADR 0013.

## Context

The OpenTelemetry exporter compiles only with `-tags otel` (ADR 0006), so the default binary stays
free of third-party modules. Until now every release shipped only that default build. Anyone who
wanted spans and metrics had to install Go and build from source, or clone the repository to use
the `obs` compose image. That is the opposite of what a release binary is for.

## Decision

- Each release attaches two archive sets for the same five platforms:
  `tape_<version>_<os>_<arch>.tar.gz` (default build, binary `tape`) and
  `tape-otel_<version>_<os>_<arch>.tar.gz` (otel build, binary `tape-otel`). One `checksums.txt`
  lists both. The distinct binary name keeps the two builds apart on the same `PATH`.
- The release smoke-tests the otel archive before anything is published. `scripts/smoke-otel.sh`
  unpacks the linux/amd64 archive, checks the version, starts `tape-otel` in replay mode with
  `OTEL_EXPORTER_OTLP_ENDPOINT` pointed at `tools/otlpsink`, replays one streamed request and
  waits for a `chat example-model` span. If no span arrives within 30 s the release stops.
- `tools/otlpsink` is a small OTLP/HTTP trace receiver written for this test: it decodes protobuf
  trace exports, prints span names and exits once the wanted one arrives. A full collector image
  would need Docker and take much longer to start, only to answer one question.
- The image job also builds the Dockerfile with `TAGS=otel` for amd64 and arm64 and smoke-tests
  it the same way as the default image. When `PUBLISH_IMAGE` is `true` it is pushed as
  `<version>-otel` and `otel` beside `<version>` and `latest`.
- Pull-request CI runs `make dist` and the same OTLP smoke test, and builds the otel image, so a
  change that breaks the otel build or its export fails before merge.

## Consequences

- Telemetry no longer needs a source build: download `tape-otel` or pull the `-otel` image.
- The GitHub Action still installs the default `tape` archive; the archive names do not overlap.
- A release builds ten archives instead of five, which adds about a minute to the release job,
  and the image job builds four images instead of two.
- The default archives and image are unchanged and still link no third-party module.
