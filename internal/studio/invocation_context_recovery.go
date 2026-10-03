package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

// CompleteContextPark finishes only a recorded invocation no-send park after its
// reservation has been reconciled through CodexExecutor.SettleContextPark. It
// restores history/checkpoint from Studio, never from a caller-written result.
// Unknown effects and unresolved settlement still fence the original Run.
func (e *AgentExecutor) CompleteContextPark(ctx context.Context, lane LaneRef, run AgentRunID, view string) (r LoopResult, err error) {
	defer func() {
		if err != nil {
			// Recovery/preparation completion is also an executor receipt
			// boundary. Failed persistence cannot advertise a settled park.
			r.Outcome, r.Output, r.OutputDigest = "interrupted", nil, [32]byte{}
		}
	}()
	c, r, terminal, err := e.store.parkedInvocationRunState(ctx, lane, run)
	if err != nil {
		return r, err
	}
	v, err := e.store.ContextView(ctx, lane, run, view)
	if err != nil || v.Rejected == nil {
		return r, ErrConflict
	}
	if terminal {
		if !contextParkTerminalMatches(r, v) {
			return LoopResult{}, ErrConflict
		}
		return r, nil
	}
	if v.Rejected.Selection {
		err = e.store.completeSelectionRefusal(ctx, c, &r, v)
		return r, err
	}
	if v.Rejected.Preparation {
		return e.completeCodexPreparation(ctx, c, r, v)
	}
	if v.Invocation == nil {
		return r, ErrConflict
	}
	initial, err := e.store.ContextView(ctx, lane, run, v.Previous)
	if err != nil || initial.CommonDigest == nil || fmt.Sprintf("%x", *initial.CommonDigest) != c.NativeRequestDigest {
		return r, ErrConflict
	}
	if err = e.parkInvocationContext(ctx, c, *v.Invocation, &codexContextPark{view: view}, &r); err != nil {
		return r, err
	}
	if err = e.finishAgentLoop(ctx, c, &r); err != nil {
		return r, err
	}
	return r, nil
}

func (s *Store) parkedInvocationRunState(ctx context.Context, lane LaneRef, run AgentRunID) (c LoopCommand, r LoopResult, terminal bool, err error) {
	m, err := s.Manifest(ctx, lane, run)
	if err != nil {
		return
	}
	r = LoopResult{Run: run, ManifestDigest: m.Digest, ContextView: m.Admission.ContextView, Outcome: "interrupted"}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var request, result, checkpoint []byte
		if err := tx.QueryRowContext(ctx, `SELECT request,result FROM studio_loops WHERE run_id=?`, run).Scan(&request, &result); err != nil {
			return err
		}
		if json.Unmarshal(request, &c) != nil || (c.NativeRequestDigest == "" && !c.CodexComposition) || c.Lane != lane || c.Run != run {
			return ErrConflict
		}
		if len(result) != 0 {
			terminal = true
			return json.Unmarshal(result, &r)
		}
		if err := readParkedInvocationHistory(ctx, tx, run, &r); err != nil {
			return err
		}
		err := tx.QueryRowContext(ctx, `SELECT checkpoint FROM studio_progress WHERE run_id=? ORDER BY step DESC LIMIT 1`, run).Scan(&checkpoint)
		if err == sql.ErrNoRows {
			r.Progress = newProgressTracker(c.Progress, r.ContextView).checkpoint
			return nil
		}
		if err != nil {
			return err
		}
		return json.Unmarshal(checkpoint, &r.Progress)
	})
	return
}

func readParkedInvocationHistory(ctx context.Context, tx *sql.Tx, run AgentRunID, r *LoopResult) error {
	rows, err := tx.QueryContext(ctx, `SELECT dispatch FROM studio_http_intents WHERE json_extract(owner,'$.Studio.AgentRun')=? ORDER BY rowid`, run)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		r.Dispatches = append(r.Dispatches, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	rows, err = tx.QueryContext(ctx, `SELECT call_id FROM studio_tool_calls WHERE run_id=? UNION ALL SELECT call_id FROM studio_process_calls WHERE run_id=? ORDER BY call_id`, run, run)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return err
		}
		r.Calls = append(r.Calls, id)
	}
	return rows.Err()
}
