package studio

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

type tokenWorkEvidence struct {
	ContextHead   string
	Submission    *LoopOutput
	ToolResults   []ToolResult
	Task          *TaskMaterial
	Checkpoint    ProgressCheckpoint
	CheckpointRun AgentRunID
	RemainingWork string
	// Exact ordered settled invocation content includes post-checkpoint results,
	// failures and work receipts. Original payloads remain in their owner journal.
	Results []InvocationResult
}

func (s *Store) tokenObservation(ctx context.Context, c LoopCommand, r *LoopResult) (out budgetplan.Observation, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = tokenObservationTx(ctx, tx, c, r)
		return err
	})
	return
}

func tokenObservationTx(ctx context.Context, tx *sql.Tx, c LoopCommand, r *LoopResult) (out budgetplan.Observation, err error) {
	if err = checkLoopFence(ctx, tx, c.Run, c.Claim, c.cursor); err != nil {
		return
	}
	var raw, admission []byte
	err = tx.QueryRowContext(ctx, `SELECT b.summary,r.admission FROM studio_budget_accounts b JOIN studio_runs r ON r.run_id=b.head WHERE b.head=?`, c.Run).Scan(&raw, &admission)
	if err != nil {
		return
	}
	var b BudgetSummary
	var a AdmissionSnapshot
	if err = json.Unmarshal(raw, &b); err != nil {
		return
	}
	if err = json.Unmarshal(admission, &a); err != nil {
		return
	}
	out.Account, out.Run = b.Identity, string(c.Run)
	out.Submitted = r.Output != nil
	out.Used, out.Samples, err = tokenUsage(b)
	if err != nil {
		return
	}
	work := tokenWorkEvidence{Task: a.Origin.NodeRun.Material, Checkpoint: b.Checkpoint, CheckpointRun: b.CheckpointRun, RemainingWork: b.RemainingWork}
	work.Submission = r.Output
	err = tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT view_id FROM studio_context_heads WHERE run_id=?),'')`, c.Run).Scan(&work.ContextHead)
	if err != nil {
		return
	}
	if r.Progress.Step != 0 {
		work.Checkpoint, work.CheckpointRun = r.Progress, c.Run
	}
	if work.Task == nil {
		return out, ErrConflict
	}
	for _, sample := range out.Samples {
		var evidence []byte
		err = tx.QueryRowContext(ctx, `SELECT r.evidence FROM studio_http_responses r JOIN studio_http_intents i ON i.dispatch=r.dispatch JOIN studio_selections s ON s.id=i.selection WHERE s.invocation=? AND r.kind='response' ORDER BY r.rowid DESC LIMIT 1`, sample.Invocation).Scan(&evidence)
		if err != nil {
			return
		}
		var dispatch DispatchEvidence
		if err = json.Unmarshal(evidence, &dispatch); err != nil {
			return
		}
		if dispatch.OAuth == nil {
			return out, ErrConflict
		}
		work.Results = append(work.Results, dispatch.OAuth.Result)
		if err = appendTokenToolEvidence(ctx, tx, dispatch, &work); err != nil {
			return
		}
	}
	out.Meter = budgetplan.Digest(out.Samples)
	out.Evidence, err = json.Marshal(work)
	out.Work = budgetplan.Digest(work)
	return
}

func appendTokenToolEvidence(ctx context.Context, tx *sql.Tx, dispatch DispatchEvidence, work *tokenWorkEvidence) error {
	for _, item := range dispatch.OAuth.Result.Content {
		if item.Call == nil {
			continue
		}
		var raw []byte
		if err := tx.QueryRowContext(ctx, `SELECT receipt FROM studio_tool_calls WHERE run_id=? AND call_id=?`, dispatch.Reservation.Binding.AgentRun, item.Call.ID).Scan(&raw); err != nil {
			return err
		}
		var result ToolResult
		if err := json.Unmarshal(raw, &result); err != nil {
			return err
		}
		if result.Status == ToolEffectUnknown {
			return budgetplan.ErrUnknown
		}
		work.ToolResults = append(work.ToolResults, result)
	}
	return nil
}

// No Studio writer can change settled usage/work between the final comparison
// and the Flow grant. The read transaction is closed before calling Flow, which
// writes only its own tables. Model evaluation never holds this short fence.
func (s *Store) grantTokens(ctx context.Context, c LoopCommand, r *LoopResult, request budgetplan.Request, assessment budgetplan.Assessment) (out budgetplan.Grant, err error) {
	return c.AllocationPort.Grant(ctx, request, assessment, func(commit func() error) error {
		return s.guardTokenObservation(ctx, c, r, request, commit)
	})
}

func (s *Store) guardTokenObservation(ctx context.Context, c LoopCommand, r *LoopResult, request budgetplan.Request, commit func() error) error {
	s.writer.Lock()
	defer s.writer.Unlock()
	if s.closed {
		return ErrUnavailable
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	current, err := tokenObservationTx(ctx, tx, c, r)
	closeErr := tx.Rollback()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if current.Meter != request.Observation.Meter || current.Work != request.Observation.Work {
		return budgetplan.ErrStale
	}
	return commit()
}
