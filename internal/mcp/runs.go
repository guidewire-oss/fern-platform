package mcp

import (
	"context"
	"errors"
	"strings"

	projectsDomain "github.com/guidewire-oss/fern-platform/internal/domains/projects/domain"
	testingDomain "github.com/guidewire-oss/fern-platform/internal/domains/testing/domain"
)

// RunLookup is the slice of the testing services that Caller needs.
// *testing/application.RunLookupService satisfies it.
type RunLookup interface {
	ListRuns(ctx context.Context, filter testingDomain.TestRunFilter, page testingDomain.PageArgs) (testingDomain.TestRunPage, error)
	GetRun(ctx context.Context, runID string) (*testingDomain.TestRun, error)
	RecentActivity(ctx context.Context, projectIDs []string, runs int) (map[string]testingDomain.ProjectActivity, error)
}

// ListRuns returns a page of one project's runs, newest first. It sets the
// filter's project fields, so the filter can't reach another project.
func (c *Caller) ListRuns(
	ctx context.Context,
	project *projectsDomain.Project,
	filter testingDomain.TestRunFilter,
	page testingDomain.PageArgs,
) (testingDomain.TestRunPage, error) {
	if !c.access.CanRead(project) {
		return testingDomain.TestRunPage{}, NotFound("project not found")
	}
	ids := []string{string(project.ProjectID())}
	filter.ProjectIDs, filter.AllowedProjectIDs = ids, ids
	return c.runs.ListRuns(ctx, filter, page)
}

// GetRun returns a run with its suites, and the project it belongs to. A run
// in a project the caller can't read is treated as if it didn't exist.
func (c *Caller) GetRun(ctx context.Context, runID string) (*testingDomain.TestRun, *projectsDomain.Project, error) {
	runID = strings.TrimSpace(runID)
	if runID == "" {
		return nil, nil, InvalidArgument("run_id is required")
	}
	missing := NotFound("no test run with ID %q", runID)

	run, err := c.runs.GetRun(ctx, runID)
	if errors.Is(err, testingDomain.ErrNotFound) {
		return nil, nil, missing
	}
	if err != nil {
		return nil, nil, err
	}
	project, err := c.projects.GetProject(ctx, projectsDomain.ProjectID(run.ProjectID))
	if errors.Is(err, projectsDomain.ErrProjectNotFound) {
		return nil, nil, missing
	}
	if err != nil {
		return nil, nil, err
	}
	if !c.access.CanRead(project) {
		return nil, nil, missing
	}
	return run, project, nil
}

// RecentActivity sums up the last `runs` runs of each project, by project ID.
// Projects the caller can't read, or without runs, are left out.
func (c *Caller) RecentActivity(ctx context.Context, projects []*projectsDomain.Project, runs int) (map[string]testingDomain.ProjectActivity, error) {
	ids := make([]string, 0, len(projects))
	for _, p := range projects {
		if c.access.CanRead(p) {
			ids = append(ids, string(p.ProjectID()))
		}
	}
	return c.runs.RecentActivity(ctx, ids, runs)
}
