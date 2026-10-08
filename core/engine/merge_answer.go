package engine

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// answeredMerge continues a ready task into merge after an operator answer.
// providerEntry is the other non-startup continuation (§17.16).
func (e *Engine) answeredMerge(ctx context.Context, task graph.Task) (*attemptState, error) {
	runs, err := e.deps.Store.Runs(ctx, ref(task), &task.Attempt)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(e.deps.ProjectPath, ".theora", "worktrees", "integration")
	_, ok := latestAskedMerge(runs, path)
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
	// restartAttempt reads the accepted answer and any completed stash note.
	return a, nil
}

// attemptNotes reconstructs the operator packet and pending merge-side action.
func (e *Engine) attemptNotes(ctx context.Context, a *attemptState, run store.Run, events []store.Event) error {
	if err := e.operatorAnswer(ctx, a, run.ID); err != nil {
		return err
	}
	if run.Stage != "merge" {
		return nil
	}
	for _, event := range events {
		if event.Kind != "note" {
			continue
		}
		var note struct {
			Operator *struct {
				Answer string
				By     string `json:"by"`
			} `json:"operator_answer"`
			Done bool `json:"stash_checkout_done"`
		}
		if err := json.Unmarshal([]byte(event.Payload), &note); err != nil {
			return err
		}
		if note.Operator != nil {
			a.stashCheckout = note.Operator.By == "human" && strings.EqualFold(strings.TrimSpace(note.Operator.Answer), "stash")
		}
		if note.Done {
			a.stashCheckout = false
		}
	}
	return nil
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
