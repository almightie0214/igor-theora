package engine

import (
	"cmp"
	"context"

	"github.com/almightie0214/igor-theora/core/gitops"
)

// repo returns the project repository on branch. The repository checks run
// once per Engine; later calls check only the branch name and its commit.
// The first call keeps Deps.Git when it is a *gitops.Repo, because that Repo
// was already opened on the same project; otherwise (a wrapper or another
// Git) it opens the project. A failed Open returns nil and is not kept, so
// the next call opens again.
func (e *Engine) repo(ctx context.Context, branch string) (opened *gitops.Repo, err error) {
	e.repoMu.Lock()
	given, _ := e.deps.Git.(*gitops.Repo)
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
