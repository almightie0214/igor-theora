package flow

import (
	"context"
	"database/sql"
)

// RejectInvestigation seals an owner rejection, not an execution result. A
// transport retry returns it; a new analysis requires a distinct command.
func (r Root) RejectInvestigation(ctx context.Context, c InvestigationCommand, reason string) (out InvestigationDecision, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if err = validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return out, err
	}
	if blank(reason) {
		return out, ErrInvestigation
	}
	digest := commandDigest("investigation_apply", c)
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		found, e := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &out)
		if e != nil || found {
			return e
		}
		item, e := readInvestigation(ctx, tx, c.Project, c.Source)
		if e != nil {
			return e
		}
		if !investigationCommandMatches(item, c) {
			return ErrInvestigation
		}
		out = InvestigationDecision{Action: "revise_plan", Reason: reason, Artifact: c.Artifact}
		if _, e = tx.ExecContext(ctx, `UPDATE flow_investigations SET decision=? WHERE project=? AND source=?`, canonicalJSON(out), c.Project, c.Source); e != nil {
			return e
		}
		return persistCommand(ctx, tx, c.Project, c.CommandID, c.Source, c.Source, digest, out)
	})
	return
}

type ReplanInvestigationCommand struct {
	ExpectedObservation            [32]byte
	Project                        ProjectKey
	CommandID, Source, ExpectedRun string
}

func (r Root) ReplanInvestigation(ctx context.Context, c ReplanInvestigationCommand) (out InvestigationReceipt, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if err = validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return out, err
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	digest := commandDigest("investigation_replan", c)
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		found, e := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &out)
		if e != nil || found {
			return e
		}
		if r.store.runtime.epoch == 0 {
			return ErrRuntimeUnavailable
		}
		item, e := readInvestigation(ctx, tx, c.Project, c.Source)
		if e != nil {
			return e
		}
		if item.Analysis == nil || c.ExpectedRun == "" {
			return ErrInvestigation
		}
		if item.RedesignRun == c.ExpectedRun || investigationWaitReady(item, c) {
			if e = resumeInvestigationAnalysis(ctx, tx, c, item, r.store.runtime.policy.Capacity); e != nil {
				return e
			}
			out = *item.Analysis
		} else {
			if item.Run != c.ExpectedRun || !investigationDecisionReady(item, c) {
				return ErrInvestigation
			}
			out, e = registerInvestigation(ctx, tx, InvestigationMaterial{Source: item.Source, Generation: item.Analysis.Generation + 1, Correction: item.Decision.Reason}, r.store.runtime.policy.Capacity)
			if e != nil {
				return e
			}
			if _, e = tx.ExecContext(ctx, `UPDATE flow_investigations SET analysis=?,decision=NULL WHERE project=? AND source=?`, canonicalJSON(out), c.Project, c.Source); e != nil {
				return e
			}
		}
		return persistCommand(ctx, tx, c.Project, c.CommandID, c.Source, c.Source, digest, out)
	})
	return
}

func investigationWaitReady(item InvestigationQuery, c ReplanInvestigationCommand) bool {
	return item.Wait != nil && item.Wait.Run == c.ExpectedRun && item.WakeReady && c.ExpectedObservation == item.Observation
}

func investigationDecisionReady(item InvestigationQuery, c ReplanInvestigationCommand) bool {
	if item.Decision == nil {
		return false
	}
	return item.Decision.Action == "revise_plan" || (item.Decision.Action == "observe" && item.WakeReady && c.ExpectedObservation == item.Observation)
}

func resumeInvestigationAnalysis(ctx context.Context, tx *sql.Tx, c ReplanInvestigationCommand, item InvestigationQuery, capacity int) error {
	q, err := resumeTarget(ctx, tx, ResumeParkedCommand{Project: c.Project, ExpectedRun: c.ExpectedRun})
	if err != nil {
		return err
	}
	q.Task = item.Source.Task
	b, g, _, err := loadDevelopmentSnapshot(ctx, tx, q, capacity)
	if err != nil {
		return err
	}
	if err = investigationPolicy(ctx, tx, item.Source, b, g); err != nil {
		return err
	}
	if err = resumeProjection(ctx, tx, q, capacity); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO flow_events(project,entity_id,run_id,evidence) VALUES(?,?,?,?)`, c.Project, c.ExpectedRun, c.ExpectedRun, canonicalJSON(ResumeReceipt{Resumed: true, RunID: c.ExpectedRun}))
	return err
}
