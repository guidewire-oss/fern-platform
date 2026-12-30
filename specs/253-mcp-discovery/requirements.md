# Requirements: MCP Project and Test Run Discovery

## Introduction

Issue #253, part of the MCP epic #250, built on #252. Three read-only tools let an
assistant find its way around: which projects exist, what ran, and how one run went.
Later tools rely on them to turn names into IDs.

## Requirements

### Requirement 1: list_projects

1. THE SYSTEM SHALL return the projects the caller can read, each with ID, name, team,
   last run time and recent pass rate, sorted by name and paged.
2. WHEN `query` is given THE SYSTEM SHALL return only projects whose name, ID or team
   contains it, ignoring case.
3. THE SYSTEM SHALL compute the recent pass rate over the project's last 10 runs as
   passed tests divided by all tests, so skipped tests count as not passed.

### Requirement 2: list_test_runs

1. THE SYSTEM SHALL return one project's runs, newest first, filtered by any of
   `branch`, `status`, `tag`, `since` and `until`, using the v2 filters and keyset paging.
2. THE SYSTEM SHALL accept the project by ID or name.
3. THE SYSTEM SHALL report and filter `status` by outcome: `passed`, `failed` or
   `running`. Stored statuses vary by reporter; a passing run is usually `completed`.
4. `since` and `until` SHALL accept a date or an RFC 3339 time. A date given as `until`
   includes that whole day (UTC).
5. IF an argument is invalid THEN THE SYSTEM SHALL return `invalid_argument` and say
   what is accepted.

### Requirement 3: get_test_run

1. THE SYSTEM SHALL return one run's outcome, counts, duration, branch, commit, start
   time, and its suites with their counts, failing suites first.
2. THE SYSTEM SHALL NOT load individual tests to answer this.

### Requirement 4: All three tools

1. THE SYSTEM SHALL return data only for projects the caller can read. A run in a hidden
   project gives the same `not_found` as one that doesn't exist.
2. Responses SHALL stay under the shared size cap and say so when they were cut.
3. THE SYSTEM SHALL have integration tests that call the tools over HTTP against a
   seeded database, including a caller from another team.

## Out of scope

- Individual test results (#254) and failure details (#258).
- A default time window. `/api/v2` defaults to 7 days, which protects cross-project
  queries. These always name one project, and hiding older runs would mislead.
