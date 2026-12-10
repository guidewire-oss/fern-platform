package infrastructure_test

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/guidewire-oss/fern-platform/internal/domains/tags/domain"
	"github.com/guidewire-oss/fern-platform/internal/domains/tags/infrastructure"
	"github.com/guidewire-oss/fern-platform/pkg/database"
)

var _ = Describe("GormTagRepository/GetJiraTagCoverageByProject", Label("integration", "infrastructure", "tags", "coverage"), func() {
	var (
		db   *gorm.DB
		repo *infrastructure.GormTagRepository
		ctx  context.Context
	)

	BeforeEach(func() {
		var err error
		db, err = gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
		Expect(err).NotTo(HaveOccurred())

		err = db.AutoMigrate(
			&database.Tag{},
			&database.TestRun{},
			&database.TestRunTag{},
			&database.SuiteRun{},
			&database.SpecRun{},
		)
		Expect(err).NotTo(HaveOccurred())

		repo = infrastructure.NewGormTagRepository(db)
		ctx = context.Background()
	})

	AfterEach(func() {
		sqlDB, err := db.DB()
		if err == nil {
			sqlDB.Close()
		}
	})

	Describe("GetJiraTagCoverageByProject", func() {
		It("returns total, passed, and failed counts from test-run-level tags", func() {
			jiraTag := &database.Tag{Name: "jira:PROJ-1", Category: "jira", Value: "PROJ-1"}
			Expect(db.Create(jiraTag).Error).NotTo(HaveOccurred())

			tr1 := &database.TestRun{ProjectID: "proj-a", RunID: "run-1", Status: "passed", StartTime: time.Now()}
			tr2 := &database.TestRun{ProjectID: "proj-a", RunID: "run-2", Status: "failed", StartTime: time.Now()}
			tr3 := &database.TestRun{ProjectID: "proj-a", RunID: "run-3", Status: "passed", StartTime: time.Now()}
			Expect(db.Create(tr1).Error).NotTo(HaveOccurred())
			Expect(db.Create(tr2).Error).NotTo(HaveOccurred())
			Expect(db.Create(tr3).Error).NotTo(HaveOccurred())

			Expect(db.Create(&database.TestRunTag{TestRunID: tr1.ID, TagID: jiraTag.ID}).Error).NotTo(HaveOccurred())
			Expect(db.Create(&database.TestRunTag{TestRunID: tr2.ID, TagID: jiraTag.ID}).Error).NotTo(HaveOccurred())
			Expect(db.Create(&database.TestRunTag{TestRunID: tr3.ID, TagID: jiraTag.ID}).Error).NotTo(HaveOccurred())

			result, err := repo.GetJiraTagCoverageByProject(ctx, "proj-a")

			Expect(err).NotTo(HaveOccurred())
			Expect(result).To(HaveKey("PROJ-1"))
			Expect(result["PROJ-1"].Total).To(Equal(3))
			Expect(result["PROJ-1"].Passed).To(Equal(2))
			Expect(result["PROJ-1"].Failed).To(Equal(1))
		})

		It("upper-cases the JIRA key so lowercase-stored tags match uppercase JIRA issue keys", func() {
			// Fern normalizes tag names/values to lowercase on ingest (tags are
			// case-insensitive), but JIRA issue keys are uppercase. The coverage map
			// must be keyed by the canonical uppercase key so it matches the hierarchy.
			jiraTag := &database.Tag{Name: "jira:gwcp-89274", Category: "jira", Value: "gwcp-89274"}
			Expect(db.Create(jiraTag).Error).NotTo(HaveOccurred())

			tr := &database.TestRun{ProjectID: "proj-a", RunID: "run-lc", Status: "passed", StartTime: time.Now()}
			Expect(db.Create(tr).Error).NotTo(HaveOccurred())
			Expect(db.Create(&database.TestRunTag{TestRunID: tr.ID, TagID: jiraTag.ID}).Error).NotTo(HaveOccurred())

			result, err := repo.GetJiraTagCoverageByProject(ctx, "proj-a")

			Expect(err).NotTo(HaveOccurred())
			Expect(result).To(HaveKey("GWCP-89274"))
			Expect(result).NotTo(HaveKey("gwcp-89274"))
			Expect(result["GWCP-89274"].Total).To(Equal(1))
		})

		It("returns total, passed, and failed counts from spec-run-level tags", func() {
			jiraTag := &database.Tag{Name: "jira:PROJ-1", Category: "jira", Value: "PROJ-1"}
			Expect(db.Create(jiraTag).Error).NotTo(HaveOccurred())

			tr := &database.TestRun{ProjectID: "proj-a", RunID: "run-1", Status: "passed", StartTime: time.Now()}
			Expect(db.Create(tr).Error).NotTo(HaveOccurred())
			su := &database.SuiteRun{TestRunID: tr.ID, SuiteName: "suite-1", Status: "passed", StartTime: time.Now()}
			Expect(db.Create(su).Error).NotTo(HaveOccurred())

			sr1 := &database.SpecRun{SuiteRunID: su.ID, SpecName: "spec-1", Status: "passed", StartTime: time.Now()}
			sr2 := &database.SpecRun{SuiteRunID: su.ID, SpecName: "spec-2", Status: "failed", StartTime: time.Now()}
			sr3 := &database.SpecRun{SuiteRunID: su.ID, SpecName: "spec-3", Status: "passed", StartTime: time.Now()}
			Expect(db.Create(sr1).Error).NotTo(HaveOccurred())
			Expect(db.Create(sr2).Error).NotTo(HaveOccurred())
			Expect(db.Create(sr3).Error).NotTo(HaveOccurred())

			Expect(db.Exec("INSERT INTO spec_run_tags (spec_run_id, tag_id) VALUES (?, ?)", sr1.ID, jiraTag.ID).Error).NotTo(HaveOccurred())
			Expect(db.Exec("INSERT INTO spec_run_tags (spec_run_id, tag_id) VALUES (?, ?)", sr2.ID, jiraTag.ID).Error).NotTo(HaveOccurred())
			Expect(db.Exec("INSERT INTO spec_run_tags (spec_run_id, tag_id) VALUES (?, ?)", sr3.ID, jiraTag.ID).Error).NotTo(HaveOccurred())

			result, err := repo.GetJiraTagCoverageByProject(ctx, "proj-a")

			Expect(err).NotTo(HaveOccurred())
			Expect(result).To(HaveKey("PROJ-1"))
			Expect(result["PROJ-1"].Total).To(Equal(3))
			Expect(result["PROJ-1"].Passed).To(Equal(2))
			Expect(result["PROJ-1"].Failed).To(Equal(1))
		})

		It("merges counts from both test-run-level and spec-run-level tags for the same issue", func() {
			jiraTag := &database.Tag{Name: "jira:PROJ-1", Category: "jira", Value: "PROJ-1"}
			Expect(db.Create(jiraTag).Error).NotTo(HaveOccurred())

			tr := &database.TestRun{ProjectID: "proj-a", RunID: "run-1", Status: "passed", StartTime: time.Now()}
			Expect(db.Create(tr).Error).NotTo(HaveOccurred())

			// one tag at the test-run level
			Expect(db.Create(&database.TestRunTag{TestRunID: tr.ID, TagID: jiraTag.ID}).Error).NotTo(HaveOccurred())

			// one tag at the spec-run level
			su := &database.SuiteRun{TestRunID: tr.ID, SuiteName: "suite-1", Status: "passed", StartTime: time.Now()}
			Expect(db.Create(su).Error).NotTo(HaveOccurred())
			sr := &database.SpecRun{SuiteRunID: su.ID, SpecName: "spec-1", Status: "failed", StartTime: time.Now()}
			Expect(db.Create(sr).Error).NotTo(HaveOccurred())
			Expect(db.Exec("INSERT INTO spec_run_tags (spec_run_id, tag_id) VALUES (?, ?)", sr.ID, jiraTag.ID).Error).NotTo(HaveOccurred())

			result, err := repo.GetJiraTagCoverageByProject(ctx, "proj-a")

			Expect(err).NotTo(HaveOccurred())
			Expect(result["PROJ-1"].Total).To(Equal(2))
			Expect(result["PROJ-1"].Passed).To(Equal(1))
			Expect(result["PROJ-1"].Failed).To(Equal(1))
		})

		It("returns counts for multiple jira issue keys", func() {
			tag1 := &database.Tag{Name: "jira:PROJ-1", Category: "jira", Value: "PROJ-1"}
			tag2 := &database.Tag{Name: "jira:PROJ-2", Category: "jira", Value: "PROJ-2"}
			Expect(db.Create(tag1).Error).NotTo(HaveOccurred())
			Expect(db.Create(tag2).Error).NotTo(HaveOccurred())

			tr1 := &database.TestRun{ProjectID: "proj-a", RunID: "run-1", Status: "passed", StartTime: time.Now()}
			tr2 := &database.TestRun{ProjectID: "proj-a", RunID: "run-2", Status: "failed", StartTime: time.Now()}
			Expect(db.Create(tr1).Error).NotTo(HaveOccurred())
			Expect(db.Create(tr2).Error).NotTo(HaveOccurred())

			Expect(db.Create(&database.TestRunTag{TestRunID: tr1.ID, TagID: tag1.ID}).Error).NotTo(HaveOccurred())
			Expect(db.Create(&database.TestRunTag{TestRunID: tr2.ID, TagID: tag2.ID}).Error).NotTo(HaveOccurred())

			result, err := repo.GetJiraTagCoverageByProject(ctx, "proj-a")

			Expect(err).NotTo(HaveOccurred())
			Expect(result).To(HaveLen(2))
			Expect(result["PROJ-1"].Total).To(Equal(1))
			Expect(result["PROJ-1"].Passed).To(Equal(1))
			Expect(result["PROJ-2"].Total).To(Equal(1))
			Expect(result["PROJ-2"].Failed).To(Equal(1))
		})

		It("excludes tags whose category is not 'jira'", func() {
			jiraTag := &database.Tag{Name: "jira:PROJ-1", Category: "jira", Value: "PROJ-1"}
			otherTag := &database.Tag{Name: "env:staging", Category: "env", Value: "staging"}
			Expect(db.Create(jiraTag).Error).NotTo(HaveOccurred())
			Expect(db.Create(otherTag).Error).NotTo(HaveOccurred())

			tr := &database.TestRun{ProjectID: "proj-a", RunID: "run-1", Status: "passed", StartTime: time.Now()}
			Expect(db.Create(tr).Error).NotTo(HaveOccurred())

			Expect(db.Create(&database.TestRunTag{TestRunID: tr.ID, TagID: jiraTag.ID}).Error).NotTo(HaveOccurred())
			Expect(db.Create(&database.TestRunTag{TestRunID: tr.ID, TagID: otherTag.ID}).Error).NotTo(HaveOccurred())

			result, err := repo.GetJiraTagCoverageByProject(ctx, "proj-a")

			Expect(err).NotTo(HaveOccurred())
			Expect(result).To(HaveLen(1))
			Expect(result).To(HaveKey("PROJ-1"))
			Expect(result).NotTo(HaveKey("staging"))
		})

		It("excludes test runs from a different project", func() {
			jiraTag := &database.Tag{Name: "jira:PROJ-1", Category: "jira", Value: "PROJ-1"}
			Expect(db.Create(jiraTag).Error).NotTo(HaveOccurred())

			trA := &database.TestRun{ProjectID: "proj-a", RunID: "run-1", Status: "passed", StartTime: time.Now()}
			trB := &database.TestRun{ProjectID: "proj-b", RunID: "run-2", Status: "failed", StartTime: time.Now()}
			Expect(db.Create(trA).Error).NotTo(HaveOccurred())
			Expect(db.Create(trB).Error).NotTo(HaveOccurred())

			Expect(db.Create(&database.TestRunTag{TestRunID: trA.ID, TagID: jiraTag.ID}).Error).NotTo(HaveOccurred())
			Expect(db.Create(&database.TestRunTag{TestRunID: trB.ID, TagID: jiraTag.ID}).Error).NotTo(HaveOccurred())

			result, err := repo.GetJiraTagCoverageByProject(ctx, "proj-a")

			Expect(err).NotTo(HaveOccurred())
			Expect(result["PROJ-1"].Total).To(Equal(1))
			Expect(result["PROJ-1"].Passed).To(Equal(1))
			Expect(result["PROJ-1"].Failed).To(Equal(0))
		})

		It("excludes spec-run tags whose parent test run is soft-deleted", func() {
			jiraTag := &database.Tag{Name: "jira:PROJ-1", Category: "jira", Value: "PROJ-1"}
			Expect(db.Create(jiraTag).Error).NotTo(HaveOccurred())

			// A live test run with a tagged spec — should be counted.
			trLive := &database.TestRun{ProjectID: "proj-a", RunID: "run-live", Status: "passed", StartTime: time.Now()}
			Expect(db.Create(trLive).Error).NotTo(HaveOccurred())
			suLive := &database.SuiteRun{TestRunID: trLive.ID, SuiteName: "suite-live", Status: "passed", StartTime: time.Now()}
			Expect(db.Create(suLive).Error).NotTo(HaveOccurred())
			srLive := &database.SpecRun{SuiteRunID: suLive.ID, SpecName: "spec-live", Status: "passed", StartTime: time.Now()}
			Expect(db.Create(srLive).Error).NotTo(HaveOccurred())
			Expect(db.Exec("INSERT INTO spec_run_tags (spec_run_id, tag_id) VALUES (?, ?)", srLive.ID, jiraTag.ID).Error).NotTo(HaveOccurred())

			// A soft-deleted test run with a tagged spec — must NOT be counted.
			trDel := &database.TestRun{ProjectID: "proj-a", RunID: "run-del", Status: "failed", StartTime: time.Now()}
			Expect(db.Create(trDel).Error).NotTo(HaveOccurred())
			suDel := &database.SuiteRun{TestRunID: trDel.ID, SuiteName: "suite-del", Status: "failed", StartTime: time.Now()}
			Expect(db.Create(suDel).Error).NotTo(HaveOccurred())
			srDel := &database.SpecRun{SuiteRunID: suDel.ID, SpecName: "spec-del", Status: "failed", StartTime: time.Now()}
			Expect(db.Create(srDel).Error).NotTo(HaveOccurred())
			Expect(db.Exec("INSERT INTO spec_run_tags (spec_run_id, tag_id) VALUES (?, ?)", srDel.ID, jiraTag.ID).Error).NotTo(HaveOccurred())
			Expect(db.Delete(trDel).Error).NotTo(HaveOccurred()) // soft delete

			result, err := repo.GetJiraTagCoverageByProject(ctx, "proj-a")

			Expect(err).NotTo(HaveOccurred())
			Expect(result["PROJ-1"].Total).To(Equal(1))
			Expect(result["PROJ-1"].Passed).To(Equal(1))
			Expect(result["PROJ-1"].Failed).To(Equal(0))
		})

		It("returns an empty map when no jira tags exist for the project", func() {
			tr := &database.TestRun{ProjectID: "proj-a", RunID: "run-1", Status: "passed", StartTime: time.Now()}
			Expect(db.Create(tr).Error).NotTo(HaveOccurred())

			result, err := repo.GetJiraTagCoverageByProject(ctx, "proj-a")

			Expect(err).NotTo(HaveOccurred())
			Expect(result).To(BeEmpty())
		})

		It("returns an error when the database is unavailable", func() {
			sqlDB, _ := db.DB()
			sqlDB.Close()

			result, err := repo.GetJiraTagCoverageByProject(ctx, "proj-a")

			Expect(err).To(HaveOccurred())
			Expect(result).To(BeNil())
		})
	})

	Describe("GetSpecRunsByJiraTag", func() {
		It("returns spec-run-level tagged runs with spec and suite detail", func() {
			jiraTag := &database.Tag{Name: "jira:PROJ-1", Category: "jira", Value: "PROJ-1"}
			Expect(db.Create(jiraTag).Error).NotTo(HaveOccurred())

			tr := &database.TestRun{ProjectID: "proj-a", RunID: "run-1", Branch: "main", Status: "passed", StartTime: time.Now()}
			Expect(db.Create(tr).Error).NotTo(HaveOccurred())
			su := &database.SuiteRun{TestRunID: tr.ID, SuiteName: "suite-1", Status: "passed", StartTime: time.Now()}
			Expect(db.Create(su).Error).NotTo(HaveOccurred())
			sr := &database.SpecRun{SuiteRunID: su.ID, SpecName: "spec-1", Status: "passed", StartTime: time.Now(), Duration: 42}
			Expect(db.Create(sr).Error).NotTo(HaveOccurred())
			Expect(db.Exec("INSERT INTO spec_run_tags (spec_run_id, tag_id) VALUES (?, ?)", sr.ID, jiraTag.ID).Error).NotTo(HaveOccurred())

			rows, err := repo.GetSpecRunsByJiraTag(ctx, "proj-a", "PROJ-1")

			Expect(err).NotTo(HaveOccurred())
			Expect(rows).To(HaveLen(1))
			Expect(rows[0].SpecName).To(Equal("spec-1"))
			Expect(rows[0].SuiteName).To(Equal("suite-1"))
			Expect(rows[0].TestRunID).To(Equal("run-1"))
			Expect(rows[0].Branch).To(Equal("main"))
			Expect(rows[0].Status).To(Equal("passed"))
		})

		It("matches case-insensitively: an uppercase JIRA key finds a lowercase-stored tag", func() {
			// Tags are lowercased on ingest, JIRA keys are uppercase. The drill-down must
			// match the same way the coverage count does, or covered issues show empty detail.
			jiraTag := &database.Tag{Name: "jira:gwcp-89274", Category: "jira", Value: "gwcp-89274"}
			Expect(db.Create(jiraTag).Error).NotTo(HaveOccurred())

			tr := &database.TestRun{ProjectID: "proj-a", RunID: "run-lc", Branch: "main", Status: "passed", StartTime: time.Now()}
			Expect(db.Create(tr).Error).NotTo(HaveOccurred())
			su := &database.SuiteRun{TestRunID: tr.ID, SuiteName: "suite-1", Status: "passed", StartTime: time.Now()}
			Expect(db.Create(su).Error).NotTo(HaveOccurred())
			sr := &database.SpecRun{SuiteRunID: su.ID, SpecName: "spec-1", Status: "passed", StartTime: time.Now(), Duration: 1}
			Expect(db.Create(sr).Error).NotTo(HaveOccurred())
			Expect(db.Exec("INSERT INTO spec_run_tags (spec_run_id, tag_id) VALUES (?, ?)", sr.ID, jiraTag.ID).Error).NotTo(HaveOccurred())

			rows, err := repo.GetSpecRunsByJiraTag(ctx, "proj-a", "GWCP-89274")

			Expect(err).NotTo(HaveOccurred())
			Expect(rows).To(HaveLen(1))
			Expect(rows[0].SpecName).To(Equal("spec-1"))
		})

		// Regression for the count/drill-down mismatch: GetJiraTagCoverageByProject counts
		// test-run-level tags, so the drill-down must surface them too (previously empty).
		It("returns test-run-level tagged runs even though they have no spec/suite", func() {
			jiraTag := &database.Tag{Name: "jira:PROJ-1", Category: "jira", Value: "PROJ-1"}
			Expect(db.Create(jiraTag).Error).NotTo(HaveOccurred())

			tr := &database.TestRun{ProjectID: "proj-a", RunID: "run-1", Branch: "main", Status: "failed", StartTime: time.Now()}
			Expect(db.Create(tr).Error).NotTo(HaveOccurred())
			Expect(db.Create(&database.TestRunTag{TestRunID: tr.ID, TagID: jiraTag.ID}).Error).NotTo(HaveOccurred())

			rows, err := repo.GetSpecRunsByJiraTag(ctx, "proj-a", "PROJ-1")

			Expect(err).NotTo(HaveOccurred())
			Expect(rows).To(HaveLen(1))
			Expect(rows[0].TestRunID).To(Equal("run-1"))
			Expect(rows[0].Status).To(Equal("failed"))
			Expect(rows[0].SpecName).To(BeEmpty())
			Expect(rows[0].SuiteName).To(BeEmpty())
		})

		It("returns both spec-run-level and test-run-level tagged runs for the same issue", func() {
			jiraTag := &database.Tag{Name: "jira:PROJ-1", Category: "jira", Value: "PROJ-1"}
			Expect(db.Create(jiraTag).Error).NotTo(HaveOccurred())

			tr := &database.TestRun{ProjectID: "proj-a", RunID: "run-1", Status: "passed", StartTime: time.Now()}
			Expect(db.Create(tr).Error).NotTo(HaveOccurred())
			Expect(db.Create(&database.TestRunTag{TestRunID: tr.ID, TagID: jiraTag.ID}).Error).NotTo(HaveOccurred())
			su := &database.SuiteRun{TestRunID: tr.ID, SuiteName: "suite-1", Status: "passed", StartTime: time.Now()}
			Expect(db.Create(su).Error).NotTo(HaveOccurred())
			sr := &database.SpecRun{SuiteRunID: su.ID, SpecName: "spec-1", Status: "passed", StartTime: time.Now()}
			Expect(db.Create(sr).Error).NotTo(HaveOccurred())
			Expect(db.Exec("INSERT INTO spec_run_tags (spec_run_id, tag_id) VALUES (?, ?)", sr.ID, jiraTag.ID).Error).NotTo(HaveOccurred())

			rows, err := repo.GetSpecRunsByJiraTag(ctx, "proj-a", "PROJ-1")

			Expect(err).NotTo(HaveOccurred())
			Expect(rows).To(HaveLen(2))
		})

		It("excludes runs whose test run is soft-deleted", func() {
			jiraTag := &database.Tag{Name: "jira:PROJ-1", Category: "jira", Value: "PROJ-1"}
			Expect(db.Create(jiraTag).Error).NotTo(HaveOccurred())

			tr := &database.TestRun{ProjectID: "proj-a", RunID: "run-del", Status: "failed", StartTime: time.Now()}
			Expect(db.Create(tr).Error).NotTo(HaveOccurred())
			Expect(db.Create(&database.TestRunTag{TestRunID: tr.ID, TagID: jiraTag.ID}).Error).NotTo(HaveOccurred())
			su := &database.SuiteRun{TestRunID: tr.ID, SuiteName: "suite-1", Status: "failed", StartTime: time.Now()}
			Expect(db.Create(su).Error).NotTo(HaveOccurred())
			sr := &database.SpecRun{SuiteRunID: su.ID, SpecName: "spec-1", Status: "failed", StartTime: time.Now()}
			Expect(db.Create(sr).Error).NotTo(HaveOccurred())
			Expect(db.Exec("INSERT INTO spec_run_tags (spec_run_id, tag_id) VALUES (?, ?)", sr.ID, jiraTag.ID).Error).NotTo(HaveOccurred())

			Expect(db.Delete(tr).Error).NotTo(HaveOccurred()) // soft delete

			rows, err := repo.GetSpecRunsByJiraTag(ctx, "proj-a", "PROJ-1")

			Expect(err).NotTo(HaveOccurred())
			Expect(rows).To(BeEmpty())
		})
	})
	Describe("CountJiraTaggedTestsInRun", func() {
		var jiraTag *database.Tag
		BeforeEach(func() {
			jiraTag = &database.Tag{Name: "jira:gwcp-12345", Category: "jira", Value: "gwcp-12345"}
			Expect(db.Create(jiraTag).Error).NotTo(HaveOccurred())
		})

		newRun := func(project, runID string) (*database.TestRun, *database.SuiteRun) {
			tr := &database.TestRun{ProjectID: project, RunID: runID, Status: "passed", StartTime: time.Now()}
			Expect(db.Create(tr).Error).NotTo(HaveOccurred())
			su := &database.SuiteRun{TestRunID: tr.ID, SuiteName: "s", Status: "passed", StartTime: time.Now()}
			Expect(db.Create(su).Error).NotTo(HaveOccurred())
			return tr, su
		}
		addSpec := func(su *database.SuiteRun, tagged bool) *database.SpecRun {
			sr := &database.SpecRun{SuiteRunID: su.ID, SpecName: "sp", Status: "passed", StartTime: time.Now()}
			Expect(db.Create(sr).Error).NotTo(HaveOccurred())
			if tagged {
				Expect(db.Exec("INSERT INTO spec_run_tags (spec_run_id, tag_id) VALUES (?, ?)", sr.ID, jiraTag.ID).Error).NotTo(HaveOccurred())
			}
			return sr
		}
		count := func(project, runID string) int {
			n, err := repo.CountJiraTaggedTestsInRun(ctx, project, runID, "GWCP-12345")
			Expect(err).NotTo(HaveOccurred())
			return n
		}
		expectNotFound := func(project, runID string) {
			GinkgoHelper()
			n, err := repo.CountJiraTaggedTestsInRun(ctx, project, runID, "GWCP-12345")
			Expect(err).To(MatchError(domain.ErrTestRunNotFound))
			Expect(n).To(BeZero())
		}

		It("counts only the tagged specs in the run (case-insensitive)", func() {
			_, su := newRun("proj-a", "run-1")
			addSpec(su, true)
			addSpec(su, true)
			addSpec(su, false)
			Expect(count("proj-a", "run-1")).To(Equal(2))
		})

		It("counts every spec when the run itself is tagged, without double counting", func() {
			tr, su := newRun("proj-a", "run-1")
			Expect(db.Create(&database.TestRunTag{TestRunID: tr.ID, TagID: jiraTag.ID}).Error).NotTo(HaveOccurred())
			addSpec(su, true)
			addSpec(su, false)
			addSpec(su, false)
			Expect(count("proj-a", "run-1")).To(Equal(3))
		})

		It("is zero, without error, for a run that exists but has nothing tagged", func() {
			_, su := newRun("proj-a", "run-1")
			addSpec(su, true)
			_, su2 := newRun("proj-a", "run-2")
			addSpec(su2, false)
			Expect(count("proj-a", "run-2")).To(Equal(0))

			// No specs at all, and a tagged run with no specs: still a run, still zero.
			newRun("proj-a", "run-empty")
			Expect(count("proj-a", "run-empty")).To(Equal(0))
			tagged, _ := newRun("proj-a", "run-tagged-empty")
			Expect(db.Create(&database.TestRunTag{TestRunID: tagged.ID, TagID: jiraTag.ID}).Error).NotTo(HaveOccurred())
			Expect(count("proj-a", "run-tagged-empty")).To(Equal(0))
		})

		// A zero count must mean "the run has no such tests", so a run the project does not
		// have is an error instead: run_id is globally unique, so proj-b asking for proj-a's
		// run is as much a miss as a typo.
		It("returns ErrTestRunNotFound for a missing run or another project's run", func() {
			_, su := newRun("proj-a", "run-1")
			addSpec(su, true)
			expectNotFound("proj-a", "nope")
			expectNotFound("proj-b", "run-1")
			Expect(count("proj-a", "run-1")).To(Equal(1))
		})

		It("excludes soft-deleted specs, and treats a soft-deleted run as not found", func() {
			tr, su := newRun("proj-a", "run-1")
			addSpec(su, true)
			Expect(db.Delete(addSpec(su, true)).Error).NotTo(HaveOccurred())
			Expect(count("proj-a", "run-1")).To(Equal(1))
			Expect(db.Delete(tr).Error).NotTo(HaveOccurred())
			expectNotFound("proj-a", "run-1")
		})

		// Deleting a tag soft-deletes the tags row but leaves its spec_run_tags rows behind,
		// so the tag must be filtered out by deleted_at at both tagging levels.
		It("ignores a soft-deleted tag at both the spec level and the run level", func() {
			_, su := newRun("proj-a", "run-spec")
			addSpec(su, true)
			tr, su2 := newRun("proj-a", "run-level")
			Expect(db.Create(&database.TestRunTag{TestRunID: tr.ID, TagID: jiraTag.ID}).Error).NotTo(HaveOccurred())
			addSpec(su2, false)
			Expect(count("proj-a", "run-spec")).To(Equal(1))
			Expect(count("proj-a", "run-level")).To(Equal(1))

			Expect(db.Delete(jiraTag).Error).NotTo(HaveOccurred()) // soft delete

			Expect(count("proj-a", "run-spec")).To(Equal(0))
			Expect(count("proj-a", "run-level")).To(Equal(0))
		})
	})
})
