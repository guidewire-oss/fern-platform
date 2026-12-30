# Tasks: MCP Project and Test Run Discovery

## Findings

- A passing run is usually stored as `completed`, so filtering on the stored status can't
  answer "which runs passed". The UI's pass rates use `PassedRunCaseSQL`.
- `GetByRunID` preloads every test, tag and stack trace of a run. `get_test_run` needs only
  the suites.
- The v2 list query already has the filters and keyset paging these tools need, but it
  returned a plain error for a bad cursor, which MCP would have reported as `internal`.

## Decisions

- **Status means outcome:** `passed`, `failed` or `running`, in filters and results. A
  finished run with no tests is `completed`, because the UI doesn't count it as a pass.
- **Recent pass rate** is passed tests divided by all tests over the last 10 runs, so a
  skipped test counts as not passed, as in the UI.
- **No default time window.** See "Out of scope" in `requirements.md`.
- **`get_test_run` has its own light query** instead of `GetByRunID`.
- **`total` is left out when it would be an estimate.**
- **`run_id` is the reporter's ID**, not the number in the web UI's `/test-runs/<n>` URLs.
- **`list_projects` keeps the 1000-project limit** in `ReadAccess`, shared with `/api/v2`.
- **List schemas stay `["null","array"]` for now.** Fixing them in `AddTool` needs a direct
  `jsonschema-go` dependency, so it belongs in its own PR. MCP Inspector reports
  portability warnings but no errors, and Claude Code works.

## Tasks

- [x] **1. Outcome in the testing domain:** `TestRun.Outcome`, the `Outcome` filter, and a
  test that SQL and Go agree for every status. _Requirements: 2.3_
- [x] **2. Run lookup:** suites without tests, recent activity per project, typed cursor
  errors. _Requirements: 1.3, 2.5, 3.1, 3.2_
- [x] **3. Access-checked lookups on `Caller`.** _Requirements: 4.1_
- [x] **4. Keyset paging and the size cap in the shared page helpers.** _Requirements: 2.1, 4.2_
- [x] **5. The three tools.** _Requirements: 1.1, 1.2, 2.1–2.5, 3.1_
- [x] **6. Integration tests over HTTP with two teams.** _Requirements: 4.3_
- [x] **7. Docs and end-to-end check.**

## End-to-end results (2026-12-30)

Real binary against Postgres 17, on a copy of a local synthetic database (18 projects,
344 runs).

- Outcome totals, pass rates and last run times matched direct SQL for the projects
  compared. Paging one project's 50 runs, 7 at a time, returned each run once.
- MCP Inspector listed the tools and called `list_projects`.
- Claude Code, asked when a project last had a failing run and which suites failed, called
  `list_test_runs` (`status: failed`, `limit: 1`) and then `get_test_run`. Its answer
  matched the database.
- With auth on and a stub identity provider: no token got 401. Two users from different
  teams each saw only their own team's projects, and the other team's run and project
  looked missing. An admin and a service account with the admin scope saw all 18 projects.
  `fern-read` saw none, as on `/api/v2`. No token appeared in the log.
