# Changelog

## [0.14.0](https://github.com/issamYahiaoui/llm-replay-proxy/compare/v0.13.1...v0.14.0) (2026-12-18)

### Features

* **release:** attach tape-otel archives and smoke-test their OTLP export ([bbfd71b](https://github.com/issamYahiaoui/llm-replay-proxy/commit/bbfd71b140f0f8998326722ddc9605e50bd4f0d0))
* **release:** build, test and optionally push an -otel container image ([77661d7](https://github.com/issamYahiaoui/llm-replay-proxy/commit/77661d7733b6ad52264f67dff23786d7aee2d935))

## [0.13.1](https://github.com/issamYahiaoui/llm-replay-proxy/compare/v0.13.0...v0.13.1) (2026-12-17)

### Performance Improvements

* benchmark and stats regenerated on Go 1.27 ([1e176db](https://github.com/issamYahiaoui/llm-replay-proxy/commit/1e176db08b2fcf6347ed17cd23beba5ad104ceaf))

## [0.13.0](https://github.com/issamYahiaoui/llm-replay-proxy/compare/v0.12.0...v0.13.0) (2026-12-16)

### Features

* build a multi-arch image on release, push to GHCR when PUBLISH_IMAGE is true ([340d473](https://github.com/issamYahiaoui/llm-replay-proxy/commit/340d473cb6220246d58407fc46b6083f1842fad2))

## [0.12.0](https://github.com/issamYahiaoui/llm-replay-proxy/compare/v0.11.1...v0.12.0) (2026-12-15)

### Features

* **domain:** decode gzip and deflate bodies and check them for secrets ([74cc7a5](https://github.com/issamYahiaoui/llm-replay-proxy/commit/74cc7a50f48aaa395e147fa1a043beadce05a1ab))
* keep the upstream Content-Encoding with --keep-encoding ([50e1b3c](https://github.com/issamYahiaoui/llm-replay-proxy/commit/50e1b3c881414f139bb3932540f50258b3684e0a))

## [0.11.1](https://github.com/issamYahiaoui/llm-replay-proxy/compare/v0.11.0...v0.11.1) (2026-12-14)

### Bug Fixes

* **tape:** keep empty streams and reject tapes that cannot be written back ([8bc2364](https://github.com/issamYahiaoui/llm-replay-proxy/commit/8bc23642836e2ba94bd827cc05a7bd3a8bb2e926))

## [0.11.0](https://github.com/issamYahiaoui/llm-replay-proxy/compare/v0.10.0...v0.11.0) (2026-12-11)

### Features

* **action:** start from the verified release binary, build only as fallback ([2079f43](https://github.com/issamYahiaoui/llm-replay-proxy/commit/2079f434e0ea6c631e9b76aa61c9e8ec21312bab))

### Bug Fixes

* **release:** pin the README's action reference to each released tag ([9796ef7](https://github.com/issamYahiaoui/llm-replay-proxy/commit/9796ef73188e902a9dfed1e4dfe0564551dff02d))

## [0.10.0](https://github.com/issamYahiaoui/llm-replay-proxy/compare/v0.9.0...v0.10.0) (2026-12-10)

### Features

* **action:** redact input passes PATH=REGEX rules to the proxy ([bfb6b16](https://github.com/issamYahiaoui/llm-replay-proxy/commit/bfb6b162cb1700e78f060844a2adba4fd17864b2))
* **application:** apply redaction rules on tape and in the match key ([0977fd8](https://github.com/issamYahiaoui/llm-replay-proxy/commit/0977fd8163325e43dcc6f30131b482d2b8dabc6e))
* **cli:** --redact PATH=REGEX for serve and lint ([faabd05](https://github.com/issamYahiaoui/llm-replay-proxy/commit/faabd05e0414187bc9807a0cc03067657e3c978b))
* **domain:** redaction rules replace private data in request bodies ([53991ce](https://github.com/issamYahiaoui/llm-replay-proxy/commit/53991ce07f9c8b59c844724a2518015f4ec6cd1e))

## [0.9.0](https://github.com/issamYahiaoui/llm-replay-proxy/compare/v0.8.0...v0.9.0) (2026-12-09)

### Features

* **cli:** tape lint checks a tape directory without starting the proxy ([94e0ec9](https://github.com/issamYahiaoui/llm-replay-proxy/commit/94e0ec92f8d6eac3585f4166584dd6a7a586f6dd))
* **domain:** lint tape files for decode errors, leaked secrets and duplicates ([3c8cd92](https://github.com/issamYahiaoui/llm-replay-proxy/commit/3c8cd92471cb288368a21d7aa2e97702a9a6f8f3))

## [0.8.0](https://github.com/issamYahiaoui/llm-replay-proxy/compare/v0.7.2...v0.8.0) (2026-12-07)

### Features

* --route sends path prefixes to their own upstreams ([435b2ff](https://github.com/issamYahiaoui/llm-replay-proxy/commit/435b2ffd6d477903ed91a669aa71dfbf892e8fc5))
* route type and a route field on tapes ([4131155](https://github.com/issamYahiaoui/llm-replay-proxy/commit/4131155ffcbf002ab8890528d2f4d1d48db3215f))

## [0.7.2](https://github.com/issamYahiaoui/llm-replay-proxy/compare/v0.7.1...v0.7.2) (2026-12-06)

### Bug Fixes

* take the shared stylesheet with the violet accent ([c3bf205](https://github.com/issamYahiaoui/llm-replay-proxy/commit/c3bf2057290b19e4901319298ee1eccccb4992b2))

## [0.7.1](https://github.com/issamYahiaoui/llm-replay-proxy/compare/v0.7.0...v0.7.1) (2026-12-04)

### Bug Fixes

* **ci:** wait for the deployed page to serve the new version before smoke testing ([8619c12](https://github.com/issamYahiaoui/llm-replay-proxy/commit/8619c12958cd9e3f88a768bd83bd334a3000ce6f))

## [0.7.0](https://github.com/issamYahiaoui/llm-replay-proxy/compare/v0.6.0...v0.7.0) (2026-12-04)

### Features

* **api:** select a tape scope with the X-Tape-Scope header ([3e6ddfa](https://github.com/issamYahiaoui/llm-replay-proxy/commit/3e6ddfa48b6183a74e634b1545a34f30fb1d3bb8))
* **domain:** tape scopes in the match key, names and miss reports ([c4592bb](https://github.com/issamYahiaoui/llm-replay-proxy/commit/c4592bb43921e36f2009e71bb145f03f927b04e9))
* **filestore:** store and load scoped tapes in subdirectories ([23b6fe3](https://github.com/issamYahiaoui/llm-replay-proxy/commit/23b6fe34878351d4001df6f13d22123403320920))

### Bug Fixes

* **site:** refresh shared stylesheet with stronger chip borders and select arrow ([e2bed18](https://github.com/issamYahiaoui/llm-replay-proxy/commit/e2bed1842b961960288feeb42c982c02cfee3e4a))

## [0.6.0](https://github.com/issamYahiaoui/llm-replay-proxy/compare/v0.5.0...v0.6.0) (2026-12-03)

### Features

* **site:** icon theme switch, shared code, JSON and table blocks ([fb608b1](https://github.com/issamYahiaoui/llm-replay-proxy/commit/fb608b13790920107b0cd08fb8e9d27f64331385))

## [0.5.0](https://github.com/issamYahiaoui/llm-replay-proxy/compare/v0.4.0...v0.5.0) (2026-12-03)

### Features

* **site:** black and white stylesheet, self-hosted fonts and a theme switch ([3e45b0a](https://github.com/issamYahiaoui/llm-replay-proxy/commit/3e45b0a2eb14663da079e3071f2af45ca597686d))

## [0.4.0](https://github.com/issamYahiaoui/llm-replay-proxy/compare/v0.3.0...v0.4.0) (2026-12-03)

### Features

* browser playground page on the Cloudflare site ([57195a5](https://github.com/issamYahiaoui/llm-replay-proxy/commit/57195a5b59e8354a0d5ffb51799a03126f1bda9e))
* in-memory tape store adapter ([a940e92](https://github.com/issamYahiaoui/llm-replay-proxy/commit/a940e924e39c8e7c227d412e4b4a3de345430114))
* playground core replays bundled tapes through the real proxy and handler ([92fe887](https://github.com/issamYahiaoui/llm-replay-proxy/commit/92fe8878dc7971600888231618b07c1b08932c76))
* WebAssembly entry point for the browser playground ([4e0cf25](https://github.com/issamYahiaoui/llm-replay-proxy/commit/4e0cf25651d7b0e683c855a68ca6dd8f7d48eaef))

### Performance Improvements

* stats regenerated with the playground ([5597161](https://github.com/issamYahiaoui/llm-replay-proxy/commit/55971614c569cff0c9c0a91a66c26f6e0de624bc))

## [0.3.0](https://github.com/issamYahiaoui/llm-replay-proxy/compare/v0.2.0...v0.3.0) (2026-12-02)

### Features

* record-missing mode replays taped requests and records only misses ([460de7d](https://github.com/issamYahiaoui/llm-replay-proxy/commit/460de7ddc2ac04a2b5644624c839ee7353d09af3))

### Performance Improvements

* benchmark and stats regenerated with record-missing ([84696ac](https://github.com/issamYahiaoui/llm-replay-proxy/commit/84696acb716435af7b3aadae36fd6f95a986545a))

## [0.2.0](https://github.com/issamYahiaoui/llm-replay-proxy/compare/v0.1.0...v0.2.0) (2026-12-02)

### Features

* obs compose profile with grafana/otel-lgtm and the Tape dashboard ([1a2a376](https://github.com/issamYahiaoui/llm-replay-proxy/commit/1a2a376f0d00183a900d76bd7df8d73288ebecbe))
* OpenTelemetry export behind the otel build tag ([50a5d74](https://github.com/issamYahiaoui/llm-replay-proxy/commit/50a5d742f578a7904a5794ed24d57c8664ca72df))
* telemetry port with GenAI call description and first-output-chunk detection ([cd72874](https://github.com/issamYahiaoui/llm-replay-proxy/commit/cd72874f0a858cd5890a658643fcf0f5bca7a7af))

### Bug Fixes

* **deploy:** wait up to 3 minutes for a new workers.dev route in the smoke test ([4fa1ceb](https://github.com/issamYahiaoui/llm-replay-proxy/commit/4fa1ceb51bd3897b6ee308d2712567a0d3e0b529))

### Performance Improvements

* benchmark and stats regenerated on Go 1.26 with the telemetry hook ([e503c95](https://github.com/issamYahiaoui/llm-replay-proxy/commit/e503c95bee852d3ee315f278655400decb6ee38a))

## [0.1.0](https://github.com/issamYahiaoui/llm-replay-proxy/compare/v0.0.0...v0.1.0) (2026-12-01)

### Features

* benchmark and generated stats tools ([7450b70](https://github.com/issamYahiaoui/llm-replay-proxy/commit/7450b70849d2942a95a4fc6390d78a5dc1562d36))
* GitHub Action and examples in Python, TypeScript and Go ([ae42d1f](https://github.com/issamYahiaoui/llm-replay-proxy/commit/ae42d1f79c04a85df6bcb40107df86bf51ffba36))
* proxy with passthrough, record and replay modes ([131b120](https://github.com/issamYahiaoui/llm-replay-proxy/commit/131b120ef78b8bb4529a1399b6f07585228664c0))

### Performance Improvements

* benchmark results and generated stats ([757ed23](https://github.com/issamYahiaoui/llm-replay-proxy/commit/757ed237ca4f214ccbd256a2b90731beb623f3e4))

Entries are written by semantic-release from conventional commits on `main`.
