package flow

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"slices"
)

// ReenterIntegrationCommand is trusted operator budget approval, never model
// output.
type ReenterIntegrationCommand struct {
	Project                                            ProjectKey
	CommandID, Reservation, SourceRun, BudgetReference string
	ExpectedWorkflowRun                                string
}

type IntegrationReentryReceipt struct {
	Reservation string
	WorkflowRun string
	Prepare     WorkID
}

type integrationReentryLineage struct {
	Kind                       string
	SourceRun, BudgetReference string
}

func (r Root) ReenterIntegration(ctx context.Context, c ReenterIntegrationCommand) (IntegrationReentryReceipt, error) {
	var out IntegrationReentryReceipt
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	if err := validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return out, err
	}
	if !validIntegrationKey(c.BudgetReference) {
		return out, ErrResumeDenied
	}
	digest := commandDigest("integration_reentry", c)
	err := r.store.write(ctx, func(tx *sql.Tx) error {
		found, err := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &out)
		if err != nil || found {
			return err
		}
		if !r.store.runtime.initialized {
			return ErrRuntimeUnavailable
		}
		q, b, g, s, err := integrationReentrySource(ctx, tx, &r.store.runtime, c)
		if err != nil {
			return err
		}
		prerequisites, err := integrationReentryPrerequisites(ctx, tx, q, g)
		if err != nil {
			return err
		}
		next, p, err := buildIntegrationReentry(b, g, s, q, c, digest, prerequisites)
		if err != nil {
			return err
		}
		if err := persistDevelopmentRevision(ctx, tx, q, next, p); err != nil {
			return err
		}
		for _, node := range p.AddUnits {
			if err := persistIntegrationReentryLineage(ctx, tx, c.Project, node.ID, c.SourceRun, c.BudgetReference); err != nil {
				return err
			}
		}
		if err := settleProjections(ctx, tx, q); err != nil {
			return err
		}
		out = IntegrationReentryReceipt{Reservation: c.Reservation, WorkflowRun: lineageTask(next, q.Task).Workflow.WorkflowRun, Prepare: p.AddUnits[0].ID}
		return persistCommand(ctx, tx, c.Project, c.CommandID, c.Reservation, c.SourceRun, digest, out)
	})
	if err != nil {
		return IntegrationReentryReceipt{}, err
	}
	return out, nil
}

func persistIntegrationReentryLineage(ctx context.Context, tx *sql.Tx, project ProjectKey, node WorkID, sourceRun, budgetReference string) error {
	lineage := integrationReentryLineage{Kind: "integration_reentry", SourceRun: sourceRun, BudgetReference: budgetReference}
	_, err := tx.ExecContext(ctx, `INSERT INTO flow_events(project,entity_id,run_id,evidence) VALUES(?,?,?,?)`, project, node, sourceRun, canonicalJSON(lineage))
	return err
}

func integrationReentrySource(ctx context.Context, tx *sql.Tx, rt *runtimeState, c ReenterIntegrationCommand) (ExecutionRequest, GoalBundle, WorkflowSpecification, DevelopmentExpansionSnapshot, error) {
	q := ExecutionRequest{Project: c.Project, RunID: c.SourceRun}
	var data, resultDigest []byte
	err := tx.QueryRowContext(ctx, `SELECT q.goal_id,q.task_id,r.work_unit,r.result,r.result_digest FROM flow_integration_queue q JOIN flow_integration_releases x ON x.reservation=q.identity JOIN flow_execution_records r ON r.project=q.project AND r.id=x.source_run WHERE q.identity=? AND q.project=? AND x.source_run=? AND q.reserved=0`, c.Reservation, c.Project, c.SourceRun).Scan(&q.Goal, &q.Task, &q.WorkUnit, &data, &resultDigest)
	if err != nil {
		return q, GoalBundle{}, WorkflowSpecification{}, DevelopmentExpansionSnapshot{}, err
	}
	b, g, s, err := loadDevelopmentSnapshot(ctx, tx, q)
	if err != nil {
		return q, b, g, s, err
	}
	q.WorkflowRun = g.WorkflowRun
	if err := validateIntegrationReentryEffects(ctx, tx, rt, c, g); err != nil {
		return q, b, g, s, err
	}
	if g.WorkflowRun != c.ExpectedWorkflowRun {
		return q, b, g, s, ErrRevisionConflict
	}
	var result SettleCommand
	if err := json.Unmarshal(data, &result); err != nil {
		return q, b, g, s, err
	}
	confirmed, err := gateOperationRecoveryConfirmed(ctx, tx, c.Project, c.SourceRun, resultDigest)
	if err != nil {
		return q, b, g, s, err
	}
	if confirmed {
		result.Class, result.EffectState = "parked", "settled"
	}
	return q, b, g, s, validateIntegrationReentry(result, s, q, c)
}

func validateIntegrationReentryEffects(ctx context.Context, tx *sql.Tx, rt *runtimeState, c ReenterIntegrationCommand, g WorkflowSpecification) error {
	var e IntegrationEntry
	e.Identity, e.Project = c.Reservation, c.Project
	if err := tx.QueryRowContext(ctx, "SELECT integration_git_target_key FROM flow_integration_queue WHERE identity=? AND project=?", c.Reservation, c.Project).Scan(&e.IntegrationGitTargetKey); err != nil {
		return err
	}
	out, err := integrationReservationEffects(ctx, tx, rt, e, g)
	if err != nil {
		return err
	}
	if !out.Released || len(out.Quarantined) > 0 {
		return ErrIntegrationReconciliationRequired
	}
	return nil
}

func validateIntegrationReentry(result SettleCommand, s DevelopmentExpansionSnapshot, q ExecutionRequest, c ReenterIntegrationCommand) error {
	// Conflict repairs and findings have their own policy/assignment authority.
	allowed := result.Class == "parked" || result.Class == "budget_exhausted" || result.Outcome == string(DevelopmentHeadChanged)
	if !allowed || result.Outcome == string(DevelopmentConflict) || result.EffectState != "settled" || result.BudgetEvidence == c.BudgetReference {
		return ErrResumeDenied
	}
	for _, n := range s.Units {
		if n.State == WorkRunning || n.EffectState != "settled" {
			return ErrIntegrationReconciliationRequired
		}
		if n.ID == q.WorkUnit && (n.State != WorkParked || n.RunID != c.SourceRun) {
			return ErrResumeDenied
		}
	}
	return nil
}

func buildIntegrationReentry(b GoalBundle, g WorkflowSpecification, s DevelopmentExpansionSnapshot, q ExecutionRequest, c ReenterIntegrationCommand, digest [32]byte, prerequisites []WorkDependency) (GoalBundle, DevelopmentExpansionPlan, error) {
	source, _ := developmentBinding(g, q.WorkUnit)
	p := DevelopmentExpansionPlan{Identity: hex.EncodeToString(digest[:]), Source: q.WorkUnit, WorkflowRun: g.WorkflowRun, TaskState: TaskActive, ReplaceReason: "integration_reentry"}
	if source.Retired {
		return b, p, ErrResumeDenied
	}
	prepare, replaced := integrationReentryAttempt(g, s, source)
	p.ReplaceUnits = replaced
	if prepare == "" {
		return b, p, ErrResumeDenied
	}
	nodes, edges, err := developmentOperationalAttempt(p.Identity, source.Round, source.BranchID)
	if err != nil {
		return b, p, err
	}
	p.AddUnits, p.AddEdges = nodes, edges
	p.Required = developmentCompletion(s.Required, p.ReplaceUnits, p.AddUnits[len(p.AddUnits)-1].ID)
	if err := validateIntegrationReentryClosure(g, p, source, prerequisites); err != nil {
		return b, p, err
	}
	for _, edge := range prerequisites {
		edge.To = p.AddUnits[0].ID
		p.AddEdges = append(p.AddEdges, edge)
	}
	bindings, err := developmentAttemptBindings(g, p, prepare)
	if err != nil {
		return b, p, err
	}
	next, err := buildDevelopmentRevision(b, g, q.Task, DevelopmentExpansionApplication{Plan: p, Bindings: bindings}, nil)
	return next, p, err
}

// Do not discard external control prerequisites or skip downstream consumers.
// Accepted local stages remain history; only fresh Artifacts feed the new attempt.
func validateIntegrationReentryClosure(g WorkflowSpecification, p DevelopmentExpansionPlan, source DevelopmentWorkBinding, prerequisites []WorkDependency) error {
	retired := make(map[WorkID]bool)
	for _, id := range p.ReplaceUnits {
		retired[id] = true
	}
	for _, edge := range g.Requirements {
		if retired[edge.From] && !retired[edge.To] {
			return ErrDevelopmentExpansion
		}
		if retired[edge.To] && edge.Kind != Consumes {
			if slices.Contains(prerequisites, edge) {
				continue
			}
			producer, ok := developmentBinding(g, edge.From)
			if !ok || producer.BranchID != source.BranchID || producer.Round != source.Round {
				return ErrDevelopmentExpansion
			}
		}
	}
	return nil
}

func integrationReentryAttempt(g WorkflowSpecification, s DevelopmentExpansionSnapshot, source DevelopmentWorkBinding) (WorkID, []WorkID) {
	incoming := integrationIncoming(g)
	prepare, ok := integrationAttemptPrepare(g, incoming, source)
	if !ok {
		return "", nil
	}
	var replaced []WorkID
	for _, n := range s.Units {
		binding, managed := developmentBinding(g, n.ID)
		if !managed {
			continue
		}
		owner, found := integrationAttemptPrepare(g, incoming, binding)
		if !found || owner.ID != prepare.ID {
			continue
		}
		if n.State == WorkPending || n.State == WorkParked {
			replaced = append(replaced, n.ID)
		}
	}
	return prepare.ID, replaced
}

// Generic checkpoint resume would reuse stale preparation/gate/review inputs.
// Only a settled Reviewer provider refusal can retain the same reserved round;
// other integration stops must settle their reservation and enter a fresh
// operational attempt in the same semantic round.
func rejectIntegrationCheckpointResume(ctx context.Context, tx *sql.Tx, q ExecutionRequest, result SettleCommand) error {
	var count int
	err := tx.QueryRowContext(ctx, `SELECT count(*) FROM flow_integration_queue q WHERE q.project=? AND q.workflow_id=?`, q.Project, q.WorkflowRun).Scan(&count)
	if err != nil || count == 0 {
		return err
	}
	var task TaskID
	if err := tx.QueryRowContext(ctx, "SELECT task_id FROM flow_work_records WHERE project=? AND workflow_id=?  AND id=?", q.Project, q.WorkflowRun, q.WorkUnit).Scan(&task); err != nil {
		return err
	}
	q.Task = task
	_, g, _, err := loadDevelopmentSnapshot(ctx, tx, q)
	if err != nil {
		return err
	}
	binding, ok := developmentBinding(g, q.WorkUnit)
	if ok && integrationStage(binding.Stage) {
		return resumeRetainedReviewRoute(ctx, tx, q, g, binding, result)
	}
	return nil
}

func resumeRetainedReviewRoute(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g WorkflowSpecification, binding DevelopmentWorkBinding, result SettleCommand) error {
	if binding.Stage != DevelopmentReview || binding.Retired || result.Class != "parked" || result.Reason != "cancelled" {
		return ErrResumeDenied
	}
	entry, allowed, err := integrationClaimEntry(ctx, tx, Task{ID: q.Task, Workflow: g}, q.Project, q.WorkUnit)
	if err != nil {
		return err
	}
	if !allowed || entry == nil || !entry.Reserved {
		return ErrResumeDenied
	}
	return nil
}

func integrationStage(stage DevelopmentStage) bool {
	return stage == DevelopmentPrepare || stage == DevelopmentGate || stage == DevelopmentReview || stage == DevelopmentPublish
}
