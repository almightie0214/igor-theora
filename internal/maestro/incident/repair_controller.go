package incident

import (
	"context"
	"errors"
	"fmt"

	"github.com/almightie0214/igor-theora/internal/flow"
)

// RepairAssessmentFlow supplies observations through current owner query ports.
// It cannot replace a failed query with false/empty observations: an error keeps
// the source undecided so a transient outage never seals a permanent park.
type RepairAssessmentFlow interface {
	RepairFlow
	AssessConflictRepair(context.Context, flow.ProjectKey, string) (RepairAssessment, error)
}

func (s *ConflictIncidents) ReconcileRepairs(ctx context.Context, peer RepairAssessmentFlow, project flow.ProjectKey) error {
	sources, err := s.sources(ctx, project)
	if err != nil {
		return err
	}
	var failures []error
	for _, source := range sources {
		if err = s.reconcileRepair(ctx, peer, project, source); err != nil {
			failures = append(failures, fmt.Errorf("repair conflict %s: %w", source, err))
		}
	}
	return errors.Join(failures...)
}

func (s *ConflictIncidents) reconcileRepair(ctx context.Context, peer RepairAssessmentFlow, project flow.ProjectKey, source string) error {
	// A sealed command is the replay authority. Do not require the old accepted
	// graph, current head, or fresh assessment after an uncertain application.
	_, err := s.QueryRepair(ctx, project, source)
	if err == nil {
		_, err = s.DeliverRepair(ctx, peer, project, source, RepairAssessment{})
		return err
	}
	if !errors.Is(err, flow.ErrNotFound) {
		return err
	}
	item, err := s.Query(ctx, project, source)
	if err != nil {
		return err
	}
	if item.Analysis == nil {
		return nil
	}
	analysis, err := s.ObserveAnalysis(ctx, peer, project, source)
	if err != nil {
		return err
	}
	if analysis.State != flow.NodeSucceeded {
		return nil
	}
	if err = validateAcceptedProposal(analysis); err != nil {
		return err
	}
	assessment, err := peer.AssessConflictRepair(ctx, project, source)
	if err != nil {
		return err
	}
	_, err = s.DeliverRepair(ctx, peer, project, source, assessment)
	return err
}
