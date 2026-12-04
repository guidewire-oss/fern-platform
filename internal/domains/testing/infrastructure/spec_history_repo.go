package infrastructure

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/guidewire-oss/fern-platform/internal/domains/testing/domain"
	"github.com/guidewire-oss/fern-platform/pkg/database"
)

// SpecHistoryRepo reads the run-by-run history of a single test from
// spec_runs, joined to the suite run and test run that hold it.
type SpecHistoryRepo struct {
	db *gorm.DB
}

// NewSpecHistoryRepo builds a history reader on an existing GORM handle.
func NewSpecHistoryRepo(db *gorm.DB) *SpecHistoryRepo {
	return &SpecHistoryRepo{db: db}
}

type specHistoryRow struct {
	SpecRunID    uint
	RunID        string
	SuiteName    string
	SpecName     string
	Status       string
	StartTime    time.Time
	DurationMs   int64
	RetryCount   int
	ErrorMessage string
	StackTrace   string
	Branch       string
	CommitSHA    string
}

// FindSpecHistory returns the runs of one test, newest first.
//
// When query.SpecID is set, the test is the suite and spec name of that
// spec run (it must belong to query.ProjectID, else domain.ErrNotFound).
// Otherwise the test is query.SuiteName plus query.SpecName. Tags are
// loaded for the returned rows in one extra batched query.
func (r *SpecHistoryRepo) FindSpecHistory(ctx context.Context, query domain.SpecHistoryQuery) ([]domain.SpecHistoryEntry, error) {
	if err := query.Validate(); err != nil {
		return nil, err
	}

	suiteName, specName := query.SuiteName, query.SpecName
	if query.SpecID != 0 {
		var ident struct {
			SuiteName string
			SpecName  string
		}
		res := r.db.WithContext(ctx).
			Table("spec_runs").
			Select("suite_runs.suite_name AS suite_name, spec_runs.spec_name AS spec_name").
			Joins("JOIN suite_runs ON suite_runs.id = spec_runs.suite_run_id AND suite_runs.deleted_at IS NULL").
			Joins("JOIN test_runs ON test_runs.id = suite_runs.test_run_id AND test_runs.deleted_at IS NULL").
			Where("spec_runs.id = ? AND spec_runs.deleted_at IS NULL", query.SpecID).
			Where("test_runs.project_id = ?", query.ProjectID).
			Limit(1).
			Scan(&ident)
		if res.Error != nil {
			return nil, fmt.Errorf("resolve spec %d: %w", query.SpecID, res.Error)
		}
		if res.RowsAffected == 0 {
			return nil, domain.ErrNotFound
		}
		suiteName, specName = ident.SuiteName, ident.SpecName
	}

	q := r.db.WithContext(ctx).
		Table("spec_runs").
		Select("spec_runs.id AS spec_run_id, test_runs.run_id AS run_id, suite_runs.suite_name AS suite_name, "+
			"spec_runs.spec_name AS spec_name, spec_runs.status AS status, spec_runs.start_time AS start_time, "+
			"spec_runs.duration_ms AS duration_ms, spec_runs.retry_count AS retry_count, "+
			"spec_runs.error_message AS error_message, spec_runs.stack_trace AS stack_trace, "+
			"test_runs.branch AS branch, test_runs.commit_sha AS commit_sha").
		Joins("JOIN suite_runs ON suite_runs.id = spec_runs.suite_run_id AND suite_runs.deleted_at IS NULL").
		Joins("JOIN test_runs ON test_runs.id = suite_runs.test_run_id AND test_runs.deleted_at IS NULL").
		Where("spec_runs.deleted_at IS NULL").
		Where("test_runs.project_id = ?", query.ProjectID).
		Where("suite_runs.suite_name = ? AND spec_runs.spec_name = ?", suiteName, specName)
	if query.Branch != "" {
		q = q.Where("test_runs.branch = ?", query.Branch)
	}
	if query.Since != nil {
		q = q.Where("spec_runs.start_time >= ?", *query.Since)
	}
	q = q.Order("spec_runs.start_time DESC, spec_runs.id DESC")
	if query.Limit > 0 {
		q = q.Limit(query.Limit)
	}

	var rows []specHistoryRow
	if err := q.Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("find spec history: %w", err)
	}

	tags, err := r.tagsBySpecRun(ctx, rows)
	if err != nil {
		return nil, err
	}

	entries := make([]domain.SpecHistoryEntry, len(rows))
	for i, row := range rows {
		entries[i] = domain.SpecHistoryEntry{
			SpecRunID:    row.SpecRunID,
			RunID:        row.RunID,
			SuiteName:    row.SuiteName,
			SpecName:     row.SpecName,
			Status:       row.Status,
			StartTime:    row.StartTime,
			Duration:     time.Duration(row.DurationMs) * time.Millisecond,
			Branch:       row.Branch,
			Commit:       row.CommitSHA,
			Tags:         tags[row.SpecRunID],
			RetryCount:   row.RetryCount,
			ErrorMessage: row.ErrorMessage,
			StackTrace:   row.StackTrace,
		}
	}
	return entries, nil
}

// tagsBySpecRun loads tag names for the given rows with one query.
func (r *SpecHistoryRepo) tagsBySpecRun(ctx context.Context, rows []specHistoryRow) (map[uint][]string, error) {
	out := map[uint][]string{}
	if len(rows) == 0 {
		return out, nil
	}
	ids := make([]uint, len(rows))
	for i, row := range rows {
		ids[i] = row.SpecRunID
	}

	var tagRows []struct {
		SpecRunID uint
		Name      string
	}
	err := r.db.WithContext(ctx).
		Model(&database.Tag{}).
		Select("spec_run_tags.spec_run_id AS spec_run_id, tags.name AS name").
		Joins("JOIN spec_run_tags ON spec_run_tags.tag_id = tags.id").
		Where("spec_run_tags.spec_run_id IN ?", ids).
		Order("tags.name ASC").
		Scan(&tagRows).Error
	if err != nil {
		return nil, fmt.Errorf("load spec history tags: %w", err)
	}
	for _, t := range tagRows {
		out[t.SpecRunID] = append(out[t.SpecRunID], t.Name)
	}
	return out, nil
}
