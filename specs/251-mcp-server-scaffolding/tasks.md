# Tasks: MCP Server Scaffolding

## Decisions

- **SDK:** `github.com/modelcontextprotocol/go-sdk` v1.9.1 (official, needs Go 1.26,
  matches our `go 1.26.0` floor). Alternative considered: `mark3labs/mcp-go`, the
  most used community SDK; rejected because #251 asks for the official SDK and it
  tracks the spec first.
- **Stateless streamable HTTP with JSON responses.** All tools are read-only and
  never call back to the client, so no session state is needed. Stateless works
  behind a load balancer across replicas without session affinity.
- **Auth now, scoping later.** `/mcp` sits behind `authMiddleware.RequireAuth()`
  like `/api/v2`. Project-level RBAC is #252; until then nobody should enable the
  flag in a shared environment.
- **Opaque offset cursors.** `pkg/cursor` is HMAC-signed and needs a secret that
  nothing configures yet. An offset only picks a position in results the caller
  can already query, so forging one gains nothing. #252 must apply project
  authorization on every call, not just the first page. Tools can switch to keyset
  cursors later without changing the wire format, since the cursor is opaque.
- **Project names aren't unique** (`project_details.name` has no unique index), so
  name lookup returns all matches and the resolver reports ambiguity.
- **`/mcp` is a reserved SPA prefix**, so it 404s instead of serving `index.html`
  when the route isn't mounted.

## Tasks

- [x] **1. Config flag**
  - `MCPConfig{Enabled}` under `mcp`, default `false`, bound to `FERN_MCP_ENABLED`.
  - Tests in `pkg/config/config_test.go`.
  - _Requirements: 1.1_

- [x] **2. Project lookup by name**
  - `ProjectRepository.FindByName` (case-insensitive, ordered by project ID) and
    `ProjectService.FindProjectsByName`; update the test fakes.
  - _Requirements: 4.5_

- [x] **3. Shared helpers in `internal/mcp`**
  - Error mapping, pagination, size cap, project resolver, each with unit tests.
  - _Requirements: 4.1–4.5_

- [x] **4. Registry, server and HTTP handler**
  - `Registry` (duplicate names panic), `AddTool` wrapper that maps errors,
    `NewHandler` (404 when disabled), `Mount` on gin.
  - Reserve `/mcp` in `internal/web` so the SPA doesn't answer it.
  - _Requirements: 1.2, 1.3, 2.1–2.3, 3.1–3.3_

- [x] **5. `get_server_info` tool**
  - `internal/mcp/tools/server_info.go`; version and commit from `main.Version` /
    `main.Commit`, which goreleaser already stamps, falling back to build info.
  - _Requirements: 5.1_

- [x] **6. Wire into `main.go`**
  - Mount only when enabled. Wiring stays in `main.go` (single-file image build).
  - _Requirements: 1.3, 2.1_

- [x] **7. Integration test**
  - SDK client against an `httptest` server: list tools, call `get_server_info`;
    disabled server returns 404.
  - _Requirements: 6.2_

- [x] **8. Docs and end-to-end check**
  - `docs/ARCHITECTURE.md`; run the app with the flag on and off, connect with MCP
    Inspector (or the SDK client) and call `get_server_info`.
  - _Requirements: 6.3_

## Verification (2026-12-16)

- `go test -race ./...` passes; `go vet` clean; the single-file image build
  (`go build cmd/fern-platform/main.go`) succeeds.
- Ran the binary against local Postgres with `AUTH_ENABLED=false`:
  - flag off: `GET` and `POST /mcp` return 404, `/` still serves the SPA, no MCP
    log line.
  - flag on: "MCP server mounted at /mcp" logged; `initialize`, `tools/list` and
    `tools/call get_server_info` succeed over raw JSON-RPC; an unknown tool is a
    -32602 protocol error; extra arguments are rejected as a tool error;
    `GET /mcp` is 405 (stateless).
- MCP Inspector 2.21.0 (CLI, streamable HTTP, `AUTH_ENABLED=false`), run 2026-12-28
  against e46358c: connects, lists tools and calls `get_server_info`; with the flag
  off it gets a 404.
- `commit` is empty in single-file builds because Go doesn't stamp VCS info for
  them; goreleaser's `-X main.Commit` fills it for releases.
