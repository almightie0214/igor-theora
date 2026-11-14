package engine

import "context"

func (e *Engine) sameContent(ctx context.Context, base, commit string) (bool, error) {
	if base == commit {
		return true, nil
	}
	files, err := e.deps.Git.ChangedFiles(ctx, base, commit)
	if err != nil {
		return false, err
	}
	return len(files) == 0, nil
}

// An empty capture still names the candidate the round continues with.
func (e *Engine) unchangedCapture(ctx context.Context, a *attemptState, empty error) error {
	if a.round >= 2 && a.candidate != "" {
		a.result = map[string]any{"candidate_commit": a.candidate, "unchanged": true}
		return nil
	}
	if a.round != 1 {
		return empty
	}
	head, err := e.treeHead(ctx, a.worktree)
	if err != nil {
		return err
	}
	if a.candidate == "" {
		same, err := e.sameContent(ctx, a.base, head)
		if err != nil {
			return err
		}
		if same {
			allowed, err := e.unchangedGoalFix(ctx, a)
			if err != nil {
				return err
			}
			if !allowed {
				return empty
			}
		}
	}
	a.candidate = head
	a.result = map[string]any{"candidate_commit": head, "unchanged": true}
	return nil
}
