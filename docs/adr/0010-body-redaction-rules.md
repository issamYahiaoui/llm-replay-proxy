# 0010. Body redaction rules for private data

Status: accepted

## Context

Secret scrubbing (ADR 0004) finds keys by header name and by shape. Prompts also carry private
data with no fixed shape: emails, names, account numbers, addresses. Those reach the tape, and the
tape is committed. Whatever removes them must not break replay: the test still sends the real
value, and the request has to find its tape.

## Decision

`--redact PATH=REGEX` (repeatable, `TAPE_REDACT` with one rule per line) replaces each match of
the pattern with `[redacted]` in every JSON string at or below a dotted body path. Paths use the
`--ignore` syntax, with `*` for any key or index.

- The rule is part of scrubbing, so it runs in the same two places: on the tape before it is
  written, and on the incoming request before its match key is built. A request with the real
  value and its redacted tape produce the same key.
- Text a rule matched in the request, four bytes or longer, is also removed from the response body
  and each stream chunk, in its plain and its JSON-escaped form, because models repeat what they
  were told. Chunk boundaries stay where they were; a chunk only gets shorter or longer.
- The upstream gets the request unchanged. Redaction is about what is stored, not what is sent.
- A body that is not JSON is left as it is. A body a rule changes is re-encoded as compact JSON
  with sorted keys; matching already ignores key order and whitespace.
- A pattern that matches empty text is rejected: it would insert the placeholder between every
  character.
- `tape lint --redact` reports a tape whose request body still matches a rule as a `private`
  finding, naming the rule and never the text.

## Consequences

- Two requests that differ only in redacted text replay the same tape. Use scopes when a test
  needs different answers for different values.
- Adding a rule changes match keys, so existing tapes with that text miss until re-recorded; lint
  lists them.
- Text matched in the request but split across two response chunks is not caught in the response.
  The request side is always redacted.
- Tests seed an email, record through the proxy, grep the tape, and replay the original request
  (`internal/application/proxy_test.go`, `internal/domain/redact_test.go`).
