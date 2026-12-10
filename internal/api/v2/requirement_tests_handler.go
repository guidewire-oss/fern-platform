package v2

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/guidewire-oss/fern-platform/internal/domains/integrations"
	tagsdomain "github.com/guidewire-oss/fern-platform/internal/domains/tags/domain"
)

// JiraTestLookup counts the tests in a run tagged with a JIRA issue key.
// integrations.CoverageService satisfies it. The count is 0 for a run with
// nothing tagged; a run the project does not have is tagsdomain.ErrTestRunNotFound.
type JiraTestLookup interface {
	CountJiraTaggedTestsInRun(ctx context.Context, projectID, runID, issueKey string) (int, error)
}

// RequirementTestsHandler serves GET /projects/:projectId/test-runs/:runId/requirements/:key/tests.
//
// The route and its response use Fern's neutral "requirement" term, like the
// requirementCoverage GraphQL query, so the public URL does not name the tool
// the requirements come from. JIRA is the only source today: a requirement key
// is a JIRA issue key, and the lookup counts the tests carrying its jira tag.
type RequirementTestsHandler struct {
	repo  JiraTestLookup
	scope ProjectScoper
}

func NewRequirementTestsHandler(repo JiraTestLookup) *RequirementTestsHandler {
	return &RequirementTestsHandler{repo: repo}
}

// WithScope attaches the project read-access boundary. Nil disables it.
func (h *RequirementTestsHandler) WithScope(s ProjectScoper) *RequirementTestsHandler {
	h.scope = s
	return h
}

func (h *RequirementTestsHandler) Register(rg *gin.RouterGroup) {
	rg.GET("/projects/:projectId/test-runs/:runId/requirements/:key/tests", h.get)
}

type requirementTestsResponse struct {
	ProjectID      string `json:"projectId"`
	RunID          string `json:"runId"`
	RequirementKey string `json:"requirementKey"`
	HasTests       bool   `json:"hasTests"`
	TestCount      int    `json:"testCount"`
}

// authorize checks project access and then validates the requirement key, writing the
// error response itself. Access comes first so a caller without access to the
// project gets 403 whatever the key looks like. It returns the upper-cased key
// and false on rejection.
func (h *RequirementTestsHandler) authorize(c *gin.Context, projectID string) (string, bool) {
	if h.scope != nil {
		allowed, unrestricted, err := h.scope.AccessibleProjects(c)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "authorization failed"})
			return "", false
		}
		if _, ok := allowed[projectID]; !unrestricted && !ok {
			c.JSON(http.StatusForbidden, gin.H{"error": "no access to project"})
			return "", false
		}
	}
	key := strings.ToUpper(c.Param("key"))
	if !integrations.JiraKeyPattern.MatchString(key) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid requirement key"})
		return "", false
	}
	return key, true
}

func (h *RequirementTestsHandler) get(c *gin.Context) {
	projectID, runID := c.Param("projectId"), c.Param("runId")
	key, ok := h.authorize(c, projectID)
	if !ok {
		return
	}
	count, err := h.repo.CountJiraTaggedTestsInRun(c.Request.Context(), projectID, runID, key)
	// A run this project does not have is 404, never 200 with a zero count: a caller
	// gating on hasTests must not read a mistyped or foreign run id as "no tests".
	if errors.Is(err, tagsdomain.ErrTestRunNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "test run not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "lookup failed"})
		return
	}
	c.JSON(http.StatusOK, requirementTestsResponse{ProjectID: projectID, RunID: runID, RequirementKey: key, HasTests: count > 0, TestCount: count})
}
