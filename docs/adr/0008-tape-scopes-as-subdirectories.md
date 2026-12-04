# 0008. Tape scopes are subdirectories selected by a header

Status: accepted

## Context

Tapes live in one flat directory and are matched on the request alone. Two tests that send the
same request but need different answers (a retry after an error, the same prompt against two
fixtures) collide: the second recording becomes `-2` in a shared sequence, and replay depends on
the order the tests run in.

## Decision

- A request may carry `X-Tape-Scope: <scope>`. The HTTP layer reads and validates it and removes
  it from the request, so it is never forwarded upstream, matched as a header or written to a
  tape.
- A scope is one or more segments of `[A-Za-z0-9._-]`, joined by `/`, none starting with a dot.
  It always names a subdirectory inside the tape directory; anything else is rejected with 400.
- The scope is the first line of the canonical match key. A scoped request matches only tapes in
  its own scope, with no fallback to unscoped tapes. On a miss the nearest tape is searched in all
  scopes, so a request sent with the wrong scope shows the scope line in its diff.
- The scope is not stored in the tape file. It is the directory the file sits in, so moving a file
  moves it to another scope. The file stem's fingerprint leaves the scope out, so the same request
  has the same file name in every scope.
- The file store reads subdirectories whose path is a valid scope and skips the others, such as
  hidden directories.

## Consequences

- A test opts in by setting one default header on its client; unscoped tapes keep working as
  before.
- A scope header in the request is the only way to select a scope. A per-test proxy or a path
  prefix would need more processes or would change the URLs the SDK builds.
- A tape directory that already held unrelated subdirectories with valid names now loads the
  `.json` files inside them.
