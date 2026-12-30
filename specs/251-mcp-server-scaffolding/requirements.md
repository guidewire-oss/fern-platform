# Requirements: MCP Server Scaffolding

## Introduction

Issue #251, part of the MCP epic #250. Fern gets a Model Context Protocol (MCP)
server as a new inbound adapter next to REST and GraphQL. This issue lays down the
transport, the tool registry and the helpers every later tool uses (#253, #254,
#255, #256, #258, #259), plus one tool, `get_server_info`, to prove the path end to
end. Authentication and project-scoped authorization are #252.

## Requirements

### Requirement 1: Off unless configured

**User Story:** As an operator, I want the MCP server off by default, so that
upgrading Fern doesn't expose a new endpoint I haven't reviewed.

#### Acceptance Criteria

1. THE SYSTEM SHALL read `mcp.enabled` from config, bound to `FERN_MCP_ENABLED`,
   defaulting to `false`.
2. WHILE MCP is disabled THE SYSTEM SHALL answer every request to `/mcp` with 404,
   not the SPA's index page.
3. WHILE MCP is disabled THE SYSTEM SHALL not register the `/mcp` route, and the MCP
   HTTP handler SHALL also return 404 on its own if it is constructed disabled.

### Requirement 2: Streamable HTTP transport at `/mcp`

**User Story:** As an engineer using an MCP host, I want to connect to Fern at
`/mcp` on the existing server, so that I don't need a separate process or port.

#### Acceptance Criteria

1. WHILE MCP is enabled THE SYSTEM SHALL serve the MCP streamable HTTP transport at
   `/mcp` using the official Go SDK (`github.com/modelcontextprotocol/go-sdk`).
2. THE SYSTEM SHALL NOT offer the legacy SSE transport.
3. THE SYSTEM SHALL apply the same authentication middleware to `/mcp` as to
   `/api/v2`.

### Requirement 3: Tool registry

**User Story:** As a Fern contributor, I want each tool to be one file registered at
startup, so that adding a tool is a small change.

#### Acceptance Criteria

1. THE SYSTEM SHALL keep one file per tool under `internal/mcp/tools/`.
2. THE SYSTEM SHALL register every tool at startup and reject two tools with the same
   name.
3. THE SYSTEM SHALL route every tool's errors through the shared error mapping.

### Requirement 4: Shared helpers

**User Story:** As a Fern contributor, I want pagination, size limits, error mapping
and project lookup done once, so that every tool behaves the same way.

#### Acceptance Criteria

1. THE SYSTEM SHALL offer cursor + limit pagination with a default page size of 50
   and a hard maximum of 200; a larger limit SHALL be clamped to 200, and
   a limit of zero or less SHALL use the default.
2. WHEN a cursor is malformed THE SYSTEM SHALL return an invalid-argument tool error.
3. THE SYSTEM SHALL cap a page's serialized size; WHEN items are dropped to fit
   THE SYSTEM SHALL set `truncated: true` and return a cursor that resumes at the
   first dropped item. A page SHALL always keep at least one item, so a single item
   larger than the cap is returned whole and paging still makes progress.
4. THE SYSTEM SHALL map domain errors to tool errors with a stable code
   (`not_found`, `invalid_argument`, `forbidden`, `internal`); WHEN an error is not a
   known domain error THE SYSTEM SHALL return `internal` without the underlying
   message and log the original.
5. THE SYSTEM SHALL resolve a project by exact project ID first, then by name
   (case-insensitive); WHEN several projects share the name THE SYSTEM SHALL return
   an invalid-argument error listing the matching IDs.

### Requirement 5: `get_server_info`

**User Story:** As an engineer setting up an MCP host, I want a tool that reports
the server version and tools, so that I can confirm the connection works.

#### Acceptance Criteria

1. THE SYSTEM SHALL offer a `get_server_info` tool returning the server name,
   version, commit (if known) and the names of the enabled tools.

### Requirement 6: Tests and docs

#### Acceptance Criteria

1. THE SYSTEM SHALL have unit tests for the registry and each helper.
2. THE SYSTEM SHALL have an integration test that connects the SDK client to a test
   server over HTTP, lists tools and calls `get_server_info`.
3. `docs/ARCHITECTURE.md` SHALL show the MCP adapter.
