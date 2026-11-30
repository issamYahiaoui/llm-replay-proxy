# Spec: llm-replay-proxy

Read `STANDARDS.md` first; it applies to everything here.

## `llm-replay-proxy` — 📼 Tape

**Pitch.** Record real LLM API traffic once, replay it byte for byte in tests, in any language.

**Why it exists.** Record-and-replay for LLM tests is crowded with small Python clones, and the
most used tool states that its replay changes how a stream is chunked. Streaming bugs live in
the chunking. No single binary works across languages.

**Stack.** Go, single static binary, no runtime dependencies.

**Scope.**
- Reverse proxy with three modes: `record`, `replay`, `passthrough`. Works with any OpenAI-compatible or Anthropic-compatible endpoint by pointing the client's base URL at it.
- Tape format: one human-readable file per exchange with the request, the response, and for server-sent-event streams every chunk with its exact bytes and its delay.
- Replay reproduces chunk boundaries exactly; timing is selectable (instant, original, scaled).
- Request matching ignores volatile fields (configurable); an unmatched request in replay fails loudly with a readable diff against the nearest tape.
- Secrets scrubbed by default: authorization headers and API keys never reach a tape.
- Terminal report: tapes used, unused and missing after a test run. Docker image and a GitHub Action that starts it in replay mode.

**Out of scope.** Load testing, response mutation, a hosted service.

**Acceptance.**
- A recorded stream replays with identical chunk boundaries (byte-compared in a test).
- No tape contains a secret (tested with seeded keys).
- Examples in Python, TypeScript and Go, each with a passing test against the same tape.
- README compares honestly with vcrpy, pytest-recording and aimock.

**Milestones**
- [ ] M1 Proxy skeleton with passthrough, config, CI and Dockerfile
- [ ] M2 Record mode and the tape format, including chunk-exact stream capture
- [ ] M3 Replay mode, request matching, loud failures with diffs
- [ ] M4 Secret scrubbing, terminal report, GitHub Action, examples in three languages
- [ ] M5 README per the standard, logo and banner, ADRs, comparison section
