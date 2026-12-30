package mcp

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	authDomain "github.com/guidewire-oss/fern-platform/internal/domains/auth/domain"
	authInterfaces "github.com/guidewire-oss/fern-platform/internal/domains/auth/interfaces"
	projectsApp "github.com/guidewire-oss/fern-platform/internal/domains/projects/application"
	projectsDomain "github.com/guidewire-oss/fern-platform/internal/domains/projects/domain"
)

// identity is who sent the request, as the auth middleware established it.
type identity struct {
	user           *authDomain.User
	serviceAccount bool
}

type identityKey struct{}

func withIdentity(ctx context.Context, id identity) context.Context {
	return context.WithValue(ctx, identityKey{}, id)
}

func identityFrom(ctx context.Context) (identity, bool) {
	id, ok := ctx.Value(identityKey{}).(identity)
	return id, ok && id.user != nil
}

// identify copies the authenticated user from the gin context to the request
// context, which is the one that reaches tool handlers.
func identify(c *gin.Context) {
	if user, ok := authInterfaces.GetAuthUser(c); ok && user != nil {
		c.Request = c.Request.WithContext(withIdentity(c.Request.Context(), identity{
			user:           user,
			serviceAccount: c.GetBool("is_service_account"),
		}))
	}
	c.Next()
}

// requireIdentity answers 401 to any request without an identified user,
// whatever middleware ran, or didn't, before it.
func requireIdentity(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := identityFrom(r.Context()); !ok {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"Authentication required"}`))
			return
		}
		next.ServeHTTP(w, r)
	})
}

var errNoIdentity = errors.New("tool called without an identified user")

// Caller is the user behind one tool call. It is a tool's only route to
// projects and their runs, so a tool can't return what the user may not read.
type Caller struct {
	identity
	access   projectsApp.ReadAccess
	projects ProjectLookup
	runs     RunLookup
}

func newCaller(ctx context.Context, env *Env) (*Caller, error) {
	id, ok := identityFrom(ctx)
	if !ok {
		return nil, errNoIdentity
	}
	return &Caller{
		identity: id,
		access:   projectsApp.NewReadAccess(id.user, env.roleGroups),
		projects: env.projects,
		runs:     env.runs,
	}, nil
}

// UserID returns the caller's user ID.
func (c *Caller) UserID() string { return c.user.UserID }

// ReadableProjects returns the projects the caller may read, unsorted.
func (c *Caller) ReadableProjects(ctx context.Context) ([]*projectsDomain.Project, error) {
	return c.access.Projects(ctx, c.projects)
}

// ReadableProjectIDs returns the IDs of the projects the caller may read.
// all is true for admins: ids is then nil and no filter is needed. Tools that
// query across projects must pass the result to the query.
func (c *Caller) ReadableProjectIDs(ctx context.Context) (ids map[string]struct{}, all bool, err error) {
	ids, err = c.access.ProjectIDs(ctx, c.projects)
	if err != nil {
		return nil, false, err
	}
	return ids, c.access.All(), nil
}

// ResolveProject finds a project from what an assistant passed as "project":
// an exact project ID first, then a name, ignoring case.
//
// A project the caller can't read is treated as if it didn't exist, so the
// error doesn't reveal it. Project names are not unique; when several readable
// projects share the name, the error lists their IDs so the assistant can
// retry with one.
func (c *Caller) ResolveProject(ctx context.Context, ref string) (*projectsDomain.Project, error) {
	return resolveProject(ctx, c.projects, c.access.CanRead, ref)
}
