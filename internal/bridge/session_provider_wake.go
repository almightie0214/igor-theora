package bridge

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// startExecution is the one Bridge preparation path for scoped start. Flow owns
// workflow registration; normal work admission resolves current Crew authority.
func (s *developmentSession) startExecution(ctx context.Context, caller flow.ExecutionControlCaller, command flow.StartExecutionCommand) (flow.ExecutionStartReceipt, error) {
	lock := &s.rt.executionStartLocks[sha256.Sum256([]byte(string(command.Target.Project) + "\x00" + command.CommandID))[0]%byte(len(s.rt.executionStartLocks))]
	lock.Lock()
	defer lock.Unlock()
	return s.startExecutionLocked(ctx, caller, command)
}

func (s *developmentSession) startExecutionLocked(ctx context.Context, caller flow.ExecutionControlCaller, command flow.StartExecutionCommand) (flow.ExecutionStartReceipt, error) {
	if receipt, found, err := s.replayExecutionStart(ctx, caller, command); err != nil || found {
		return receipt, err
	}
	commits, err := s.resolveExecutionStartCommits(ctx, caller, command)
	if err != nil {
		return flow.ExecutionStartReceipt{}, err
	}
	command.ResolvedCommits = commits
	receipt, err := s.rt.root.flow.StartExecution(ctx, caller, command)
	if err == nil {
		s.signal.wake()
	}
	return receipt, err
}

func (s *developmentSession) replayExecutionStart(ctx context.Context, caller flow.ExecutionControlCaller, command flow.StartExecutionCommand) (receipt flow.ExecutionStartReceipt, found bool, err error) {
	receipt, found, err = s.rt.root.flow.LookupExecutionStart(ctx, caller, command)
	if err != nil || !found {
		return receipt, found, err
	}
	state, err := s.rt.root.flow.QueryExecutionStartReplayState(ctx, receipt.Target.Project, receipt.CommandID)
	if err != nil || state.Aborted {
		if state.Aborted {
			err = flow.ErrExecutionStartStale
		}
		return receipt, true, err
	}
	if state.Scope.CommandID != receipt.CommandID || !state.Scope.Active {
		return receipt, true, err
	}
	s.signal.wake()
	return receipt, true, err
}

// The immutable admission identifies retained work even if its conversation
// head is absent. Only the subsequent authorized admission may rebuild it.
func (s *developmentSession) workSessionRecoveryIdentity(ctx context.Context, previous studio.RunManifest) (flow.SessionRecoveryEvidence, error) {
	var out flow.SessionRecoveryEvidence
	q := previous.Admission.Origin.WorkExecution
	if q == nil || previous.Admission.Session == "" {
		return out, nil
	}
	head, err := s.rt.agents.store.SessionHead(ctx, q.Project, previous.Admission.Session)
	if errors.Is(err, sql.ErrNoRows) {
		return flow.SessionRecoveryEvidence{WorkflowRun: q.WorkflowRun, Session: previous.Admission.Session}, nil
	}
	if err != nil {
		return out, err
	}
	return flow.SessionRecoveryEvidence{WorkflowRun: head.Workflow, Session: head.Session}, nil
}
