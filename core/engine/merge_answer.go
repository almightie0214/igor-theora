package engine

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// answeredMerge is the one non-startup entry that continues existing stage work.
func (e *Engine) answeredMerge(ctx context.Context, task graph.Task) (*attemptState, error) {
	runs, err := e.deps.Store.Runs(ctx, ref(task), &task.Attempt)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(e.deps.ProjectPath, ".theora", "worktrees", "integration")
	run, ok := latestAskedMerge(runs, path)
	if !ok {
		return nil, nil
	}
	a, err := e.restartAttempt(ctx, task)
	if err != nil {
		e.deps.Logger.Warn("merge entry reset", "task", task.GoalID+"/"+task.ID, "attempt", task.Attempt, "error", err)
		return nil, nil
	}
	if a == nil {
		return nil, nil
	}
	a.entry, a.restartedMerge = "merge", true
	// Read only the answer on this merge, not a prior implement question.
	a.packet.Operator = nil
	if err := e.operatorAnswer(ctx, a, run.ID); err != nil {
		return nil, err
	}
	if a.packet.Operator != nil {
		a.stashCheckout = strings.EqualFold(strings.TrimSpace(a.packet.Operator.Answer), "stash")
	}
	return a, nil
}

func latestAskedMerge(runs []store.Run, integration string) (store.Run, bool) {
	index := -1
	for i, run := range runs {
		if run.Stage == "merge" {
			index = i
		}
	}
	if index < 0 {
		return store.Run{}, false
	}
	merge := runs[index]
	if merge.Status != "failed" || merge.Failure != graph.NeedsInput {
		return store.Run{}, false
	}
	for _, run := range runs[index+1:] {
		if run.Stage == "maestro" {
			continue
		}
		if run.Stage != "gate" || run.Worktree != integration || run.Status == "running" || run.StartedAt.Before(merge.StartedAt) || run.FinishedAt.After(merge.FinishedAt) {
			return store.Run{}, false
		}
	}
	return merge, true
}
