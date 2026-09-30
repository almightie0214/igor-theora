package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

const currentExecutionSchema = `
CREATE TABLE IF NOT EXISTS studio_execution_summaries (
 run_id TEXT PRIMARY KEY REFERENCES studio_runs(run_id),
 binding BLOB NOT NULL, budget BLOB
);
` + workflowBudgetSchema

func persistExecutionBinding(ctx context.Context, tx *sql.Tx, run AgentRunID, admission AdmissionSnapshot, raw []byte) error {
	origin := admission.Origin.WorkExecution
	binding := ExecutionRun{ID: run, Execution: origin.RunID, Goal: origin.Goal, Task: origin.Task, WorkUnit: origin.WorkUnit,
		Lane: admission.Lane, ManifestDigest: sha256.Sum256(raw), CrewDigest: admission.CrewDigest}
	data, err := json.Marshal(binding)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO studio_execution_summaries(run_id,binding) VALUES(?,?)`, run, data)
	return err
}

func persistExecutionBudget(ctx context.Context, tx *sql.Tx, run AgentRunID, summary BudgetSummary) error {
	tokenUsed, _, tokenErr := tokenUsage(summary)
	if tokenErr != nil && !errors.Is(tokenErr, budgetplan.ErrUnknown) {
		return tokenErr
	}
	b := publicExecutionBudget(summary)
	b.Reason = boundedStudioText(b.Reason, 400)
	for _, limit := range []*ExecutionBudgetLimitObservation{&b.Input, &b.Output, &b.Reasoning, &b.Cost} {
		limit.Source, limit.Reason = boundedStudioText(limit.Source, 400), boundedStudioText(limit.Reason, 400)
	}
	raw, err := json.Marshal(b)
	if err != nil {
		return err
	}
	// Absence is an unavailable projection on pre-existing history, never a
	// reason to reconstruct its admission or imply zero usage.
	_, err = tx.ExecContext(ctx, `UPDATE studio_execution_summaries SET budget=? WHERE run_id=?`, raw, run)
	if err != nil {
		return err
	}
	return persistWorkflowBudget(ctx, tx, run, *b, tokenUsed)
}

const currentExecutionQuery = `SELECT r.run_id,r.work_execution,c.binding,c.budget,
 COALESCE(l.state,''),COALESCE(l.phase,''),COALESCE(l.cursor,0)
 FROM json_each(?) wanted JOIN studio_runs r ON r.work_execution=wanted.value AND r.project=?
 LEFT JOIN studio_execution_summaries c ON c.run_id=r.run_id
 LEFT JOIN studio_loops l ON l.run_id=r.run_id ORDER BY CAST(wanted.key AS INTEGER)`

// QueryCurrentExecutionRuns reads only exact owner-selected identities and
// compact projections. Detailed admission, transcript, checkpoints, meters and
// terminal result remain in the explicit history APIs.
func (s *Store) QueryCurrentExecutionRuns(ctx context.Context, project string, executions []string) (out []ExecutionRun, err error) {
	if !validKey(project) {
		return nil, ErrConflict
	}
	for _, execution := range executions {
		if !validKey(execution) {
			return nil, ErrConflict
		}
	}
	wanted, err := json.Marshal(executions)
	if err != nil {
		return nil, err
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, currentExecutionQuery, string(wanted), project)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			item, err := scanCurrentExecution(rows)
			if err != nil {
				return err
			}
			out = append(out, item)
		}
		return rows.Err()
	})
	return out, err
}

func scanCurrentExecution(rows *sql.Rows) (ExecutionRun, error) {
	var id AgentRunID
	var execution string
	var binding, budget []byte
	var loop ExecutionLoopObservation
	err := rows.Scan(&id, &execution, &binding, &budget, &loop.State, &loop.Phase, &loop.Cursor)
	if err != nil {
		return ExecutionRun{}, err
	}
	var out ExecutionRun
	if len(binding) == 0 {
		out.PreparationReasons = []string{"current_state_unavailable"}
	} else if err := json.Unmarshal(binding, &out); err != nil {
		return out, err
	}
	out.ID, out.Execution = id, execution
	if len(budget) != 0 {
		if err := json.Unmarshal(budget, &out.Budget); err != nil {
			return out, err
		}
	}
	if loop.State != "" {
		out.Loop = &loop
	}
	out.Source = &ExecutionEvidenceReference{Owner: "studio", Kind: "run", Reference: "studio-run:" + string(id), Available: true}
	return out, nil
}
