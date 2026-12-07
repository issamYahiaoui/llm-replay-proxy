# 0009. Several upstreams in one proxy, routed by path prefix

Status: accepted

## Context

An app that calls two providers, for example OpenAI and Anthropic, needed one Tape process per
provider: one `--upstream` each, two ports, two tape directories. Tests had to start and stop
both and merge two reports.

## Decision

- `--route PREFIX=URL` (repeatable; `TAPE_ROUTES` comma-separated) sends requests whose path
  starts with `PREFIX` to `URL`, with the prefix removed. `--upstream` stays and becomes the
  default route for every other path.
- The longest prefix wins, and a prefix matches only whole path segments, so `/openai` does not
  take `/openaix/...`. Prefixes follow the scope name rules and may not shadow `/__tape/`.
- Tapes keep the path the client sent, prefix included, and record the route prefix in a
  `route` field. Matching ignores that field because the prefix is already part of the path.
  Replay therefore needs no routes, and a tape directory replays the same with or without them.
- Routing lives in the domain as a value type, the application picks the route and sets it on
  the request before calling the upstream port, and the HTTP adapter (`Router`) holds one client
  per route. A single `--upstream` is a route with an empty prefix, so there is one code path and
  existing tapes are unchanged: an empty route is not written.
- With no default upstream, a request outside every route is rejected with 404 and
  `tape_no_route` before anything is sent, so a misconfigured base URL fails at once.
- With the otel build, `server.address` and `server.port` come from the upstream of the route
  each call took.

## Consequences

- One proxy, one tape directory and one report cover a multi-provider test suite. Clients set a
  base URL with the prefix (`http://127.0.0.1:8787/anthropic`).
- Moving an app from one proxy per provider to routes changes the recorded paths, so its tapes
  need recording again (or renaming the `path` in each file).
- Routing by header or by request body was rejected: SDKs build paths themselves but let the
  caller set the base URL, which is the one setting every SDK has.
