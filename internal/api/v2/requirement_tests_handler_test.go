package v2_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	apiv2 "github.com/guidewire-oss/fern-platform/internal/api/v2"
	tagsdomain "github.com/guidewire-oss/fern-platform/internal/domains/tags/domain"
)

type fakeJiraLookup struct {
	count      int
	err        error
	gotKey     string // empty until called
	gotRun     string
	gotProject string
}

func (f *fakeJiraLookup) CountJiraTaggedTestsInRun(_ context.Context, projectID, runID, issueKey string) (int, error) {
	f.gotKey, f.gotRun, f.gotProject = issueKey, runID, projectID
	return f.count, f.err
}

type requirementTestsResp struct {
	ProjectID      string `json:"projectId"`
	RunID          string `json:"runId"`
	RequirementKey string `json:"requirementKey"`
	HasTests       bool   `json:"hasTests"`
	TestCount      int    `json:"testCount"`
}

func TestRequirementTestsHandler(t *testing.T) {
	p1 := fakeScope{allowed: allow("p1")}
	cases := []struct {
		name       string
		pid, key   string
		repo       *fakeJiraLookup
		scope      apiv2.ProjectScoper
		wantCode   int
		wantCalled bool
	}{
		{"run has tagged tests", "p1", "GWCP-12345", &fakeJiraLookup{count: 3}, p1, http.StatusOK, true},
		{"run has no tagged tests", "p1", "GWCP-12345", &fakeJiraLookup{}, p1, http.StatusOK, true},
		{"lowercase key accepted", "p1", "gwcp-12345", &fakeJiraLookup{count: 3}, p1, http.StatusOK, true},
		{"unrestricted caller", "any", "GWCP-1", &fakeJiraLookup{count: 1}, fakeScope{unrestricted: true}, http.StatusOK, true},
		{"nil scope", "any", "GWCP-1", &fakeJiraLookup{}, nil, http.StatusOK, true},
		{"invalid key", "p1", "not-a-key", &fakeJiraLookup{}, p1, http.StatusBadRequest, false},
		{"foreign project", "other", "GWCP-1", &fakeJiraLookup{count: 3}, p1, http.StatusForbidden, false},
		// Access is decided before the key is looked at: no project access is 403 even for a bad key.
		{"foreign project with invalid key", "other", "not-a-key", &fakeJiraLookup{}, p1, http.StatusForbidden, false},
		{"scope error", "p1", "GWCP-1", &fakeJiraLookup{}, fakeScope{err: errors.New("boom")}, http.StatusInternalServerError, false},
		{"scope error with invalid key", "p1", "not-a-key", &fakeJiraLookup{}, fakeScope{err: errors.New("boom")}, http.StatusInternalServerError, false},
		{"repo error", "p1", "GWCP-1", &fakeJiraLookup{err: errors.New("db down")}, p1, http.StatusInternalServerError, true},
		// A run the project does not have is 404, not 200 with a zero count. The count is
		// set to prove the handler never reports it alongside the error.
		{"run not found", "p1", "GWCP-1", &fakeJiraLookup{count: 3, err: fmt.Errorf("lookup: %w", tagsdomain.ErrTestRunNotFound)}, p1, http.StatusNotFound, true},
	}
	gin.SetMode(gin.TestMode)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := gin.New()
			apiv2.NewRequirementTestsHandler(tc.repo).WithScope(tc.scope).Register(r.Group("/api/v2"))
			w := httptest.NewRecorder()
			path := fmt.Sprintf("/api/v2/projects/%s/test-runs/run-9/requirements/%s/tests", tc.pid, tc.key)
			r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))

			if w.Code != tc.wantCode {
				t.Fatalf("code = %d, want %d; body=%s", w.Code, tc.wantCode, w.Body.String())
			}
			if called := tc.repo.gotKey != ""; called != tc.wantCalled {
				t.Fatalf("repo called = %v, want %v", called, tc.wantCalled)
			}
			if tc.wantCode == http.StatusNotFound {
				if got := strings.TrimSpace(w.Body.String()); got != `{"error":"test run not found"}` {
					t.Errorf("body = %s, want the test-run-not-found error", got)
				}
			}
			if tc.wantCode != http.StatusOK {
				return
			}
			if tc.repo.gotProject != tc.pid {
				t.Errorf("projectID passed = %q, want %q", tc.repo.gotProject, tc.pid)
			}
			if tc.repo.gotRun != "run-9" {
				t.Errorf("runID passed = %q, want run-9", tc.repo.gotRun)
			}
			if strings.Contains(w.Body.String(), "issueKey") {
				t.Errorf("body still uses the jira-specific field name: %s", w.Body.String())
			}
			var resp requirementTestsResp
			if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			want := requirementTestsResp{tc.pid, "run-9", strings.ToUpper(tc.key), tc.repo.count > 0, tc.repo.count}
			if resp != want {
				t.Errorf("response = %+v, want %+v", resp, want)
			}
		})
	}
}
