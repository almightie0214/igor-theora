package bridge

import (
	"context"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (s *developmentSession) taskCompletionOwnerEvidence(ctx context.Context, c flow.TaskCompletionRecoveryCommand) (flow.TaskCompletionOwnerEvidence, string, error) {
	out, evidence, owner, err := s.taskCompletionStudioEvidence(ctx, c)
	if err != nil {
		return out, owner, err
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
		if evidence.Stopped != nil {
			return out, "studio", flow.ErrExecutionResumeBlocked
		}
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
		if !evidence.FreshEligible {
			return out, "studio", flow.ErrExecutionResumeBlocked
		}
		if err = s.completionFreshAuthority(ctx, c, current); err != nil {
			return out, "crew", err
		}
	}
	out.FreshEligible = evidence.FreshEligible
	return out, "flow", nil
}

// Compose current factual recovery evidence before Crew continuation or fresh
// authority selection. Source ancestry comes from Flow; accounting and the
// detached current no-worker-dispatch fact come only from Studio.
func (s *developmentSession) taskCompletionStudioEvidence(ctx context.Context, c flow.TaskCompletionRecoveryCommand) (flow.TaskCompletionOwnerEvidence, studio.WorkRecoveryEvidence, string, error) {
	var out flow.TaskCompletionOwnerEvidence
	var evidence studio.WorkRecoveryEvidence
	provenance, err := s.rt.root.flow.QueryTaskCompletionRecoveryBinding(ctx, c)
	if err != nil {
		return out, evidence, "flow", err
	}
	out.Sources = provenance.Sources
	evidence, err = s.rt.agents.store.QueryWorkRecovery(ctx, studioRecoveryBinding(provenance))
	if err != nil {
		return out, evidence, "studio", err
	}
	if !evidence.FreshEligible {
		evidence, out.StoppedProcess, err = s.reconcileStoppedTaskCompletion(ctx, c, studioRecoveryBinding(provenance))
		if err != nil {
			return out, evidence, "studio", err
		}
	}
	if evidence.PreflightStop != nil {
		p := evidence.PreflightStop
		out.PreflightStop = &flow.TaskCompletionPreflightStop{SourceRun: p.SourceRun, AgentRun: p.AgentRun, TokenAssessment: p.TokenAssessment, ManifestDigest: p.ManifestDigest}
	}
	return out, evidence, "studio", nil
}

func (s *developmentSession) completionContinuationReady(ctx context.Context, current crew.ConfigRevision, previous studio.RunManifest) (bool, error) {
	origin := previous.Admission.Origin.WorkExecution
	if origin == nil || origin.Project != string(current.Project) {
		return false, nil
	}
	identity, err := s.workSessionRecoveryIdentity(ctx, previous)
	return err == nil && identity.WorkflowRun != "" && identity.WorkflowRun == origin.WorkflowRun, err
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
