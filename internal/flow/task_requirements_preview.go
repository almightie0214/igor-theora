package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"unicode/utf8"
)

func requirementsBundles(ctx context.Context, tx *sql.Tx, project ProjectKey, goal GoalID, task TaskID) (GoalBundle, Task, error) {
	s, _, err := loadClaimSnapshot(ctx, tx, ClaimCommand{Project: project, Goal: goal})
	if err != nil {
		return GoalBundle{}, Task{}, err
	}
	if lineageTask(s.Bundle, task).ID == "" {
		return GoalBundle{}, Task{}, ErrNotFound
	}
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT definition FROM flow_graphs WHERE project=? AND goal_id=? AND EXISTS(SELECT 1 FROM json_each(definition,'$.Tasks') t WHERE json_extract(t.value,'$.ID')=?) ORDER BY revision LIMIT 1`, project, goal, task).Scan(&raw)
	var original GoalBundle
	if err == nil {
		err = json.Unmarshal(raw, &original)
	}
	if err != nil {
		return GoalBundle{}, Task{}, err
	}
	return s.Bundle, lineageTask(original, task), nil
}

func previewTaskRequirements(ctx context.Context, tx *sql.Tx, project ProjectKey, goal GoalID, task TaskID, proposed string) (out TaskRequirementsPreview, err error) {
	b, _, err := requirementsBundles(ctx, tx, project, goal, task)
	if err != nil {
		return out, err
	}
	t := lineageTask(b, task)
	if blank(proposed) || !utf8.ValidString(proposed) || len(proposed) > 128*1024 || proposed == objectiveMaterial(t.Objective, t.Description) {
		return out, ErrInvalidResult
	}
	out = TaskRequirementsPreview{Project: project, Goal: goal, Task: task, Effective: objectiveMaterial(t.Objective, t.Description), Proposed: proposed, RequirementsRevision: b.Graph.Revision, Graph: b.Graph, WorkflowRun: t.Workflow.WorkflowRun}
	out.Sources, err = requirementsRecoverySources(ctx, tx, b, task)
	if err != nil {
		return out, err
	}
	scope, err := loadExecutionScope(ctx, tx, project)
	if err != nil {
		return out, err
	}
	holds, err := loadExecutionHolds(ctx, tx, project, false)
	if err != nil {
		return out, err
	}
	// Stable sorted projections capture ancestor Stop generations, graph/workflow
	// changes and exact accepted artifact evidence, without treating a claim's
	// mere settlement as permission to change an already approved difference.
	var relevant []ExecutionStopReceipt
	for target, hold := range holds {
		if target.Kind == TargetProject || target.Goal == goal && (target.Kind == TargetGoal || target.Task == task) {
			relevant = append(relevant, hold)
		}
	}
	slices.SortFunc(relevant, func(a, b ExecutionStopReceipt) int { return requirementsCompareJSON(a, b) })
	accepted, err := requirementsAcceptedEvidence(ctx, tx, project, t.Workflow.WorkflowRun)
	if err != nil {
		return out, err
	}
	out.Observation = commandDigest("task_requirements_basis", struct {
		Graph    GraphRevision
		Workflow WorkflowSpecification
		Scope    ExecutionScopeReceipt
		Holds    []ExecutionStopReceipt
		Accepted []string
	}{b.Graph, t.Workflow, scope, relevant, accepted})
	return out, nil
}

func requirementsCompareJSON(a, b any) int {
	return slices.Compare(canonicalJSON(a), canonicalJSON(b))
}

func requirementsAcceptedEvidence(ctx context.Context, tx *sql.Tx, project ProjectKey, workflow string) (out []string, err error) {
	rows, err := tx.QueryContext(ctx, `SELECT r.id,hex(r.result_digest) FROM flow_execution_records r JOIN flow_work_results a ON a.project=r.project AND a.execution_id=r.id WHERE r.project=? AND r.workflow_id=? AND a.decision_reason='result_accepted' ORDER BY r.id`, project, workflow)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, digest string
		if err = rows.Scan(&id, &digest); err != nil {
			return nil, err
		}
		out = append(out, id+":"+digest)
	}
	return out, rows.Err()
}

func requirementsRecoverySources(ctx context.Context, tx *sql.Tx, b GoalBundle, task TaskID) (out []WorkRecoveryBinding, err error) {
	g := lineageTask(b, task).Workflow
	for _, u := range g.Units {
		runs, e := recoverySourceRuns(ctx, tx, b.Project, g.WorkflowRun, string(u.ID))
		if e != nil {
			return nil, e
		}
		if len(runs) == 0 {
			continue
		}
		slices.Sort(runs)
		var latest string
		if e = tx.QueryRowContext(ctx, `SELECT id FROM flow_execution_records WHERE project=? AND workflow_id=? AND work_unit=? ORDER BY execution_sequence DESC LIMIT 1`, b.Project, g.WorkflowRun, u.ID).Scan(&latest); e != nil {
			return nil, e
		}
		out = append(out, WorkRecoveryBinding{Project: string(b.Project), Goal: string(b.ID), Task: string(task), SourceWork: string(u.ID), SourceRun: latest, Sources: []WorkRecoverySource{{WorkUnit: string(u.ID), Runs: runs}}})
	}
	slices.SortFunc(out, func(a, b WorkRecoveryBinding) int { return requirementsCompareJSON(a, b) })
	return out, nil
}

func requirementsReceipts(ctx context.Context, tx *sql.Tx, project ProjectKey, goal GoalID, task TaskID) (out []TaskRequirementsReceipt, err error) {
	rows, err := tx.QueryContext(ctx, `SELECT evidence FROM flow_events WHERE project=? AND entity_id=? AND json_extract(evidence,'$.Kind') IN ('task_requirements_approved','task_requirements_adopted') ORDER BY sequence`, project, task)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	positions := map[string]int{}
	for rows.Next() {
		var raw []byte
		var receipt TaskRequirementsReceipt
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &receipt); err != nil {
			return nil, err
		}
		if receipt.Preview.Goal != goal {
			continue
		}
		if at, ok := positions[receipt.CommandID]; ok {
			out[at] = receipt
		} else {
			positions[receipt.CommandID] = len(out)
			out = append(out, receipt)
		}
	}
	return out, rows.Err()
}
