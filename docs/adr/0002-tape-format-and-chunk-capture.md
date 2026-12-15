# 0002. Tape format: one JSON file per exchange, one entry per upstream read

Status: accepted

## Context

Streaming bugs live in how a server-sent-event stream is split. A replay that joins the stream and
splits it again by event hides the bugs the test was meant to catch: partial events, several
events in one read, or a UTF-8 character split across reads.

## Decision

- A tape is one indented JSON file per exchange, named
  `<method>-<path>-<fingerprint>[-<sequence>].json`, so reviewers can read it in a diff.
- For a `text/event-stream` response, every `Read` on the upstream body becomes one chunk with
  its exact bytes and the delay since the previous chunk (microsecond precision, Go's
  monotonic clock). The proxy flushes each chunk to the client as its own write.
- Bytes that are valid UTF-8 are stored as strings; anything else goes to a `*_base64` field.
  Decoding gives back the same bytes.
- The proxy asks the upstream for identity encoding (no gzip) so tapes stay readable. The
  client's `Accept-Encoding` is not forwarded.
- Request bodies that are JSON are stored as JSON. They are used for matching only, so
  whitespace is not kept.
- A stream that sent no chunks is written as `"chunks": []`, so it reads back as a stream and
  not as an empty plain body.
- Decoding rejects values that could not be written back: a `recorded_at` outside the years 0
  to 9999 in UTC, and a delay or latency beyond ±24 hours, which would overflow a Go duration.
  Any file that decodes encodes again to the same tape; fuzz tests check this and that decoding
  and matching never panic, whatever a hand-edited file holds.

## Consequences

- Chunk boundaries are the ones the proxy saw over TCP. They match what the provider flushed when
  flushes are a few milliseconds apart (the usual case for token streams). Two flushes that land
  in one TCP read are recorded as one chunk, which is also what a client reading the same
  connection would have seen.
- Tapes recorded through Tape replay compressed-free by default. A test that checks
  `Content-Encoding` records with `--keep-encoding` instead (ADR 0012).
