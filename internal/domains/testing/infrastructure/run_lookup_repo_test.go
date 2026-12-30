package infrastructure_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/guidewire-oss/fern-platform/internal/domains/testing/domain"
	"github.com/guidewire-oss/fern-platform/internal/domains/testing/infrastructure"
	"github.com/guidewire-oss/fern-platform/pkg/database"
)

func addRun(t *testing.T, db *gorm.DB, run database.TestRun) database.TestRun {
	t.Helper()
	if err := db.Create(&run).Error; err != nil {
		t.Fatalf("seed run: %v", err)
	}
	return run
}

// The outcome filter is SQL and TestRun.Outcome is Go; a run must land in the
// same place in both.
func TestOutcomeFilter_AgreesWithOutcome(t *testing.T) {
	db := openSQLite(t)
	i := 0
	for _, status := range []string{"completed", "passed", "failed", "error", "running", "cancelled"} {
		for _, counts := range [][2]int{{0, 0}, {3, 0}, {3, 1}} {
			i++
			addRun(t, db, database.TestRun{
				ProjectID: "p", RunID: fmt.Sprintf("r%02d", i), Status: status, StartTime: historyT0.Add(time.Duration(i) * time.Minute),
				TotalTests: counts[0], FailedTests: counts[1], PassedTests: counts[0] - counts[1],
			})
		}
	}
	repo := infrastructure.NewTestRunQueryRepo(db)
	all, err := repo.Query(context.Background(), domain.TestRunFilter{ProjectIDs: []string{"p"}}, domain.PageArgs{})
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Edges) != 18 {
		t.Fatalf("got %d runs, want 18", len(all.Edges))
	}

	want := map[domain.RunOutcome]int{domain.OutcomePassed: 2, domain.OutcomeFailed: 10, domain.OutcomeRunning: 2}
	for outcome, n := range want {
		got, err := repo.Query(context.Background(), domain.TestRunFilter{ProjectIDs: []string{"p"}, Outcome: outcome}, domain.PageArgs{})
		if err != nil {
			t.Fatal(err)
		}
		inSQL := map[string]bool{}
		for _, e := range got.Edges {
			inSQL[e.Node.RunID] = true
		}
		if len(inSQL) != n {
			t.Errorf("%s: filter found %d runs, want %d", outcome, len(inSQL), n)
		}
		for _, e := range all.Edges {
			if inGo := e.Node.Outcome() == outcome; inGo != inSQL[e.Node.RunID] {
				t.Errorf("%s: run %s (%s, %d failed of %d): Go says %v, SQL says %v", outcome,
					e.Node.RunID, e.Node.Status, e.Node.FailedTests, e.Node.TotalTests, inGo, inSQL[e.Node.RunID])
			}
		}
	}
}

// A run that ran nothing didn't pass, even if its reporter said so.
func TestOutcome_NoTestsIsNotAPass(t *testing.T) {
	for _, status := range []string{"passed", "completed"} {
		if got := (&domain.TestRun{Status: status}).Outcome(); got != "completed" {
			t.Errorf("%s with no tests: got %q, want completed", status, got)
		}
	}
}

func TestOutcomeFilter_RejectsUnknown(t *testing.T) {
	f := domain.TestRunFilter{Outcome: "completed"}
	if err := f.Validate(); err == nil {
		t.Fatal("want an error")
	}
}

func TestQuery_BadCursorIsTyped(t *testing.T) {
	repo := infrastructure.NewTestRunQueryRepo(openSQLite(t))
	for _, cursor := range []string{"nonsense", "ts=x&id=1", "ts=1&id=x", "%zz"} {
		_, err := repo.Query(context.Background(), domain.TestRunFilter{}, domain.PageArgs{After: cursor})
		if !errors.Is(err, domain.ErrInvalidCursor) {
			t.Errorf("%q: got %v, want ErrInvalidCursor", cursor, err)
		}
	}
}

func TestRecentActivity(t *testing.T) {
	db := openSQLite(t)
	// p1 has three runs; only the newest two count. p2 has one. p3 has none.
	for i, passed := range []int{0, 8, 10} {
		addRun(t, db, database.TestRun{ProjectID: "p1", RunID: fmt.Sprintf("a%d", i), StartTime: historyT0.Add(time.Duration(i) * time.Hour), TotalTests: 10, PassedTests: passed})
	}
	addRun(t, db, database.TestRun{ProjectID: "p2", RunID: "b", StartTime: historyT0, TotalTests: 4, PassedTests: 1})
	deleted := addRun(t, db, database.TestRun{ProjectID: "p2", RunID: "gone", StartTime: historyT0.Add(time.Hour), TotalTests: 100})
	if err := db.Delete(&deleted).Error; err != nil {
		t.Fatal(err)
	}

	got, err := infrastructure.NewRunLookupRepo(db).RecentActivity(context.Background(), []string{"p1", "p2", "p3"}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d projects, want 2: %v", len(got), got)
	}
	if a := got["p1"]; a.Runs != 2 || a.TotalTests != 20 || a.PassedTests != 18 || !a.LastRunAt.Equal(historyT0.Add(2*time.Hour)) {
		t.Errorf("p1: %+v", a)
	}
	if a := got["p2"]; a.Runs != 1 || a.TotalTests != 4 || a.PassedTests != 1 || !a.LastRunAt.Equal(historyT0) {
		t.Errorf("p2: %+v", a)
	}

	none, err := infrastructure.NewRunLookupRepo(db).RecentActivity(context.Background(), nil, 2)
	if err != nil || len(none) != 0 {
		t.Errorf("no projects: got %v, %v", none, err)
	}
}

func TestFindRunWithSuites(t *testing.T) {
	db := openSQLite(t)
	run := addRun(t, db, database.TestRun{ProjectID: "p", RunID: "r", Status: "failed", StartTime: historyT0, TotalTests: 5, FailedTests: 2, Duration: 1500})
	for _, s := range []database.SuiteRun{
		{SuiteName: "clean", TotalSpecs: 2, PassedSpecs: 2},
		{SuiteName: "broken", TotalSpecs: 3, PassedSpecs: 1, FailedSpecs: 2, Duration: 900},
	} {
		s.TestRunID, s.StartTime = run.ID, historyT0
		if err := db.Create(&s).Error; err != nil {
			t.Fatal(err)
		}
	}
	repo := infrastructure.NewRunLookupRepo(db)

	got, err := repo.FindRunWithSuites(context.Background(), "r")
	if err != nil {
		t.Fatal(err)
	}
	if got.ProjectID != "p" || got.Duration != 1500*time.Millisecond || len(got.SuiteRuns) != 2 {
		t.Fatalf("run: %+v", got)
	}
	if s := got.SuiteRuns[0]; s.Name != "broken" || s.FailedTests != 2 || s.Duration != 900*time.Millisecond {
		t.Errorf("first suite should be the failing one: %+v", s)
	}

	if _, err := repo.FindRunWithSuites(context.Background(), "nope"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("missing run: got %v, want ErrNotFound", err)
	}
}
