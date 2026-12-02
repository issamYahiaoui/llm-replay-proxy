# Backlog

Ranked. One item per session, top first, delivered with tests and docs, then ticked.
New ideas go at the bottom. Do not reorder items Issam has reordered.

- [x] **OpenTelemetry export and a Grafana dashboard.** Reason: closes the STANDARDS 4.7 gap
  (ADR 0005). Spans `chat {model}` per proxied LLM call with GenAI semantic conventions pinned
  to v0.1.0, latency and time-to-first-chunk metrics, `docker compose --profile obs up` with
  `grafana/otel-lgtm`, dashboard in `ops/grafana/`. Off unless an OTLP endpoint is set; the
  default binary keeps zero third-party modules (build tag or separate adapter).
  Acceptance: an integration test against an in-process OTLP receiver sees one span per request
  with `gen_ai.request.model`; prompts are absent by default; the dashboard JSON loads in the
  compose stack.
- [ ] **`record-missing` mode.** Reason: re-recording a whole suite to add one test spends keys
  and churns every tape. Replay what matches, forward and record only misses.
  Acceptance: a test with one taped and one untaped request makes exactly one upstream call and
  writes exactly one new tape.
- [ ] **Per-test tape scopes via an `X-Tape-Scope` header.** Reason: two tests sending the same
  request with different expected answers collide in one flat directory. The header selects a
  subdirectory; the header itself is not forwarded or matched.
  Acceptance: two scopes holding different answers for the same request each replay their own.
- [ ] **Several upstreams in one proxy, routed by path prefix.** Reason: an app that calls OpenAI
  and Anthropic needs two proxies today. `--route /anthropic=https://api.anthropic.com`.
  Acceptance: one proxy records and replays both providers in one test; tapes record the route.
- [ ] **Real-provider recording job in CI, only when keys are present.** Reason: the example
  tapes come from the fake LLM; a scheduled job should prove record/replay against the real
  OpenAI and Anthropic streams. Skips with a notice when keys are absent.
  Acceptance: with keys set, the job records, replays and byte-compares chunks for both
  providers; without keys it passes with a notice and spends nothing.
- [ ] **`tape lint` for tape directories.** Reason: catch corrupt tapes, secrets and duplicates in
  CI without starting the proxy. Exit non-zero on any finding.
  Acceptance: fixtures with a seeded key, an invalid file and a duplicate key each produce one
  finding; a clean directory exits 0.
- [ ] **Body redaction rules for private data.** Reason: secrets are scrubbed but emails or names
  in prompts are not. `--redact messages.*.content=regex` replaces matches on tape and in the
  match key consistently.
  Acceptance: a seeded email never reaches a tape and the redacted request still matches on replay.
- [ ] **The GitHub Action downloads a release binary.** Reason: building from source costs about
  20 s per job and sets up Go on runners that may not need it. Fall back to building when the
  repo is private or no release matches.
  Acceptance: the action runs on a runner without Go in under 5 s when a release exists; the
  examples job still passes.
- [ ] **Fuzz tests for the tape decoder and the matcher.** Reason: tapes are user-edited files;
  the decoder and canonicaliser must not panic on any input.
  Acceptance: `go test -fuzz` targets for `domain.Decode` and `Matcher.Canonical` run for 60 s
  in CI with no crash; any crashers found are fixed and committed as seeds.
- [ ] **Optional preservation of `Content-Encoding`.** Reason: some clients test gzip handling;
  today Tape forces identity encoding (ADR 0002). `--keep-encoding` stores compressed bytes as
  base64 and replays them unchanged.
  Acceptance: a gzip stream recorded with the flag replays identical compressed bytes.
- [ ] **Container image on GHCR, configured but disabled until the repo is public.** Reason:
  `docker run ghcr.io/...` is the shortest quickstart for non-Go users.
  Acceptance: the release workflow builds a multi-arch image and pushes only when a
  `PUBLISH_IMAGE` variable is true; the smoke test runs the built image.
- [ ] **Move to Go 1.27 once golangci-lint ships a Go 1.27 build.** Reason: STANDARDS 4.5 asks
  for the current stable Go (1.27); golangci-lint v2.15 is built with Go 1.26 and cannot load a
  module targeting 1.27, so the repo stays on 1.26.
  Acceptance: `go.mod`, the Dockerfile and CI use Go 1.27 and `make lint typecheck test` passes.
- [ ] **Release archives and an image with the otel build.** Reason: telemetry needs a source
  build today (ADR 0006). Attach `tape-otel` archives to each release beside the default ones.
  Acceptance: a release lists both archive sets; `tape-otel` exports a span to a local collector
  in the release smoke test.
