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
	_, g, snapshot, err := loadDevelopmentSnapshot(ctx, tx, q)
	if err != nil {
		return err
	}
	publish, ok := developmentBinding(g, q.WorkUnit)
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
		err = tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM flow_execution_records WHERE state='running' AND project=? AND id=?) + (SELECT count(*) FROM flow_integration_intents i WHERE i.reservation=? AND NOT EXISTS(SELECT 1 FROM flow_integration_settlements s WHERE s.intent=i.identity))`, q.Project, n.RunID, n.Reservation).Scan(&pending)
		if err != nil {
			return err
		}
		if pending != 0 {
			continue
		}
		if _, err = tx.ExecContext(ctx, `UPDATE flow_work_progress SET state='skipped',reason=? WHERE project=? AND workflow_id=?  AND id=? AND state='parked'`, canonicalJSON([]DecisionReason{{Code: "conflict_repair_completed", SourceWork: q.WorkUnit}}), q.Project, g.WorkflowRun, n.WorkUnit); err != nil {
			return err
		}
	}
	return nil
}

func confirmedConflictSources(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g WorkflowSpecification) ([]commonConflictAuthority, error) {
	var out []commonConflictAuthority
	for _, node := range g.Units {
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

func confirmedRepairSourceMatches(g WorkflowSpecification, s DevelopmentExpansionSnapshot, publish DevelopmentWorkBinding, authority commonConflictAuthority) bool {
	n := authority.Source.Conflict
	if n == nil || (authority.Action != ConflictReprepare && authority.Action != ConflictOriginalImplementer && authority.Action != ConflictIsolatedFixer) || g.Development == nil || n.IntegrationGitTargetKey != g.Development.IntegrationGitTargetKey {
		return false
	}
	if !commonConflictPublishMatches(g, authority, publish) {
		return false
	}
	for _, source := range s.Units {
		if source.ID == n.WorkUnit {
			return confirmedSourceSettled(source, *n, publish)
		}
	}
	return false
}

func commonConflictPublishMatches(g WorkflowSpecification, authority commonConflictAuthority, publish DevelopmentWorkBinding) bool {
	source := authority.Source.Conflict
	if source == nil {
		return false
	}
	prepare, ok := conflictSuccessorPrepare(g, *source, publish)
	if !ok {
		return false
	}
	if authority.Action == ConflictReprepare {
		return slices.Contains(g.Requirements, WorkDependency{From: authority.Analysis.WorkUnit, To: prepare.ID, Kind: RequiresSuccess})
	}
	triage := developmentArtifactProducer(g, prepare.ID, "assignment", map[WorkID]bool{})
	if triage == "" {
		return false
	}
	for _, node := range g.Units {
		m := node.ReviewTriage
		if node.ID != triage || !commonConflictTriageMatches(g, m, authority, *source) {
			continue
		}
		if !commonConflictTriageEdgesMatch(g, authority.Analysis.WorkUnit, node.ID, prepare, m.Round) {
			continue
		}
		return true
	}
	return false
}

func conflictSuccessorPrepare(g WorkflowSpecification, source IntegrationConflictNotification, publish DevelopmentWorkBinding) (DevelopmentWorkBinding, bool) {
	if publish.Retired || publish.Stage != DevelopmentPublish {
		return DevelopmentWorkBinding{}, false
	}
	original, ok := developmentBinding(g, source.WorkUnit)
	if !ok || original.Stage != DevelopmentPrepare || original.ID == publish.ID {
		return DevelopmentWorkBinding{}, false
	}
	prepare, ok := integrationAttemptPrepare(g, integrationIncoming(g), publish)
	if !ok || prepare.ID == original.ID || prepare.BranchID != original.BranchID || prepare.Round < original.Round {
		return DevelopmentWorkBinding{}, false
	}
	return prepare, true
}

func commonConflictTriageMatches(g WorkflowSpecification, m *ReviewTriageMaterial, authority commonConflictAuthority, source IntegrationConflictNotification) bool {
	if m == nil || m.Conflict == nil || m.Conflict.Analysis != authority.Analysis.WorkUnit || validateConflictTriageMaterial(g, *m) != nil {
		return false
	}
	a := m.Conflict.Assignment
	proof := a.Conflict
	return proof != nil && a.Mode == FixMode(authority.Action) && proof.Incident == authority.Source.Incident && proof.Notification == source.Identity && proof.AnalysisRun == authority.Run && proof.ProposalArtifact == authority.Proposal.Binding.ID && proof.ProposalDigest == authority.Proposal.Digest
}

func commonConflictTriageEdgesMatch(g WorkflowSpecification, analysis, triage WorkID, prepare DevelopmentWorkBinding, round uint32) bool {
	if !slices.Contains(g.Requirements, WorkDependency{From: analysis, To: triage, Kind: RequiresSuccess}) ||
		!slices.Contains(g.Requirements, WorkDependency{From: analysis, To: triage, Kind: Consumes, Input: "proposal", Output: "repair_proposal"}) {
		return false
	}
	for _, edge := range g.Requirements {
		fix, ok := developmentBinding(g, edge.To)
		if edge.From == triage && edge.Kind == Consumes && edge.Input == "assignment" && edge.Output == "assignment" && ok && !fix.Retired && fix.Stage == DevelopmentFix && fix.BranchID == prepare.BranchID && fix.Round == prepare.Round && fix.Round == round {
			return true
		}
	}
	return false
}

func confirmedSourceSettled(source DevelopmentExpansionWork, n IntegrationConflictNotification, publish DevelopmentWorkBinding) bool {
	return source.Stage == DevelopmentPrepare && source.ID != publish.ID && source.BranchID == publish.BranchID && source.Round <= publish.Round && source.State == WorkParked && source.RunID == n.RunID && source.EffectState == "settled" && n.EffectState == "settled"
}
