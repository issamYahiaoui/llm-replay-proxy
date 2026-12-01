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

## Consequences

- Chunk boundaries are the ones the proxy saw over TCP. They match what the provider flushed when
  flushes are a few milliseconds apart (the usual case for token streams). Two flushes that land
  in one TCP read are recorded as one chunk, which is also what a client reading the same
  connection would have seen.
- Tapes recorded through Tape replay compressed-free. A test that checks `Content-Encoding`
  would see a difference.
