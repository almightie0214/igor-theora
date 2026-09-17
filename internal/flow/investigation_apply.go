package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

type InvestigationCommand struct {
	Project                                  ProjectKey
	CommandID, Source, AnalysisRun, Artifact string
	Digest                                   [32]byte
}

func (r Root) InvestigationReceiptFor(ctx context.Context, c InvestigationCommand) (out InvestigationDecision, found bool, err error) {
	if r.store == nil {
		return out, false, ErrRuntimeUnavailable
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		var e error
		found, e = loadCommandReceipt(ctx, tx, c.Project, c.CommandID, commandDigest("investigation_apply", c), &out)
		return e
	})
	return
}

func (r Root) ApplyInvestigation(ctx context.Context, c InvestigationCommand) (out InvestigationDecision, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if err = validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return out, err
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	digest := commandDigest("investigation_apply", c)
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
		if !investigationCommandMatches(item, c) {
			return ErrInvestigation
		}
		var p struct {
			Action        string
			Investigation InvestigationPlan
		}
		if json.Unmarshal(item.Proposal.Payload, &p) != nil {
			return ErrInvestigation
		}
		if p.Action != "continue_work" && p.Action != "observe" && p.Action != "user_decision" {
			return ErrInvestigation
		}
		out = InvestigationDecision{Action: p.Action, Reason: p.Investigation.Guidance, Artifact: c.Artifact, Observation: item.Observation}
		if p.Action == "continue_work" {
			if e = applyInvestigationContinuation(ctx, tx, c, item, p.Investigation, r.store.runtime.policy.Capacity); e != nil {
				return e
			}
			out.Resumed = true
		}
		if _, e = tx.ExecContext(ctx, `UPDATE flow_investigations SET decision=? WHERE project=? AND source=?`, canonicalJSON(out), c.Project, c.Source); e != nil {
			return e
		}
		return persistCommand(ctx, tx, c.Project, c.CommandID, c.Source, c.Source, digest, out)
	})
	if errors.Is(err, ErrInvestigation) || errors.Is(err, ErrRevisionConflict) || errors.Is(err, ErrResumeDenied) {
		return r.RejectInvestigation(ctx, c, err.Error())
	}
	return
}

func applyInvestigationContinuation(ctx context.Context, tx *sql.Tx, c InvestigationCommand, item InvestigationQuery, p InvestigationPlan, capacity int) error {
	n := item.Source
	q, err := resumeTarget(ctx, tx, ResumeParkedCommand{Project: c.Project, ExpectedRun: c.Source})
	if err != nil {
		return err
	}
	q.Task = n.Task
	b, g, _, err := loadDevelopmentSnapshot(ctx, tx, q, capacity)
	if err != nil {
		return err
	}
	if p.Source != c.Source || p.ResultDigest != n.ResultDigest || p.ExpectedRevision != g.Revision || blank(p.Guidance) {
		return ErrInvestigation
	}
	if err = investigationPolicy(ctx, tx, n, b, g); err != nil {
		return err
	}
	if err = validateInvestigationEvidence(ctx, tx, item, p); err != nil {
		return err
	}
	var pending int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM flow_execution_operations WHERE project=? AND run_id=? AND state!='settled'`, c.Project, c.Source).Scan(&pending); err != nil {
		return err
	}
	if pending != 0 {
		return ErrInvestigation
	}
	next := buildInvestigationContinuation(b, n, c, p)
	if err = ValidateBundle(n.Project, next); err != nil {
		return err
	}
	plan := DevelopmentExpansionPlan{Identity: c.CommandID, Source: n.Node, ExpectedRevision: g.Revision, NextRevision: g.Revision.Revision + 1, TaskState: TaskActive}
	if err = persistDevelopmentRevision(ctx, tx, q, next, plan); err != nil {
		return err
	}
	q.ExecutionGraph = lineageTask(next, n.Task).Graph.Revision
	if err = resumeProjection(ctx, tx, q, capacity); err != nil {
		return err
	}
	resume := ResumeReceipt{Resumed: true, RunID: c.Source}
	_, err = tx.ExecContext(ctx, `INSERT INTO flow_events(project,entity_id,run_id,evidence) VALUES(?,?,?,?)`, c.Project, c.Source, c.Source, canonicalJSON(resume))
	return err
}

func investigationCommandMatches(item InvestigationQuery, c InvestigationCommand) bool {
	return item.Decision == nil && item.Proposal != nil && item.Run == c.AnalysisRun && item.Proposal.Binding.ID == c.Artifact && item.Proposal.Digest == c.Digest
}

func buildInvestigationContinuation(b GoalBundle, n InvestigationSource, c InvestigationCommand, p InvestigationPlan) GoalBundle {
	next := canonicalBundle(b)
	for i := range next.Tasks {
		if next.Tasks[i].ID != n.Task {
			continue
		}
		graph := &next.Tasks[i].Graph
		for j := range graph.Nodes {
			if graph.Nodes[j].ID == n.Node {
				graph.Nodes[j].InvestigationContinuation = &InvestigationContinuation{SourceRun: c.Source, Command: c.CommandID, Artifact: c.Artifact, Digest: c.Digest, Guidance: p.Guidance}
			}
		}
		graph.Revision.Revision++
	}
	next.Graph.Revision++
	return canonicalBundle(next)
}

func validateInvestigationEvidence(ctx context.Context, tx *sql.Tx, item InvestigationQuery, p InvestigationPlan) error {
	if len(p.Evidence) == 0 {
		return ErrInvestigation
	}
	// Read the immutable analysis claim rather than accepting arbitrary owner
	// references supplied by the model. Only its fixed inputs are evidence.
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT evidence FROM flow_events WHERE project=? AND run_id=? AND json_extract(evidence,'$.Request.RunID')=? ORDER BY sequence LIMIT 1`, item.Source.Project, item.Run, item.Run).Scan(&raw)
	if err != nil {
		return err
	}
	var claim ClaimReceipt
	if json.Unmarshal(raw, &claim) != nil || claim.Request == nil {
		return ErrInvestigation
	}
	condition := p.ResumeCondition
	binding, ok := claim.Request.Inputs[condition.Input]
	if !ok || !slices.Contains(p.Evidence, binding.ID) {
		return fmt.Errorf("%w: resume condition must name a cited fixed input", ErrInvestigation)
	}
	input, err := readClaimArtifact(ctx, tx, item.Source.Project, binding)
	if err != nil {
		return err
	}
	if input.Digest != condition.Digest {
		return fmt.Errorf("%w: resume condition input digest does not match owner content", ErrInvestigation)
	}
	for _, id := range p.Evidence {
		found := false
		for _, binding := range claim.Request.Inputs {
			if binding.ID == id {
				if _, err := readClaimArtifact(ctx, tx, item.Source.Project, binding); err != nil {
					return err
				}
				found = true
			}
		}
		if !found {
			return ErrInvestigation
		}
	}
	return nil
}
