# 0007. A browser playground compiled to WebAssembly

Status: accepted.

## Context

Trying Tape meant cloning the repo or installing the binary. A page where anyone can replay a
tape, change the request and see the miss shows the two things Tape is for (chunk-exact replay
and loud misses) in seconds. A JavaScript re-implementation of matching and diffing would drift
from the Go code and show behaviour the binary does not have.

## Decision

- **Real code in the browser.** `cmd/playground` compiles to `GOOS=js GOARCH=wasm` and calls
  `internal/playground`, which builds the same `application.Proxy` in replay mode and the same
  `api.Handler` the binary serves, over an in-memory tape store (`adapters/memstore`).
- **Waits are returned, not slept.** The proxy's `Sleeper` port is replaced by one that adds up
  the waits the timing strategy asks for. Each write to the response is returned with the wait
  before it, and the page plays them back, capped at 1.5 s per chunk.
- **Recorded data only.** Three tapes recorded from `cmd/fakellm` are embedded in the module.
  No provider is called, there is no server endpoint and no key is accepted. Nothing typed is
  stored or logged; the handler's logger discards everything.
- **Limits.** Body up to 64 KiB, 32 headers, 32 ignored fields, timing factor up to 10.
- **Delivery.** `scripts/build-site.sh` builds `tape.wasm` and copies Go's `wasm_exec.js` into
  the static site, served at `/playground` by Cloudflare static assets. Playwright tests run in
  CI against the built site and in the release workflow against the deployed one.

## Consequences

- The page downloads about 6.8 MB of WebAssembly (about 1.9 MB compressed).
- `cmd/playground` builds only for `js/wasm`; `make typecheck` vets it with that target.
- The default binary is unchanged and still links no third-party module.
