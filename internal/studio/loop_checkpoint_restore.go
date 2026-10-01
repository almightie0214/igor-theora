package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Restore completed progress from owner journals without executing old turns.
// The first incomplete turn still uses normal current-context/effect admission.
func (s *Store) restoreLoopCheckpoint(ctx context.Context, c LoopCommand, r *LoopResult) (ContextView, InvocationTurn, bool, error) {
	checkpoint, ordinal, exists, err := s.latestLoopProgress(ctx, c.Run)
	if err != nil || !exists {
		return ContextView{}, InvocationTurn{}, false, err
	}
	prefix := string(c.Run) + "-inv-"
	views, view, err := s.checkpointContextAncestry(ctx, c, checkpoint.ContextView)
	if err != nil {
		return ContextView{}, InvocationTurn{}, false, err
	}
	if view.ID != checkpoint.ContextView || view.State != "ready" || view.Invocation == nil {
		return view, InvocationTurn{}, false, ErrConflict
	}
	var last InvocationTurn
	var dispatches, calls []string
	for n := uint64(1); n <= ordinal; n++ {
		id := fmt.Sprintf("%s%d-http", prefix, n)
		turn, present, err := s.completedCheckpointTurn(ctx, c, id, views)
		if err != nil {
			return view, last, false, err
		}
		if !present {
			continue
		}
		dispatches = append(dispatches, id)
		for _, call := range turn.calls {
			calls = append(calls, call.ID)
		}
		last = turn
	}
	if err := validateCheckpointHistory(checkpoint, dispatches, calls, last); err != nil {
		return view, last, false, err
	}
	r.Dispatches, r.Calls = dispatches, calls
	r.Progress, r.ContextView, r.InvocationOrdinal = checkpoint, view.ID, ordinal
	return view, last, true, nil
}

func validateCheckpointHistory(checkpoint ProgressCheckpoint, dispatches, calls []string, last InvocationTurn) error {
	if checkpoint.Invocations == 0 || len(dispatches) == 0 || dispatches[len(dispatches)-1] != checkpoint.Invocation+"-http" || last.Binding.View == "" {
		return ErrConflict
	}
	if uint64(len(dispatches)) != checkpoint.Invocations || uint64(len(calls)) != checkpoint.ToolCalls {
		return ErrConflict
	}
	return nil
}

func (s *Store) latestLoopProgress(ctx context.Context, run AgentRunID) (checkpoint ProgressCheckpoint, ordinal uint64, exists bool, err error) {
	var raw []byte
	var step uint64
	err = s.db.QueryRowContext(ctx, `SELECT step,checkpoint FROM studio_progress WHERE run_id=? ORDER BY step DESC LIMIT 1`, run).Scan(&step, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return checkpoint, 0, false, nil
	}
	if err != nil {
		return
	}
	if json.Unmarshal(raw, &checkpoint) != nil || checkpoint.Step == 0 || checkpoint.Step != step {
		return checkpoint, 0, false, ErrConflict
	}
	prefix := string(run) + "-inv-"
	ordinal, err = strconv.ParseUint(strings.TrimPrefix(checkpoint.Invocation, prefix), 10, 64)
	if err != nil || checkpoint.Invocation != fmt.Sprintf("%s%d", prefix, ordinal) || ordinal == 0 {
		return checkpoint, 0, false, ErrConflict
	}
	return checkpoint, ordinal, true, nil
}

func (s *Store) checkpointContextAncestry(ctx context.Context, c LoopCommand, selected string) (map[string]InvocationContextBinding, ContextView, error) {
	views := make(map[string]InvocationContextBinding)
	var checkpointView ContextView
	err := s.loopTransaction(ctx, func(tx *sql.Tx) error {
		if err := checkLoopFence(ctx, tx, c.Run, c.Claim, c.cursor); err != nil {
			return err
		}
		if err := checkRun(ctx, tx, c.Lane, c.Run); err != nil {
			return err
		}
		var id string
		if err := tx.QueryRowContext(ctx, `SELECT view_id FROM studio_context_heads WHERE run_id=?`, c.Run).Scan(&id); err != nil {
			return err
		}
		for id != "" {
			if _, seen := views[id]; seen {
				return ErrConflict
			}
			view, err := loadContextView(ctx, tx, c.Run, id)
			if err != nil {
				return err
			}
			if view.Run != c.Run || view.ID != id {
				return ErrConflict
			}
			if err := validateContextPagingSuccessor(ctx, tx, &view); err != nil {
				return err
			}
			views[id] = contextBinding(view)
			if id == selected {
				checkpointView = view
			}
			id = view.Previous
		}
		return nil
	})
	return views, checkpointView, err
}
