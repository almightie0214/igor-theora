package flow

import (
	"context"
	"database/sql"
)

// IntegrationMainFallbackEvidence comes only from the pre-intent branch switch
// executor. It preserves the reviewed candidate; it never authorizes publishing it
// to main. The new attempt must prepare, gate and review its own exact candidate.
type IntegrationMainFallbackEvidence struct {
	IntegrationCandidateEvidence
	Reservation string
	MainHead    string
	Diagnostic  string
	NotStarted  bool
}

func integrationReprepareOutcome(outcome string) bool {
	return outcome == string(DevelopmentHeadChanged) || outcome == string(DevelopmentMainFallback)
}

func CompleteDevelopmentMainFallbackResult(base SettleCommand, q ExecutionRequest, e IntegrationMainFallbackEvidence) (SettleCommand, error) {
	if !validMainFallbackEvidence(e) {
		return base, ErrInvalidResult
	}
	base.Completion = &CompletionEvidence{Commit: e.IntegrationCandidateEvidence.Binding.Commit, Tree: e.IntegrationCandidateEvidence.Binding.Tree, Evidence: []string{e.Reservation}}
	return completeDevelopmentResult(base, q, DevelopmentPublish, DevelopmentMainFallback, e)
}

func validMainFallbackEvidence(e IntegrationMainFallbackEvidence) bool {
	return e.NotStarted && e.Reservation != "" && e.Diagnostic != "" && reviewObjectID(e.MainHead) && validIntegrationRef(e.IntegrationCandidateEvidence.IntegrationBranchRef) && e.IntegrationCandidateEvidence.IntegrationBranchRef != "refs/heads/main"
}

func validateIntegrationMainFallback(ctx context.Context, tx *sql.Tx, q ExecutionRequest, c SettleCommand, g WorkflowSpecification) error {
	if c.Outcome != string(DevelopmentMainFallback) {
		return nil
	}
	if len(c.Outputs) != 1 || WorkUsesMainIntegration(g, q.WorkUnit) {
		return ErrInvalidResult
	}
	var e IntegrationMainFallbackEvidence
	if err := decodeReviewJSON(c.Outputs[0].Payload, &e); err != nil {
		return err
	}
	if !validMainFallbackEvidence(e) || q.Integration == nil || q.Integration.Identity != e.Reservation {
		return ErrInvalidResult
	}
	if err := validateIntegrationReservation(ctx, tx, q, Task{Workflow: g, ID: q.Task}); err != nil {
		return err
	}
	var exists bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM flow_integration_intents WHERE project=? AND run_id=?)", q.Project, q.RunID).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return ErrIntegrationReconciliationRequired
	}
	return validateIntegrationReadiness(ctx, tx, AdmitIntegrationCommand{Request: q, Candidate: e.IntegrationCandidateEvidence})
}

// Main is scoped to this attempt and its source lineage, never to Project
// configuration or siblings. History retains the original configured ref.
func WorkUsesMainIntegration(g WorkflowSpecification, id WorkID) bool {
	seen := map[WorkID]bool{}
	for id != "" && !seen[id] {
		seen[id] = true
		found := lineageNode(g, id)
		if found.ID == "" {
			return false
		}
		if found.MainIntegration {
			return true
		}
		id = found.SourceWork
		if found.Investigation != nil {
			id = found.Investigation.Source.WorkUnit
		}
	}
	return false
}

func markMainIntegrationAttempt(b GoalBundle, task TaskID, p DevelopmentExpansionPlan, outcome string) GoalBundle {
	if outcome != string(DevelopmentMainFallback) {
		return b
	}
	added := map[WorkID]bool{}
	for _, n := range p.AddUnits {
		added[n.ID] = true
	}
	for i := range b.Tasks {
		if b.Tasks[i].ID != task {
			continue
		}
		for j := range b.Tasks[i].Workflow.Units {
			n := &b.Tasks[i].Workflow.Units[j]
			if added[n.ID] {
				n.MainIntegration = true
			}
		}
	}
	return canonicalBundle(b)
}

func persistIntegrationMainFallback(ctx context.Context, tx *sql.Tx, rt *runtimeState, q ExecutionRequest, c SettleCommand, b GoalBundle, p DevelopmentExpansionPlan) error {
	if c.Outcome != string(DevelopmentMainFallback) {
		return nil
	}
	if _, err := integrationReservationEffects(ctx, tx, rt, *q.Integration, WorkflowSpecification{WorkflowRun: q.WorkflowRun}); err != nil {
		return err
	}
	task := lineageTask(b, q.Task)
	prepare, _ := developmentBinding(task.Workflow, p.AddUnits[0].ID)
	if err := insertIntegrationReady(ctx, tx, b, task, prepare); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE flow_integration_queue SET reserved=0 WHERE identity=?", q.Integration.Identity); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "UPDATE flow_integration_queue SET reserved=1 WHERE project=? AND workflow_id=? AND prepare_work=?", q.Project, q.WorkflowRun, prepare.ID)
	return err
}
