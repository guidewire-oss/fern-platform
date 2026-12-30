package mcp_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	projectsDomain "github.com/guidewire-oss/fern-platform/internal/domains/projects/domain"
	"github.com/guidewire-oss/fern-platform/internal/mcp"
)

type fakeProjects struct {
	byID      map[string]*projectsDomain.Project
	byName    map[string][]*projectsDomain.Project
	getErr    error
	findErr   error
	listErr   error
	nameCalls int
}

func (f *fakeProjects) GetProject(_ context.Context, id projectsDomain.ProjectID) (*projectsDomain.Project, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	if p, ok := f.byID[string(id)]; ok {
		return p, nil
	}
	return nil, projectsDomain.ErrProjectNotFound
}

func (f *fakeProjects) FindProjectsByName(_ context.Context, name string) ([]*projectsDomain.Project, error) {
	f.nameCalls++
	if f.findErr != nil {
		return nil, f.findErr
	}
	return f.byName[strings.ToLower(name)], nil
}

func (f *fakeProjects) ListProjects(context.Context, int, int) ([]*projectsDomain.Project, int64, error) {
	if f.listErr != nil {
		return nil, 0, f.listErr
	}
	var all []*projectsDomain.Project
	for _, p := range f.byID {
		all = append(all, p)
	}
	return all, int64(len(all)), nil
}

func readAll(*projectsDomain.Project) bool { return true }

func readOnly(ids ...string) func(*projectsDomain.Project) bool {
	return func(p *projectsDomain.Project) bool { return slices.Contains(ids, string(p.ProjectID())) }
}

func newProject(t *testing.T, id, name string) *projectsDomain.Project {
	t.Helper()
	p, err := projectsDomain.NewProject(projectsDomain.ProjectID(id), name, "team")
	require.NoError(t, err)
	return p
}

func requireToolError(t *testing.T, err error, code mcp.ErrorCode) *mcp.ToolError {
	t.Helper()
	var te *mcp.ToolError
	require.ErrorAs(t, err, &te)
	assert.Equal(t, code, te.Code)
	return te
}

func TestResolveProject_ByID(t *testing.T) {
	p := newProject(t, "proj-1", "Checkout")
	f := &fakeProjects{byID: map[string]*projectsDomain.Project{"proj-1": p}}

	got, err := mcp.ResolveProject(context.Background(), f, readAll, " proj-1 ")

	require.NoError(t, err)
	assert.Same(t, p, got)
	assert.Equal(t, 0, f.nameCalls, "an ID match must not fall through to a name search")
}

func TestResolveProject_ByName(t *testing.T) {
	p := newProject(t, "proj-1", "Checkout")
	f := &fakeProjects{byName: map[string][]*projectsDomain.Project{"checkout": {p}}}

	got, err := mcp.ResolveProject(context.Background(), f, readAll, "CheckOut")

	require.NoError(t, err)
	assert.Same(t, p, got)
}

func TestResolveProject_Ambiguous(t *testing.T) {
	f := &fakeProjects{byName: map[string][]*projectsDomain.Project{"checkout": {
		newProject(t, "proj-a", "Checkout"),
		newProject(t, "proj-b", "checkout"),
	}}}

	_, err := mcp.ResolveProject(context.Background(), f, readAll, "checkout")

	te := requireToolError(t, err, mcp.CodeInvalidArgument)
	assert.Contains(t, te.Message, "2 projects")
	assert.Contains(t, te.Message, "proj-a, proj-b")
}

func TestResolveProject_AmbiguousListIsBounded(t *testing.T) {
	var many []*projectsDomain.Project
	for i := range 15 {
		many = append(many, newProject(t, fmt.Sprintf("proj-%02d", i), "Same"))
	}
	f := &fakeProjects{byName: map[string][]*projectsDomain.Project{"same": many}}

	_, err := mcp.ResolveProject(context.Background(), f, readAll, "same")

	te := requireToolError(t, err, mcp.CodeInvalidArgument)
	assert.Contains(t, te.Message, "15 projects")
	assert.Contains(t, te.Message, "proj-09, ...")
	assert.NotContains(t, te.Message, "proj-10")
}

func TestResolveProject_NotFound(t *testing.T) {
	_, err := mcp.ResolveProject(context.Background(), &fakeProjects{}, readAll, "ghost")

	te := requireToolError(t, err, mcp.CodeNotFound)
	assert.Contains(t, te.Message, `"ghost"`)
}

func TestResolveProject_Empty(t *testing.T) {
	_, err := mcp.ResolveProject(context.Background(), &fakeProjects{}, readAll, "  ")
	requireToolError(t, err, mcp.CodeInvalidArgument)
}

func TestResolveProject_PropagatesServiceErrors(t *testing.T) {
	boom := errors.New("db down")

	_, err := mcp.ResolveProject(context.Background(), &fakeProjects{getErr: boom}, readAll, "x")
	assert.ErrorIs(t, err, boom, "a GetProject failure other than not-found must not fall through to a name search")

	_, err = mcp.ResolveProject(context.Background(), &fakeProjects{findErr: boom}, readAll, "x")
	assert.ErrorIs(t, err, boom)
}

func TestResolveProject_HiddenLooksMissing(t *testing.T) {
	hidden := newProject(t, "proj-1", "Checkout")
	f := &fakeProjects{
		byID:   map[string]*projectsDomain.Project{"proj-1": hidden},
		byName: map[string][]*projectsDomain.Project{"checkout": {hidden}},
	}

	for _, ref := range []string{"proj-1", "Checkout"} {
		_, err := mcp.ResolveProject(context.Background(), f, readOnly(), ref)
		_, missing := mcp.ResolveProject(context.Background(), &fakeProjects{}, readOnly(), ref)
		requireToolError(t, err, mcp.CodeNotFound)
		assert.Equal(t, missing.Error(), err.Error(), "the error must not reveal that the project exists")
	}
}

func TestResolveProject_AmbiguityIgnoresHidden(t *testing.T) {
	f := &fakeProjects{byName: map[string][]*projectsDomain.Project{"checkout": {
		newProject(t, "proj-a", "Checkout"),
		newProject(t, "proj-b", "Checkout"),
		newProject(t, "proj-c", "Checkout"),
	}}}

	got, err := mcp.ResolveProject(context.Background(), f, readOnly("proj-b"), "checkout")
	require.NoError(t, err)
	assert.Equal(t, projectsDomain.ProjectID("proj-b"), got.ProjectID())

	_, err = mcp.ResolveProject(context.Background(), f, readOnly("proj-a", "proj-b"), "checkout")
	te := requireToolError(t, err, mcp.CodeInvalidArgument)
	assert.Contains(t, te.Message, "2 projects")
	assert.NotContains(t, te.Message, "proj-c")
}
