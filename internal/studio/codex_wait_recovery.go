package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

var errRecoveredNoDispatch = errors.New("recovered settled no-dispatch attempt")
var errRecoveredSettledFailure = errors.New("recovered independently settled quota failure")

// Read the exact immutable request of a committed response. No remote replay,
// account rebinding or reconstructed provider-private bytes are needed here.
func (p *codexCallComposer) replayRequest(ctx context.Context, input *InvocationRequest) (DispatchEvidence, bool, error) {
	c := p.command
	out, response, err := p.agent.store.dispatchEvidence(ctx, c.Lane, c.Run, input.ID+"-http")
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	if err != nil {
		return out, false, err
	}
	if !response || out.OAuth == nil {
		return out, false, ErrRunWaiting
	}
	*input = out.OAuth.Request
	return out, true, nil
}

// Response and usage commit together; resume only drains the original pending
// Flow settlement receipts. Unknown effects remain in the authoritative meter.
func (e *AgentExecutor) settleWaitingResponses(ctx context.Context, c LoopCommand, http *CodexExecutor) error {
	var raw []byte
	if err := e.store.db.QueryRowContext(ctx, `SELECT summary FROM studio_budget_accounts WHERE head=?`, c.Run).Scan(&raw); err != nil {
		return err
	}
	var b BudgetSummary
	if err := json.Unmarshal(raw, &b); err != nil {
		return err
	}
	for _, id := range b.SettlementUnsettled {
		if err := http.SettleDispatch(ctx, c.Lane, c.Run, id); err != nil {
			return err
		}
	}
	return nil
}

// Preparation may have committed a protected context after the last wait. Read
// that exact binding instead of trying to create a second initial context.
func (s *Store) recoverWaitingPreparation(ctx context.Context, c LoopCommand, saved *codexWaitSnapshot) error {
	if saved.Input.Version != "" {
		return nil
	}
	view, err := s.ContextHead(ctx, c.Lane, c.Run)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if view.State != "ready" || view.Invocation == nil {
		return ErrConflict
	}
	var raw []byte
	if err := s.db.QueryRowContext(ctx, `SELECT request FROM studio_loops WHERE run_id=?`, c.Run).Scan(&raw); err != nil {
		return err
	}
	var command LoopCommand
	if err := json.Unmarshal(raw, &command); err != nil {
		return err
	}
	if !sameWaitingCommand(c, command) {
		return ErrConflict
	}
	command.Claim, command.ProcessAuthority = c.Claim, c.ProcessAuthority
	saved.Command, saved.Input = command, *view.Invocation
	saved.Result.ContextView = view.ID
	return nil
}
func (e *AgentExecutor) recordNativeProgress(ctx context.Context, c LoopCommand, invocation string, p *progressTracker, r *LoopResult) error {
	var raw []byte
	err := e.store.db.QueryRowContext(ctx, `SELECT checkpoint FROM studio_progress WHERE run_id=? AND json_extract(checkpoint,'$.Invocation')=? ORDER BY step DESC LIMIT 1`, c.Run, invocation).Scan(&raw)
	if err == nil {
		var checkpoint ProgressCheckpoint
		if err := json.Unmarshal(raw, &checkpoint); err != nil {
			return err
		}
		if checkpoint.Invocations != uint64(len(r.Dispatches)) || checkpoint.ToolCalls != uint64(len(r.Calls)) {
			return ErrConflict
		}
		r.Progress, p.checkpoint = checkpoint, checkpoint
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	r.Progress = p.advance(r, invocation)
	return e.store.saveProgress(ctx, c.Lane, c.Run, r.Progress)
}
