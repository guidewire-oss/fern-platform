package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	authDomain "github.com/guidewire-oss/fern-platform/internal/domains/auth/domain"
	"github.com/guidewire-oss/fern-platform/internal/domains/projects/application"
	"github.com/guidewire-oss/fern-platform/internal/domains/projects/domain"
)

var accessRoles = application.RoleGroups{Admin: "admins", Manager: "managers", User: "users"}

func accessUser(role authDomain.UserRole, groups ...string) *authDomain.User {
	u := &authDomain.User{UserID: "u", Role: role}
	for _, g := range groups {
		u.Groups = append(u.Groups, authDomain.UserGroup{GroupName: g})
	}
	return u
}

func accessProject(t *testing.T, id, team string) *domain.Project {
	t.Helper()
	p, err := domain.NewProject(domain.ProjectID(id), id, domain.Team(team))
	require.NoError(t, err)
	return p
}

type listerFunc func() ([]*domain.Project, error)

func (f listerFunc) ListProjects(context.Context, int, int) ([]*domain.Project, int64, error) {
	ps, err := f()
	return ps, int64(len(ps)), err
}

func TestReadAccess_CanRead(t *testing.T) {
	tests := []struct {
		name string
		user *authDomain.User
		want bool
	}{
		{"admin", accessUser(authDomain.RoleAdmin), true},
		{"in the team", accessUser(authDomain.RoleUser, "atlas"), true},
		{"in the team, Keycloak-style path", accessUser(authDomain.RoleUser, "/atlas"), true},
		{"in another team", accessUser(authDomain.RoleUser, "borealis"), false},
		{"manager of no team", accessUser(authDomain.RoleManager, "managers"), false},
		{"no groups", accessUser(authDomain.RoleUser), false},
		{"nil user", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			access := application.NewReadAccess(tt.user, accessRoles)
			assert.Equal(t, tt.want, access.CanRead(accessProject(t, "p", "atlas")))
		})
	}
}

func TestReadAccess_RoleGroupsAreNotTeams(t *testing.T) {
	access := application.NewReadAccess(accessUser(authDomain.RoleUser, "/admins", "managers", "users", ""), accessRoles)
	for _, team := range []string{"admins", "managers", "users"} {
		assert.False(t, access.CanRead(accessProject(t, "p", team)), team)
	}
}

func TestReadAccess_ZeroValueAndNilProject(t *testing.T) {
	assert.False(t, application.ReadAccess{}.CanRead(accessProject(t, "p", "atlas")))
	assert.False(t, application.ReadAccess{}.All())
	assert.False(t, application.NewReadAccess(accessUser(authDomain.RoleAdmin), accessRoles).CanRead(nil))
}

func TestReadAccess_ProjectIDs(t *testing.T) {
	lister := listerFunc(func() ([]*domain.Project, error) {
		return []*domain.Project{accessProject(t, "a", "atlas"), accessProject(t, "b", "borealis")}, nil
	})

	ids, err := application.NewReadAccess(accessUser(authDomain.RoleUser, "atlas"), accessRoles).ProjectIDs(context.Background(), lister)
	require.NoError(t, err)
	assert.Equal(t, map[string]struct{}{"a": {}}, ids)

	ids, err = application.NewReadAccess(accessUser(authDomain.RoleUser), accessRoles).ProjectIDs(context.Background(), lister)
	require.NoError(t, err)
	assert.NotNil(t, ids)
	assert.Empty(t, ids)
}

func TestReadAccess_ProjectIDsFailsClosed(t *testing.T) {
	boom := errors.New("db down")
	ids, err := application.NewReadAccess(accessUser(authDomain.RoleUser, "atlas"), accessRoles).
		ProjectIDs(context.Background(), listerFunc(func() ([]*domain.Project, error) { return nil, boom }))
	assert.ErrorIs(t, err, boom)
	assert.Nil(t, ids)
}
