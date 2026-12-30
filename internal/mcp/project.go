package mcp

import (
	"context"
	"errors"
	"strings"

	projectsDomain "github.com/guidewire-oss/fern-platform/internal/domains/projects/domain"
)

// ProjectLookup is the slice of the projects service that Caller needs.
// *projects/application.ProjectService satisfies it.
type ProjectLookup interface {
	GetProject(ctx context.Context, projectID projectsDomain.ProjectID) (*projectsDomain.Project, error)
	FindProjectsByName(ctx context.Context, name string) ([]*projectsDomain.Project, error)
	ListProjects(ctx context.Context, limit, offset int) ([]*projectsDomain.Project, int64, error)
}

// maxAmbiguousListed bounds how many candidate IDs an ambiguity error names.
const maxAmbiguousListed = 10

// resolveProject is Caller.ResolveProject. canRead is applied to an ID match
// and to every name match before anything is counted or listed.
func resolveProject(
	ctx context.Context,
	lookup ProjectLookup,
	canRead func(*projectsDomain.Project) bool,
	ref string,
) (*projectsDomain.Project, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, InvalidArgument("project is required")
	}

	project, err := lookup.GetProject(ctx, projectsDomain.ProjectID(ref))
	if err == nil && canRead(project) {
		return project, nil
	}
	if err != nil && !errors.Is(err, projectsDomain.ErrProjectNotFound) {
		return nil, err
	}

	named, err := lookup.FindProjectsByName(ctx, ref)
	if err != nil {
		return nil, err
	}
	var matches []*projectsDomain.Project
	for _, p := range named {
		if canRead(p) {
			matches = append(matches, p)
		}
	}
	switch len(matches) {
	case 0:
		return nil, NotFound("no project with ID or name %q", ref)
	case 1:
		return matches[0], nil
	}

	ids := make([]string, 0, min(len(matches), maxAmbiguousListed))
	for _, p := range matches[:min(len(matches), maxAmbiguousListed)] {
		ids = append(ids, string(p.ProjectID()))
	}
	more := ""
	if len(matches) > maxAmbiguousListed {
		more = ", ..."
	}
	return nil, InvalidArgument("%d projects are named %q; pass a project ID instead: %s%s",
		len(matches), ref, strings.Join(ids, ", "), more)
}
