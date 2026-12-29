# Requirements: MCP Authentication and Project-Scoped Authorization

## Introduction

Issue #252, part of the MCP epic #250, built on #251. An MCP caller must see only
the projects they can already read through `/api/v2`. This issue makes that rule
part of the tool registry, so tools added later (#253 onwards) can't skip it.

The demo client is Claude Code, which sends a static bearer token. The OAuth 2.1
flow that Claude Desktop needs is therefore out of scope.

## Requirements

### Requirement 1: Authentication

**User Story:** As an engineer using Claude Code, I want to connect with the same
bearer token I use for Fern's REST API, so that I don't need another credential.

#### Acceptance Criteria

1. THE SYSTEM SHALL accept on `/mcp` the bearer tokens `/api/v2` accepts: OAuth user
   tokens and service-account (client-credentials) tokens.
2. WHEN a request to `/mcp` has no valid credentials THE SYSTEM SHALL return 401 for
   every HTTP method and `Accept` header, never a redirect to the login page.
3. IF a request reaches the MCP handler without an identified user THEN THE SYSTEM
   SHALL reject it.

### Requirement 2: Project-scoped authorization

**User Story:** As a team lead, I want MCP to respect team boundaries, so that
enabling it doesn't expose my team's results to other teams.

#### Acceptance Criteria

1. THE SYSTEM SHALL apply one shared access rule to `/api/v2` and `/mcp`: admins read
   every project; everyone else reads projects whose team matches one of their
   groups, ignoring the configured role groups.
2. THE SYSTEM SHALL evaluate access on every tool call, including calls that pass a
   paging cursor.
3. WHEN a caller names a project they can't read THE SYSTEM SHALL return the same
   `not_found` error as for a project that doesn't exist.
4. WHEN a project name is ambiguous THE SYSTEM SHALL count and list only the projects
   the caller can read.
5. IF access can't be determined THEN THE SYSTEM SHALL return an error and no data.
6. THE SYSTEM SHALL apply the same rule to service accounts. A service account with
   an admin scope reads every project; one with only `fern-read` or a manager scope
   belongs to no team and reads none, as on `/api/v2` today.

### Requirement 3: Read-only tools

#### Acceptance Criteria

1. THE SYSTEM SHALL refuse to start if a registered tool isn't marked read-only.

### Requirement 4: Audit log

**User Story:** As an operator, I want a record of each tool call, so that I can see
who queried what.

#### Acceptance Criteria

1. WHEN a tool call finishes THE SYSTEM SHALL log one entry with the user ID, whether
   the caller is a service account, tool name, arguments, outcome, duration and
   result size. This includes calls that fail or are rejected.
2. THE SYSTEM SHALL NOT log tokens, cookies or `Authorization` headers, and SHALL
   redact arguments whose names suggest a secret and truncate long values.

### Requirement 5: Tests and docs

#### Acceptance Criteria

1. THE SYSTEM SHALL have an integration test in which a user on team A can't list or
   query team B's project through a tool.
2. THE SYSTEM SHALL have tests that service-account tokens authenticate and get the
   access in Requirement 2.6.
3. THE SYSTEM SHALL have a test that a token sent with a tool call doesn't appear in
   the audit log.
4. `docs/ARCHITECTURE.md` SHALL describe MCP authorization and drop the warning
   against enabling MCP on shared deployments.

## Out of scope

- **Rate limiting** (P1 in #252): needs its own issue. See Decisions in `tasks.md`.
- **OAuth 2.1, PKCE and dynamic client registration**: only Claude Desktop needs them.
- **Service-account changes** (#221): token caching, local JWT checks, per-team access
  and telling one service account from another.
