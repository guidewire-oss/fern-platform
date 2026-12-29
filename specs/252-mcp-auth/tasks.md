# Tasks: MCP Authentication and Project-Scoped Authorization

## Findings

- `RequireAuth` answers `/mcp` with 401 only when `Accept` or `Content-Type` is JSON.
  A `GET /mcp` asking for `text/event-stream` gets a 302 to `/auth/login`.
- The team rule for `/api/v2` lives in `v2ProjectScope` in `main.go` and takes a
  `*gin.Context`, so MCP can't call it as is.
- Values put on the request context reach SDK tool handlers in stateless mode.
- Every bearer request calls the identity provider and adds a session row. MCP sends
  several requests per question, so this will be more noticeable (#221, item 3).

## Decisions

- **Demo client: Claude Code** (decided 2026-12-28). A static bearer token is enough.
- **Access is part of the tool signature.** `AddTool` handlers receive a `Caller` that
  resolves projects and lists the allowed IDs. Tools no longer get the raw project
  lookup, so a tool author can't forget the check.
- **`mcp.AddTool` is the only way to register a tool.** Tools aren't given the SDK server,
  so none can skip the access, read-only or audit checks.
- **Hidden projects look missing.** `not_found` rather than `forbidden`, so callers
  can't probe for other teams' projects.
- **Service accounts follow the `/api/v2` rule** (decided 2026-12-28). Giving `fern-read` access
  to every project would be a new grant; it belongs in #221, for REST and MCP alike.
- **Audit log now, rate limiting later** (decided 2026-12-28). The audit log is small and helps
  debug the demo. A per-process limit would multiply with the number of replicas, and
  all service accounts of a tier share one identity and so would share one limit.

## Tasks

- [x] **1. Return 401 on `/mcp`**
  - Treat `/mcp` as an API path; test each method with JSON, event-stream and no
    `Accept` header.
  - _Requirements: 1.1, 1.2_

- [x] **2. Share the access rule**
  - Move the rule out of `v2ProjectScope` into a function of context and user; have
    `v2ProjectScope` call it. Existing v2 tests must pass unchanged.
  - _Requirements: 2.1, 2.5, 2.6_

- [x] **3. `Caller` in `internal/mcp`**
  - Put the user on the request context in `Mount`; reject requests without one.
  - `Caller` gives the identity, allowed project IDs and `ResolveProject`, which
    filters both the ID match and the name candidates.
  - Change the `AddTool` handler signature; update `get_server_info`.
  - _Requirements: 1.3, 2.2–2.5_

- [x] **4. Require read-only tools**
  - `AddTool` panics at startup without `ReadOnlyHint`.
  - _Requirements: 3.1_

- [x] **5. Audit log**
  - SDK receiving middleware, so rejected arguments and unknown tools are logged too.
  - _Requirements: 4.1, 4.2_

- [x] **6. Integration tests**
  - SDK client over HTTP with a test-only tool that lists and resolves projects:
    team A, team B, admin, each service-account tier, no token.
  - _Requirements: 5.1–5.3_

- [x] **7. Docs and end-to-end check, before the first push**
  - `docs/ARCHITECTURE.md`.
  - Run with auth enabled against a local identity provider. Check with MCP Inspector
    and Claude Code, and record the results here.
  - _Requirements: 5.4_

## End-to-end results (2026-12-29)

Real binary with auth enabled, a throwaway Postgres 17 and a stub identity provider
(userinfo and introspection endpoints), not a full one such as Keycloak.

- No token or a bad token: 401 on `/mcp`. GET, POST and DELETE without a token were each
  tried with JSON, event-stream and `*/*`.
- `/api/v2/test-runs` with two teams: each user sees only their team's runs, admins see
  both, `fern-read` sees none.
- MCP Inspector and Claude Code (static bearer header) both called `get_server_info`.
- Each call logged one audit entry, with no token in it.

No shipped tool reads projects yet, so project scoping on `/mcp` is covered by the
integration tests in `internal/mcp/authorization_test.go`, not by this run.
