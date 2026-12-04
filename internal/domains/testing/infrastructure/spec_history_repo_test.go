package infrastructure_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/guidewire-oss/fern-platform/internal/domains/testing/domain"
	"github.com/guidewire-oss/fern-platform/internal/domains/testing/infrastructure"
	"github.com/guidewire-oss/fern-platform/pkg/database"
)

var historyT0 = time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)

// seedHistoryRun creates one test run holding one suite with one spec run
// and returns the spec run.
func seedHistoryRun(t *testing.T, db *gorm.DB, project, branch, suite, spec, status string, at time.Time, errMsg string) database.SpecRun {
	t.Helper()
	run := database.TestRun{
		ProjectID: project,
		RunID:     project + "-" + branch + "-" + at.Format("150405") + "-" + spec,
		Branch:    branch,
		CommitSHA: "sha-" + at.Format("150405"),
		Status:    "completed",
		StartTime: at,
	}
	if err := db.Create(&run).Error; err != nil {
		t.Fatalf("seed test run: %v", err)
	}
	suiteRun := database.SuiteRun{TestRunID: run.ID, SuiteName: suite, Status: "completed", StartTime: at}
	if err := db.Create(&suiteRun).Error; err != nil {
		t.Fatalf("seed suite run: %v", err)
	}
	spec1 := database.SpecRun{
		SuiteRunID:   suiteRun.ID,
		SpecName:     spec,
		Status:       status,
		StartTime:    at,
		Duration:     250,
		ErrorMessage: errMsg,
		StackTrace:   "trace for " + spec,
		RetryCount:   1,
	}
	if err := db.Create(&spec1).Error; err != nil {
		t.Fatalf("seed spec run: %v", err)
	}
	return spec1
}

func TestFindSpecHistory_ReturnsOnlyThatTestNewestFirst(t *testing.T) {
	db := openSQLite(t)
	seedHistoryRun(t, db, "proj-a", "main", "checkout", "pays", "passed", historyT0, "")
	seedHistoryRun(t, db, "proj-a", "main", "checkout", "pays", "failed", historyT0.Add(1*time.Hour), "boom 1")
	seedHistoryRun(t, db, "proj-a", "main", "checkout", "pays", "passed", historyT0.Add(2*time.Hour), "")
	seedHistoryRun(t, db, "proj-a", "main", "checkout", "refunds", "failed", historyT0.Add(3*time.Hour), "other test")
	seedHistoryRun(t, db, "proj-a", "main", "cart", "pays", "failed", historyT0.Add(4*time.Hour), "same spec, other suite")
	seedHistoryRun(t, db, "proj-b", "main", "checkout", "pays", "failed", historyT0.Add(5*time.Hour), "other project")

	repo := infrastructure.NewSpecHistoryRepo(db)
	got, err := repo.FindSpecHistory(context.Background(), domain.SpecHistoryQuery{ProjectID: "proj-a", SuiteName: "checkout", SpecName: "pays"})
	if err != nil {
		t.Fatalf("FindSpecHistory: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d entries, want 3: %+v", len(got), got)
	}
	wantStatus := []string{"passed", "failed", "passed"}
	for i, e := range got {
		if e.Status != wantStatus[i] {
			t.Fatalf("entry %d status = %s, want %s (newest first)", i, e.Status, wantStatus[i])
		}
		if e.SuiteName != "checkout" || e.SpecName != "pays" {
			t.Fatalf("entry %d is for %s/%s", i, e.SuiteName, e.SpecName)
		}
	}
	first := got[1]
	if first.ErrorMessage != "boom 1" || first.Branch != "main" || first.Duration != 250*time.Millisecond || first.RetryCount != 1 {
		t.Fatalf("entry fields not mapped: %+v", first)
	}
	if first.Commit == "" || first.RunID == "" || first.StackTrace != "trace for pays" {
		t.Fatalf("run fields not mapped: %+v", first)
	}
}

func TestFindSpecHistory_ResolvesTestFromSpecID(t *testing.T) {
	db := openSQLite(t)
	older := seedHistoryRun(t, db, "proj-a", "main", "checkout", "pays", "passed", historyT0, "")
	seedHistoryRun(t, db, "proj-a", "main", "checkout", "pays", "failed", historyT0.Add(time.Hour), "x")
	seedHistoryRun(t, db, "proj-a", "main", "checkout", "refunds", "failed", historyT0.Add(2*time.Hour), "y")

	repo := infrastructure.NewSpecHistoryRepo(db)
	got, err := repo.FindSpecHistory(context.Background(), domain.SpecHistoryQuery{ProjectID: "proj-a", SpecID: older.ID})
	if err != nil {
		t.Fatalf("FindSpecHistory: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d entries, want both runs of the same test", len(got))
	}
}

func TestFindSpecHistory_SpecIDFromAnotherProjectIsNotFound(t *testing.T) {
	db := openSQLite(t)
	spec := seedHistoryRun(t, db, "proj-b", "main", "checkout", "pays", "passed", historyT0, "")

	repo := infrastructure.NewSpecHistoryRepo(db)
	_, err := repo.FindSpecHistory(context.Background(), domain.SpecHistoryQuery{ProjectID: "proj-a", SpecID: spec.ID})
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	_, err = repo.FindSpecHistory(context.Background(), domain.SpecHistoryQuery{ProjectID: "proj-a", SpecID: 99999})
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown id: err = %v, want ErrNotFound", err)
	}
}

func TestFindSpecHistory_FiltersByBranchSinceAndLimit(t *testing.T) {
	db := openSQLite(t)
	seedHistoryRun(t, db, "proj-a", "main", "s", "t", "passed", historyT0, "")
	seedHistoryRun(t, db, "proj-a", "feature", "s", "t", "failed", historyT0.Add(1*time.Hour), "f")
	seedHistoryRun(t, db, "proj-a", "main", "s", "t", "failed", historyT0.Add(2*time.Hour), "m")
	seedHistoryRun(t, db, "proj-a", "main", "s", "t", "passed", historyT0.Add(3*time.Hour), "")

	repo := infrastructure.NewSpecHistoryRepo(db)
	base := domain.SpecHistoryQuery{ProjectID: "proj-a", SuiteName: "s", SpecName: "t"}

	q := base
	q.Branch = "feature"
	got, err := repo.FindSpecHistory(context.Background(), q)
	if err != nil || len(got) != 1 || got[0].Branch != "feature" {
		t.Fatalf("branch filter: %v %+v", err, got)
	}

	q = base
	since := historyT0.Add(2 * time.Hour)
	q.Since = &since
	got, err = repo.FindSpecHistory(context.Background(), q)
	if err != nil || len(got) != 2 {
		t.Fatalf("since filter: %v, %d entries, want 2", err, len(got))
	}

	q = base
	q.Limit = 2
	got, err = repo.FindSpecHistory(context.Background(), q)
	if err != nil || len(got) != 2 {
		t.Fatalf("limit: %v, %d entries, want 2", err, len(got))
	}
	if !got[0].StartTime.After(got[1].StartTime) {
		t.Fatalf("limit must keep the newest runs first")
	}
}

func TestFindSpecHistory_LoadsTagsInOneExtraQuery(t *testing.T) {
	db := openSQLite(t)
	a := seedHistoryRun(t, db, "proj-a", "main", "s", "t", "passed", historyT0, "")
	b := seedHistoryRun(t, db, "proj-a", "main", "s", "t", "failed", historyT0.Add(time.Hour), "e")
	smoke := database.Tag{Name: "smoke"}
	slow := database.Tag{Name: "slow"}
	if err := db.Create(&[]*database.Tag{&smoke, &slow}).Error; err != nil {
		t.Fatalf("seed tags: %v", err)
	}
	if err := db.Model(&a).Association("Tags").Append(&smoke, &slow); err != nil {
		t.Fatalf("tag spec a: %v", err)
	}
	if err := db.Model(&b).Association("Tags").Append(&smoke); err != nil {
		t.Fatalf("tag spec b: %v", err)
	}

	var queries int
	repo := infrastructure.NewSpecHistoryRepo(countQueries(db, &queries))
	got, err := repo.FindSpecHistory(context.Background(), domain.SpecHistoryQuery{ProjectID: "proj-a", SuiteName: "s", SpecName: "t"})
	if err != nil {
		t.Fatalf("FindSpecHistory: %v", err)
	}
	if queries != 2 {
		t.Fatalf("ran %d queries, want 2 (history + tags)", queries)
	}
	if len(got) != 2 || len(got[0].Tags) != 1 || got[0].Tags[0] != "smoke" {
		t.Fatalf("newest entry tags = %+v", got)
	}
	if len(got[1].Tags) != 2 || got[1].Tags[0] != "slow" || got[1].Tags[1] != "smoke" {
		t.Fatalf("oldest entry tags = %v, want sorted [slow smoke]", got[1].Tags)
	}
}

func TestFindSpecHistory_NoRunsReturnsEmpty(t *testing.T) {
	db := openSQLite(t)
	repo := infrastructure.NewSpecHistoryRepo(db)
	got, err := repo.FindSpecHistory(context.Background(), domain.SpecHistoryQuery{ProjectID: "proj-a", SuiteName: "s", SpecName: "t"})
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v, %+v", err, got)
	}
}

func TestFindSpecHistory_IgnoresSoftDeletedRuns(t *testing.T) {
	db := openSQLite(t)
	gone := seedHistoryRun(t, db, "proj-a", "main", "s", "t", "failed", historyT0, "x")
	seedHistoryRun(t, db, "proj-a", "main", "s", "t", "passed", historyT0.Add(time.Hour), "")
	if err := db.Delete(&gone).Error; err != nil {
		t.Fatalf("soft delete: %v", err)
	}
	repo := infrastructure.NewSpecHistoryRepo(db)
	got, err := repo.FindSpecHistory(context.Background(), domain.SpecHistoryQuery{ProjectID: "proj-a", SuiteName: "s", SpecName: "t"})
	if err != nil || len(got) != 1 || got[0].Status != "passed" {
		t.Fatalf("got %v, %+v", err, got)
	}
}

func TestFindSpecHistory_RejectsInvalidQuery(t *testing.T) {
	repo := infrastructure.NewSpecHistoryRepo(openSQLite(t))
	_, err := repo.FindSpecHistory(context.Background(), domain.SpecHistoryQuery{ProjectID: "proj-a"})
	if !errors.Is(err, domain.ErrInvalidSpecHistoryQuery) {
		t.Fatalf("err = %v, want ErrInvalidSpecHistoryQuery", err)
	}
}
