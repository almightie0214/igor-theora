package flow

import (
	"context"
	"database/sql"
	"encoding/json"
)

type confirmedConflictSource struct {
	source IntegrationConflictNotification
	repair ConflictRepairReceipt
}

// Only a confirmed successor publication retires the historical conflict's
// current projection. The original Run/result and the immutable Graph remain
// unchanged; repair claims and reservation release still see the parked source
// throughout repair execution.
func completeConfirmedConflictSources(ctx context.Context, tx *sql.Tx, q ExecutionRequest) error {
	items, err := confirmedConflictSources(ctx, tx, q)
	if err != nil || len(items) == 0 {
		return err
	}
	_, g, snapshot, err := loadDevelopmentSnapshot(ctx, tx, q, 1)
	if err != nil {
		return err
	}
	publish, ok := developmentBinding(g, q.Node)
	if !ok || publish.Stage != DevelopmentPublish || publish.Retired {
		return ErrConflictRepair
	}
	for _, item := range items {
		if !confirmedRepairSourceMatches(g, snapshot, publish, item) {
			continue
		}
		n := item.source
		var pending int
		err = tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM flow_slots WHERE project=? AND run_id=?) + (SELECT count(*) FROM flow_integration_intents i WHERE i.reservation=? AND NOT EXISTS(SELECT 1 FROM flow_integration_settlements s WHERE s.intent=i.identity))`, q.Project, n.RunID, n.Reservation).Scan(&pending)
		if err != nil {
			return err
		}
		if pending != 0 {
			continue
		}
		_, err = tx.ExecContext(ctx, `UPDATE flow_nodes SET state='skipped',reason=? WHERE project=? AND graph_id=? AND graph_revision=? AND id=? AND state='parked'`, canonicalJSON([]DecisionReason{{Code: "conflict_repair_completed", SourceNode: q.Node}}), q.Project, g.Revision.ID, g.Revision.Revision, n.Node)
		if err != nil {
			return err
		}
	}
	return nil
}

func confirmedConflictSources(ctx context.Context, tx *sql.Tx, q ExecutionRequest) ([]confirmedConflictSource, error) {
	rows, err := tx.QueryContext(ctx, `SELECT n.evidence,r.evidence FROM flow_conflict_repairs r JOIN flow_integration_conflicts n ON n.project=r.project AND n.identity=r.identity WHERE r.project=? AND r.task_id=?`, q.Project, q.Task)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []confirmedConflictSource
	for rows.Next() {
		var raw, receipt []byte
		if err = rows.Scan(&raw, &receipt); err != nil {
			return nil, err
		}
		var item confirmedConflictSource
		if err = json.Unmarshal(raw, &item.source); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(receipt, &item.repair); err != nil {
			return nil, err
		}
		if item.source.Project != q.Project || item.source.Goal != q.Goal || item.source.Task != q.Task || item.source.Identity != item.repair.Notification {
			return nil, ErrConflictRepair
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func confirmedRepairSourceMatches(g ExecutionGraph, s DevelopmentExpansionSnapshot, publish DevelopmentNodeBinding, item confirmedConflictSource) bool {
	r, n := item.repair, item.source
	if (r.Action != ConflictReprepare && r.Action != ConflictOriginalImplementer && r.Action != ConflictIsolatedFixer) || len(r.Nodes) == 0 || r.Revision.ID != g.Revision.ID || r.Revision.Revision > g.Revision.Revision || n.IntegrationGitTargetKey != g.Development.IntegrationGitTargetKey {
		return false
	}
	prior, ok := developmentBinding(g, r.Nodes[len(r.Nodes)-1])
	if !ok || prior.Stage != DevelopmentPublish || prior.BranchID != publish.BranchID || prior.Round > publish.Round {
		return false
	}
	for _, source := range s.Nodes {
		if source.ID == n.Node {
			return confirmedSourceSettled(source, n, publish, prior)
		}
	}
	return false
}

func confirmedSourceSettled(source DevelopmentExpansionNode, n IntegrationConflictNotification, publish, prior DevelopmentNodeBinding) bool {
	return source.Stage == DevelopmentPrepare && source.BranchID == publish.BranchID && source.Round < prior.Round && source.State == NodeParked && source.RunID == n.RunID && source.EffectState == "settled" && n.EffectState == "settled"
}
