package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

var errRecoveredNoDispatch = errors.New("recovered settled no-dispatch attempt")
var errRecoveredSettledFailure = errors.New("recovered independently confirmed failed call")

// Read the exact immutable request of a committed attempt. No remote replay,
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
	if out.OAuth == nil {
		return out, false, ErrRunWaiting
	}
	if !response {
		if retried, err := p.agent.store.retriedModelCall(ctx, c.Run, out.Dispatch); err != nil {
			return out, false, err
		} else if retried {
			*input = out.OAuth.Request
			return out, true, nil
		}
		if _, err := p.agent.store.confirmedCall(ctx, c.Run, out.Dispatch); err != nil {
			return out, false, ErrRunWaiting
		}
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
	if err := http.retryCheckpointModelCalls(ctx, c.Lane, c.Run); err != nil {
		return modelRetryRecoveryError(err)
	}
	for _, id := range b.SettlementUnsettled {
		if err := http.drainSettlement(ctx, c.Run, id); err != nil {
			return err
		}
	}
	return nil
}

func (e *AgentExecutor) recordInvocationProgress(ctx context.Context, c LoopCommand, invocation string, p *progressTracker, r *LoopResult) error {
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
		return progressActionError(checkpoint)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	r.Progress = p.advance(r, invocation)
	if err := e.store.saveProgress(ctx, c.Lane, c.Run, r.Progress); err != nil {
		return err
	}
	return progressActionError(r.Progress)
}
