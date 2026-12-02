# Changelog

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
