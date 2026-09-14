package bridge

import (
	"context"

	"github.com/almightie0214/igor-theora/internal/flow"
)

// Apply calls this only after seal/replay and current-owner authority checks.
// Release precedes new Fix dispatch: an active descendant must never be treated
// as quiescent. Flow authenticates the source and retained effects atomically.
func (s *LocalAPIServer) settleRepairReservation(ctx context.Context, c flow.ConflictRepairCommand) error {
	owner := s.runtime.root.flow
	notifications, err := owner.QueryIntegrationConflicts(ctx, c.Project, false)
	if err != nil {
		return err
	}
	for _, source := range notifications {
		if source.Identity != c.Notification {
			continue
		}
		analysis, err := owner.QueryConflictAnalysis(ctx, c.Project, c.Notification)
		if err != nil {
			return err
		}
		if !repairReleaseSourceMatches(c, source, analysis) {
			return flow.ErrConflictRepair
		}
		released, err := owner.SettleIntegrationReservation(ctx, flow.SettleIntegrationReservationCommand{
			Project: c.Project, CommandID: c.CommandID + "/reservation", Reservation: source.Reservation,
			SourceRun: source.RunID, ExpectedRevision: c.ExpectedRevision,
		})
		if err != nil {
			return err
		}
		if !released.Released {
			return flow.ErrIntegrationSettlement
		}
		return nil
	}
	return flow.ErrConflictRepair
}

func repairReleaseSourceMatches(c flow.ConflictRepairCommand, n flow.IntegrationConflictNotification, a flow.ConflictAnalysisQuery) bool {
	if n.Project != c.Project || n.Goal != c.Goal || n.Task != c.Task || n.IntegrationGitTargetKey != c.Target || n.Revision != c.SourceRevision {
		return false
	}
	if n.EffectState != "settled" || c.Action != flow.ConflictReprepare && c.ExpectedHead != n.Evidence.Head {
		return false
	}
	if n.Receipt == nil || n.Receipt.Incident != c.Incident || a.State != flow.NodeSucceeded || a.AcceptedRun != c.AnalysisRun || a.Proposal == nil {
		return false
	}
	return a.Proposal.Binding.ID == c.ProposalArtifact && a.Proposal.Digest == c.ProposalDigest
}
