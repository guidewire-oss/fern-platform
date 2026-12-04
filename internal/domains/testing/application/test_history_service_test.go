package application_test

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/guidewire-oss/fern-platform/internal/domains/testing/application"
	"github.com/guidewire-oss/fern-platform/internal/domains/testing/domain"
)

type stubHistoryReader struct {
	entries []domain.SpecHistoryEntry
	err     error
	got     domain.SpecHistoryQuery
	calls   int
}

func (s *stubHistoryReader) FindSpecHistory(_ context.Context, q domain.SpecHistoryQuery) ([]domain.SpecHistoryEntry, error) {
	s.calls++
	s.got = q
	if s.err != nil {
		return nil, s.err
	}
	n := len(s.entries)
	if q.Limit > 0 && q.Limit < n {
		n = q.Limit
	}
	return s.entries[:n], nil
}

var historyBase = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

// flakyFixture builds a deterministic history, newest first, for the
// oldest-to-newest sequence given (p = passed, f = failed, s = skipped).
func flakyFixture(sequence string, errs map[int]string) []domain.SpecHistoryEntry {
	entries := make([]domain.SpecHistoryEntry, len(sequence))
	for i, c := range sequence {
		status, ok := map[rune]string{'p': "passed", 'f': "failed", 's': "skipped"}[c]
		if !ok {
			panic(fmt.Sprintf("flakyFixture: unknown status character %q (use p, f or s)", c))
		}
		entries[len(sequence)-1-i] = domain.SpecHistoryEntry{
			SpecRunID:    uint(i + 1),
			SuiteName:    "checkout",
			SpecName:     "pays with a saved card",
			Status:       status,
			StartTime:    historyBase.Add(time.Duration(i) * time.Hour),
			Duration:     1500 * time.Millisecond,
			Branch:       "main",
			Commit:       "abc123",
			ErrorMessage: errs[i],
		}
	}
	return entries
}

func TestGetHistory_FlakyFixtureSummary(t *testing.T) {
	// oldest -> newest: P F P F P
	reader := &stubHistoryReader{entries: flakyFixture("pfpfp", map[int]string{
		1: "timeout after 30s waiting for element #1042",
		3: "timeout after 45s waiting for element #7",
	})}
	svc := application.NewTestHistoryService(reader, application.TestHistoryOptions{})

	h, err := svc.GetHistory(context.Background(), domain.SpecHistoryQuery{ProjectID: "p1", SuiteName: "checkout", SpecName: "pays with a saved card"})
	if err != nil {
		t.Fatalf("GetHistory: %v", err)
	}

	s := h.Summary
	if s.Total != 5 || s.Passed != 3 || s.Failed != 2 || s.Skipped != 0 {
		t.Fatalf("counts = %+v", s)
	}
	if s.Flips != 4 {
		t.Fatalf("flips = %d, want 4", s.Flips)
	}
	if got, want := s.FailureRate, 0.4; got != want {
		t.Fatalf("failure rate = %v, want %v", got, want)
	}
	if len(s.ErrorSignatures) != 1 || s.ErrorSignatures[0].Count != 2 {
		t.Fatalf("signatures = %+v, want one signature with count 2", s.ErrorSignatures)
	}
	if want := "timeout after <n>s waiting for element #<n>"; s.ErrorSignatures[0].Signature != want {
		t.Fatalf("signature = %q, want %q", s.ErrorSignatures[0].Signature, want)
	}
	if !s.ErrorSignatures[0].LastSeen.Equal(historyBase.Add(3 * time.Hour)) {
		t.Fatalf("last seen = %v", s.ErrorSignatures[0].LastSeen)
	}
	if h.Runs[0].StartedAt.Before(h.Runs[len(h.Runs)-1].StartedAt) {
		t.Fatalf("runs should be newest first")
	}
	if h.HasMore {
		t.Fatalf("HasMore should be false")
	}
	if h.TestName != "pays with a saved card" {
		t.Fatalf("test name = %q", h.TestName)
	}
}

func TestGetHistory_SkippedRunsDoNotCountAsFlips(t *testing.T) {
	reader := &stubHistoryReader{entries: flakyFixture("pspf", nil)}
	svc := application.NewTestHistoryService(reader, application.TestHistoryOptions{})

	h, err := svc.GetHistory(context.Background(), domain.SpecHistoryQuery{ProjectID: "p1", SpecID: 9})
	if err != nil {
		t.Fatalf("GetHistory: %v", err)
	}
	if h.Summary.Skipped != 1 || h.Summary.Flips != 1 {
		t.Fatalf("summary = %+v, want 1 skipped and 1 flip", h.Summary)
	}
	if h.Summary.FailureRate != 1.0/3.0 {
		t.Fatalf("failure rate = %v, want 1/3", h.Summary.FailureRate)
	}
}

func TestGetHistory_StablePassingTestHasNoFlips(t *testing.T) {
	reader := &stubHistoryReader{entries: flakyFixture("pppp", nil)}
	svc := application.NewTestHistoryService(reader, application.TestHistoryOptions{})

	h, err := svc.GetHistory(context.Background(), domain.SpecHistoryQuery{ProjectID: "p1", SpecID: 1})
	if err != nil {
		t.Fatalf("GetHistory: %v", err)
	}
	if h.Summary.Flips != 0 || h.Summary.FailureRate != 0 || len(h.Summary.ErrorSignatures) != 0 {
		t.Fatalf("summary = %+v", h.Summary)
	}
}

func TestGetHistory_LimitDefaultsClampsAndDetectsMore(t *testing.T) {
	seq := strings.Repeat("p", 300)
	reader := &stubHistoryReader{entries: flakyFixture(seq, nil)}
	svc := application.NewTestHistoryService(reader, application.TestHistoryOptions{})
	q := domain.SpecHistoryQuery{ProjectID: "p1", SpecID: 1}

	h, err := svc.GetHistory(context.Background(), q)
	if err != nil {
		t.Fatalf("GetHistory: %v", err)
	}
	if len(h.Runs) != application.DefaultHistoryLimit || !h.HasMore {
		t.Fatalf("default: runs=%d hasMore=%v", len(h.Runs), h.HasMore)
	}
	if reader.got.Limit != application.DefaultHistoryLimit+1 {
		t.Fatalf("reader limit = %d, want default+1", reader.got.Limit)
	}

	q.Limit = 10_000
	h, err = svc.GetHistory(context.Background(), q)
	if err != nil {
		t.Fatalf("GetHistory: %v", err)
	}
	if len(h.Runs) != application.MaxHistoryLimit || !h.HasMore {
		t.Fatalf("clamped: runs=%d hasMore=%v", len(h.Runs), h.HasMore)
	}
}

func TestGetHistory_TruncatesLongErrorsAndStacks(t *testing.T) {
	entries := flakyFixture("f", nil)
	entries[0].ErrorMessage = strings.Repeat("é", 50) // multi-byte on purpose
	entries[0].StackTrace = strings.Repeat("x", 300)
	svc := application.NewTestHistoryService(&stubHistoryReader{entries: entries}, application.TestHistoryOptions{MaxErrorChars: 20, MaxStackChars: 100})

	h, err := svc.GetHistory(context.Background(), domain.SpecHistoryQuery{ProjectID: "p1", SpecID: 1})
	if err != nil {
		t.Fatalf("GetHistory: %v", err)
	}
	run := h.Runs[0]
	if !run.Truncated {
		t.Fatalf("Truncated should be set")
	}
	if got := len([]rune(run.Error)); got != 20 {
		t.Fatalf("error length = %d runes, want 20", got)
	}
	if len(run.StackTrace) != 100 {
		t.Fatalf("stack length = %d, want 100", len(run.StackTrace))
	}
}

func TestGetHistory_ShortTextIsNotMarkedTruncated(t *testing.T) {
	entries := flakyFixture("f", map[int]string{0: "boom"})
	svc := application.NewTestHistoryService(&stubHistoryReader{entries: entries}, application.TestHistoryOptions{})

	h, _ := svc.GetHistory(context.Background(), domain.SpecHistoryQuery{ProjectID: "p1", SpecID: 1})
	if h.Runs[0].Truncated || h.Runs[0].Error != "boom" {
		t.Fatalf("run = %+v", h.Runs[0])
	}
}

func TestGetHistory_RejectsQueriesThatDoNotIdentifyATest(t *testing.T) {
	cases := map[string]domain.SpecHistoryQuery{
		"no project":         {SpecID: 1},
		"no test":            {ProjectID: "p1"},
		"suite without spec": {ProjectID: "p1", SuiteName: "checkout"},
		"spec without suite": {ProjectID: "p1", SpecName: "pays"},
		"blank names":        {ProjectID: "p1", SuiteName: " ", SpecName: " "},
		"blank project":      {ProjectID: "  ", SpecID: 1},
	}
	for name, q := range cases {
		t.Run(name, func(t *testing.T) {
			reader := &stubHistoryReader{}
			svc := application.NewTestHistoryService(reader, application.TestHistoryOptions{})
			_, err := svc.GetHistory(context.Background(), q)
			if !errors.Is(err, domain.ErrInvalidSpecHistoryQuery) {
				t.Fatalf("err = %v, want ErrInvalidSpecHistoryQuery", err)
			}
			if reader.calls != 0 {
				t.Fatalf("reader should not be called for an invalid query")
			}
		})
	}
}

func TestGetHistory_WrapsReaderErrors(t *testing.T) {
	boom := errors.New("db down")
	svc := application.NewTestHistoryService(&stubHistoryReader{err: boom}, application.TestHistoryOptions{})
	_, err := svc.GetHistory(context.Background(), domain.SpecHistoryQuery{ProjectID: "p1", SpecID: 1})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want wrapped %v", err, boom)
	}
}

func TestGetHistory_NoRunsEchoesRequestedName(t *testing.T) {
	svc := application.NewTestHistoryService(&stubHistoryReader{}, application.TestHistoryOptions{})
	h, err := svc.GetHistory(context.Background(), domain.SpecHistoryQuery{ProjectID: "p1", SuiteName: "s", SpecName: "never ran"})
	if err != nil {
		t.Fatalf("GetHistory: %v", err)
	}
	if h.TestName != "never ran" || h.Summary.Total != 0 || len(h.Runs) != 0 {
		t.Fatalf("history = %+v", h)
	}
}

func TestNormalizeErrorSignature(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"empty", "", ""},
		{"blank lines", "\n  \n", ""},
		{"first line only", "boom\nsecond line", "boom"},
		{"numbers", "expected 3 items, got 17", "expected <n> items, got <n>"},
		{"uuid", "order 3f2b1c9e-1a2b-4c3d-8e9f-0123456789ab not found", "order <uuid> not found"},
		{"timestamp", "token expired at 2026-12-01T10:15:30Z", "token expired at <time>"},
		{"hex", "nil deref at 0xc000123abc", "nil deref at <hex>"},
		{"unix path", "open /tmp/build-42/out.log: no such file", "open <path>: no such file"},
		{"path with line", "failed in /app/src/pay.go:88", "failed in <path>"},
		{"white space", "too   many\t spaces", "too many spaces"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := application.NormalizeErrorSignature(c.in); got != c.want {
				t.Fatalf("NormalizeErrorSignature(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

func TestNormalizeErrorSignature_CapsLength(t *testing.T) {
	got := application.NormalizeErrorSignature(strings.Repeat("a", 1000))
	if len([]rune(got)) != 200 {
		t.Fatalf("length = %d, want 200", len([]rune(got)))
	}
}

func TestNormalizeErrorSignature_SameCauseGroupsTogether(t *testing.T) {
	a := application.NormalizeErrorSignature("connect to 10.0.0.5:5432 failed after 3 retries")
	b := application.NormalizeErrorSignature("connect to 10.0.0.9:5432 failed after 5 retries")
	if a != b {
		t.Fatalf("signatures differ: %q vs %q", a, b)
	}
}

func TestGetHistory_LimitBoundaries(t *testing.T) {
	cases := []struct {
		name       string
		rows       int
		limit      int
		wantRuns   int
		wantMore   bool
		wantReader int
	}{
		{"exactly limit rows has no more", 5, 5, 5, false, 6},
		{"one over limit has more", 6, 5, 5, true, 6},
		{"zero limit uses default", 3, 0, 3, false, application.DefaultHistoryLimit + 1},
		{"negative limit uses default", 3, -4, 3, false, application.DefaultHistoryLimit + 1},
		{"exactly max limit has no more", application.MaxHistoryLimit, application.MaxHistoryLimit, application.MaxHistoryLimit, false, application.MaxHistoryLimit + 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			reader := &stubHistoryReader{entries: flakyFixture(strings.Repeat("p", c.rows), nil)}
			svc := application.NewTestHistoryService(reader, application.TestHistoryOptions{})
			h, err := svc.GetHistory(context.Background(), domain.SpecHistoryQuery{ProjectID: "p1", SpecID: 1, Limit: c.limit})
			if err != nil {
				t.Fatalf("GetHistory: %v", err)
			}
			if len(h.Runs) != c.wantRuns || h.HasMore != c.wantMore {
				t.Fatalf("runs=%d hasMore=%v, want runs=%d hasMore=%v", len(h.Runs), h.HasMore, c.wantRuns, c.wantMore)
			}
			if reader.got.Limit != c.wantReader {
				t.Fatalf("reader limit = %d, want %d", reader.got.Limit, c.wantReader)
			}
		})
	}
}

func TestGetHistory_ErrorSignaturesSortByCountThenSignature(t *testing.T) {
	// oldest -> newest: two "zeta", two "alpha", one "mid" (counts 2, 2, 1).
	reader := &stubHistoryReader{entries: flakyFixture("fffff", map[int]string{
		0: "zeta broke",
		1: "alpha broke",
		2: "mid broke",
		3: "zeta broke",
		4: "alpha broke",
	})}
	svc := application.NewTestHistoryService(reader, application.TestHistoryOptions{})
	h, err := svc.GetHistory(context.Background(), domain.SpecHistoryQuery{ProjectID: "p1", SpecID: 1})
	if err != nil {
		t.Fatalf("GetHistory: %v", err)
	}
	sigs := h.Summary.ErrorSignatures
	got := make([]string, len(sigs))
	for i, s := range sigs {
		got[i] = fmt.Sprintf("%s=%d", s.Signature, s.Count)
	}
	want := []string{"alpha broke=2", "zeta broke=2", "mid broke=1"}
	if !sort.StringsAreSorted(got[:2]) || strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("signatures = %v, want %v", got, want)
	}
}

func TestGetHistory_OutcomeAliases(t *testing.T) {
	cases := []struct {
		status  string
		outcome string
	}{
		{"passed", "passed"}, {"PASS", "passed"}, {" success ", "passed"}, {"succeeded", "passed"},
		{"failed", "failed"}, {"fail", "failed"}, {"failure", "failed"}, {"error", "failed"},
		{"errored", "failed"}, {"timedOut", "failed"}, {"timed_out", "failed"},
		{"skipped", "skipped"}, {"skip", "skipped"}, {"pending", "skipped"}, {"Ignored", "skipped"},
		{"Flaky", "flaky"}, {"", ""},
	}
	for _, c := range cases {
		t.Run(c.status, func(t *testing.T) {
			entries := flakyFixture("p", nil)
			entries[0].Status = c.status
			svc := application.NewTestHistoryService(&stubHistoryReader{entries: entries}, application.TestHistoryOptions{})
			h, err := svc.GetHistory(context.Background(), domain.SpecHistoryQuery{ProjectID: "p1", SpecID: 1})
			if err != nil {
				t.Fatalf("GetHistory: %v", err)
			}
			if h.Runs[0].Outcome != c.outcome {
				t.Fatalf("outcome(%q) = %q, want %q", c.status, h.Runs[0].Outcome, c.outcome)
			}
			wantOther := 0
			if c.outcome != "passed" && c.outcome != "failed" && c.outcome != "skipped" {
				wantOther = 1
			}
			if h.Summary.Other != wantOther {
				t.Fatalf("Other = %d, want %d", h.Summary.Other, wantOther)
			}
		})
	}
}

func TestFlakyFixture_PanicsOnUnknownCharacter(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatalf("expected a panic for an unknown status character")
		}
	}()
	flakyFixture("px", nil)
}

// nameOnlyWhenUnfiltered returns a run only when no Branch or Since filter
// is set, like a real repository whose filters match nothing.
type nameOnlyWhenUnfiltered struct {
	entry domain.SpecHistoryEntry
	calls []domain.SpecHistoryQuery
}

func (r *nameOnlyWhenUnfiltered) FindSpecHistory(_ context.Context, q domain.SpecHistoryQuery) ([]domain.SpecHistoryEntry, error) {
	r.calls = append(r.calls, q)
	if q.Branch != "" || q.Since != nil {
		return nil, nil
	}
	return []domain.SpecHistoryEntry{r.entry}, nil
}

func TestGetHistory_SpecIDWithFiltersMatchingNothingKeepsTestName(t *testing.T) {
	reader := &nameOnlyWhenUnfiltered{entry: flakyFixture("p", nil)[0]}
	svc := application.NewTestHistoryService(reader, application.TestHistoryOptions{})
	since := historyBase.Add(48 * time.Hour)

	for name, q := range map[string]domain.SpecHistoryQuery{
		"branch": {ProjectID: "p1", SpecID: 1, Branch: "nope"},
		"since":  {ProjectID: "p1", SpecID: 1, Since: &since},
	} {
		t.Run(name, func(t *testing.T) {
			h, err := svc.GetHistory(context.Background(), q)
			if err != nil {
				t.Fatalf("GetHistory: %v", err)
			}
			if len(h.Runs) != 0 || h.Summary.Total != 0 {
				t.Fatalf("history = %+v, want no runs", h)
			}
			if h.TestName != "pays with a saved card" {
				t.Fatalf("test name = %q, want the resolved spec name", h.TestName)
			}
		})
	}
}

func TestTruncate_MultiByteBoundaryViaGetHistory(t *testing.T) {
	entries := flakyFixture("f", nil)
	entries[0].ErrorMessage = "日本語テキスト" // 7 runes, 21 bytes
	svc := application.NewTestHistoryService(&stubHistoryReader{entries: entries}, application.TestHistoryOptions{MaxErrorChars: 7})
	h, _ := svc.GetHistory(context.Background(), domain.SpecHistoryQuery{ProjectID: "p1", SpecID: 1})
	if h.Runs[0].Truncated || h.Runs[0].Error != "日本語テキスト" {
		t.Fatalf("exact-length text must not be cut: %+v", h.Runs[0])
	}
	svc = application.NewTestHistoryService(&stubHistoryReader{entries: entries}, application.TestHistoryOptions{MaxErrorChars: 3})
	h, _ = svc.GetHistory(context.Background(), domain.SpecHistoryQuery{ProjectID: "p1", SpecID: 1})
	if !h.Runs[0].Truncated || h.Runs[0].Error != "日本語" {
		t.Fatalf("cut = %+v", h.Runs[0])
	}
}
