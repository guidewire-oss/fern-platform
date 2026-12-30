package domain

import (
	"errors"
	"time"
)

// ErrInvalidCursor is returned when a page cursor can't be decoded.
var ErrInvalidCursor = errors.New("invalid cursor")

// RunOutcome is how a test run ended, whatever status its reporter stored.
// A passing run is usually stored as "completed", so the raw status can't
// tell a reader, or a filter, which runs passed.
type RunOutcome string

const (
	OutcomePassed  RunOutcome = "passed"
	OutcomeFailed  RunOutcome = "failed"
	OutcomeRunning RunOutcome = "running"

	// outcomeCompleted is a run that finished without running any tests. It
	// isn't a pass, and can't be filtered for.
	outcomeCompleted RunOutcome = "completed"
)

// Stored statuses behind each outcome.
var (
	PassedStatuses  = []string{"completed", "passed"}
	FailedStatuses  = []string{"failed", "error"}
	RunningStatuses = []string{"running"}
)

// Outcome classifies the run. "Passed" has the same meaning as
// PassedRunCaseSQL, which the pass rates in the UI use. A run that fits none
// of the outcomes, such as a cancelled one, keeps its stored status.
func (r *TestRun) Outcome() RunOutcome {
	switch {
	case contains(FailedStatuses, r.Status) || r.FailedTests > 0:
		return OutcomeFailed
	case contains(RunningStatuses, r.Status):
		return OutcomeRunning
	case contains(PassedStatuses, r.Status):
		if r.TotalTests == 0 {
			return outcomeCompleted
		}
		return OutcomePassed
	}
	return RunOutcome(r.Status)
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// ProjectActivity sums up a project's most recent runs.
type ProjectActivity struct {
	LastRunAt   time.Time
	Runs        int
	TotalTests  int
	PassedTests int
}
