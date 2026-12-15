# 0012. Optional preservation of Content-Encoding

Status: accepted

## Context

Tape asks the upstream for identity encoding (ADR 0002) so tapes stay readable. Some clients
test their own gzip handling, for example a streaming parser that must decompress as chunks
arrive. Against Tape they only ever see plain bytes, so that code path is untested.

Scrubbing (ADR 0004, ADR 0010) edits bytes: it replaces secrets and redacted text in the
response body and in each chunk. Doing that inside compressed data would corrupt it.

## Decision

`--keep-encoding` (`TAPE_KEEP_ENCODING`) is off by default. When it is on:

- The upstream adapter forwards the client's `Accept-Encoding`, limited to `gzip`, `x-gzip`,
  `deflate` and `identity`. Tape can decode those with the Go standard library; it never offers
  `br` or `zstd`, which it could not check.
- The HTTP client never decompresses. Every upstream read is still one chunk, so a gzip stream
  keeps its flush boundaries. The tape stores the bytes through the existing base64 fields and
  keeps the `Content-Encoding` header, so replay sends them back unchanged with no flag.
- Scrubbing leaves compressed bytes alone. Before saving, the proxy decodes the whole response
  and runs the scrubber on the plain text. If that would change anything, or the coding cannot be
  decoded, the tape is not written and the error is logged. The client has its response already.
- `tape lint` decodes compressed tapes before looking for secrets, and reports a tape whose
  coding it cannot decode. Decoding stops at 64 MiB so a crafted tape cannot exhaust memory.

The format version does not change: a compressed tape is a plain tape whose body happens to be
binary.

## Consequences

- A request whose answer contains a secret cannot be recorded with `--keep-encoding`. Recording
  it without the flag scrubs it as usual. This is the price of never altering compressed bytes.
- A replayed compressed answer goes to every client that matches the tape, including one that
  did not ask for gzip. Keep compressed tapes in their own scope if that matters.
- Telemetry sees compressed bytes and does not report token counts for those calls.
- Compressed tapes are not readable in a diff; decode them with `gzip -d` after base64 decoding.
- `internal/api/encoding_e2e_test.go` records a flushed gzip event stream, compares the tape's
  chunks with what the client received, and replays the same compressed bytes chunk by chunk.
