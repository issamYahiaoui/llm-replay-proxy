<p align="center">
  <img src="assets/banner-light.svg#gh-light-mode-only" alt="Tape: record real LLM API traffic once, replay it byte for byte in tests, in any language." width="100%">
  <img src="assets/banner-dark.svg#gh-dark-mode-only" alt="Tape: record real LLM API traffic once, replay it byte for byte in tests, in any language." width="100%">
</p>

# 📼 Tape

Record real LLM API traffic once, replay it byte for byte in tests, in any language.

**[Try it in your browser](https://llm-replay-proxy.mr-issam-yahiaoui.workers.dev/playground)**: replay a recorded stream chunk by chunk, edit the request, and see the miss with its diff. No install, no key.

[![CI](https://github.com/issamYahiaoui/llm-replay-proxy/actions/workflows/ci.yml/badge.svg)](https://github.com/issamYahiaoui/llm-replay-proxy/actions/workflows/ci.yml)
![Go 1.27](https://img.shields.io/badge/go-1.27-00ADD8)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

<p align="center">
  <img src="assets/demo.gif" alt="Terminal: Tape records a streamed chat completion from a local fake LLM, replays it with no network and no key, then rejects a changed request with a diff against the nearest tape." width="100%">
</p>

The demo is generated from [`demo/demo.tape`](demo/demo.tape) on every release ([still image](assets/demo.png)).
**Walkthrough video (2 min):** [`docs/walkthrough.mp4`](docs/walkthrough.mp4), generated from [`demo/walkthrough.tape`](demo/walkthrough.tape).
**Live site:** [llm-replay-proxy.mr-issam-yahiaoui.workers.dev](https://llm-replay-proxy.mr-issam-yahiaoui.workers.dev): the demo, the video and the latest benchmark, deployed to Cloudflare Workers by the release workflow.

## Quickstart

```sh
git clone https://github.com/issamYahiaoui/llm-replay-proxy && cd llm-replay-proxy
docker compose up -d   # Tape on :8787, replaying examples/tapes
make examples          # Python, TypeScript and Go tests against the same tape
```

To use it on your own traffic, build the binary (`make build`, or download it from a release) and:

```sh
# once, with a real key: Tape forwards to the provider and writes tapes/
tape serve --mode record --upstream https://api.openai.com
# in tests, with no key and no network
tape serve --mode replay
# after adding a test: replay what is taped, record only the new calls
tape serve --mode record-missing --upstream https://api.openai.com
```

Or run the container image, built for amd64 and arm64 on every release (pushed to GHCR once
the maintainers switch publishing on, see [ADR 0013](docs/adr/0013-container-image-on-ghcr.md)):

```sh
docker run --rm -p 8787:8787 -v "$PWD/tapes:/tapes" ghcr.io/issamyahiaoui/llm-replay-proxy serve --mode replay
```

Point the SDK at Tape: `base_url="http://127.0.0.1:8787/v1"` for OpenAI-compatible APIs,
`base_url="http://127.0.0.1:8787"` for Anthropic-compatible ones. Nothing else changes in the test.

In GitHub Actions:

```yaml
- uses: issamYahiaoui/llm-replay-proxy@v0.14.0
  with:
    tapes: tapes            # sets $TAPE_URL and puts `tape` on PATH
- run: tape lint tapes      # fails on a broken tape, a leaked key or a duplicate
- run: OPENAI_BASE_URL="$TAPE_URL/v1" pytest
- run: tape report --strict # fails if any request had no tape
```

If you recorded with `--redact`, pass the same rules as the action's `redact` input, one per line.

The action downloads the release archive for its own version, checks it against the release's
`checksums.txt` and starts it, so the job needs no Go toolchain and starts in a few seconds. When no
archive matches (a fork without releases, a private copy, an unreleased commit, an unsupported
platform) it builds from source instead. `binary: release` fails instead of building;
`binary: source` always builds the referenced commit.

## The headline number

<!-- HEADLINE:START -->
**Tape adds 60 µs per stream chunk at the median (p95 159 µs)** while relaying a live stream, measured over 200 paired runs against a fake provider with a fixed delay. Reproduce with `make bench`.
<!-- HEADLINE:END -->

## By the numbers

<!-- STATS:START -->
| What | Number | How it was measured |
|---|---|---|
| Go source | 4,185 lines in 36 files | `scc`, code lines in `cmd/ internal/ tools/`, tests excluded |
| Go tests | 3,170 lines | `scc`, code lines in `*_test.go` |
| Examples | Python 14, TypeScript 19, Go 61 lines | `scc`, code lines in `examples/` |
| Tests | 112 tests, 92.6% statement coverage, 2.4 s wall time | `go test -tags otel -coverpkg=./internal/... ./...` |
| Direct runtime dependencies | 0 in the default binary, 7 with `-tags otel` | modules imported by `./cmd/tape` and its packages (`go list -deps`) |
| Binary size | 7.8 MB | `tape`, linux/amd64, go1.27.5, `-trimpath -ldflags "-s -w"` |
| Overhead per request (passthrough) | p50 186 µs, p95 485 µs | `make bench`, 200 runs after 20 warm-up |
| Overhead per stream chunk (passthrough) | p50 60 µs, p95 159 µs | `make bench`, 200 runs after 20 warm-up |
| Overhead per stream chunk (record, incl. tape write) | p50 73 µs, p95 228 µs | `make bench`, 200 runs after 20 warm-up |
| Replay of a full stream (instant timing) | p50 177 µs, p95 489 µs | `make bench`, 1000 runs after 20 warm-up |
| Replay throughput | 4,615 streamed responses/s, one client | `make bench`, 1000 sequential requests |

Performance: linux/amd64, 4 CPUs, Intel(R) Xeon(R) Processor @ 2.30GHz, commit `6a06889`, 2026-12-17. Overhead is the paired difference between a direct call and the same call through Tape, against the built-in fake LLM with a fixed 2ms delay per chunk (13 chunks per stream). Raw samples: [`bench/results.json`](bench/results.json).
<!-- STATS:END -->

Every number above is generated by `make stats` (sizes, tests) and `make bench` (performance).
CI fails if the table is out of date.

## How it works

```mermaid
flowchart LR
  T[your test<br/>any language, any SDK] -- base URL --> P[tape serve]
  P -- record / record-missing /<br/>passthrough --> U[provider API]
  U -- SSE chunks --> P
  P -- record --> F[(tapes/*.json<br/>bytes + delay per chunk,<br/>secrets scrubbed)]
  F -- replay --> P
  P -- same chunks,<br/>instant / original / scaled --> T
  P -. miss .-> E[404 + diff against<br/>the nearest tape]
```

- **record** forwards each request, relays every read from the upstream stream to the client as
  its own flushed write, and saves the exchange as one JSON tape: the request, the status and
  headers, and each chunk with its exact bytes and the delay since the previous one.
- **replay** matches the request against the tapes and writes the recorded chunks back with the
  same boundaries. Timing is `instant` (default), `original`, or `scaled:<factor>`.
- **record-missing** replays every request that has a tape and forwards and records only the
  ones that do not. Adding a test to a recorded suite makes one upstream call and writes one new
  tape; existing tapes are never rewritten. A new tape replays for repeats in the same run, and a
  request that already has a tape is never sent upstream, even when called more times than were
  recorded.
- **passthrough** forwards without recording.

A tape, abridged ([full example](examples/tapes/)):

```json
{
  "version": 1,
  "sequence": 1,
  "request": { "method": "POST", "path": "/v1/chat/completions",
               "body": { "model": "example-model", "stream": true, "messages": [ … ] } },
  "response": {
    "status": 200, "latency_ms": 1.025,
    "chunks": [
      { "delay_ms": 25.357, "data": "data: {\"choices\":[{\"delta\":{\"content\":\"\",\"role\":\"assistant\"} …}\n\n" },
      { "delay_ms": 25.588, "data": "data: {\"choices\":[{\"delta\":{\"content\":\"Tape\"} …}\n\n" }
    ]
  }
}
```

**Matching.** The key is the method, path, sorted query and the JSON body with sorted keys and
volatile fields removed (`--ignore`, default `user,metadata`; dotted paths, `*` for any key or
index). The same request recorded twice is replayed in order. A request with no tape gets a 404
whose message names the nearest tape and shows a diff:

```text
no tape matches POST /v1/chat/completions
nearest tape: post-v1-chat-completions-1b0b8096
--- tape
+++ request
-   "model": "gpt-demo",
+   "model": "gpt-demo-2",
```

**Scopes.** Two tests that send the same request but expect different answers can each use
their own scope: set the `X-Tape-Scope` header (for example `X-Tape-Scope: checkout/refund`) and
Tape records into and replays from that subdirectory of the tape directory. The header is
removed before matching, forwarding and recording. A scoped request matches only tapes in its
own scope, with no fallback to the top level or to another scope, and a miss names the scope and
shows it in the diff. A scope is one or more names of letters, digits, `.`, `_` and `-` joined
by `/`; anything else gets a 400. Most SDKs accept default headers when the client is built:

```python
client = OpenAI(base_url="http://127.0.0.1:8787/v1", default_headers={"X-Tape-Scope": "test_refund"})
```

**Several providers.** An app that calls OpenAI and Anthropic can use one proxy. Each
`--route PREFIX=URL` sends paths under the prefix to that upstream with the prefix removed, and
`--upstream`, if set, takes every other path:

```sh
tape serve --mode record \
  --route /openai=https://api.openai.com \
  --route /anthropic=https://api.anthropic.com
```

Point the OpenAI client at `http://127.0.0.1:8787/openai/v1` and the Anthropic client at
`http://127.0.0.1:8787/anthropic`. Tapes keep the full path the client sent and record the route
as `"route": "/anthropic"`, so replay needs no routes: the prefix is part of the match. The
longest matching prefix wins and a prefix only matches whole path segments (`/openai` does not
take `/openaix`). With no default upstream, a request outside every route gets a 404 with
`tape_no_route` and is never forwarded.

**Secrets.** `Authorization`, `X-Api-Key` and the other key headers are dropped, key query
parameters are redacted, and their values plus anything shaped like a provider key are removed
from bodies and chunks. Scrubbing cannot be turned off. Tests seed keys and grep every tape.

**Private data.** Secrets are found by shape; emails, names or account numbers in a prompt are
not. `--redact PATH=REGEX` replaces every match of the pattern with `[redacted]` in the request
body strings at that dotted path, before the tape is written. The path uses the same syntax as
`--ignore` (`*` for any key or index) and covers every string below it, so
`messages.*.content` also reaches content parts. The path ends at the first `=`, so the pattern
may contain one. Matched text of four or more bytes is also removed where the answer repeats it,
in the response body and in each stream chunk. Replay applies the same rules to the incoming
request before matching, so a test that sends the real address still finds its redacted tape,
and a miss diff never shows the redacted text. The upstream always gets the request unchanged.

```sh
tape serve --mode record --upstream https://api.openai.com \
  --redact 'messages.*.content=[\w.+-]+@[\w-]+\.[\w.]+' \
  --redact 'messages.*.content=\b\d{4}[ -]?\d{4}[ -]?\d{4}[ -]?\d{4}\b'
```

`TAPE_REDACT` takes one rule per line, since a pattern may contain commas. A body that is not
JSON is left as it is, and a body a rule changes is stored as compact JSON with sorted keys.
Pass the same rules to `serve` in replay mode as you recorded with; a rule added later makes old
tapes miss until they are re-recorded, and `tape lint --redact …` lists them.

**Compressed responses.** By default Tape asks the upstream for identity encoding, so tapes
stay readable and a client always gets an uncompressed answer. A client that tests its own gzip
handling can record with `--keep-encoding` (or `TAPE_KEEP_ENCODING=true`): the proxy forwards the
client's `Accept-Encoding`, limited to `gzip` and `deflate`, and stores what the upstream sends
as it arrived. Compressed bytes are not valid UTF-8, so they land in `body_base64` or in each
chunk's `data_base64`, and the tape keeps the `Content-Encoding` header. Replay needs no flag: it
sends the same compressed bytes, chunk by chunk, with the same header.

```sh
tape serve --mode record --upstream https://api.openai.com --keep-encoding
```

Scrubbing cannot edit compressed bytes without changing them, so before saving Tape decodes the
response and checks it. If the answer holds a secret or text a `--redact` rule matched in the
request, the client still gets its response but no tape is written, and the log says why; record
that request without `--keep-encoding`. `tape lint` decodes compressed tapes the same way.
Codings other than `gzip` and `deflate` (`br`, `zstd`) are never offered to the upstream, since
Tape could not check them. Telemetry does not see token counts in a compressed answer.

**Report.** `GET /__tape/report` (or `tape report`) lists tapes used, unused and missing.
The same report is printed when the proxy stops, and `--report-file` writes it as JSON.

**Lint.** `tape lint [DIR]` checks a tape directory without starting the proxy, which suits a
pre-commit hook or a CI step before the tests. It reports every file that does not decode, every
secret scrubbing would have removed (a key header, an unredacted key query parameter, or a value
shaped like a provider key in a body or chunk), and every tape that is a second recording of the
same request with the same sequence number, for example a file copied by hand. A finding names the
tape and where the secret is, never the secret. With `--redact`, a tape whose request body still
matches a rule is a `private` finding that names the rule, never the text. It reads `--tapes`,
`--ignore`, `--secret-headers` and `--redact` (and their `TAPE_*` variables) like `serve`, so
pass the same values; `--json`
prints the report as JSON. It exits 1 on any finding and 0 on a clean directory.

A file that does not decode is one that is not tape JSON, has an unknown `version`, holds broken
base64, a `recorded_at` outside the years 0 to 9999 in UTC, or a delay or latency beyond ±24
hours. A stream that sent no chunks is written as `"chunks": []` and stays a stream when read back.

```console
$ tape lint tapes
tape lint: dir=tapes tapes=14 findings=2
  secret    checkout/post-v1-chat-completions-1f0c2a9e: secret in response chunk 3
  duplicate post-v1-messages-7d41e0b2-copy: same request and sequence 1 as post-v1-messages-7d41e0b2
tape: 2 finding(s) in tapes
```

| Flag | Env | Default |
|---|---|---|
| `--mode` | `TAPE_MODE` | `replay` (others: `record`, `record-missing`, `passthrough`) |
| `--upstream` | `TAPE_UPSTREAM` | default upstream; replay needs none, other modes need it or a route |
| `--route` | `TAPE_ROUTES` | none; `PREFIX=URL`, repeatable (comma-separated in the env) |
| `--tapes` | `TAPE_TAPES` | `tapes` |
| `--listen` | `TAPE_LISTEN` | `127.0.0.1:8787` |
| `--timing` | `TAPE_TIMING` | `instant` |
| `--ignore` | `TAPE_IGNORE` | `user,metadata` |
| `--secret-headers` | `TAPE_SECRET_HEADERS` | none (added to the defaults) |
| `--redact` | `TAPE_REDACT` | none; `PATH=REGEX`, repeatable (one per line in the env) |
| `--keep-encoding` | `TAPE_KEEP_ENCODING` | off; forward `Accept-Encoding` (gzip, deflate) and keep compressed bytes |
| `--report-file` | `TAPE_REPORT_FILE` | none |
| `--log` | `TAPE_LOG` | `text` (`json` for structured logs) |

**Telemetry.** The `tape-otel` binary, attached to every release beside `tape`, exports one OpenTelemetry span per call, named `chat {model}`, and the GenAI client metrics:
call duration, time to first chunk, and input, output and cached tokens as the provider reported
them. Attributes follow the GenAI semantic conventions pinned to v0.1.0, plus `tape.mode` and
`tape.name`. A replay miss is a span with `error.type = tape_no_match`. Export is off unless
`OTEL_EXPORTER_OTLP_ENDPOINT` is set; prompts and completions are never exported; log lines
about a call carry its `trace_id`. The default binary has none of this and no dependencies.
From source, build it with `make build-otel`; the container image has it under the `-otel` tags.
([ADR 0006](docs/adr/0006-opentelemetry-behind-a-build-tag.md), [ADR 0014](docs/adr/0014-otel-build-in-releases.md))

```sh
tar -xzf tape-otel_<version>_linux_amd64.tar.gz
OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318 ./tape-otel_<version>_linux_amd64/tape-otel serve --mode replay
```

```sh
docker compose --profile obs up -d --build   # Tape (otel build) on :8789, Grafana on :3000
make obs-check                               # sends three calls, checks dashboard, traces, metrics
```

The [Tape dashboard](ops/grafana/tape.json) shows replays, recordings, misses, latency, time to
first chunk and token rates, with the latest traces below:

<img src="assets/dashboard.png" alt="Grafana dashboard for Tape: call counts by replayed, recorded and missed, calls per second by mode, p50 and p95 call duration and time to first chunk, tokens per second, and recent traces" width="100%">

### Checked against real providers

The tests and examples run against the built-in fake LLM, so CI needs no key. A separate
[workflow](.github/workflows/providers.yml) runs every Monday, and on demand, against the real
OpenAI and Anthropic APIs: it records one streamed answer from each through a routed proxy,
replays it, and byte-compares every chunk with the tape. It also checks that the key never
reached the tape. A provider whose key is not set as a repository secret is skipped with a
notice, and nothing is spent. Locally, with keys in your environment:

```sh
make providers   # one short streamed call per provider; spends a few hundred tokens
```

The models default to small ones and can be changed with the `OPENAI_MODEL` and
`ANTHROPIC_MODEL` variables (and `OPENAI_BASE_URL`, `ANTHROPIC_BASE_URL` for a compatible
gateway). The test runs only when `TAPE_REAL_PROVIDERS=1` is set, so `go test ./...` never calls
a provider even with a key in your shell.

### Browser playground

[The playground](https://llm-replay-proxy.mr-issam-yahiaoui.workers.dev/playground) runs the same replay proxy and HTTP handler as the binary,
compiled to WebAssembly from [`cmd/playground`](cmd/playground). It bundles three tapes recorded
from the fake LLM (`make playground` re-records them), so every answer on the page is a recorded
tape, never a live provider call. Nothing typed leaves the browser tab. `make e2e` builds the site
and drives the default example and an edited request with Playwright on a desktop and a phone
viewport; the release workflow runs the same tests against the deployed site.

The site is black and white, with one violet accent on the primary button, the current nav item and the focus ring: dark by default, with an icon button (a sun, or a moon in light)
that switches to light and remembers the choice. States are shown by a shape and a word rather
than a colour. Code, diffs, stream chunks and reports are shown in framed blocks with a copy
button, the tapes as folding JSON trees, and the benchmark as a sortable table. The stylesheet
and its behaviour script (`site/ink.css` and `site/ink.js`, kept unedited) and the fonts are
served from the site itself, with no CDN; the fonts are under the SIL Open Font License
([`site/fonts/OFL.txt`](site/fonts/OFL.txt)), and Tape's own rules live in `site/tape.css`.
Playwright tests read every computed colour on each page, in both themes, and fail on any
colour with a hue; others measure edges and gaps at 375, 768 and 1440 px and fail when a heading,
block or the theme icon leaves the page's left or right edge, or a gap leaves the spacing scale.

## Design decisions and tradeoffs

- **A proxy, not a library.** One binary serves every language. The cost: the test has to set a
  base URL instead of getting interception for free. ([ADR 0001](docs/adr/0001-single-go-binary-ports-and-adapters.md))
- **Chunks are upstream reads.** Tape keeps what arrived on the wire, not a re-split by event, so
  partial events and multi-event reads replay as they happened. Two flushes that arrive in one TCP
  read are one chunk. ([ADR 0002](docs/adr/0002-tape-format-and-chunk-capture.md))
- **JSON tapes, identity encoding by default.** Tapes are readable in a pull-request diff. The
  proxy asks the upstream not to compress. `--keep-encoding` keeps gzip or deflate bytes for
  clients that test compression, and refuses to save a compressed answer that holds a secret
  rather than alter its bytes. ([ADR 0012](docs/adr/0012-optional-content-encoding.md))
- **Loud misses.** No fallback to the live API and no fuzzy match: a changed prompt fails with a
  diff. ([ADR 0003](docs/adr/0003-request-matching-and-loud-misses.md))
- **Scopes by header, not by test name.** A test picks its tape subdirectory with
  `X-Tape-Scope`; the proxy cannot see which test is running, and a header needs no extra
  process or URL change. Scopes never fall back to each other. ([ADR 0008](docs/adr/0008-tape-scopes-as-subdirectories.md))
- **Routes by path prefix, not by header.** Every SDK lets the caller set a base URL, so
  `--route /anthropic=…` needs only a base URL change. Tapes keep the prefixed path, so replay
  needs no routes. ([ADR 0009](docs/adr/0009-several-upstreams-routed-by-path-prefix.md))
- **Redaction is opt-in and applied to the match key too.** Private data has no fixed shape, so
  Tape cannot find it without a rule. The rule runs on the tape and on the incoming request
  alike, so a redacted tape still matches, at the cost of not telling apart two prompts that
  differ only in redacted text. ([ADR 0010](docs/adr/0010-body-redaction-rules.md))
- **The action runs the released binary, verified.** Building from source cost about 20 s and
  a Go setup in every job. The action takes the archive for its own `VERSION`, checks it against
  the release checksums and falls back to a source build when that fails, so a fork or an
  unreleased commit still works. ([ADR 0011](docs/adr/0011-action-uses-release-binaries.md))
- **One image for amd64 and arm64, pushed behind a switch.** The Dockerfile cross-compiles in a
  stage that runs on the builder's own platform, so the arm64 image needs no emulation to build.
  Every release builds and smoke-tests both, in a default and an `-otel` variant; the push to GHCR
  happens only when the `PUBLISH_IMAGE` repository variable is `true`. ([ADR 0013](docs/adr/0013-container-image-on-ghcr.md))
- **Two release builds, both tested.** Each release ships `tape` (no dependencies) and
  `tape-otel` (OpenTelemetry). Before publishing, the release runs `tape-otel` against a small
  local OTLP receiver and stops if no span arrives. ([ADR 0014](docs/adr/0014-otel-build-in-releases.md))
- **No third-party Go modules by default.** The default binary links only the standard library;
  logs use `log/slog`. OpenTelemetry lives behind the `otel` build tag, and CI checks that the
  default binary stays dependency-free. ([ADR 0001](docs/adr/0001-single-go-binary-ports-and-adapters.md), [ADR 0006](docs/adr/0006-opentelemetry-behind-a-build-tag.md))
- **The playground runs the real code.** WebAssembly instead of a JavaScript rewrite, so the page
  cannot drift from the binary. The cost is a 2 MB download (compressed) on first load.
  ([ADR 0007](docs/adr/0007-playground-in-webassembly.md))
- **First chunk is the first output event.** Time to first chunk is measured to the first stream
  event carrying text, tool-call or reasoning content, as the conventions define it, not to the
  first TCP read. Replayed spans measure the replay timing, not the provider.

## Comparison

| | Tape | [vcrpy](https://github.com/kevin1024/vcrpy) | [pytest-recording](https://github.com/kiwicom/pytest-recording) | [aimock](https://github.com/CopilotKit/aimock) |
|---|---|---|---|---|
| How it hooks in | HTTP proxy, base URL | Patches Python HTTP clients | pytest plugin on vcrpy | HTTP server, base URL |
| Languages | Any | Python | Python | Any (Node server) |
| Stream replay | Same chunk bytes and boundaries, per-chunk delay | Response body, no per-chunk timing | Same as vcrpy | Recorded time to first token and average pace; its docs say the replayed chunk count may differ |
| Secrets | Scrubbed by default | `filter_headers` and similar, opt-in | Same, configured per test | Known secrets redacted |
| Unmatched request | 404 with a diff against the nearest tape | Error per record mode | `--block-network` stops live calls | Flags stale recordings |
| Scope | Record and replay only | General HTTP | General HTTP | Broad: 11 providers, fixtures, chaos testing, MCP, A2A, metrics |

Use aimock if you want hand-written fixtures, fault injection or providers beyond plain HTTP.
Use vcrpy or pytest-recording for a Python-only suite that records more than LLM traffic.
Use Tape when you want the stream your code saw, byte for byte, in more than one language.

## When not to use this

- **WebSockets and realtime APIs.** Tape proxies HTTP request/response and server-sent events only.
- **Fixtures you write by hand.** Tapes come from real traffic. For scripted answers or injected
  failures, use a mock server.
- **Load or latency testing.** `original` timing replays recorded delays, not provider behaviour
  under load.
- **Tests that check exact request bytes, or `br` and `zstd` responses.** Tape matches on a
  canonical form of the body, and `--keep-encoding` covers gzip and deflate only.
- **Cost tracking.** Tape knows no prices, so the `tape-otel` build exports tokens, not cost.

> [!NOTE]
> Tapes contain your prompts and the model's answers. Secrets are scrubbed; other private data in
> a prompt is redacted only where a `--redact` rule matches it. Review tapes before committing them.

## Contributing

Bug reports and ideas are welcome in [issues](https://github.com/issamYahiaoui/llm-replay-proxy/issues). Changes per release are in [`CHANGELOG.md`](CHANGELOG.md).

`make lint typecheck test` runs the checks CI runs. Tapes are edited by hand, so the tape decoder
and the request matcher have fuzz tests: `make fuzz` runs each for 60 s (`FUZZTIME=5m make fuzz`
for longer), and CI runs both on every pull request. A failing input is saved under
`internal/domain/testdata/fuzz/`; commit it with the fix so `go test` replays it from then on.

<!-- SERIES:START -->
## Part of a series

Small, measured pieces of the agent stack. Each works alone and plugs into the next.

| | Repo | What it is |
|---|---|---|
| **📼 Tape** | [`llm-replay-proxy`](https://github.com/issamYahiaoui/llm-replay-proxy) | Record real LLM API traffic once, replay it byte for byte in tests, in any language. |
| 🧰 Once | [`tool-once`](https://github.com/issamYahiaoui/tool-once) | Define an agent tool once in TypeScript; use it in every SDK and over MCP. |
| 🤺 Shootout | [`agent-harness-shootout`](https://github.com/issamYahiaoui/agent-harness-shootout) | The same ten agent tasks run through five harnesses, with trajectories, tokens, latency and success side by side. |
| 👣 Trail | [`agent-trajectory-evals`](https://github.com/issamYahiaoui/agent-trajectory-evals) | pytest assertions for what an agent did, not just what it said, with the score change posted on every pull request. |
| 📒 Ledger | [`agent-memory-ledger`](https://github.com/issamYahiaoui/agent-memory-ledger) | A memory service for agents where every write records why it happened and every recall shows its score. |
| 🎧 Callsift | [`callsift`](https://github.com/issamYahiaoui/callsift) | Classify call recordings into a strict QA schema using several engines fused by deterministic rules, with reproducible evals. |
| 🚧 Gatekeeper | [`rag-pr-gate`](https://github.com/issamYahiaoui/rag-pr-gate) | A RAG service where no retrieval change merges without its effect on recall and citation correctness showing up on the pull request. |
| ✍️ Countersign | [`agent-tool-confirm`](https://github.com/issamYahiaoui/agent-tool-confirm) | Human approval for destructive agent tool calls, as a small library: the model cannot change the arguments between preview and execution. |
| ⏱️ Stopwatch | [`voice-latency-bench`](https://github.com/issamYahiaoui/voice-latency-bench) | How much latency does your voice agent framework add, and how do Arabic and English compare? |
| 📞 Caller | [`voice-agent-evals`](https://github.com/issamYahiaoui/voice-agent-evals) | Regression tests for voice agents with pre-recorded callers, so the same call is placed the same way every time. |
| 🔦 Beacon | [`agent-observability-grafana`](https://github.com/issamYahiaoui/agent-observability-grafana) | One Grafana stack for agents built on any SDK: collector rules that normalise each SDK's telemetry to the OpenTelemetry GenAI conventions, and dashboards built only on those names. |
| ✂️ Tailor | [`llm-context-fit`](https://github.com/issamYahiaoui/llm-context-fit) | Fit a conversation into a token budget without breaking it: tool results are cut by whole records, stay valid JSON, and say how much was removed. |
| 🧹 Thrift | [`prompt-cache-lint`](https://github.com/issamYahiaoui/prompt-cache-lint) | Find what breaks your prompt cache, offline, in CI, and put a price on it. |
| ⚖️ Verdict | [`llm-decide`](https://github.com/issamYahiaoui/llm-decide) | Ask a model a typed question and get probabilities, not prose. |
| 🚪 Open Door | [`ai-crawl-readiness`](https://github.com/issamYahiaoui/ai-crawl-readiness) | Can AI crawlers and answer engines actually read your site? One binary, one score, with evidence. |
| 🧱 Stack | [`agent-stack`](https://github.com/issamYahiaoui/agent-stack) | The whole series running together from one compose file. |
<!-- SERIES:END -->

## License

[MIT](LICENSE)
