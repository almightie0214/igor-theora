package main

import (
	"context"

	"github.com/almightie0214/igor-theora/core/gitops"
)

// These local views belong to the command consumers, not the engine API.
type projectRepository interface {
	LocalIndex(context.Context, string, ...string) (string, error)
}
type hostingRepository interface {
	Upstream(context.Context, string) (string, bool, error)
}
type runRepository interface {
	hostingRepository
	RefHead(context.Context, string) (string, error)
}
type gateRepository interface {
	Head(context.Context) (string, error)
	FileAt(context.Context, string, string) ([]byte, error)
}
type statusRepository interface {
	Head(context.Context) (string, error)
	BuildChanged(context.Context, string, string) (bool, error)
	CommitExists(context.Context, string) (bool, error)
}
type gitMetadata func(context.Context, string, ...string) ([]byte, error)

// inspectProjectGit validates a project root and reports the branch HEAD names.
// The merge branch is chosen from that name by the add procedure.
func inspectProjectGit(ctx context.Context, project string) (projectRepository, string, []error) {
	repo, head, failures := gitops.InspectProject(ctx, project)
	if repo == nil {
		return nil, head, failures
	}
	return repo, head, failures
}
