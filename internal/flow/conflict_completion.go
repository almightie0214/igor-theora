package flow

import (
	"context"
	"database/sql"
	"slices"
)

// Only a confirmed publication descended from a successfully applied common
// conflict Investigation may retire the historical parked conflict projection.
// The original Run/result stays immutable; pending target or source effects keep
// the source parked even after a later ref is confirmed.
func completeConfirmedConflictSources(ctx context.Context, tx *sql.Tx, q ExecutionRequest) error {
	_, g, snapshot, err := loadDevelopmentSnapshot(ctx, tx, q, 1)
	if err != nil {
		return err
	}
	publish, ok := developmentBinding(g, q.Node)
	if !ok || publish.Stage != DevelopmentPublish || publish.Retired {
		return ErrConflictRepair
	}
	items, err := confirmedConflictSources(ctx, tx, q, g)
	if err != nil || len(items) == 0 {
		return err
	}
	for _, authority := range items {
		if !confirmedRepairSourceMatches(g, snapshot, publish, authority) {
			continue
		}
		n := *authority.Source.Conflict
		var pending int
		err = tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM flow_slots WHERE project=? AND run_id=?) + (SELECT count(*) FROM flow_integration_intents i WHERE i.reservation=? AND NOT EXISTS(SELECT 1 FROM flow_integration_settlements s WHERE s.intent=i.identity))`, q.Project, n.RunID, n.Reservation).Scan(&pending)
		if err != nil {
			return err
		}
		if pending != 0 {
			continue
		}
		if _, err = tx.ExecContext(ctx, `UPDATE flow_nodes SET state='skipped',reason=? WHERE project=? AND graph_id=? AND graph_revision=? AND id=? AND state='parked'`, canonicalJSON([]DecisionReason{{Code: "conflict_repair_completed", SourceNode: q.Node}}), q.Project, g.Revision.ID, g.Revision.Revision, n.Node); err != nil {
			return err
		}
	}
	return nil
}

func confirmedConflictSources(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g ExecutionGraph) ([]commonConflictAuthority, error) {
	var out []commonConflictAuthority
	for _, node := range g.Nodes {
		if node.Investigation == nil || node.Investigation.Source.Conflict == nil {
			continue
		}
		authority, current, err := acceptedCommonConflictAuthority(ctx, tx, g, node.ID)
		if err != nil {
			return nil, err
		}
		if !current {
			continue
		}
		if authority.Source.Project != q.Project || authority.Source.Goal != q.Goal || authority.Source.Task != q.Task {
			return nil, ErrConflictRepair
		}
		out = append(out, authority)
	}
	return out, nil
}

func confirmedRepairSourceMatches(g ExecutionGraph, s DevelopmentExpansionSnapshot, publish DevelopmentNodeBinding, authority commonConflictAuthority) bool {
	n := authority.Source.Conflict
	if n == nil || (authority.Action != ConflictReprepare && authority.Action != ConflictOriginalImplementer && authority.Action != ConflictIsolatedFixer) || g.Development == nil || n.IntegrationGitTargetKey != g.Development.IntegrationGitTargetKey {
		return false
	}
	prior, ok := commonConflictSuccessorPublish(g, authority)
	if !ok || prior.BranchID != publish.BranchID || prior.Round > publish.Round {
		return false
	}
	for _, source := range s.Nodes {
		if source.ID == n.Node {
			return confirmedSourceSettled(source, *n, publish, prior)
		}
	}
	return false
}

func commonConflictSuccessorPublish(g ExecutionGraph, authority commonConflictAuthority) (DevelopmentNodeBinding, bool) {
	n := authority.Source.Conflict
	if n == nil {
		return DevelopmentNodeBinding{}, false
	}
	original, ok := developmentBinding(g, n.Node)
	if !ok || original.Stage != DevelopmentPrepare {
		return DevelopmentNodeBinding{}, false
	}
	round := original.Round + 1
	publish, ok := uniqueDevelopmentRoundBinding(g, original.BranchID, round, DevelopmentPublish)
	if !ok {
		return DevelopmentNodeBinding{}, false
	}
	if authority.Action == ConflictReprepare {
		return publish, commonConflictReprepareSuccessor(g, authority, original.BranchID, round)
	}
	fix, ok := uniqueDevelopmentRoundBinding(g, original.BranchID, round, DevelopmentFix)
	if !ok {
		return DevelopmentNodeBinding{}, false
	}
	return publish, commonConflictFixSuccessor(g, authority, *n, round, fix)
}

func commonConflictReprepareSuccessor(g ExecutionGraph, authority commonConflictAuthority, branch string, round uint32) bool {
	prepare, found := uniqueDevelopmentRoundBinding(g, branch, round, DevelopmentPrepare)
	return found && slices.Contains(g.Edges, Edge{From: authority.Analysis.Node, To: prepare.ID, Kind: RequiresSuccess})
}

func commonConflictFixSuccessor(g ExecutionGraph, authority commonConflictAuthority, source IntegrationConflictNotification, round uint32, fix DevelopmentNodeBinding) bool {
	for _, node := range g.Nodes {
		m := node.ReviewTriage
		if !commonConflictTriageMatches(g, m, authority, source, round) {
			continue
		}
		if !commonConflictTriageEdgesMatch(g, authority.Analysis.Node, node.ID, fix.ID) {
			continue
		}
		return true
	}
	return false
}

func commonConflictTriageMatches(g ExecutionGraph, m *ReviewTriageMaterial, authority commonConflictAuthority, source IntegrationConflictNotification, round uint32) bool {
	if m == nil || m.Conflict == nil || m.Round != round || m.Conflict.Analysis != authority.Analysis.Node || validateConflictTriageMaterial(g, *m) != nil {
		return false
	}
	a := m.Conflict.Assignment
	proof := a.Conflict
	return proof != nil && a.Mode == FixMode(authority.Action) && proof.Incident == authority.Source.Incident && proof.Notification == source.Identity && proof.AnalysisRun == authority.Run && proof.ProposalArtifact == authority.Proposal.Binding.ID && proof.ProposalDigest == authority.Proposal.Digest
}

func commonConflictTriageEdgesMatch(g ExecutionGraph, analysis, triage, fix NodeID) bool {
	return slices.Contains(g.Edges, Edge{From: analysis, To: triage, Kind: RequiresSuccess}) &&
		slices.Contains(g.Edges, Edge{From: analysis, To: triage, Kind: Consumes, Input: "proposal", Output: "repair_proposal"}) &&
		slices.Contains(g.Edges, Edge{From: triage, To: fix, Kind: Consumes, Input: "assignment", Output: "assignment"})
}

func confirmedSourceSettled(source DevelopmentExpansionNode, n IntegrationConflictNotification, publish, prior DevelopmentNodeBinding) bool {
	return source.Stage == DevelopmentPrepare && source.BranchID == publish.BranchID && source.Round < prior.Round && source.State == NodeParked && source.RunID == n.RunID && source.EffectState == "settled" && n.EffectState == "settled"
}
