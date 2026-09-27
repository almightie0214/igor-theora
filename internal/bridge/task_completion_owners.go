package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (s *developmentSession) taskCompletionOwnerEvidence(ctx context.Context, c flow.TaskCompletionRecoveryCommand) (flow.TaskCompletionOwnerEvidence, string, error) {
	var out flow.TaskCompletionOwnerEvidence
	lineage, err := s.rt.root.flow.QueryTaskCompletionLineage(ctx, c.Project, c.Goal, c.Task)
	if err != nil {
		return out, "flow", err
	}
	for _, run := range lineage.Runs {
		if run.Node == c.SourceNode {
			out.SourceRuns = append(out.SourceRuns, run.Run)
		}
	}
	slices.Sort(out.SourceRuns)
	binding := studio.WorkRecoveryBinding{Project: string(c.Project), Goal: string(c.Goal), Task: string(c.Task), SourceNode: string(c.SourceNode), SourceRun: c.SourceRun, DecisionID: c.CommandID, SourceRuns: out.SourceRuns}
	evidence, err := s.rt.agents.store.QueryWorkRecovery(ctx, binding)
	if err != nil {
		return out, "studio", err
	}
	if !evidence.FreshEligible {
		return out, "studio", fmt.Errorf("%s: %w", evidence.Blocker, flow.ErrExecutionResumeBlocked)
	}
	current, err := s.rt.root.crew.QueryCurrent(ctx, crew.ProjectKey(c.Project))
	if err != nil {
		return out, "crew", err
	}
	if evidence.Continuation != nil {
		out.ContinuationReady, err = s.completionContinuationReady(ctx, current, *evidence.Continuation)
		if err != nil {
			return out, "studio", err
		}
	}
	if !out.ContinuationReady {
		if err = s.completionFreshAuthority(ctx, c, current); err != nil {
			return out, "crew", err
		}
	}
	out.FreshEligible = true
	return out, "flow", nil
}

func (s *developmentSession) completionContinuationReady(ctx context.Context, current crew.ConfigRevision, previous studio.RunManifest) (bool, error) {
	var admitted crew.SnapshotMaterial
	if err := json.Unmarshal(previous.Admission.Crew, &admitted); err != nil {
		return false, err
	}
	allowed, err := repairActionAuthority(current.Registry, admitted, flow.ConflictOriginalImplementer)
	if err != nil || !allowed {
		return false, err
	}
	snapshot, err := s.rt.root.crew.Resolve(ctx, crew.ResolveRequest{Project: current.Project, Revision: current.Revision, ConfigDigest: current.Digest, Agent: admitted.Agent.ID, Tools: admitted.Tools})
	if err != nil {
		return false, err
	}
	raw, err := json.Marshal(snapshot.Material())
	if err != nil {
		return false, err
	}
	captured, err := studio.CaptureCrewMaterial(raw, snapshot.Digest())
	if err != nil {
		return false, err
	}
	err = s.rt.agents.store.ValidateWorkContinuationCrew(ctx, string(current.Project), previous.ID, captured)
	if errors.Is(err, studio.ErrConflict) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, err = s.rt.agents.continuationSupervisorBudget(ctx, previous, previous.Admission.Budget, current)
	return err == nil, err
}

func (s *developmentSession) completionFreshAuthority(ctx context.Context, c flow.TaskCompletionRecoveryCommand, current crew.ConfigRevision) error {
	binding, err := s.completionStageBinding(c)
	if err != nil {
		return err
	}
	request, err := crew.WorkRequest(current, crew.RoleImplementer, binding.Crew.Agent)
	if err != nil {
		return err
	}
	if !binding.AutoCrew {
		request.Tools = binding.Crew.Tools
	} else {
		request.Tools = implementedWorkTools(request.Tools, "agent", binding.ProcessTools)
	}
	snapshot, err := s.rt.root.crew.Resolve(ctx, request)
	if err != nil {
		return err
	}
	validation, err := s.rt.agents.store.ValidateRoleRoute(ctx, roleRouteCheck(current, snapshot.Material().Route))
	if err != nil {
		return err
	}
	if !validation.Valid {
		return errRepairCrewUnavailable
	}
	// The ordinary claim acquires its Task delegation through Maestro before
	// Studio can admit process effects; no prior workspace grant is required.
	return nil
}

func (s *developmentSession) completionStageBinding(c flow.TaskCompletionRecoveryCommand) (AgentBinding, error) {
	if s.config.API.Development != nil {
		return projectStageBinding(crew.ProjectKey(c.Project), s.config.API.Development, flow.DevelopmentImplement), nil
	}
	for _, task := range s.config.Tasks {
		if task.Goal == c.Goal && task.Task == c.Task {
			binding, ok := task.Stages[flow.DevelopmentImplement]
			if ok {
				return binding, nil
			}
		}
	}
	return AgentBinding{}, flow.ErrTaskCompletionStageUnsupported
}
