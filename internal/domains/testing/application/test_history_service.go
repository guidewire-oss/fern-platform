package application

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/guidewire-oss/fern-platform/internal/domains/testing/domain"
)

const (
	// DefaultHistoryLimit is the number of runs returned when the caller
	// does not ask for a specific amount.
	DefaultHistoryLimit = 50
	// MaxHistoryLimit is the hard cap on runs returned in one call.
	MaxHistoryLimit = 200
	// DefaultMaxErrorChars is the default cut-off for an error message.
	DefaultMaxErrorChars = 500
	// DefaultMaxStackChars is the default cut-off for a stack trace.
	DefaultMaxStackChars = 2000

	maxSignatureChars = 200
)

// TestHistoryReader is the read-side dependency of TestHistoryService.
//
// FindSpecHistory returns the runs of one test newest first and honours
// query.Limit. Defined here, next to its consumer, so the service can be
// unit tested with a fake and without GORM.
type TestHistoryReader interface {
	FindSpecHistory(ctx context.Context, query domain.SpecHistoryQuery) ([]domain.SpecHistoryEntry, error)
}

// TestHistoryOptions tunes how much text a history response carries.
// A zero value in any field selects its default.
type TestHistoryOptions struct {
	MaxErrorChars int
	MaxStackChars int
}

// TestHistoryService builds the run-by-run history of a single test, with
// a summary an assistant can use to judge flakiness and failure causes.
type TestHistoryService struct {
	reader TestHistoryReader
	opts   TestHistoryOptions
}

// NewTestHistoryService wires a reader. Pass a zero TestHistoryOptions for
// the defaults.
func NewTestHistoryService(reader TestHistoryReader, opts TestHistoryOptions) *TestHistoryService {
	if opts.MaxErrorChars <= 0 {
		opts.MaxErrorChars = DefaultMaxErrorChars
	}
	if opts.MaxStackChars <= 0 {
		opts.MaxStackChars = DefaultMaxStackChars
	}
	return &TestHistoryService{reader: reader, opts: opts}
}

// HistoryRun is one run of the test as returned to the caller.
type HistoryRun struct {
	SpecRunID  uint      `json:"spec_run_id"`
	RunID      string    `json:"run_id,omitempty"`
	Suite      string    `json:"suite,omitempty"`
	Outcome    string    `json:"outcome"`
	StartedAt  time.Time `json:"started_at"`
	DurationMs int64     `json:"duration_ms"`
	Branch     string    `json:"branch,omitempty"`
	Commit     string    `json:"commit,omitempty"`
	Tags       []string  `json:"tags,omitempty"`
	Retries    int       `json:"retries,omitempty"` // retry count recorded for the run, when above zero
	Error      string    `json:"error,omitempty"`
	StackTrace string    `json:"stack_trace,omitempty"`
	// Truncated is true when Error or StackTrace was cut to the configured length.
	Truncated bool `json:"truncated,omitempty"`
}

// ErrorSignature groups failures whose messages are the same once volatile
// parts (IDs, numbers, timestamps, paths) are removed.
type ErrorSignature struct {
	Signature string    `json:"signature"`
	Count     int       `json:"count"`
	LastSeen  time.Time `json:"last_seen"`
}

// HistorySummary aggregates the returned runs.
type HistorySummary struct {
	Total   int `json:"total"`
	Passed  int `json:"passed"`
	Failed  int `json:"failed"`
	Skipped int `json:"skipped"`
	// Other counts runs whose status is neither passed, failed nor skipped.
	Other int `json:"other,omitempty"`
	// FailureRate is failed / (passed + failed). Skipped runs are left out.
	FailureRate float64 `json:"failure_rate"`
	// Flips counts changes between passed and failed from one run to the
	// next, oldest to newest. Skipped and other runs are ignored.
	Flips           int              `json:"flips"`
	ErrorSignatures []ErrorSignature `json:"error_signatures,omitempty"`
}

// TestHistory is the result of GetHistory. Runs are newest first.
type TestHistory struct {
	TestName string         `json:"test"`
	Runs     []HistoryRun   `json:"runs"`
	Summary  HistorySummary `json:"summary"`
	// HasMore is true when older runs exist beyond the returned limit.
	HasMore bool `json:"has_more,omitempty"`
}

// GetHistory returns the run history for the test named by query.
// query.Limit is clamped to [1, MaxHistoryLimit] and defaults to
// DefaultHistoryLimit.
func (s *TestHistoryService) GetHistory(ctx context.Context, query domain.SpecHistoryQuery) (*TestHistory, error) {
	if err := query.Validate(); err != nil {
		return nil, err
	}
	limit := query.Limit
	switch {
	case limit <= 0:
		limit = DefaultHistoryLimit
	case limit > MaxHistoryLimit:
		limit = MaxHistoryLimit
	}

	// Ask for one extra row so we can tell whether older runs exist.
	fetch := query
	fetch.Limit = limit + 1
	entries, err := s.reader.FindSpecHistory(ctx, fetch)
	if err != nil {
		return nil, fmt.Errorf("find spec history: %w", err)
	}

	hasMore := len(entries) > limit
	if hasMore {
		entries = entries[:limit]
	}

	runs := make([]HistoryRun, len(entries))
	for i, e := range entries {
		runs[i] = s.toRun(e)
	}

	history := &TestHistory{
		Runs:    runs,
		Summary: summarize(entries),
		HasMore: hasMore,
	}
	if len(entries) > 0 {
		history.TestName = entries[0].SpecName
	} else {
		history.TestName = s.resolveTestName(ctx, query)
	}
	return history, nil
}

// resolveTestName finds the test name when the filtered query matched no
// runs. A query by suite and spec name already carries it. A query by spec
// ID does not, so look the test up again without the Branch and Since
// filters, asking for a single row.
func (s *TestHistoryService) resolveTestName(ctx context.Context, query domain.SpecHistoryQuery) string {
	if query.SpecName != "" || query.SpecID == 0 {
		return query.SpecName
	}
	if query.Branch == "" && query.Since == nil {
		return ""
	}
	probe := query
	probe.Branch = ""
	probe.Since = nil
	probe.Limit = 1
	entries, err := s.reader.FindSpecHistory(ctx, probe)
	if err != nil || len(entries) == 0 {
		return ""
	}
	return entries[0].SpecName
}

func (s *TestHistoryService) toRun(e domain.SpecHistoryEntry) HistoryRun {
	msg, msgCut := truncateText(e.ErrorMessage, s.opts.MaxErrorChars)
	stack, stackCut := truncateText(e.StackTrace, s.opts.MaxStackChars)
	return HistoryRun{
		SpecRunID:  e.SpecRunID,
		RunID:      e.RunID,
		Suite:      e.SuiteName,
		Outcome:    normalizeOutcome(e.Status),
		StartedAt:  e.StartTime,
		DurationMs: e.Duration.Milliseconds(),
		Branch:     e.Branch,
		Commit:     e.Commit,
		Tags:       e.Tags,
		Retries:    e.RetryCount,
		Error:      msg,
		StackTrace: stack,
		Truncated:  msgCut || stackCut,
	}
}

// truncateText cuts s to at most max characters (not bytes) and reports
// whether it cut anything.
func truncateText(s string, max int) (string, bool) {
	if max <= 0 {
		return s, false
	}
	// Walk the string once and stop at the byte offset of rune number max,
	// so no copy of the whole text is made.
	n := 0
	for i := range s {
		if n == max {
			return s[:i], true
		}
		n++
	}
	return s, false
}

const (
	outcomePassed  = "passed"
	outcomeFailed  = "failed"
	outcomeSkipped = "skipped"
)

// normalizeOutcome maps the status strings that reporters write onto
// passed, failed or skipped. Anything else is returned lower-cased.
func normalizeOutcome(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "passed", "pass", "success", "succeeded":
		return outcomePassed
	case "failed", "fail", "failure", "error", "errored", "timedout", "timed_out":
		return outcomeFailed
	case "skipped", "skip", "pending", "ignored":
		return outcomeSkipped
	default:
		return strings.ToLower(strings.TrimSpace(status))
	}
}

// summarize aggregates entries that are ordered newest first.
func summarize(entries []domain.SpecHistoryEntry) HistorySummary {
	sum := HistorySummary{Total: len(entries)}
	type sig struct {
		count    int
		lastSeen time.Time
	}
	signatures := map[string]*sig{}

	// Walk oldest to newest so flips follow real time order.
	lastDecided := ""
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		switch outcome := normalizeOutcome(e.Status); outcome {
		case outcomePassed:
			sum.Passed++
			if lastDecided == outcomeFailed {
				sum.Flips++
			}
			lastDecided = outcomePassed
		case outcomeFailed:
			sum.Failed++
			if lastDecided == outcomePassed {
				sum.Flips++
			}
			lastDecided = outcomeFailed
			if key := NormalizeErrorSignature(e.ErrorMessage); key != "" {
				s, ok := signatures[key]
				if !ok {
					s = &sig{}
					signatures[key] = s
				}
				s.count++
				if e.StartTime.After(s.lastSeen) {
					s.lastSeen = e.StartTime
				}
			}
		case outcomeSkipped:
			sum.Skipped++
		default:
			sum.Other++
		}
	}

	if decided := sum.Passed + sum.Failed; decided > 0 {
		sum.FailureRate = float64(sum.Failed) / float64(decided)
	}

	for key, s := range signatures {
		sum.ErrorSignatures = append(sum.ErrorSignatures, ErrorSignature{Signature: key, Count: s.count, LastSeen: s.lastSeen})
	}
	sort.Slice(sum.ErrorSignatures, func(i, j int) bool {
		a, b := sum.ErrorSignatures[i], sum.ErrorSignatures[j]
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		return a.Signature < b.Signature
	})
	return sum
}

var (
	uuidPattern      = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)
	timestampPattern = regexp.MustCompile(`\b\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:?\d{2})?\b`)
	hexPattern       = regexp.MustCompile(`(?i)\b0x[0-9a-f]+\b`)
	pathPattern      = regexp.MustCompile(`(?:[A-Za-z]:)?(?:[/\\][\w.\-]+){2,}(?::\d+)*`)
	numberPattern    = regexp.MustCompile(`\d+(?:\.\d+)?`)
	spacePattern     = regexp.MustCompile(`\s+`)
)

// NormalizeErrorSignature reduces an error message to a stable signature so
// failures with the same cause group together. It keeps the first
// non-empty line, replaces UUIDs, timestamps, hex values, file paths and
// numbers with placeholders, collapses white space and caps the length.
// An empty message gives an empty signature.
func NormalizeErrorSignature(message string) string {
	line := ""
	for _, l := range strings.Split(message, "\n") {
		if trimmed := strings.TrimSpace(l); trimmed != "" {
			line = trimmed
			break
		}
	}
	if line == "" {
		return ""
	}
	line = uuidPattern.ReplaceAllString(line, "<uuid>")
	line = timestampPattern.ReplaceAllString(line, "<time>")
	line = hexPattern.ReplaceAllString(line, "<hex>")
	line = pathPattern.ReplaceAllString(line, "<path>")
	line = numberPattern.ReplaceAllString(line, "<n>")
	line = spacePattern.ReplaceAllString(line, " ")
	out, _ := truncateText(strings.TrimSpace(line), maxSignatureChars)
	return out
}
