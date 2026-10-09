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
	events, err := e.deps.Store.Events(ctx, last.ID)
	if err != nil {
		return false, err
	}
	note := readCaptureSync(events)
	if note == nil {
		return false, nil
	}
	a.captureSync = note
	return true, nil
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
