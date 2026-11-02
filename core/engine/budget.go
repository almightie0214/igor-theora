package engine

import (
	"context"
	"encoding/json"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func currentAttemptRuns(runs []store.Run, attempt int) []store.Run {
	out := make([]store.Run, 0, len(runs))
	for _, run := range runs {
		if run.Attempt == attempt && run.Stage != "maestro" {
			out = append(out, run)
		}
	}
	return out
}

type budgetNote struct {
	Action *struct{ Action, Reason string } `json:"operator_action"`
}

// Retry and reopen reuse attempt numbers; the boundary note may sit on a Maestro row.
func (e *Engine) runsAfterRetry(ctx context.Context, task graph.Task) ([]store.Run, error) {
	runs, err := e.deps.Store.Runs(ctx, ref(task), nil)
	if err != nil {
		return nil, err
	}
	start := 0
	for i, run := range runs {
		events, err := e.deps.Store.Events(ctx, run.ID)
		if err != nil {
			return nil, err
		}
		for _, event := range events {
			var note budgetNote
			if event.Kind == "note" && json.Unmarshal([]byte(event.Payload), &note) == nil && note.Action != nil && (note.Action.Action == "retry" || note.Action.Action == "reopen") {
				start = i + 1
			}
		}
	}
	return runs[start:], nil
}

func (e *Engine) restartReady(ctx context.Context, a *attemptState) error {
	// Publication is judged before requiring a worktree; it may already be removed.
	if a.entry != "merge" || len(a.validated) == 0 {
		if err := e.checkRestartTree(ctx, a); err != nil {
			return err
		}
	}
	return nil
}
