package infrastructure

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/guidewire-oss/fern-platform/internal/domains/testing/domain"
	"github.com/guidewire-oss/fern-platform/pkg/database"
)

// RunLookupRepo reads run summaries without touching spec_runs, which holds
// most of the data.
type RunLookupRepo struct {
	db *gorm.DB
}

// NewRunLookupRepo builds the repo on an existing GORM handle.
func NewRunLookupRepo(db *gorm.DB) *RunLookupRepo {
	return &RunLookupRepo{db: db}
}

// FindRunWithSuites returns the run and its suites, most failures first, or
// domain.ErrNotFound.
func (r *RunLookupRepo) FindRunWithSuites(ctx context.Context, runID string) (*domain.TestRun, error) {
	var row database.TestRun
	err := r.db.WithContext(ctx).
		Preload("SuiteRuns", func(db *gorm.DB) *gorm.DB {
			return db.Order("suite_runs.failed_specs DESC, suite_runs.suite_name, suite_runs.id")
		}).
		Where("run_id = ?", runID).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find run with suites: %w", err)
	}

	run := toDomain(row)
	for _, s := range row.SuiteRuns {
		run.SuiteRuns = append(run.SuiteRuns, domain.SuiteRun{
			ID:           s.ID,
			TestRunID:    s.TestRunID,
			Name:         s.SuiteName,
			Status:       s.Status,
			StartTime:    s.StartTime,
			EndTime:      s.EndTime,
			TotalTests:   s.TotalSpecs,
			PassedTests:  s.PassedSpecs,
			FailedTests:  s.FailedSpecs,
			SkippedTests: s.SkippedSpecs,
			Duration:     time.Duration(s.Duration) * time.Millisecond,
		})
	}
	return run, nil
}

// RecentActivity sums up the last `runs` runs of each project.
//
// It asks for each project's newest rows separately, joined with UNION ALL,
// so each part reads only `runs` rows from the (project_id, start_time DESC)
// index. A window function would read every run of every project.
func (r *RunLookupRepo) RecentActivity(ctx context.Context, projectIDs []string, runs int) (map[string]domain.ProjectActivity, error) {
	out := make(map[string]domain.ProjectActivity, len(projectIDs))
	if len(projectIDs) == 0 || runs <= 0 {
		return out, nil
	}

	parts := make([]string, len(projectIDs))
	args := make([]any, 0, 2*len(projectIDs))
	for i, id := range projectIDs {
		parts[i] = `SELECT * FROM (
			SELECT project_id, start_time, total_tests, passed_tests
			FROM test_runs
			WHERE project_id = ? AND deleted_at IS NULL
			ORDER BY start_time DESC
			LIMIT ?
		) AS recent`
		args = append(args, id, runs)
	}

	var rows []struct {
		ProjectID   string
		StartTime   time.Time
		TotalTests  int
		PassedTests int
	}
	if err := r.db.WithContext(ctx).Raw(strings.Join(parts, " UNION ALL "), args...).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("recent activity: %w", err)
	}
	for _, row := range rows {
		a := out[row.ProjectID]
		if row.StartTime.After(a.LastRunAt) {
			a.LastRunAt = row.StartTime
		}
		a.Runs++
		a.TotalTests += row.TotalTests
		a.PassedTests += row.PassedTests
		out[row.ProjectID] = a
	}
	return out, nil
}
