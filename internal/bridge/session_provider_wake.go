package bridge

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"slices"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// startExecution is the one Bridge preparation path for scoped start. Flow owns
// source binding and resumption; Bridge supplies only current Crew/provider facts.
func (s *developmentSession) startExecution(ctx context.Context, caller flow.ExecutionPolicyCaller, command flow.StartExecutionCommand) (flow.ExecutionStartReceipt, error) {
	if receipt, found, err := s.rt.root.flow.LookupExecutionStart(ctx, caller, command); err != nil || found {
		return receipt, err
	}
	configuration, err := s.rt.root.crew.QueryCurrent(ctx, crew.ProjectKey(command.Target.Project))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return flow.ExecutionStartReceipt{}, err
	}
	ready, err := s.continuationStartReady(ctx, command, configuration)
	if err != nil {
		return flow.ExecutionStartReceipt{}, err
	}
	if err == nil {
		command.CurrentCrew = &flow.CrewConfigurationStop{Revision: configuration.Revision, Digest: [32]byte(configuration.Digest)}
	}
	command.ContinuationReadyRuns = ready
	receipt, err := s.rt.root.flow.StartExecution(ctx, caller, command)
	if err == nil {
		s.signal.wake()
	}
	return receipt, err
}

// A stopped no-send call can open a new Run only when a current approved Role
// route is supported by Studio's latest authenticated account observation.
func (s *developmentSession) continuationStartReady(ctx context.Context, command flow.StartExecutionCommand, configuration crew.ConfigRevision) (map[string]bool, error) {
	stopped, err := s.continuationStartStops(ctx, command)
	if err != nil || len(stopped) == 0 {
		return nil, err
	}
	ready := make(map[string]bool, len(stopped))
	for _, run := range stopped {
		ready[run] = false
		material, agentRun, err := s.continuationStopMaterial(ctx, command.Target.Project, run)
		if err != nil {
			return nil, err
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
		if err = s.rt.agents.store.ValidateWorkContinuationCrew(ctx, string(command.Target.Project), agentRun, captured); err != nil {
			if errors.Is(err, studio.ErrConflict) {
				continue
			}
			return nil, err
		}
		previous, err := s.rt.agents.store.RunManifest(ctx, string(command.Target.Project), agentRun)
		if err != nil {
			return nil, err
		}
		if _, err := s.rt.agents.continuationSupervisorBudget(ctx, previous, previous.Admission.Budget, configuration); err != nil {
			continue
		}
		ready[run] = true
	}
	return ready, nil
}

func (s *developmentSession) continuationStartStops(ctx context.Context, command flow.StartExecutionCommand) ([]string, error) {
	cancelled, stopped := make(map[string]bool), make(map[string]bool)
	for _, graph := range command.ExpectedGraphs {
		query, err := s.rt.root.flow.QueryExecution(ctx, command.Target.Project, graph.Goal, 0, 1)
		if err != nil {
			return nil, err
		}
		current := make(map[string]bool)
		for task, briefing := range query.Tasks {
			if command.Target.Kind == flow.TargetTask && task != command.Target.Task {
				continue
			}
			for _, run := range briefing.CurrentRuns {
				current[run] = true
			}
		}
		for _, run := range query.Runs {
			if !current[run.Run] || run.Result == nil {
				continue
			}
			if run.Result.Reason == "cancelled" {
				cancelled[run.Run] = true
			} else if flow.RuntimeInvestigationReason(run.Result.Reason) && run.Result.Class == "parked" && run.Result.EffectState == "settled" {
				stopped[run.Run] = true
			}
		}
	}
	account, err := s.accountSelectionStops(ctx, command.Target.Project, slices.Sorted(maps.Keys(cancelled)))
	for _, run := range account {
		stopped[run] = true
	}
	return slices.Sorted(maps.Keys(stopped)), err
}

func runtimeRecoveryAvailable(refs []flow.ScopeTaskRef, runs map[flow.ScopeTaskRef][]flow.ExecutionTargetRun) bool {
	for _, ref := range refs {
		for _, run := range runs[ref] {
			if run.Class == "parked" && run.EffectState == "settled" && flow.RuntimeInvestigationReason(run.Reason) {
				return true
			}
		}
	}
	return false
}

func (s *developmentSession) accountSelectionStops(ctx context.Context, project flow.ProjectKey, cancelled []string) ([]string, error) {
	stopped := make(map[string]bool)
	for _, run := range cancelled {
		manifest, err := s.rt.agents.store.NodeRunManifest(ctx, string(project), run)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		observed, err := s.rt.agents.store.QueryExecutionRuns(ctx, string(project), []string{run}, 0, 1)
		if err != nil {
			return nil, err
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
