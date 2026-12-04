package domain

import (
	"fmt"
	"strings"
	"time"
)

// SpecHistoryQuery selects the run-by-run history of a single test.
//
// A test is identified either by SpecID (the ID of any one spec run of
// that test) or by SuiteName plus SpecName. The history then covers every
// run of that same suite and spec name inside the project.
type SpecHistoryQuery struct {
	ProjectID string
	SpecID    uint
	SuiteName string
	SpecName  string
	Branch    string     // optional: only runs on this branch
	Since     *time.Time // optional: only runs that started at or after this time
	Limit     int        // maximum rows to return; the repository treats 0 or less as no limit (the service always sets a positive value)
}

// Validate checks that the query names a project and identifies a test.
func (q SpecHistoryQuery) Validate() error {
	if strings.TrimSpace(q.ProjectID) == "" {
		return fmt.Errorf("%w: project is required", ErrInvalidSpecHistoryQuery)
	}
	if q.SpecID == 0 && (strings.TrimSpace(q.SuiteName) == "" || strings.TrimSpace(q.SpecName) == "") {
		return fmt.Errorf("%w: identify the test by spec ID or by suite and spec name", ErrInvalidSpecHistoryQuery)
	}
	return nil
}

// SpecHistoryEntry is one execution of a test, joined with the run it
// belonged to.
type SpecHistoryEntry struct {
	SpecRunID    uint
	RunID        string
	SuiteName    string
	SpecName     string
	Status       string
	StartTime    time.Time
	Duration     time.Duration
	Branch       string
	Commit       string
	Tags         []string
	RetryCount   int
	ErrorMessage string
	StackTrace   string
}
