VERSION ?= $(shell cat VERSION)
LDFLAGS := -s -w -X github.com/issamYahiaoui/llm-replay-proxy/internal/cli.Version=$(VERSION)
SCC ?= $(shell go env GOPATH)/bin/scc
export SCC

.PHONY: smoke-otel fuzz lint-tapes providers playground e2e dev build build-otel obs-check test lint typecheck examples record-examples tools bench stats stats-check dist demo site docker

## dev: run the proxy replaying the example tapes on :8787
dev:
	go run ./cmd/tape serve --mode replay --tapes examples/tapes

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/tape ./cmd/tape
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o bin/fakellm ./cmd/fakellm

## build-otel: bin/tape-otel with the OpenTelemetry exporter (ADR 0006)
build-otel:
	CGO_ENABLED=0 go build -trimpath -tags otel -ldflags "$(LDFLAGS)" -o bin/tape-otel ./cmd/tape

test:
	go test -race -count=1 ./...
	go test -race -count=1 -tags otel ./...
	./scripts/test-install-release.sh

## fuzz: fuzz the tape decoder and the request matcher, FUZZTIME each (crashers land in testdata/fuzz)
FUZZTIME ?= 60s
fuzz:
	go test -run '^$$' -fuzz '^FuzzDecode$$' -fuzztime $(FUZZTIME) ./internal/domain/
	go test -run '^$$' -fuzz '^FuzzMatcherCanonical$$' -fuzztime $(FUZZTIME) ./internal/domain/

lint:
	@test -z "$$(gofmt -l .)" || (gofmt -l . && exit 1)
	golangci-lint run ./...
	golangci-lint run --build-tags otel ./...
	GOOS=js GOARCH=wasm golangci-lint run ./cmd/playground/ ./internal/playground/
	$(MAKE) lint-tapes

## lint-tapes: check the committed tapes for broken files, secrets and duplicates
lint-tapes:
	go run ./cmd/tape lint examples/tapes
	go run ./cmd/tape lint internal/playground/tapes

## typecheck: vet both builds; the default binary must link no third-party module
typecheck:
	go vet ./...
	go vet -tags otel ./...
	cd examples/go && go vet ./...
	GOOS=js GOARCH=wasm go vet ./cmd/playground ./internal/playground
	./scripts/check-no-deps.sh

## obs-check: after `docker compose --profile obs up -d`, check dashboard, traces and metrics
obs-check:
	./scripts/obs-check.sh

## examples: run the Python, TypeScript and Go examples against examples/tapes
examples:
	./scripts/run-examples.sh

record-examples:
	./scripts/record-example-tapes.sh

tools:
	@test -x "$(SCC)" || go install github.com/boyter/scc/v3@v3.5.0

## bench: measure overhead and replay throughput into bench/results.json
bench:
	go run ./tools/bench -runs 200 -warmup 20

## stats: regenerate bench/stats.json and the README "By the numbers" table
stats: tools
	go run ./tools/stats

stats-check: tools
	go run ./tools/stats --check

## dist: cross-compiled release archives and checksums in dist/
dist:
	VERSION=$(VERSION) ./scripts/dist.sh

## smoke-otel: after `make dist`, check that the tape-otel archive exports a span over OTLP
smoke-otel:
	./scripts/smoke-otel.sh dist/tape-otel_$(VERSION)_linux_amd64.tar.gz $(VERSION)

## demo: render assets/demo.gif and docs/walkthrough.mp4 (needs vhs, ttyd, ffmpeg)
demo: build
	./demo/render.sh

## e2e: build the site and drive the browser playground with Playwright
e2e: site
	cd e2e && pnpm install --frozen-lockfile && pnpm typecheck && pnpm test

## site: assemble the static Cloudflare site into site/dist
site:
	./scripts/build-site.sh

docker:
	docker build --build-arg VERSION=$(VERSION) -t llm-replay-proxy:local .

## providers: record and replay one real OpenAI and Anthropic stream (spends tokens; needs keys)
providers:
	TAPE_REAL_PROVIDERS=1 go test -count=1 -run '^TestRealProviders$$' -v ./internal/api/

## playground: re-record the tapes bundled into the browser playground
playground:
	./scripts/record-playground-tapes.sh
