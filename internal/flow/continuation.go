package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// Resume evidence remains immutable in its command receipt; the next execution
// request fixes that approved reference alongside the previous checkpoint.
func loadContinuation(ctx context.Context, tx *sql.Tx, q *ExecutionRequest) error {
	var data []byte
	var run string
	err := tx.QueryRowContext(ctx, `SELECT id,result FROM flow_runs WHERE project=? AND graph_id=? AND graph_revision=? AND node_id=? ORDER BY ordinal DESC LIMIT 1`, q.Project, q.ExecutionGraph.ID, q.ExecutionGraph.Revision, q.Node).Scan(&run, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(data) == 0 {
		return nil
	}
	var result SettleCommand
	if err = json.Unmarshal(data, &result); err != nil {
		return err
	}
	if result.Class != "parked" && result.Class != "budget_exhausted" {
		return nil
	}
	q.Checkpoint = result.Checkpoint
	q.RemainingWork = result.RemainingWork
	err = tx.QueryRowContext(ctx, `SELECT evidence FROM flow_events WHERE project=? AND run_id=? AND json_extract(evidence,'$.Resumed')=1 ORDER BY sequence DESC LIMIT 1`, q.Project, run).Scan(&data)
	if err != nil {
		return err
	}
	var receipt ResumeReceipt
	if err = json.Unmarshal(data, &receipt); err != nil {
		return err
	}
	q.BudgetReference = receipt.BudgetReference
	return nil
}
