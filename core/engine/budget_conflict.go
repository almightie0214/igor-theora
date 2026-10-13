package engine

import (
	"context"
	"encoding/json"

	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) readSourceConflict(ctx context.Context, old *attemptState, source *treeSource, run store.Run) error {
	var result attemptRunResult
	_ = json.Unmarshal([]byte(run.Result), &result)
	if result.AfterAbort != nil {
		old.conflictTree = nil
		source.base, source.commit = result.AfterAbort.Base, result.AfterAbort.Candidate
	}
	events, err := e.deps.Store.Events(ctx, run.ID)
	if err != nil {
		return err
	}
	for _, event := range events {
		var note struct {
			Abort *mergedNext `json:"source_abort"`
		}
		if event.Kind == "note" && json.Unmarshal([]byte(event.Payload), &note) == nil && note.Abort != nil {
			source.base, source.commit = note.Abort.Base, note.Abort.Candidate
		}
	}
	if conflictContinue(run) != nil {
		return applyConflictNext(old, run)
	}
	if run.Status == "succeeded" && (run.Stage == "capture" || run.Stage == "prepare") {
		old.conflictTree = nil
	}
	return nil
}

// Prepare is the boundary where preserved merges cease to be continuations.
// Consult durable conflict state, not the current blocked reason or retry author.
func (e *Engine) cleanSourceConflict(ctx context.Context, a *attemptState, repo Git, source *treeSource, runs []store.Run) error {
	old := &attemptState{task: a.task, worktree: source.path, branch: source.branch}
	old.task.Attempt = source.attempt
	for _, run := range runs {
		if run.Attempt != source.attempt || run.Stage == "maestro" || run.ID == a.runID {
			continue
		}
		if err := e.readSourceConflict(ctx, old, source, run); err != nil {
			return err
		}
	}
	if old.conflictTree == nil {
		return nil
	}
	next := old.conflictTree.Next
	// Persist the restored identity before abort: a restart between abort and
	// carry must not select the newer conflict base from the stopped implement.
	if err := e.writeNote(ctx, a.runID, map[string]any{"source_abort": &mergedNext{Base: next.PreviousBase, Candidate: next.PreviousCandidate}}); err != nil {
		return err
	}
	if repo.PendingMerge(ctx, source.path) {
		if err := e.abortConflict(ctx, old); err != nil {
			return err
		}
	} else {
		if err := e.dropConflictMarkers(ctx, repo, source.path); err != nil {
			return err
		}
	}
	source.base, source.commit = next.PreviousBase, next.PreviousCandidate
	return nil
}
