# Requirement Tests in a Test Run — Requirements

## Context

Test runs report `@jira:<KEY>` labels, which ingest stores in `tags`
(`category='jira'`) and links through `spec_run_tags` (a spec) or
`test_run_tags` (the whole run). Runs belong to a project via
`test_runs.project_id` and are identified by clients by `test_runs.run_id`.
Clients need a REST call that answers "how many tests in run R of project P
are tagged with KEY?".

The public surface uses Fern's neutral term **requirement** instead of
naming JIRA: the path segment is `requirements`, the response field is
`requirementKey`. That is the vocabulary the other test-data reads use
(`FernFieldRequirementID`, the `REQUIREMENT_*` enum and the
`requirementCoverage` GraphQL query), and a public v2 URL is the one part
of this change that is expensive to rename later. JIRA stays the only
requirement source: a requirement key is a JIRA issue key, and the lookup
underneath is still JIRA-specific (`CountJiraTaggedTestsInRun`).

## Requirements (EARS)

- **R1** When a client sends
  `GET /api/v2/projects/{projectId}/test-runs/{runId}/requirements/{key}/tests`
  for a test run that exists in the project (see R7),
  the system shall return `200` with `{projectId, runId, requirementKey, hasTests, testCount}`.
  `testCount` is the number of distinct non-deleted spec runs, in the
  non-deleted test run whose `run_id` is `runId` in that project, that carry
  the JIRA tag; a tag on the test run itself counts every spec in it.
  A soft-deleted tag does not count.
  `hasTests` is `testCount > 0`. A run that exists with nothing tagged
  yields `testCount: 0`.
- **R2** The system shall match the requirement key case-insensitively and
  return it upper-cased as `requirementKey`.
- **R3** If the upper-cased `key` does not match
  `integrations.JiraKeyPattern` (`^[A-Z][A-Z0-9]+-\d+$`, the same rule the
  coverage tree uses), the system shall return `400`.
- **R4** If the caller has no read access to `projectId` (and is not
  unrestricted), the system shall return `403` without querying. Access is
  checked before the key, so R4 (and an authorization failure under R5)
  takes precedence over R3.
- **R5** If the authorization lookup or the query fails, the system shall
  return `500`.
- **R6** The endpoint shall sit behind the same auth middleware as the
  other `/api/v2` routes.
- **R7** If the project has no non-deleted test run whose `run_id` is
  `runId`, the system shall return `404` with
  `{"error": "test run not found"}`. That covers an unknown id, a
  soft-deleted run, and a run that belongs to another project (`run_id` is
  globally unique, so the run is not this project's). R4 and R3 take
  precedence over R7. A `200` therefore always describes a run that exists,
  so a caller gating on `hasTests` cannot read a mistyped or foreign run id
  as "no tests".

## Design

- `GormTagRepository.CountJiraTaggedTestsInRun`: one statement that
  selects the run's row from `test_runs` with, as a scalar subquery, a
  `COUNT(DISTINCT spec_runs.id)` over the run's live suites and specs,
  matching a spec-level tag or a run-level tag via `EXISTS`. No row means
  the project has no such run and the method returns
  `tagsdomain.ErrTestRunNotFound`; a run with nothing tagged returns `0`.
- `integrations.CoverageService.CountJiraTaggedTestsInRun` passes through,
  error included; `JiraKeyPattern` is exported so the handler validates
  keys the same way.
- `internal/api/v2/requirement_tests_handler.go`: `RequirementTestsHandler` with a
  one-method `JiraTestLookup` interface (satisfied by
  `integrations.CoverageService`) and the shared `ProjectScoper`. It maps
  `tagsdomain.ErrTestRunNotFound` to `404`, the way `saved_view_handler.go`
  maps `domain.ErrNotFound`.
- `MountOptions.JiraTests` wires it in `MountV2`; `cmd/fern-platform/main.go`
  passes `domainFactory.GetCoverageService()`, which is always constructed
  and does not need `JIRA_ENCRYPTION_KEY` for this lookup.
- Access is project read (same as other v2 reads).
- `docs/api/v2-openapi.yaml` documents the route as
  `getTestRunRequirementTests` with the `TestRunRequirementTests` response
  schema and the shared `Error` schema
  for `400`/`401`/`403`/`404`/`500`. It states that `runId` is the
  client-supplied `run_id`, not the numeric `id` that v2 test-run nodes
  also expose.

## Tasks

- [x] T1 Repo method + service passthrough + SQLite repo tests (R1, R2, R7)
- [x] T2 Handler + interface + handler tests (R1–R5, R7)
- [x] T3 Mount in `MountV2` and `main.go` (R6)
- [ ] T4 End-to-end check against a running server
- [x] T5 Document the route in `docs/api/v2-openapi.yaml`
