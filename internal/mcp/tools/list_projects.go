package tools

import (
	"cmp"
	"context"
	"slices"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	projectsDomain "github.com/guidewire-oss/fern-platform/internal/domains/projects/domain"
	"github.com/guidewire-oss/fern-platform/internal/mcp"
)

// recentRuns is how many runs a project's recent pass rate covers.
const recentRuns = 10

// ListProjectsInput is the input of list_projects.
type ListProjectsInput struct {
	Query string `json:"query,omitempty" jsonschema:"only projects whose name, ID or team contains this text, ignoring case"`
	mcp.PageInput
}

// ProjectSummary is one project in list_projects.
type ProjectSummary struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Team           string   `json:"team,omitempty"`
	LastRunAt      string   `json:"last_run_at,omitempty" jsonschema:"start time of the newest run; absent if the project has no runs"`
	RecentPassRate *float64 `json:"recent_pass_rate,omitempty" jsonschema:"share of tests that passed in the last 10 runs, 0 to 1; skipped tests count as not passed"`
}

// ListProjects is the list_projects tool.
func ListProjects() mcp.Tool {
	const name = "list_projects"
	return mcp.Tool{
		Name: name,
		Register: func(env *mcp.Env) {
			mcp.AddTool(env, &sdk.Tool{
				Name: name,
				Description: "List the Fern projects you can read, with their last run time and recent pass rate. " +
					"Use this first when you don't know the exact project, or to compare projects. " +
					"Other tools accept a project's ID or its name.",
				Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
			}, listProjects)
		},
	}
}

func listProjects(ctx context.Context, caller *mcp.Caller, in ListProjectsInput) (mcp.Page[ProjectSummary], error) {
	var none mcp.Page[ProjectSummary]
	window, err := mcp.ResolvePage(in.PageInput)
	if err != nil {
		return none, err
	}
	projects, err := caller.ReadableProjects(ctx)
	if err != nil {
		return none, err
	}
	if query := strings.ToLower(strings.TrimSpace(in.Query)); query != "" {
		projects = slices.DeleteFunc(projects, func(p *projectsDomain.Project) bool {
			return !strings.Contains(strings.ToLower(p.Name()), query) &&
				!strings.Contains(strings.ToLower(string(p.ProjectID())), query) &&
				!strings.Contains(strings.ToLower(string(p.Team())), query)
		})
	}
	slices.SortFunc(projects, func(a, b *projectsDomain.Project) int {
		return cmp.Or(
			cmp.Compare(strings.ToLower(a.Name()), strings.ToLower(b.Name())),
			cmp.Compare(a.ProjectID(), b.ProjectID()))
	})
	projects = projects[min(window.Offset, len(projects)):]
	projects = projects[:min(window.FetchLimit(), len(projects))]

	activity, err := caller.RecentActivity(ctx, projects, recentRuns)
	if err != nil {
		return none, err
	}
	rows := make([]ProjectSummary, len(projects))
	for i, p := range projects {
		rows[i] = ProjectSummary{ID: string(p.ProjectID()), Name: p.Name(), Team: string(p.Team())}
		if a, ok := activity[rows[i].ID]; ok {
			rows[i].LastRunAt = formatTime(a.LastRunAt)
			rows[i].RecentPassRate = passRate(a.PassedTests, a.TotalTests)
		}
	}
	return mcp.BuildPage(window, rows), nil
}
