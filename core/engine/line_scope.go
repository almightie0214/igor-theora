package engine

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/almightie0214/igor-theora/core/gitops"
)

func (e *Engine) checkBudgetWorktree(ctx context.Context, a *attemptState) error {
	if e.deps.ReadLineBudget == nil {
		return nil
	}
	_, err := e.deps.Git.FileAt(ctx, a.base, "theora.budget.json")
	absent := errors.Is(err, gitops.ErrFileNotFound)
	if err != nil && !absent {
		return err
	}
	root, err := os.OpenRoot(a.worktree)
	if err != nil {
		return err
	}
	defer root.Close()
	info, err := root.Lstat("theora.budget.json")
	if os.IsNotExist(err) && absent {
		return nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("theora.budget.json is outside Task scope")
	}
	// Git compares the clean-filtered representation that capture will record.
	changed, err := e.deps.Git.Local(ctx, a.worktree, "diff", "--name-only", "-z", a.base, "--", "theora.budget.json")
	if err != nil {
		return err
	}
	if absent || changed != "" {
		return fmt.Errorf("theora.budget.json is outside Task scope")
	}
	return nil
}
