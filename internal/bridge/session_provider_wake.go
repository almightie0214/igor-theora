package bridge

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// A stopped no-send call can open a new Run only when a current approved Role
// route is supported by Studio's latest authenticated account observation.
func (s *developmentSession) providerWakeReady(ctx context.Context, c sessionWakeCommand, configuration crew.ConfigRevision) error {
	stopped, err := s.providerWakeStops(ctx, c)
	if err != nil || len(stopped) == 0 {
		return err
	}
	for _, run := range stopped {
		material, agentRun, err := s.providerStopMaterial(ctx, c.Project, run)
		if err != nil {
			return err
		}
		request := crew.ResolveRequest{Project: configuration.Project, Revision: configuration.Revision, ConfigDigest: configuration.Digest, Agent: material.Agent.ID, Tools: material.Tools}
		snapshot, err := s.rt.root.crew.Resolve(ctx, request)
		if err != nil {
			return flow.ErrResumeDenied
		}
		raw, err := json.Marshal(snapshot.Material())
		if err != nil {
			return err
		}
		captured, err := studio.CaptureCrewMaterial(raw, snapshot.Digest())
		if err != nil {
			return err
		}
		if err = s.rt.agents.store.ValidateWorkContinuationCrew(ctx, string(c.Project), agentRun, captured); err != nil {
			if errors.Is(err, studio.ErrConflict) {
				return flow.ErrResumeDenied
			}
			return err
		}
		validation, err := s.rt.agents.store.ValidateRoleRoute(ctx, roleRouteCheck(configuration, snapshot.Material().Route))
		if err != nil {
			return err
		}
		if !validation.Valid {
			return flow.ErrResumeDenied
		}
		previous, err := s.rt.agents.store.RunManifest(ctx, string(c.Project), agentRun)
		if err != nil {
			return err
		}
		if _, err := s.rt.agents.continuationSupervisorBudget(ctx, previous, previous.Admission.Budget, configuration); err != nil {
			return flow.ErrResumeDenied
		}
	}
	return nil
}

func (s *developmentSession) providerWakeStops(ctx context.Context, c sessionWakeCommand) ([]string, error) {
	query, err := s.rt.root.flow.QueryExecution(ctx, c.Project, c.Goal, 0, 1)
	if err != nil {
		return nil, err
	}
	current := make(map[string]bool)
	for _, run := range query.Tasks[c.Task].CurrentRuns {
		current[run] = true
	}
	var stopped []string
	for _, run := range query.Runs {
		if current[run.Run] && run.Result != nil && run.Result.Reason == "model_capability_options_unavailable" {
			stopped = append(stopped, run.Run)
		}
	}
	return stopped, nil
}

func (s *developmentSession) providerStopMaterial(ctx context.Context, project flow.ProjectKey, run string) (crew.SnapshotMaterial, studio.AgentRunID, error) {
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
