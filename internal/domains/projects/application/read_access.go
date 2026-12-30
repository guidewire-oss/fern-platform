package application

import (
	"context"
	"strings"

	authDomain "github.com/guidewire-oss/fern-platform/internal/domains/auth/domain"
	"github.com/guidewire-oss/fern-platform/internal/domains/projects/domain"
)

// maxAccessibleProjects is the cap on projects considered when listing what a
// caller may read, the same one the GraphQL path uses. The TODO shared with
// it is to push team filtering into the query.
const maxAccessibleProjects = 1000

// RoleGroups names the groups that grant a role. They are not teams, so
// belonging to one gives no access to any project.
type RoleGroups struct {
	Admin   string
	Manager string
	User    string
}

// ReadAccess says which projects a user may read. It is the one rule behind
// /api/v2 and /mcp, and mirrors the v1 GraphQL resolvers: admins read every
// project, everyone else reads projects whose team is one of their groups.
//
// The zero value reads nothing.
type ReadAccess struct {
	all   bool
	teams map[string]struct{}
}

// NewReadAccess works out what user may read. A nil user reads nothing.
func NewReadAccess(user *authDomain.User, roles RoleGroups) ReadAccess {
	if user == nil {
		return ReadAccess{}
	}
	if user.IsAdmin() {
		return ReadAccess{all: true}
	}
	teams := make(map[string]struct{})
	for _, g := range user.Groups {
		name := strings.TrimPrefix(g.GroupName, "/")
		switch name {
		case "", roles.Admin, roles.Manager, roles.User:
			continue
		}
		teams[name] = struct{}{}
	}
	return ReadAccess{teams: teams}
}

// All reports whether every project is readable, so no filter is needed.
func (a ReadAccess) All() bool { return a.all }

// CanRead reports whether p is readable.
func (a ReadAccess) CanRead(p *domain.Project) bool {
	if p == nil {
		return false
	}
	if a.all {
		return true
	}
	_, ok := a.teams[string(p.Team())]
	return ok
}

// ProjectLister lists projects. *ProjectService satisfies it.
type ProjectLister interface {
	ListProjects(ctx context.Context, limit, offset int) ([]*domain.Project, int64, error)
}

// Projects returns the readable projects, in no particular order.
func (a ReadAccess) Projects(ctx context.Context, lister ProjectLister) ([]*domain.Project, error) {
	projects, _, err := lister.ListProjects(ctx, maxAccessibleProjects, 0)
	if err != nil {
		return nil, err
	}
	var readable []*domain.Project
	for _, p := range projects {
		if a.CanRead(p) {
			readable = append(readable, p)
		}
	}
	return readable, nil
}

// ProjectIDs returns the IDs of the readable projects. When All is true the
// set is nil: callers must check All first rather than read nil as "none".
func (a ReadAccess) ProjectIDs(ctx context.Context, lister ProjectLister) (map[string]struct{}, error) {
	if a.all {
		return nil, nil
	}
	projects, err := a.Projects(ctx, lister)
	if err != nil {
		return nil, err
	}
	allowed := make(map[string]struct{}, len(projects))
	for _, p := range projects {
		allowed[string(p.ProjectID())] = struct{}{}
	}
	return allowed, nil
}
