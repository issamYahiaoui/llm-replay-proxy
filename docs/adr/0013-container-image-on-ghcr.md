# 0013. A multi-arch container image on GHCR, pushed behind a switch

Status: accepted

## Context

People who do not write Go reach for `docker run` before they download a binary. The repository
already has a `Dockerfile` that builds a static `tape` into a `scratch` image of about 20 MB, but
nothing publishes it, so the only Docker path was to clone the repository and build. Many
developer laptops and CI runners are arm64, so an amd64-only image would run under emulation
there or not at all.

Pushing to a registry is a public, lasting act: a tag that was pushed is pulled by others even
if it is removed later. The maintainer should decide when the first image goes out.

## Decision

- The release workflow has an `image` job that runs after semantic-release cuts a version. It
  checks out the release tag and builds `linux/amd64` and `linux/arm64` with the version stamped
  into the binary.
- The build stage runs on the builder's own platform and cross-compiles with `GOOS` and `GOARCH`
  from `TARGETOS` and `TARGETARCH`. The final stage is `scratch` with no `RUN` step, so no stage
  needs emulation and an arm64 build takes as long as an amd64 one.
- Each platform's image is loaded and smoke-tested with `scripts/smoke-image.sh`: it checks that
  `tape version` reports the release, starts the image in replay mode on `examples/tapes` and
  replays one streamed request. arm64 runs under QEMU for this test only.
- The image is pushed to `ghcr.io/issamyahiaoui/llm-replay-proxy` as `<version>` and `latest`
  only when the repository variable `PUBLISH_IMAGE` is `true`. Otherwise the job ends with a
  notice saying the image was built and tested but not pushed. After a push, the pushed tag is
  pulled and smoke-tested again.
- Pull-request CI builds both architectures and runs the same smoke script, so a change that
  breaks the arm64 image fails before it is merged.

## Consequences

- One switch turns on publishing; no workflow change is needed. Until then every release still
  proves that both images build and replay a tape.
- The `latest` and `<version>` tags carry the default build. The OpenTelemetry build is built,
  tested and pushed beside it as `<version>-otel` and `otel` (ADR 0014).
- The release takes about a minute longer for the image job, which runs beside the site deploy.
