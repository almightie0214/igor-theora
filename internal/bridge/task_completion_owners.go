package bridge

import (
	"context"
	"database/sql"
	"errors"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (s *developmentSession) taskCompletionOwnerEvidence(ctx context.Context, c flow.TaskCompletionRecoveryCommand) (flow.TaskCompletionOwnerEvidence, string, error) {
	var out flow.TaskCompletionOwnerEvidence
	provenance, err := s.rt.root.flow.QueryTaskCompletionRecoveryBinding(ctx, c)
	if err != nil {
		return out, "flow", err
	}
	out.Sources = provenance.Sources
	binding := studioRecoveryBinding(provenance)
	evidence, err := s.rt.agents.store.QueryWorkRecovery(ctx, binding)
	if err != nil {
		return out, "studio", err
	}
	if !evidence.FreshEligible {
		return out, "studio", flow.ErrExecutionResumeBlocked
	}
	work, err := s.rt.root.flow.QueryTaskCompletionWork(ctx, c)
	if err != nil {
		return out, "flow", err
	}
	_, configured, special, err := s.candidateConfig(work)
	if err != nil {
		return out, "bridge", err
	}
	_, needsCrew := candidateCrewRole(work, configured)
	if special || !needsCrew && work.Work.Kind != "agent" && configured.Crew.Agent == "" {
		out.FreshEligible = true
		return out, "flow", nil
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
	if previous.Admission.Session == "" {
		return false, nil
	}
	head, err := s.rt.agents.store.SessionHead(ctx, string(current.Project), previous.Admission.Session)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	origin := previous.Admission.Origin.NodeRun
	return origin != nil && head.Workflow == origin.WorkflowRun, nil
}

func (s *developmentSession) completionFreshAuthority(ctx context.Context, c flow.TaskCompletionRecoveryCommand, current crew.ConfigRevision) error {
	work, err := s.rt.root.flow.QueryTaskCompletionWork(ctx, c)
	if err != nil {
		return err
	}
	_, binding, special, err := s.candidateConfig(work)
	if err != nil {
		return err
	}
	role, needed := candidateCrewRole(work, binding)
	if special || !needed && work.Work.Kind != "agent" && binding.Crew.Agent == "" {
		return nil
	}
	request := binding.Crew
	request.Project, request.Revision, request.ConfigDigest = current.Project, current.Revision, current.Digest
	if needed {
		request, err = crew.WorkRequest(current, role, candidateCrewAgent(work, binding))
	}
	if err != nil {
		return err
	}
	request, err = candidateCrewTools(request, work, binding)
	if err != nil {
		return err
	}
	snapshot, err := s.rt.root.crew.Resolve(ctx, request)
	if err != nil {
		return err
	}
	if err = validateCrewWork(work, snapshot.Material()); err != nil {
		return err
	}
	validation, err := s.rt.agents.store.ValidateRoleRoute(ctx, roleRouteCheck(current, snapshot.Material().Route))
	if err != nil {
		return err
	}
	if !validation.Valid {
		return errRepairCrewUnavailable
	}
	// The ordinary Flow claim is the only execution authority; no prior
	// workspace grant is required before Studio admission.
	return nil
}
