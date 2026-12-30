package application

import (
	"context"

	"github.com/guidewire-oss/fern-platform/internal/domains/testing/domain"
)

// RunLister pages through filtered test runs. TestRunQueryRepo satisfies it.
type RunLister interface {
	Query(ctx context.Context, filter domain.TestRunFilter, page domain.PageArgs) (domain.TestRunPage, error)
}

// RunReader reads run summaries without loading individual tests.
type RunReader interface {
	// FindRunWithSuites returns the run and its suites, or
	// domain.ErrNotFound. The suites have no SpecRuns.
	FindRunWithSuites(ctx context.Context, runID string) (*domain.TestRun, error)
	// RecentActivity sums up the last `runs` runs of each project. Projects
	// without runs are absent from the result.
	RecentActivity(ctx context.Context, projectIDs []string, runs int) (map[string]domain.ProjectActivity, error)
}

// RunLookupService answers "what ran, and how did it go" questions. Unlike
// TestRunQueryService it computes no facets, which only the web UI needs.
//
// It does not check access; callers do.
type RunLookupService struct {
	lister RunLister
	reader RunReader
}

// NewRunLookupService wires the two read sides.
func NewRunLookupService(lister RunLister, reader RunReader) *RunLookupService {
	return &RunLookupService{lister: lister, reader: reader}
}

// ListRuns returns one page of runs, newest first.
func (s *RunLookupService) ListRuns(ctx context.Context, filter domain.TestRunFilter, page domain.PageArgs) (domain.TestRunPage, error) {
	return s.lister.Query(ctx, filter, page)
}

// GetRun returns a run and its suites, without individual tests.
func (s *RunLookupService) GetRun(ctx context.Context, runID string) (*domain.TestRun, error) {
	return s.reader.FindRunWithSuites(ctx, runID)
}

// RecentActivity sums up the last `runs` runs of each project.
func (s *RunLookupService) RecentActivity(ctx context.Context, projectIDs []string, runs int) (map[string]domain.ProjectActivity, error) {
	return s.reader.RecentActivity(ctx, projectIDs, runs)
}
