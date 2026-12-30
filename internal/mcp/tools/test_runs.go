package tools

import (
	"context"
	"math"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	testingDomain "github.com/guidewire-oss/fern-platform/internal/domains/testing/domain"
	"github.com/guidewire-oss/fern-platform/internal/mcp"
)

// Counts are the test counts of a run or a suite. Zeros are kept: "failed: 0"
// is information.
type Counts struct {
	Total   int `json:"total"`
	Passed  int `json:"passed"`
	Failed  int `json:"failed"`
	Skipped int `json:"skipped"`
}

// RunSummary describes one test run.
type RunSummary struct {
	RunID       string `json:"run_id"`
	Status      string `json:"status" jsonschema:"passed, failed or running; completed means it finished without running any tests; anything else is the status the reporter stored"`
	Branch      string `json:"branch,omitempty"`
	Commit      string `json:"commit,omitempty"`
	Environment string `json:"environment,omitempty"`
	StartedAt   string `json:"started_at"`
	DurationMs  int64  `json:"duration_ms"`
	Counts
}

// ListTestRunsInput is the input of list_test_runs.
type ListTestRunsInput struct {
	Project string `json:"project" jsonschema:"project ID or name"`
	Branch  string `json:"branch,omitempty" jsonschema:"exact branch name"`
	Status  string `json:"status,omitempty" jsonschema:"passed, failed or running"`
	Tag     string `json:"tag,omitempty" jsonschema:"only runs with a suite carrying this tag; exact tag name"`
	Since   string `json:"since,omitempty" jsonschema:"earliest start, as a date (2026-01-31) or RFC 3339 time; dates are UTC"`
	Until   string `json:"until,omitempty" jsonschema:"latest start, as a date (the whole day is included) or RFC 3339 time"`
	mcp.PageInput
}

// ListTestRunsOutput is the result of list_test_runs.
type ListTestRunsOutput struct {
	ProjectID string `json:"project_id"`
	Total     *int64 `json:"total,omitempty" jsonschema:"runs matching the filters, across all pages"`
	mcp.Page[RunSummary]
}

// ListTestRuns is the list_test_runs tool.
func ListTestRuns() mcp.Tool {
	const name = "list_test_runs"
	return mcp.Tool{
		Name: name,
		Register: func(env *mcp.Env) {
			mcp.AddTool(env, &sdk.Tool{
				Name: name,
				Description: "List a project's test runs, newest first, with pass and fail counts. " +
					"Use this to see what ran, to find the latest run or the last failing one, or to get " +
					"a run_id for get_test_run. There is no default time range, so set since for " +
					"questions like \"this week\".",
				Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
			}, listTestRuns)
		},
	}
}

func listTestRuns(ctx context.Context, caller *mcp.Caller, in ListTestRunsInput) (ListTestRunsOutput, error) {
	var none ListTestRunsOutput
	filter, err := runFilter(in)
	if err != nil {
		return none, err
	}
	after, limit, err := mcp.ResolveKeyset(in.PageInput)
	if err != nil {
		return none, err
	}
	project, err := caller.ResolveProject(ctx, in.Project)
	if err != nil {
		return none, err
	}
	res, err := caller.ListRuns(ctx, project, filter, testingDomain.PageArgs{First: limit, After: after})
	if err != nil {
		return none, err
	}

	rows := make([]RunSummary, len(res.Edges))
	cursors := make([]string, len(res.Edges))
	for i, e := range res.Edges {
		rows[i], cursors[i] = summarize(e.Node), e.Cursor
	}
	out := ListTestRunsOutput{
		ProjectID: string(project.ProjectID()),
		Page:      mcp.BuildKeysetPage(rows, cursors, res.PageInfo.HasNextPage),
	}
	if !res.TotalCountIsEstimate {
		out.Total = &res.TotalCount
	}
	return out, nil
}

func runFilter(in ListTestRunsInput) (testingDomain.TestRunFilter, error) {
	var f testingDomain.TestRunFilter
	if branch := strings.TrimSpace(in.Branch); branch != "" {
		f.Branches = []string{branch}
	}
	if tag := strings.TrimSpace(in.Tag); tag != "" {
		// Fern stores tags in lower case, but older rows kept their case.
		f.Tags = []string{tag, strings.ToLower(tag)}
	}
	switch outcome := testingDomain.RunOutcome(strings.ToLower(strings.TrimSpace(in.Status))); outcome {
	case "", testingDomain.OutcomePassed, testingDomain.OutcomeFailed, testingDomain.OutcomeRunning:
		f.Outcome = outcome
	default:
		return f, mcp.InvalidArgument("status must be passed, failed or running, not %q", in.Status)
	}

	since, err := parseTime("since", in.Since, false)
	if err != nil {
		return f, err
	}
	until, err := parseTime("until", in.Until, true)
	if err != nil {
		return f, err
	}
	if since != nil && until != nil && until.Before(*since) {
		return f, mcp.InvalidArgument("until is before since")
	}
	if since != nil || until != nil {
		f.StartedAt = &testingDomain.DateTimeRange{Gte: since, Lte: until}
	}
	return f, nil
}

// GetTestRunInput is the input of get_test_run.
type GetTestRunInput struct {
	RunID string `json:"run_id" jsonschema:"run_id from list_test_runs"`
}

// SuiteSummary describes one suite of a run.
type SuiteSummary struct {
	Name       string `json:"name"`
	DurationMs int64  `json:"duration_ms"`
	Counts
}

// GetTestRunOutput is the result of get_test_run.
type GetTestRunOutput struct {
	ProjectID   string `json:"project_id"`
	ProjectName string `json:"project_name"`
	RunSummary
	Suites     []SuiteSummary `json:"suites" jsonschema:"suites with the most failures first"`
	SuiteCount int            `json:"suite_count"`
	Truncated  bool           `json:"truncated,omitempty" jsonschema:"true if suites was cut to fit the size limit; those left out have the fewest failures"`
}

// GetTestRun is the get_test_run tool.
func GetTestRun() mcp.Tool {
	const name = "get_test_run"
	return mcp.Tool{
		Name: name,
		Register: func(env *mcp.Env) {
			mcp.AddTool(env, &sdk.Tool{
				Name: name,
				Description: "Get one test run: its outcome, counts, branch, commit and a breakdown by suite. " +
					"Use this after list_test_runs to see which suites failed in a run. " +
					"It does not list individual tests or error messages.",
				Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
			}, getTestRun)
		},
	}
}

func getTestRun(ctx context.Context, caller *mcp.Caller, in GetTestRunInput) (GetTestRunOutput, error) {
	run, project, err := caller.GetRun(ctx, in.RunID)
	if err != nil {
		return GetTestRunOutput{}, err
	}
	suites := make([]SuiteSummary, len(run.SuiteRuns))
	for i, s := range run.SuiteRuns {
		suites[i] = SuiteSummary{
			Name:       s.Name,
			DurationMs: s.Duration.Milliseconds(),
			Counts:     Counts{Total: s.TotalTests, Passed: s.PassedTests, Failed: s.FailedTests, Skipped: s.SkippedTests},
		}
	}
	kept, truncated := mcp.CapItems(suites)
	return GetTestRunOutput{
		ProjectID:   string(project.ProjectID()),
		ProjectName: project.Name(),
		RunSummary:  summarize(run),
		Suites:      kept,
		SuiteCount:  len(suites),
		Truncated:   truncated,
	}, nil
}

func summarize(r *testingDomain.TestRun) RunSummary {
	return RunSummary{
		RunID:       r.RunID,
		Status:      string(r.Outcome()),
		Branch:      r.Branch,
		Commit:      r.GitCommit,
		Environment: r.Environment,
		StartedAt:   formatTime(r.StartTime),
		DurationMs:  r.Duration.Milliseconds(),
		Counts:      Counts{Total: r.TotalTests, Passed: r.PassedTests, Failed: r.FailedTests, Skipped: r.SkippedTests},
	}
}

func formatTime(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// parseTime reads a date or an RFC 3339 time. A date means the start of that
// day in UTC, or its last instant when endOfDay is set.
func parseTime(field, s string, endOfDay bool) (*time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	if t, err := time.Parse(time.DateOnly, s); err == nil {
		if endOfDay {
			t = t.AddDate(0, 0, 1).Add(-time.Microsecond)
		}
		return &t, nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return nil, mcp.InvalidArgument("%s must be a date like 2026-01-31 or an RFC 3339 time, not %q", field, s)
	}
	return &t, nil
}

// passRate is passed/total to three decimals, or nil when nothing ran.
func passRate(passed, total int) *float64 {
	if total == 0 {
		return nil
	}
	rate := math.Round(float64(passed)/float64(total)*1000) / 1000
	return &rate
}
