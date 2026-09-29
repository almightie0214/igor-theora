package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// startExecution is the one Bridge preparation path for scoped start. Flow owns
// source binding and resumption; Bridge supplies only current Crew/provider facts.
func (s *developmentSession) startExecution(ctx context.Context, caller flow.ExecutionPolicyCaller, command flow.StartExecutionCommand) (flow.ExecutionStartReceipt, error) {
	lock := &s.rt.executionStartLocks[sha256.Sum256([]byte(string(command.Target.Project) + "\x00" + command.CommandID))[0]%byte(len(s.rt.executionStartLocks))]
	lock.Lock()
	defer lock.Unlock()
	return s.startExecutionLocked(ctx, caller, command)
}

func (s *developmentSession) startExecutionLocked(ctx context.Context, caller flow.ExecutionPolicyCaller, command flow.StartExecutionCommand) (flow.ExecutionStartReceipt, error) {
	if receipt, found, err := s.replayExecutionStart(ctx, caller, command); err != nil || found {
		return receipt, err
	}
	configuration, crewErr := s.rt.root.crew.QueryCurrent(ctx, crew.ProjectKey(command.Target.Project))
	receipts, err := s.continuationStartReceipts(ctx, command, configuration)
	if err != nil {
		return flow.ExecutionStartReceipt{}, err
	}
	if crewErr == nil {
		command.CurrentCrew = &flow.CrewConfigurationStop{Revision: configuration.Revision, Digest: [32]byte(configuration.Digest)}
	}
	command.ContinuationReceipts = receipts
	receipt, err := s.rt.root.flow.StartExecution(ctx, caller, command)
	if err == nil {
		err = s.recoverExplicitStart(ctx, receipt)
		if err != nil {
			err = errors.Join(err, s.abortFailedStart(ctx, receipt))
		}
	}
	if err == nil {
		s.signal.wake()
	}
	return receipt, err
}

func (s *developmentSession) replayExecutionStart(ctx context.Context, caller flow.ExecutionPolicyCaller, command flow.StartExecutionCommand) (receipt flow.ExecutionStartReceipt, found bool, err error) {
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
	err = s.recoverExplicitStart(ctx, receipt)
	if err != nil {
		err = errors.Join(err, s.abortFailedStart(ctx, receipt))
	}
	return receipt, true, err
}

func (s *developmentSession) abortFailedStart(ctx context.Context, receipt flow.ExecutionStartReceipt) error {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return s.rt.root.flow.AbortExecutionStart(cleanup, receipt.Target.Project, receipt.CommandID)
}

func (s *developmentSession) recoverExplicitStart(ctx context.Context, receipt flow.ExecutionStartReceipt) error {
	for _, path := range receipt.Paths {
		if path.Kind != flow.CompletionRecovery {
			continue
		}
		command, err := s.rt.root.flow.PlanTaskCompletionRecovery(ctx, receipt.Target.Project, path.Ref.Goal, path.Ref.Task)
		if err != nil {
			return err
		}
		owner, _, err := s.taskCompletionOwnerEvidence(ctx, command)
		if err != nil {
			return err
		}
		command.OwnerEvidence = &owner
		if _, err = s.rt.root.flow.RecoverTaskCompletion(ctx, command); err != nil {
			return err
		}
	}
	return nil
}

// A stopped no-send call can open a new Run only when a current approved Role
// route is supported by Studio's latest authenticated account observation.
func (s *developmentSession) continuationStartReceipts(ctx context.Context, command flow.StartExecutionCommand, configuration crew.ConfigRevision) (map[string]flow.ContinuationReceipt, error) {
	stopped, err := s.continuationStartStops(ctx, command)
	if err != nil || len(stopped) == 0 {
		return nil, err
	}
	return s.validateContinuationReceipts(ctx, command.Target.Project, stopped, configuration)
}

func (s *developmentSession) validateContinuationReceipts(ctx context.Context, project flow.ProjectKey, stopped map[string][32]byte, configuration crew.ConfigRevision) (map[string]flow.ContinuationReceipt, error) {
	receipts := make(map[string]flow.ContinuationReceipt, len(stopped))
	for run, checkpoint := range stopped {
		material, agentRun, err := s.continuationStopMaterial(ctx, project, run)
		if err != nil {
			// An unavailable continuation is retained as a completion recovery
			// obligation. It must not reject Start for unrelated selected Tasks.
			continue
		}
		request := crew.ResolveRequest{Project: configuration.Project, Revision: configuration.Revision, ConfigDigest: configuration.Digest, Agent: material.Agent.ID, Tools: material.Tools}
		snapshot, err := s.rt.root.crew.Resolve(ctx, request)
		if err != nil {
			continue
		}
		raw, err := json.Marshal(snapshot.Material())
		if err != nil {
			return nil, err
		}
		captured, err := studio.CaptureCrewMaterial(raw, snapshot.Digest())
		if err != nil {
			return nil, err
		}
		if err = s.rt.agents.store.ValidateWorkContinuationCrew(ctx, string(project), agentRun, captured); err != nil {
			continue
		}
		previous, err := s.rt.agents.store.RunManifest(ctx, string(project), agentRun)
		if err != nil {
			continue
		}
		if _, err := s.rt.agents.continuationSupervisorBudget(ctx, previous, previous.Admission.Budget, configuration); err != nil {
			continue
		}
		if checkpoint == [32]byte{} || previous.Admission.Execution.Workspace == "" {
			continue
		}
		receipts[run] = flow.ContinuationReceipt{Run: run, AgentRun: string(previous.ID), ManifestDigest: previous.Digest, Workspace: previous.Admission.Execution.Workspace, CheckpointDigest: checkpoint}
	}
	return receipts, nil
}

func (s *developmentSession) continuationStartStops(ctx context.Context, command flow.StartExecutionCommand) (map[string][32]byte, error) {
	cancelled, stopped := make(map[string]bool), make(map[string][32]byte)
	for _, graph := range command.ExpectedGraphs {
		query, err := s.rt.root.flow.QueryExecution(ctx, command.Target.Project, graph.Goal, 0, 1)
		if err != nil {
			return nil, err
		}
		for task := range query.Tasks {
			if command.Target.Kind == flow.TargetTask && task != command.Target.Task {
				continue
			}
			lineage, err := s.rt.root.flow.QueryTaskCompletionLineage(ctx, command.Target.Project, graph.Goal, task)
			if err != nil {
				return nil, err
			}
			for _, run := range lineage.Runs {
				if run.Reason == "cancelled" {
					cancelled[run.Run] = true
					stopped[run.Run] = run.CheckpointDigest
				} else if flow.RuntimeContinuationReason(run.Reason) && run.Class == "parked" && run.EffectState == "settled" {
					stopped[run.Run] = run.CheckpointDigest
				}
			}
		}
	}
	account, err := s.accountSelectionStops(ctx, command.Target.Project, slices.Sorted(maps.Keys(cancelled)))
	for _, run := range account {
		if _, ok := stopped[run]; !ok {
			stopped[run] = [32]byte{}
		}
	}
	return stopped, err
}

func (s *developmentSession) accountSelectionStops(ctx context.Context, project flow.ProjectKey, cancelled []string) ([]string, error) {
	stopped := make(map[string]bool)
	for _, run := range cancelled {
		manifest, err := s.rt.agents.store.NodeRunManifest(ctx, string(project), run)
		if err != nil {
			stopped[run] = true
			continue
		}
		observed, err := s.rt.agents.store.QueryExecutionRuns(ctx, string(project), []string{run}, 0, 1)
		if err != nil {
			stopped[run] = true
			continue
		}
		for _, item := range observed.Runs {
			if item.ID == manifest.ID && len(item.SelectionFailures) != 0 {
				stopped[run] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(stopped)), nil
}

func (s *developmentSession) continuationStopMaterial(ctx context.Context, project flow.ProjectKey, run string) (crew.SnapshotMaterial, studio.AgentRunID, error) {
	manifest, err := s.rt.agents.store.NodeRunManifest(ctx, string(project), run)
	if err != nil {
		return crew.SnapshotMaterial{}, "", err
	}
	var admitted crew.SnapshotMaterial
	if json.Unmarshal(manifest.Admission.Crew, &admitted) != nil || admitted.Role.ID == "" {
		return crew.SnapshotMaterial{}, "", flow.ErrResumeDenied
	}
	return admitted, manifest.ID, nil
}
