package flow

import (
	"context"
	"database/sql"
)

// ReleasePrerequisite completes checkpoint four. Both nodes return to ordinary
// dependency scheduling; B cannot run until C's accepted output exists.
func (r Root) ReleasePrerequisite(ctx context.Context, c PrerequisiteRequest) (out ResumeReceipt, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if err = validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return out, err
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	digest := commandDigest("prerequisite_release", c)
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		found, e := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &out)
		if e != nil || found {
			return e
		}
		item, e := readPrerequisite(ctx, tx, c.Project, c.Source)
		if e != nil {
			return e
		}
		if item.Applied == nil {
			return ErrPrerequisite
		}
		if !item.Released {
			if r.store.runtime.epoch == 0 {
				return ErrRuntimeUnavailable
			}
			if e = releasePrerequisiteNodes(ctx, tx, item, r.store.runtime.policy.Capacity); e != nil {
				return e
			}
		}
		out = ResumeReceipt{Resumed: true, RunID: c.Source}
		return persistCommand(ctx, tx, c.Project, c.CommandID, c.Source, c.Source, digest, out)
	})
	return
}

func releasePrerequisiteNodes(ctx context.Context, tx *sql.Tx, item PrerequisiteQuery, capacity int) error {
	n := item.Source
	q := ExecutionRequest{Project: n.Project, Goal: n.Goal, Task: n.Task, Node: n.Node, RunID: n.Run}
	b, g, s, err := loadDevelopmentSnapshot(ctx, tx, q, capacity)
	if err != nil {
		return err
	}
	if err = prerequisitePolicy(ctx, tx, b, g, q); err != nil {
		return err
	}
	if err = prerequisiteSourceEffects(ctx, tx, q, g, s); err != nil {
		return err
	}
	for _, id := range []NodeID{n.Node, item.Applied.Node} {
		result, e := tx.ExecContext(ctx, `UPDATE flow_nodes SET state='pending',retry_delay_ns=0,reason=? WHERE project=? AND graph_id=? AND graph_revision=? AND id=? AND state='parked'`, canonicalJSON([]DecisionReason{{Code: "prerequisite_dependencies_restored"}}), n.Project, g.Revision.ID, g.Revision.Revision, id)
		if e != nil {
			return e
		}
		count, e := result.RowsAffected()
		if e != nil {
			return e
		}
		if count != 1 {
			return ErrPrerequisite
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE flow_prerequisites SET released=1 WHERE project=? AND source=?`, n.Project, n.Run); err != nil {
		return err
	}
	q.ExecutionGraph = g.Revision
	return settleProjections(ctx, tx, q, capacity)
}
