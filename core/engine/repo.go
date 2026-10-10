package engine

import (
	"context"

	"github.com/almightie0214/igor-theora/core/gitops"
)

// repo returns the project repository on branch. The repository checks run
// once per Engine; later calls check only the branch name and its commit. A
// failed Open is not kept, so the next call opens again.
func (e *Engine) repo(ctx context.Context, branch string) (*gitops.Repo, error) {
	e.repoMu.Lock()
	opened := e.opened
	if opened == nil {
		repo, err := gitops.Open(ctx, e.deps.ProjectPath, e.deps.Branch)
		if err != nil {
			e.repoMu.Unlock()
			return nil, err
		}
		e.opened, opened = repo, repo
	}
	e.repoMu.Unlock()
	return opened.WithBranch(ctx, branch)
}
