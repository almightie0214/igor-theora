package engine

import (
	"context"
	"encoding/json"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func conflictResult(result any) bool {
	data, err := json.Marshal(result)
	if err != nil {
		return false
	}
	var value attemptRunResult
	return json.Unmarshal(data, &value) == nil && value.Continue != nil
}

func continuedCaptureConflict(kind graph.Failure, result any) bool {
	return (kind == graph.MergeConflict || kind == graph.ConflictUnresolved) && conflictResult(result)
}

func (e *Engine) captureSyncEntry(ctx context.Context, a *attemptState, last store.Run) (bool, error) {
	if last.Status != "interrupted" {
		return false, nil
	}
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return false, err
	}
	// A replacement can die between StartRun and its first note. Only the
	// uninterrupted chain of unfinished captures in this round shares intent;
	// never cross a completed capture or an intervening stage.
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if run.ID > last.ID {
			continue
		}
		if run.Stage != "capture" || run.Status != "interrupted" || run.Round != last.Round {
			break
		}
		events, err := e.deps.Store.Events(ctx, run.ID)
		if err != nil {
			return false, err
		}
		if note := readCaptureSync(events); note != nil {
			a.captureSync = note
			return true, nil
		}
	}
	return false, nil
}

// A requestless implement above a newly synced candidate must not fall back to
// review of an ungated tree. Reopen its round; capture will demand M's gate.
func (e *Engine) syncedImplementEntry(ctx context.Context, a *attemptState, last store.Run, found bool) (bool, error) {
	if last.Stage != "implement" || found || a.headSyncedRound != last.Round || a.candidate == "" {
		return false, nil
	}
	passed, err := e.candidatePassed(ctx, a)
	if err != nil || passed {
		return false, err
	}
	selectImplementEntry(a, last, false)
	return true, nil
}
