package mcp

import (
	"context"
	"errors"
	"strings"

	projectsDomain "github.com/guidewire-oss/fern-platform/internal/domains/projects/domain"
)

// ProjectLookup is the slice of the projects service the resolver needs.
// *projects/application.ProjectService satisfies it.
type ProjectLookup interface {
	GetProject(ctx context.Context, projectID projectsDomain.ProjectID) (*projectsDomain.Project, error)
	FindProjectsByName(ctx context.Context, name string) ([]*projectsDomain.Project, error)
}

// maxAmbiguousListed bounds how many candidate IDs an ambiguity error names.
const maxAmbiguousListed = 10

// ResolveProject finds a project from what an assistant passed as "project":
// an exact project ID first, then a name, ignoring case.
//
// Project names are not unique. When several projects share the name, the
// error lists their IDs so the assistant can retry with one.
//
// The resolver does not check access. Callers must apply project-level
// authorization (#252) to the result, and before the candidate list in an
// ambiguity error, once that exists.
func ResolveProject(ctx context.Context, lookup ProjectLookup, ref string) (*projectsDomain.Project, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, InvalidArgument("project is required")
	}

	project, err := lookup.GetProject(ctx, projectsDomain.ProjectID(ref))
	if err == nil {
		return project, nil
	}
	if !errors.Is(err, projectsDomain.ErrProjectNotFound) {
		return nil, err
	}

	matches, err := lookup.FindProjectsByName(ctx, ref)
	if err != nil {
		return nil, err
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
