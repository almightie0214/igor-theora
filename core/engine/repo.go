package engine

import (
	"cmp"
	"context"

	"github.com/almightie0214/igor-theora/core/gitops"
)

// repo returns the project repository on branch. The repository checks run
// once per Engine; later calls check only the branch name and its commit.
// The first call keeps Deps.Git's Repo, directly or through RepoSource, so
// wrappers and branch copies share its lock. Other Git implementations open
// the project once. A failed Open is not kept; the next call opens again.
func (e *Engine) repo(ctx context.Context, branch string) (opened *gitops.Repo, err error) {
	e.repoMu.Lock()
	given, _ := e.deps.Git.(*gitops.Repo)
	if source, ok := e.deps.Git.(RepoSource); given == nil && ok {
		given = source.GitRepo()
	}
	if opened = cmp.Or(e.opened, given); opened == nil {
		opened, err = gitops.Open(ctx, e.deps.ProjectPath, e.deps.Branch)
	}
	e.opened = opened
	e.repoMu.Unlock()
	if err != nil {
		return nil, err
	}
	return opened.WithBranch(ctx, branch)
}
