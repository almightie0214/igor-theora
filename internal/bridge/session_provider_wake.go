package bridge

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"slices"

	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// startExecution is the one Bridge preparation path for scoped start. Flow owns
// source binding and resumption; Bridge supplies only current Crew/provider facts.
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
	configuration, crewErr := s.rt.root.crew.QueryCurrent(ctx, crew.ProjectKey(command.Target.Project))
	receipts, err := s.startSessionRecovery(ctx, caller, command)
	if err != nil {
		return flow.ExecutionStartReceipt{}, err
	}
	if crewErr == nil {
		command.CurrentCrew = &flow.CrewConfigurationStop{Revision: configuration.Revision, Digest: [32]byte(configuration.Digest)}
	}
	command.SessionRecovery = receipts
	receipt, err := s.rt.root.flow.StartExecution(ctx, caller, command)
	if err == nil {
		err = s.recoverExplicitStart(ctx, receipt)
		if err != nil {
			err = errors.Join(err, s.abortFailedStart(ctx, receipt, err))
		}
	}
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
	recovery := receipt
	recovery.Paths = state.PendingRecoveryPaths
	err = s.recoverExplicitStart(ctx, recovery)
	if err != nil {
		err = errors.Join(err, s.abortFailedStart(ctx, receipt, err))
	} else {
		s.signal.wake()
	}
	return receipt, true, err
}

func (s *developmentSession) abortFailedStart(ctx context.Context, receipt flow.ExecutionStartReceipt, cause error) error {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	var child *executionStartRecoveryError
	if errors.As(cause, &child) {
		return s.rt.root.flow.AbortExecutionStart(cleanup, receipt.Target.Project, receipt.CommandID, &child.failure)
	}
	return s.rt.root.flow.AbortExecutionStart(cleanup, receipt.Target.Project, receipt.CommandID, nil)
}

func (s *developmentSession) recoverExplicitStart(ctx context.Context, receipt flow.ExecutionStartReceipt) error {
	for _, path := range receipt.Paths {
		if path.Kind != flow.CompletionRecovery {
			continue
		}
		if err := s.recoverExplicitStartPath(ctx, receipt.Target.Project, path); err != nil {
			// Another owner may have committed this exact path after our replay
			// snapshot. Resolve its receipt even when the HTTP response was lost.
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			state, readErr := s.rt.root.flow.QueryExecutionStartReplayState(cleanup, receipt.Target.Project, receipt.CommandID)
			cancel()
			if readErr != nil {
				return errors.Join(err, readErr)
			}
			if state.Aborted || !state.Scope.Active || state.Scope.CommandID != receipt.CommandID || slices.ContainsFunc(state.PendingRecoveryPaths, func(p flow.TaskCompletionPath) bool { return p.Reference == path.Reference }) {
				return err
			}
		}
	}
	return nil
}

func (s *developmentSession) recoverExplicitStartPath(ctx context.Context, project flow.ProjectKey, path flow.TaskCompletionPath) error {
	command, err := s.rt.root.flow.PlanTaskCompletionRecovery(ctx, project, path.Ref.Goal, path.Ref.Task)
	if err != nil {
		return executionStartChildFailure("PlanTaskCompletionRecovery", "flow", err)
	}
	if command.PathReference != path.Reference {
		return executionStartChildFailure("PlanTaskCompletionRecovery", "flow", flow.ErrExecutionStartStale)
	}
	owner, ownerName, err := s.taskCompletionOwnerEvidence(ctx, command)
	if err != nil {
		return executionStartChildFailure("taskCompletionOwnerEvidence", ownerName, err)
	}
	command.OwnerEvidence = &owner
	if _, err = s.rt.root.flow.RecoverTaskCompletion(ctx, command); err != nil {
		if errors.Is(err, flow.ErrIntegrationReconciliationRequired) {
			// The runner reconciles the retained effect before admission.
			return nil
		}
		return executionStartChildFailure("RecoverTaskCompletion", "flow", err)
	}
	return nil
}

// Start observes only Flow's current attempt and its directly linked portable
// Session. History and transcript size do not expand the candidate set.
func (s *developmentSession) startSessionRecovery(ctx context.Context, caller flow.ExecutionControlCaller, command flow.StartExecutionCommand) (map[string]flow.SessionRecoveryEvidence, error) {
	current, err := s.rt.root.flow.QueryExecutionTargets(ctx, caller, command.Target.Project, nil)
	if err != nil {
		return nil, err
	}
	out := make(map[string]flow.SessionRecoveryEvidence)
	for _, run := range current.Runs {
		if !startIncludesCurrent(command.Target, run) || run.Run == "" || run.WorkflowRun == "" {
			continue
		}
		if run.Class != "parked" || run.EffectState != "settled" || run.Reason != "cancelled" && !flow.RuntimeContinuationReason(run.Reason) {
			continue
		}
		evidence, ready, err := s.currentSessionRecovery(ctx, command.Target.Project, run)
		if err != nil {
			return nil, err
		}
		if ready {
			out[run.Run] = evidence
		}
	}
	return out, nil
}

func startIncludesCurrent(target flow.ExecutionTarget, run flow.ExecutionTargetRun) bool {
	return (target.Goal == "" || target.Goal == run.Ref.Goal) && (target.Task == "" || target.Task == run.Ref.Task)
}

func (s *developmentSession) currentSessionRecovery(ctx context.Context, project flow.ProjectKey, run flow.ExecutionTargetRun) (flow.SessionRecoveryEvidence, bool, error) {
	var out flow.SessionRecoveryEvidence
	previous, err := s.rt.agents.store.WorkExecutionManifest(ctx, string(project), run.Run)
	if err != nil || previous.Admission.Session == "" {
		return out, false, nil
	}
	identity, err := s.workSessionRecoveryIdentity(ctx, previous)
	if err != nil {
		return out, false, err
	}
	if identity.WorkflowRun != run.WorkflowRun {
		return out, false, nil
	}
	// Source recoverability concerns retained work and settled effects. Flow
	// selects a currently available worker when it admits the next attempt.
	captured, err := studio.CaptureCrewMaterial(previous.Admission.Crew, previous.Admission.CrewDigest)
	if err != nil {
		return out, false, err
	}
	if err = s.rt.agents.store.ValidateWorkContinuationCrew(ctx, string(project), previous.ID, captured); err != nil {
		return out, false, nil
	}
	if previous.Admission.Execution.Workspace == "" {
		return out, false, nil
	}
	if previous.Admission.Review == nil {
		workspace, err := studio.ReadWorktreeReceipt(ctx, previous.Admission.Execution.Workspace)
		if err != nil {
			return out, false, nil
		}
		if _, err = s.rt.agents.store.PlanAdmittedWorkspace(ctx, previous, workspace.GitRepository); err != nil {
			return out, false, nil
		}
	}
	return identity, true, nil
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
