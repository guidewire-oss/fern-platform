package tools_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	authDomain "github.com/guidewire-oss/fern-platform/internal/domains/auth/domain"
	projectsApp "github.com/guidewire-oss/fern-platform/internal/domains/projects/application"
	projectsInfra "github.com/guidewire-oss/fern-platform/internal/domains/projects/infrastructure"
	testingApp "github.com/guidewire-oss/fern-platform/internal/domains/testing/application"
	testingInfra "github.com/guidewire-oss/fern-platform/internal/domains/testing/infrastructure"
	"github.com/guidewire-oss/fern-platform/internal/mcp"
	"github.com/guidewire-oss/fern-platform/internal/mcp/tools"
	"github.com/guidewire-oss/fern-platform/pkg/database"
)

// These tests call the real tools over HTTP, backed by the real services and
// a seeded database. Two teams have one project each called "Checkout".

var t0 = time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)

func seed(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1) // each connection has its own :memory: database
	require.NoError(t, db.AutoMigrate(&database.ProjectDetails{}, &database.TestRun{}, &database.SuiteRun{}, &database.SpecRun{}, &database.Tag{}))

	for _, p := range []database.ProjectDetails{
		{ProjectID: "atlas-1", Name: "Checkout", Team: "atlas", IsActive: true},
		{ProjectID: "atlas-2", Name: "billing", Team: "atlas", IsActive: true},
		{ProjectID: "boreal-1", Name: "Checkout", Team: "borealis", IsActive: true},
	} {
		require.NoError(t, db.Create(&p).Error)
	}
	// atlas-1: one run a day. Day 2 failed; the rest passed, stored as "completed".
	for day := range 5 {
		run := database.TestRun{
			ProjectID: "atlas-1", RunID: fmt.Sprintf("run-%d", day), Branch: "main", CommitSHA: fmt.Sprintf("c%d", day),
			Status: "completed", StartTime: t0.AddDate(0, 0, day), TotalTests: 10, PassedTests: 9, SkippedTests: 1, Duration: 2000,
		}
		if day == 2 {
			run.Status, run.Branch, run.PassedTests, run.FailedTests = "failed", "feature", 6, 3
		}
		require.NoError(t, db.Create(&run).Error)
		clean := database.SuiteRun{TestRunID: run.ID, SuiteName: "cart", StartTime: run.StartTime, TotalSpecs: 5, PassedSpecs: 5}
		pay := database.SuiteRun{TestRunID: run.ID, SuiteName: "pay", StartTime: run.StartTime, TotalSpecs: 5, PassedSpecs: 5 - run.FailedTests, FailedSpecs: run.FailedTests}
		if day == 4 {
			pay.Tags = []database.Tag{{Name: "nightly"}}
		}
		require.NoError(t, db.Create(&clean).Error)
		require.NoError(t, db.Create(&pay).Error)
	}
	require.NoError(t, db.Create(&database.TestRun{ProjectID: "boreal-1", RunID: "secret-run", Status: "completed", StartTime: t0, TotalTests: 1, PassedTests: 1}).Error)
	return db
}

func user(role authDomain.UserRole, teams ...string) *authDomain.User {
	u := &authDomain.User{UserID: "u", Role: role}
	for _, team := range teams {
		u.Groups = append(u.Groups, authDomain.UserGroup{GroupName: team})
	}
	return u
}

func connect(t *testing.T, db *gorm.DB, as *authDomain.User) *sdk.ClientSession {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	mcp.Mount(r, mcp.Options{
		Enabled: true,
		Info:    mcp.ServerInfo{Name: "fern", Version: "test"},
		Tools:   tools.All(),
		Deps: mcp.Deps{
			Projects: projectsApp.NewProjectService(projectsInfra.NewGormProjectRepository(db), nil),
			Runs:     testingApp.NewRunLookupService(testingInfra.NewTestRunQueryRepo(db), testingInfra.NewRunLookupRepo(db)),
		},
	}, func(c *gin.Context) { c.Set("user", as) })
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	session, err := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "0"}, nil).
		Connect(context.Background(), &sdk.StreamableClientTransport{Endpoint: srv.URL + mcp.Path}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })
	return session
}

type args = map[string]any

// call returns the tool's text, and decodes it into out when it succeeded.
func call(t *testing.T, s *sdk.ClientSession, tool string, in args, out any) (text string, isError bool) {
	t.Helper()
	res, err := s.CallTool(context.Background(), &sdk.CallToolParams{Name: tool, Arguments: in})
	require.NoError(t, err)
	require.Len(t, res.Content, 1)
	text = res.Content[0].(*sdk.TextContent).Text
	if !res.IsError && out != nil {
		require.NoError(t, json.Unmarshal([]byte(text), out))
	}
	return text, res.IsError
}

func runIDs(out tools.ListTestRunsOutput) []string {
	ids := []string{}
	for _, r := range out.Items {
		ids = append(ids, r.RunID)
	}
	return ids
}

func TestListProjects(t *testing.T) {
	db := seed(t)
	atlas := connect(t, db, user(authDomain.RoleUser, "atlas"))

	var page mcp.Page[tools.ProjectSummary]
	text, _ := call(t, atlas, "list_projects", nil, &page)
	require.Len(t, page.Items, 2, text)
	assert.Equal(t, "billing", page.Items[0].Name, "sorted by name, ignoring case")
	assert.Empty(t, page.Items[0].LastRunAt)
	assert.Nil(t, page.Items[0].RecentPassRate)
	checkout := page.Items[1]
	assert.Equal(t, "atlas-1", checkout.ID)
	assert.Equal(t, "2026-12-05T08:00:00Z", checkout.LastRunAt)
	require.NotNil(t, checkout.RecentPassRate)
	assert.InDelta(t, 0.84, *checkout.RecentPassRate, 1e-9, "42 of 50 passed; the skipped ones count against it")
	assert.NotContains(t, text, "boreal")

	call(t, connect(t, db, user(authDomain.RoleAdmin)), "list_projects", args{"query": "CHECK"}, &page)
	assert.Len(t, page.Items, 2)
	page = mcp.Page[tools.ProjectSummary]{}
	call(t, connect(t, db, user(authDomain.RoleUser)), "list_projects", nil, &page)
	assert.Empty(t, page.Items)
}

func TestListProjects_Pages(t *testing.T) {
	s := connect(t, seed(t), user(authDomain.RoleAdmin))
	var seen []string
	in := args{"limit": 1}
	for range 5 {
		var page mcp.Page[tools.ProjectSummary]
		call(t, s, "list_projects", in, &page)
		for _, p := range page.Items {
			seen = append(seen, p.ID)
		}
		if page.NextCursor == "" {
			break
		}
		in["cursor"] = page.NextCursor
	}
	assert.Equal(t, []string{"atlas-2", "atlas-1", "boreal-1"}, seen)
}

func TestListTestRuns_Filters(t *testing.T) {
	s := connect(t, seed(t), user(authDomain.RoleUser, "atlas"))
	tests := map[string]struct {
		in   args
		want []string
	}{
		"all, newest first":      {args{}, []string{"run-4", "run-3", "run-2", "run-1", "run-0"}},
		"passed":                 {args{"status": "passed"}, []string{"run-4", "run-3", "run-1", "run-0"}},
		"failed, any case":       {args{"status": "Failed"}, []string{"run-2"}},
		"running":                {args{"status": "running"}, []string{}},
		"branch":                 {args{"branch": "feature"}, []string{"run-2"}},
		"tag, any case":          {args{"tag": "Nightly"}, []string{"run-4"}},
		"until includes the day": {args{"since": "2026-12-02", "until": "2026-12-03"}, []string{"run-2", "run-1"}},
		"exact times":            {args{"since": "2026-12-04T08:00:00Z", "until": "2026-12-05T07:59:59Z"}, []string{"run-3"}},
		"by ID rather than name": {args{"project": "atlas-1", "limit": 1}, []string{"run-4"}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if tt.in["project"] == nil {
				tt.in["project"] = "checkout"
			}
			var out tools.ListTestRunsOutput
			text, isError := call(t, s, "list_test_runs", tt.in, &out)
			require.False(t, isError, text)
			assert.Equal(t, "atlas-1", out.ProjectID, "the name must resolve to the caller's own Checkout")
			assert.Equal(t, tt.want, runIDs(out))
		})
	}
}

func TestListTestRuns_PagesWithoutGapsOrRepeats(t *testing.T) {
	s := connect(t, seed(t), user(authDomain.RoleUser, "atlas"))
	var seen []string
	in := args{"project": "atlas-1", "limit": 2}
	for range 5 {
		var out tools.ListTestRunsOutput
		call(t, s, "list_test_runs", in, &out)
		require.NotNil(t, out.Total)
		assert.EqualValues(t, 5, *out.Total)
		seen = append(seen, runIDs(out)...)
		if out.NextCursor == "" {
			break
		}
		in["cursor"] = out.NextCursor
	}
	assert.Equal(t, []string{"run-4", "run-3", "run-2", "run-1", "run-0"}, seen)
}

func TestListTestRuns_BadArguments(t *testing.T) {
	s := connect(t, seed(t), user(authDomain.RoleUser, "atlas"))
	forged := "azE6bm9uc2Vuc2U" // k1:nonsense
	for name, in := range map[string]args{
		"status":        {"status": "completed"},
		"since":         {"since": "last week"},
		"until":         {"until": "2026-13-01"},
		"range":         {"since": "2026-12-05", "until": "2026-12-01"},
		"cursor":        {"cursor": "nope"},
		"forged cursor": {"cursor": forged},
	} {
		t.Run(name, func(t *testing.T) {
			in["project"] = "atlas-1"
			text, isError := call(t, s, "list_test_runs", in, nil)
			assert.True(t, isError)
			assert.Contains(t, text, "invalid_argument: ")
		})
	}
}

func TestGetTestRun(t *testing.T) {
	s := connect(t, seed(t), user(authDomain.RoleUser, "atlas"))

	var out tools.GetTestRunOutput
	text, isError := call(t, s, "get_test_run", args{"run_id": "run-2"}, &out)
	require.False(t, isError, text)
	assert.Equal(t, "Checkout", out.ProjectName)
	assert.Equal(t, "failed", out.Status)
	assert.Equal(t, "c2", out.Commit)
	assert.EqualValues(t, 2000, out.DurationMs)
	assert.Equal(t, tools.Counts{Total: 10, Passed: 6, Failed: 3, Skipped: 1}, out.Counts)
	require.Len(t, out.Suites, 2)
	assert.Equal(t, "pay", out.Suites[0].Name, "failing suites come first")
	assert.Equal(t, 3, out.Suites[0].Failed)
	assert.Equal(t, 2, out.SuiteCount)
	assert.False(t, out.Truncated)

	out = tools.GetTestRunOutput{}
	call(t, s, "get_test_run", args{"run_id": "run-0"}, &out)
	assert.Equal(t, "passed", out.Status, `stored as "completed"`)
}

func TestGetTestRun_LongSuiteListIsCut(t *testing.T) {
	db := seed(t)
	var run database.TestRun
	require.NoError(t, db.First(&run, "run_id = ?", "run-2").Error)
	many := make([]database.SuiteRun, 2000)
	for i := range many {
		many[i] = database.SuiteRun{TestRunID: run.ID, SuiteName: fmt.Sprintf("suite with a longish name %04d", i), StartTime: t0, TotalSpecs: 1, PassedSpecs: 1}
	}
	require.NoError(t, db.CreateInBatches(many, 100).Error)

	var out tools.GetTestRunOutput
	text, _ := call(t, connect(t, db, user(authDomain.RoleAdmin)), "get_test_run", args{"run_id": "run-2"}, &out)
	assert.True(t, out.Truncated)
	assert.Equal(t, 2002, out.SuiteCount)
	assert.Equal(t, "pay", out.Suites[0].Name)
	assert.Less(t, len(text), mcp.MaxResponseBytes+1024)
}

func TestOtherTeamsDataLooksMissing(t *testing.T) {
	s := connect(t, seed(t), user(authDomain.RoleUser, "atlas"))

	hidden, isError := call(t, s, "get_test_run", args{"run_id": "secret-run"}, nil)
	assert.True(t, isError)
	assert.Equal(t, `not_found: no test run with ID "secret-run"`, hidden)
	missing, _ := call(t, s, "get_test_run", args{"run_id": "no-such-run"}, nil)
	assert.Equal(t, `not_found: no test run with ID "no-such-run"`, missing)

	text, isError := call(t, s, "list_test_runs", args{"project": "boreal-1"}, nil)
	assert.True(t, isError)
	assert.Equal(t, `not_found: no project with ID or name "boreal-1"`, text)
}
