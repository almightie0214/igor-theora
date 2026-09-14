package flow

import (
	"context"
	"database/sql"
	"encoding/json"
)

type RedesignPrerequisiteCommand struct {
	Project                        ProjectKey
	CommandID, Source, ExpectedRun string
}

func readPrerequisiteRedesign(ctx context.Context, tx *sql.Tx, item *PrerequisiteQuery, state NodeState) error {
	if state != NodeParked || item.Applied != nil {
		return nil
	}
	var run, runState string
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT r.id,r.state,r.result FROM flow_runs r WHERE r.project=? AND r.graph_id=? AND r.node_id=? ORDER BY r.graph_revision DESC,r.ordinal DESC LIMIT 1`, item.Source.Project, item.Analysis.Revision.ID, item.Analysis.Node).Scan(&run, &runState, &raw)
	if err != nil {
		return err
	}
	var result SettleCommand
	if err = json.Unmarshal(raw, &result); err != nil {
		return err
	}
	if runState == "suspended" && result.Class == "parked" && result.Reason == "invalid_prerequisite_proposal" && resumable(result, "") {
		item.RedesignRun = run
	}
	return nil
}

// Retry only a settled, rejected analysis through the ordinary resume projection.
// The source B is never resumed here; accepted designs and resource/effect parks
// cannot acquire this automatic retry authority.
func (r Root) RedesignPrerequisite(ctx context.Context, c RedesignPrerequisiteCommand) (out ResumeReceipt, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if err = validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return out, err
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	digest := commandDigest("prerequisite_redesign", c)
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		found, e := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &out)
		if e != nil || found {
			return e
		}
		if r.store.runtime.epoch == 0 {
			return ErrRuntimeUnavailable
		}
		item, e := readPrerequisite(ctx, tx, c.Project, c.Source)
		if e != nil {
			return e
		}
		if e = readPrerequisiteProposal(ctx, tx, &item); e != nil {
			return e
		}
		if c.ExpectedRun == "" || item.RedesignRun != c.ExpectedRun {
			return ErrPrerequisite
		}
		q, e := resumeTarget(ctx, tx, ResumeParkedCommand{Project: c.Project, CommandID: c.CommandID, ExpectedRun: c.ExpectedRun})
		if e != nil {
			return e
		}
		if q.Node != item.Analysis.Node || q.Goal != item.Source.Goal {
			return ErrPrerequisite
		}
		q.Task = item.Source.Task
		b, g, s, e := loadDevelopmentSnapshot(ctx, tx, q, r.store.runtime.policy.Capacity)
		if e != nil {
			return e
		}
		if e = prerequisitePolicy(ctx, tx, b, g, q); e != nil {
			return e
		}
		source := q
		source.Node, source.RunID = item.Source.Node, item.Source.Run
		if e = prerequisiteSourceEffects(ctx, tx, source, g, s); e != nil {
			return e
		}
		if e = resumeProjection(ctx, tx, q, r.store.runtime.policy.Capacity); e != nil {
			return e
		}
		out = ResumeReceipt{Resumed: true, RunID: c.ExpectedRun}
		return persistCommand(ctx, tx, c.Project, c.CommandID, c.ExpectedRun, c.ExpectedRun, digest, out)
	})
	return
}
