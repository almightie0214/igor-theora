package engine

import (
	"context"

	"github.com/almightie0214/igor-theora/core/gitops"
)

// RepoGit connects a real repository to the engine's Git contract.
type RepoGit struct{ *gitops.Repo }

func (r RepoGit) Bind(ctx context.Context, branch string) (Git, error) {
	repo, err := r.WithBranch(ctx, branch)
	if err != nil {
		return nil, err
	}
	return RepoGit{Repo: repo}, nil
}

func (e *Engine) repo(ctx context.Context, branch string) (Git, error) {
	return e.deps.Git.Bind(ctx, branch)
}
