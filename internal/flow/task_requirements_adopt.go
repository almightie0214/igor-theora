package flow

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"slices"
	"strings"
)

func adoptTaskRequirements(ctx context.Context, tx *sql.Tx, approved TaskRequirementsReceipt, groups []WorkRecoveryBinding) (out TaskRequirementsReceipt, err error) {
	p := approved.Preview
	if err = validateRequirementsAccountGroups(p.Sources, groups); err != nil {
		return out, err
	}
	out, err = readRequirementsAdoption(ctx, tx, approved)
	if err != nil || out.State == "adopted" {
		return
	}
	current, err := previewTaskRequirements(ctx, tx, p.Project, p.Goal, p.Task, p.Proposed)
	if err != nil {
		return out, err
	}
	if commandDigest("preview", current) != commandDigest("preview", p) {
		return out, ErrRequirementsStale
	}
	if err = requirementsSafeBoundary(ctx, tx, p); err != nil {
		return out, err
	}
	b, original, err := requirementsBundles(ctx, tx, p.Project, p.Goal, p.Task)
	if err != nil {
		return out, err
	}
	if err = settleRequirementsReservations(ctx, tx, p, lineageTask(b, p.Task).Workflow); err != nil {
		return out, err
	}
	identity := fmt.Sprintf("requirements-%x", commandDigest("task_requirements_adoption", approved))
	next, ids := requirementsSuccessors(b, p.Task, original, identity, p.Proposed)
	if err = ValidateBundle(p.Project, next); err != nil {
		return out, err
	}
	if err = persistRequirementsSuccessors(ctx, tx, approved, next, ids, groups); err != nil {
		return out, err
	}
	out = approved
	out.Kind = "task_requirements_adopted"
	out.State = "adopted"
	out.Graph = next.Graph
	out.RequirementsRevision = next.Graph.Revision
	_, err = tx.ExecContext(ctx, `INSERT INTO flow_events(project,entity_id,evidence) VALUES(?,?,?)`, p.Project, p.Task, canonicalJSON(out))
	return
}

func requirementsSafeBoundary(ctx context.Context, tx *sql.Tx, p TaskRequirementsPreview) error {
	var unsafe int
	err := tx.QueryRowContext(ctx, `SELECT
 (SELECT count(*) FROM flow_claims c JOIN flow_execution_records r ON r.project=c.project AND r.id=c.run_id WHERE r.project=? AND r.workflow_id=?) +
 (SELECT count(*) FROM flow_execution_resources x JOIN flow_execution_records r ON r.project=x.project AND r.id=x.run_id WHERE r.project=? AND r.workflow_id=?) +
 (SELECT count(*) FROM flow_execution_operations o JOIN flow_execution_records r ON r.project=o.project AND r.id=o.run_id WHERE r.project=? AND r.workflow_id=? AND o.state!='settled') +
 (SELECT count(*) FROM flow_integration_intents i JOIN flow_execution_records r ON r.project=i.project AND r.id=i.run_id WHERE r.project=? AND r.workflow_id=? AND NOT EXISTS(SELECT 1 FROM flow_integration_settlements s WHERE s.intent=i.identity))`, p.Project, p.WorkflowRun, p.Project, p.WorkflowRun, p.Project, p.WorkflowRun, p.Project, p.WorkflowRun).Scan(&unsafe)
	if err != nil {
		return err
	}
	if unsafe != 0 {
		return ErrRequirementsPending
	}
	return nil
}

// A material amendment conservatively invalidates the entire Task's work.
// Fresh initial work avoids reusing old candidate/Review packets. Accepted old
// work and original definitions remain immutable history in the same workflow.
func requirementsSuccessors(b GoalBundle, task TaskID, original Task, identity, proposed string) (GoalBundle, map[WorkID]WorkID) {
	next := canonicalBundle(b)
	ids := map[WorkID]WorkID{}
	for _, u := range original.Workflow.Units {
		ids[u.ID] = WorkID(identity + "/" + string(u.ID))
	}
	for i := range next.Tasks {
		t := &next.Tasks[i]
		if t.ID != task {
			continue
		}
		t.Objective, t.Description, _ = strings.Cut(proposed, "\n\n")
		g := &t.Workflow
		prior := original.Workflow
		prior.WorkflowRun = g.WorkflowRun
		if g.Development != nil {
			for j := range g.Development.Units {
				g.Development.Units[j].Retired = true
			}
		}
		successorRecoveryWork(g, prior, ids)
		restartContextFamilies(g, prior, ids, identity)
		for _, edge := range prior.Requirements {
			edge.From = ids[edge.From]
			edge.To = ids[edge.To]
			g.Requirements = append(g.Requirements, edge)
		}
		g.Required = nil
		for _, id := range prior.Required {
			g.Required = append(g.Required, ids[id])
		}
	}
	next.Graph.Revision++
	return canonicalBundle(next), ids
}

func persistRequirementsSuccessors(ctx context.Context, tx *sql.Tx, approved TaskRequirementsReceipt, next GoalBundle, ids map[WorkID]WorkID, groups []WorkRecoveryBinding) error {
	p := approved.Preview
	g := registeredSpecification(lineageTask(next, p.Task).Workflow, p.WorkflowRun)
	if err := persistRegisteredWork(ctx, tx, p.Project, g); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE flow_workflows SET specification=? WHERE project=? AND id=?`, canonicalJSON(g), p.Project, p.WorkflowRun); err != nil {
		return err
	}
	newIDs := map[WorkID]bool{}
	for _, id := range ids {
		newIDs[id] = true
	}
	for _, u := range g.Units {
		if newIDs[u.ID] {
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE flow_work_progress SET state='skipped',reason=? WHERE project=? AND workflow_id=? AND id=? AND state NOT IN ('succeeded','skipped')`, canonicalJSON([]DecisionReason{{Code: "requirements_superseded"}}), p.Project, p.WorkflowRun, u.ID); err != nil {
			return err
		}
	}
	if err := insertGraph(ctx, tx, p.Project, next.Graph, "task", p.Goal, nil, canonicalJSON(next)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE flow_goals SET graph_revision=?,state='active' WHERE project=? AND id=?`, next.Graph.Revision, p.Project, p.Goal); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE flow_tasks SET state='pending',objective=? WHERE project=? AND id=?`, lineageTask(next, p.Task).Objective, p.Project, p.Task); err != nil {
		return err
	}
	if err := holdAmendedTask(ctx, tx, approved); err != nil {
		return err
	}
	return persistRequirementsRecovery(ctx, tx, approved, g, ids, groups)
}

func persistRequirementsRecovery(ctx context.Context, tx *sql.Tx, approved TaskRequirementsReceipt, g WorkflowSpecification, ids map[WorkID]WorkID, groups []WorkRecoveryBinding) error {
	for original, fresh := range ids {
		for _, group := range groups {
			if !slices.ContainsFunc(group.Sources, func(source WorkRecoverySource) bool { return source.WorkUnit == string(original) }) {
				continue
			}
			group.DecisionID = approved.CommandID
			receipt := TaskCompletionRecoveryReceipt{Kind: "task_requirements_recovery", WorkUnit: fresh, WorkflowRun: g.WorkflowRun, Recovery: group}
			if _, err := tx.ExecContext(ctx, `INSERT INTO flow_events(project,entity_id,evidence) VALUES(?,?,?)`, approved.Preview.Project, fresh, canonicalJSON(receipt)); err != nil {
				return err
			}
		}
	}
	return nil
}

func holdAmendedTask(ctx context.Context, tx *sql.Tx, approved TaskRequirementsReceipt) error {
	p := approved.Preview
	target := ExecutionTarget{Kind: TargetTask, Project: p.Project, Goal: p.Goal, Task: p.Task}
	hold, err := loadExecutionHold(ctx, tx, target)
	if err != nil {
		return err
	}
	if hold.Generation >= math.MaxInt64 {
		return ErrRevisionConflict
	}
	hold = ExecutionStopReceipt{Target: target, CommandID: approved.CommandID, Generation: hold.Generation + 1, Active: true, Principal: approved.Principal, AuthorityRevision: "task-requirements", Reason: "requirements_adopted_requires_start"}
	hold.Digest = commandDigest("execution_stop_snapshot", hold)
	return persistExecutionHold(ctx, tx, hold)
}

func validateRequirementsAccountGroups(sources, groups []WorkRecoveryBinding) error {
	expected := map[string]WorkRecoverySource{}
	for _, source := range sources {
		for _, item := range source.Sources {
			expected[item.WorkUnit] = item
		}
	}
	seen := map[string]bool{}
	for _, group := range groups {
		if len(group.Sources) == 0 {
			return ErrInvalidResult
		}
		for _, item := range group.Sources {
			original, ok := expected[item.WorkUnit]
			if !ok || seen[item.WorkUnit] || !slices.Equal(original.Runs, item.Runs) {
				return ErrInvalidResult
			}
			seen[item.WorkUnit] = true
		}
	}
	if len(seen) != len(expected) {
		return ErrInvalidResult
	}
	return nil
}
