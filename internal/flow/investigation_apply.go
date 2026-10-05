package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

type InvestigationCommand struct {
	CompletionObservationOnly                             bool `json:",omitempty"`
	Project                                               ProjectKey
	CommandID, Source, AnalysisRun, Artifact, Disposition string
	Digest, OwnerObservation, ApplyObservation            [32]byte
	ExpectedObservation                                   [32]byte
	Conflict                                              *InvestigationConflictOwnerProof `json:"-"`
}

// InvestigationConflictOwnerProof contains observations that Flow cannot derive
// from its own store. Trusted composition supplies the current target head and,
// for a Fix, the Studio predecessor lineage. Flow still authenticates the common
// Investigation, source conflict, graph, policy, scope, effects and implementation
// binding before accepting either value as part of a workflow change.
type InvestigationConflictOwnerProof struct {
	CurrentHead string
	Lineage     *FixLineage `json:",omitempty"`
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
		if !r.store.runtime.initialized {
			return ErrRuntimeUnavailable
		}
		if runtimeExecutionLive(&r.store.runtime, ExecutionClaim{Project: c.Project, RunID: c.Source}) {
			return ErrOperationContended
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
		out, e = applyInvestigationPlan(ctx, tx, c, item, p.Action, p.Investigation)
		if e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, `UPDATE flow_investigations SET decision=? WHERE project=? AND source=?`, canonicalJSON(out), c.Project, c.Source); e != nil {
			return e
		}
		return persistCommand(ctx, tx, c.Project, c.CommandID, c.Source, c.Source, digest, out)
	})
	if errors.Is(err, ErrInvestigation) || errors.Is(err, ErrPrerequisite) || errors.Is(err, ErrConflictRepair) || errors.Is(err, ErrConflictAnalysis) || errors.Is(err, ErrIntegrationSettlement) || errors.Is(err, ErrRevisionConflict) || errors.Is(err, ErrResumeDenied) {
		return r.RejectInvestigation(ctx, c, err.Error())
	}
	return
}

func applyInvestigationPlan(ctx context.Context, tx *sql.Tx, c InvestigationCommand, item InvestigationQuery, action string, p InvestigationPlan) (InvestigationDecision, error) {
	out := InvestigationDecision{Action: action, Reason: p.Guidance, Artifact: c.Artifact, Observation: item.Observation, OwnerObservation: c.OwnerObservation}
	if !supportedInvestigationAction(action) {
		return out, ErrInvestigation
	}
	var err error
	switch {
	case p.Conflict != nil:
		if p.FreshPerspective {
			return out, ErrInvestigation
		}
		err = applyInvestigationConflictPlan(ctx, tx, c, item, action, p)
	case c.Conflict != nil:
		return out, ErrInvestigation
	case action == "abandon":
		return out, ErrInvestigation
	case action != "continue_work":
		err = validateNonContinuingInvestigationPlan(p)
	default:
		err = applyContinuingInvestigationPlan(ctx, tx, c, item, p)
	}
	if err == nil && action == "continue_work" {
		out.Resumed = true
	}
	return out, err
}

// RecordInvestigationRecovery seals an owner-validated fresh recovery or wait
// against the same analysis command. It does not create work itself.
func (r Root) RecordInvestigationRecovery(ctx context.Context, c InvestigationCommand, action, reason string, recovery TaskCompletionRecoveryReceipt) (out InvestigationDecision, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if err = validateCommandIdentity(c.Project, c.CommandID); err != nil || c.OwnerObservation == ([32]byte{}) || blank(reason) {
		return out, ErrInvestigation
	}
	if action != "fresh_work" && action != "continue_work" && action != "observe" && action != "user_decision" {
		return out, ErrInvestigation
	}
	if (action == "fresh_work" || action == "continue_work") && (recovery.SourceRun != c.Source || recovery.Reference == "") {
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
		if c.Disposition == InvestigationCompletionRecovery {
			if e = validateExhaustedInvestigationRecord(ctx, tx, c, item, recovery); e != nil {
				return e
			}
		} else if c.Artifact == "" {
			if item.Analysis != nil {
				return ErrInvestigation
			}
			if item.Decision != nil && (item.Decision.Action != "observe" || item.Decision.OwnerObservation != c.OwnerObservation || action == "observe") {
				return ErrInvestigation
			}
		} else if !investigationCommandMatches(item, c) {
			return ErrInvestigation
		}
		out = InvestigationDecision{CompletionRecovery: c.Disposition == InvestigationCompletionRecovery, Action: action, Reason: reason, Artifact: c.Artifact, Observation: item.Observation, OwnerObservation: c.OwnerObservation, Recovery: recovery.Reference, Resumed: action == "continue_work"}
		if _, e = tx.ExecContext(ctx, `UPDATE flow_investigations SET decision=? WHERE project=? AND source=?`, canonicalJSON(out), c.Project, c.Source); e != nil {
			return e
		}
		return persistCommand(ctx, tx, c.Project, c.CommandID, c.Source, c.Source, digest, out)
	})
	return out, err
}

func supportedInvestigationAction(action string) bool {
	switch action {
	case "continue_work", "observe", "user_decision", "abandon":
		return true
	default:
		return false
	}
}

func applyInvestigationConflictPlan(ctx context.Context, tx *sql.Tx, c InvestigationCommand, item InvestigationQuery, action string, p InvestigationPlan) error {
	if p.Conflict != nil {
		if (action != "continue_work" && action != "abandon") || (action == "abandon") != (p.Conflict.Action == ConflictAbandon) || p.Prerequisite != nil || c.Conflict == nil {
			return ErrInvestigation
		}
	}
	return applyInvestigationConflict(ctx, tx, c, item, p)
}

func validateNonContinuingInvestigationPlan(p InvestigationPlan) error {
	if p.Prerequisite != nil || p.FreshPerspective {
		return ErrInvestigation
	}
	return nil
}

func applyContinuingInvestigationPlan(ctx context.Context, tx *sql.Tx, c InvestigationCommand, item InvestigationQuery, p InvestigationPlan) error {
	if p.FreshPerspective && p.Prerequisite != nil {
		return ErrInvestigation
	}
	prerequisite, err := hasPrerequisiteSource(ctx, tx, c.Project, c.Source)
	if err != nil {
		return err
	}
	if prerequisite {
		if p.Prerequisite == nil {
			return ErrPrerequisite
		}
		return applyInvestigationPrerequisite(ctx, tx, c, item, p)
	}
	if p.Prerequisite != nil {
		return ErrPrerequisite
	}
	return applyInvestigationContinuation(ctx, tx, c, item, p)
}

func hasPrerequisiteSource(ctx context.Context, tx *sql.Tx, project ProjectKey, source string) (bool, error) {
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM flow_prerequisites WHERE project=? AND source=?`, project, source).Scan(&count); err != nil {
		return false, err
	}
	return count == 1, nil
}

func applyInvestigationPrerequisite(ctx context.Context, tx *sql.Tx, c InvestigationCommand, item InvestigationQuery, p InvestigationPlan) error {
	if p.Source != c.Source || p.ResultDigest != item.Source.ResultDigest || blank(p.Guidance) || p.Prerequisite == nil {
		return ErrInvestigation
	}
	if err := validateInvestigationEvidenceReferences(ctx, tx, item, p.Evidence); err != nil {
		return err
	}
	domain, err := readPrerequisite(ctx, tx, c.Project, c.Source)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return ErrPrerequisite
		}
		return err
	}
	d := p.Prerequisite
	design := PrerequisiteDesign{
		Source: c.Source, ExpectedWorkflowRun: p.ExpectedWorkflowRun,
		After: domain.Source.After, Before: domain.Source.WorkUnit,
		Reason: d.Reason, Work: d.Work, Result: d.Result,
		Role: d.Role, Input: d.Input, Output: d.Output,
	}
	receipt, err := applyPrerequisiteGraph(ctx, tx, c.CommandID, design, domain)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE flow_prerequisites SET applied=? WHERE project=? AND source=?`, canonicalJSON(receipt), c.Project, c.Source); err != nil {
		return err
	}
	return activatePrerequisiteNodes(ctx, tx, domain.Source, receipt)
}

func applyInvestigationContinuation(ctx context.Context, tx *sql.Tx, c InvestigationCommand, item InvestigationQuery, p InvestigationPlan) error {
	n := item.Source
	q, err := resumeTarget(ctx, tx, ResumeParkedCommand{Project: c.Project, ExpectedRun: c.Source})
	if err != nil {
		return err
	}
	q.Task = n.Task
	b, g, _, err := loadDevelopmentSnapshot(ctx, tx, q)
	if err != nil {
		return err
	}
	if err = validateInvestigationContinuation(ctx, tx, c, item, p, b, g); err != nil {
		return err
	}
	next := buildInvestigationContinuation(b, n, c, p)
	if err = ValidateBundle(n.Project, next); err != nil {
		return err
	}
	plan := DevelopmentExpansionPlan{Identity: c.CommandID, Source: n.WorkUnit, WorkflowRun: g.WorkflowRun, TaskState: TaskActive, ReplaceReason: "input_superseded"}
	for _, u := range lineageTask(next, n.Task).Workflow.Units {
		if u.SourceWork != "" && strings.HasPrefix(string(u.ID), c.CommandID+"/") {
			plan.ReplaceUnits = append(plan.ReplaceUnits, u.SourceWork)
		}
	}
	if err = persistDevelopmentRevision(ctx, tx, q, next, plan); err != nil {
		return err
	}
	q.WorkflowRun = lineageTask(next, n.Task).Workflow.WorkflowRun
	if err = settleProjections(ctx, tx, q); err != nil {
		return err
	}
	resume := ResumeReceipt{Resumed: true, RunID: c.Source}
	_, err = tx.ExecContext(ctx, `INSERT INTO flow_events(project,entity_id,run_id,evidence) VALUES(?,?,?,?)`, c.Project, c.Source, c.Source, canonicalJSON(resume))
	return err
}

func validateInvestigationContinuation(ctx context.Context, tx *sql.Tx, c InvestigationCommand, item InvestigationQuery, p InvestigationPlan, b GoalBundle, g WorkflowSpecification) error {
	n := item.Source
	var err error
	if p.Source != c.Source || p.ResultDigest != n.ResultDigest || p.ExpectedWorkflowRun != g.WorkflowRun || blank(p.Guidance) {
		return ErrInvestigation
	}
	if err = investigationPolicy(ctx, tx, n, b, g); err != nil {
		return err
	}
	if err = validateInvestigationEvidence(ctx, tx, item, p); err != nil {
		return err
	}
	return nil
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
		g := &next.Tasks[i].Workflow
		root, _ := registerMaterialSuccessors(g, n.WorkUnit, c.CommandID)
		for j := range g.Units {
			if g.Units[j].ID == root {
				g.Units[j].InvestigationContinuation = &InvestigationContinuation{SourceRun: c.Source, Command: c.CommandID, Artifact: c.Artifact, Digest: c.Digest, Guidance: p.Guidance, FreshPerspective: p.FreshPerspective, SourceResultDigest: n.ResultDigest}
			}
		}
	}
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
	return validateInvestigationClaimEvidence(ctx, tx, item, claim, p.Evidence)
}

func validateInvestigationEvidenceReferences(ctx context.Context, tx *sql.Tx, item InvestigationQuery, evidence []string) error {
	if len(evidence) == 0 {
		return ErrInvestigation
	}
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT evidence FROM flow_events WHERE project=? AND run_id=? AND json_extract(evidence,'$.Request.RunID')=? ORDER BY sequence LIMIT 1`, item.Source.Project, item.Run, item.Run).Scan(&raw); err != nil {
		return err
	}
	var claim ClaimReceipt
	if json.Unmarshal(raw, &claim) != nil || claim.Request == nil {
		return ErrInvestigation
	}
	return validateInvestigationClaimEvidence(ctx, tx, item, claim, evidence)
}

func validateInvestigationClaimEvidence(ctx context.Context, tx *sql.Tx, item InvestigationQuery, claim ClaimReceipt, evidence []string) error {
	for _, id := range evidence {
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
