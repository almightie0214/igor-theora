package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
)

// ExecutionStartCheckpoint is operator intent. Reference resolution belongs to
// trusted Git composition; its first accepted commit is frozen in the workflow.
type ExecutionStartCheckpoint struct {
	Goal      GoalID
	Task      TaskID
	Reference string
}

type ExecutionStartedWorkflow struct {
	Goal        GoalID
	Task        TaskID
	WorkflowRun string
	StartCommit string
}

func registerTaskWorkflow(ctx context.Context, tx *sql.Tx, project ProjectKey, goal GoalID, task TaskID, specification WorkflowSpecification, reason, seed string) (WorkflowRun, error) {
	w, err := createWorkflow(ctx, tx, ExecutionRequest{Project: project, Goal: goal, Task: task}, reason, seed)
	if err != nil {
		return w, err
	}
	g := registeredSpecification(specification, w.ID)
	if _, err = tx.ExecContext(ctx, `UPDATE flow_workflows SET specification=? WHERE project=? AND id=?`, canonicalJSON(g), project, w.ID); err != nil {
		return w, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE flow_tasks SET workflow_id=?,state='pending' WHERE project=? AND id=?`, w.ID, project, task); err != nil {
		return w, err
	}
	return w, persistRegisteredWork(ctx, tx, project, g)
}

// A Start registers the entire authored workflow, never the mutable current
// expansion or its accepted producers. Current Task requirements stay in the
// published Task graph consumed by ReadClaimMaterial.
func freshStartSpecification(original WorkflowSpecification, identity string) WorkflowSpecification {
	g := canonicalBundle(GoalBundle{Tasks: []Task{{Workflow: original}}}).Tasks[0].Workflow
	ids := make(map[WorkID]WorkID, len(g.Units))
	for _, u := range g.Units {
		ids[u.ID] = WorkID(identity + "/" + string(u.ID))
	}
	for i := range g.Units {
		u := &g.Units[i]
		u.AuthoredWork = u.ID
		u.ID, u.Key = ids[u.ID], WorkKey(ids[u.ID])
		u.Parent, u.SourceWork = ids[u.Parent], ""
		u.WorkflowRun = ""
	}
	for i := range g.Requirements {
		e := &g.Requirements[i]
		e.From, e.To = ids[e.From], ids[e.To]
	}
	for i, id := range g.Required {
		g.Required[i] = ids[id]
	}
	if g.Development != nil {
		for i := range g.Development.Units {
			g.Development.Units[i].ID = ids[g.Development.Units[i].ID]
		}
	}
	g.WorkflowRun = ""
	return g
}

func executionStartIdentity(command string, task TaskID) string {
	return fmt.Sprintf("start-%x", commandDigest("start_work", []string{command, string(task)}))
}

func registerExecutionStartWorkflows(ctx context.Context, tx *sql.Tx, rt *runtimeState, command StartExecutionCommand, members []ScopeTaskRef, receipt *ExecutionStartReceipt) error {
	if err := validateStartCheckpoints(command, members); err != nil {
		return err
	}
	for _, member := range members {
		original, err := readAuthoredStartTask(ctx, tx, command.Target.Project, member.Goal, member.Task)
		if err != nil {
			return err
		}
		identity := executionStartIdentity(command.CommandID, member.Task)
		g := freshStartSpecification(original.Workflow, identity)
		g.StartCommit = command.ResolvedCommits[member.Task]
		w, err := registerTaskWorkflow(ctx, tx, command.Target.Project, member.Goal, member.Task, g, "execution_start", identity)
		if err != nil {
			return err
		}
		if err = settleRetiredIntegrationReservations(ctx, tx, rt, command.Target.Project, member.Task); err != nil {
			return err
		}
		receipt.Workflows = append(receipt.Workflows, ExecutionStartedWorkflow{Goal: member.Goal, Task: member.Task, WorkflowRun: w.ID, StartCommit: g.StartCommit})
	}
	return nil
}

func readAuthoredStartTask(ctx context.Context, tx *sql.Tx, project ProjectKey, goal GoalID, task TaskID) (Task, error) {
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT g.definition FROM flow_graphs g
 WHERE g.project=? AND g.goal_id=? AND g.kind='task'
 AND EXISTS(SELECT 1 FROM flow_receipts r WHERE r.project=g.project
 AND json_extract(r.result_identity,'$.GoalID')=g.goal_id
 AND json_extract(r.result_identity,'$.Graph.ID')=g.id
 AND json_extract(r.result_identity,'$.Graph.Revision')=g.revision)
 ORDER BY g.revision DESC LIMIT 1`, project, goal).Scan(&raw)
	if err != nil {
		return Task{}, err
	}
	var bundle GoalBundle
	if err = json.Unmarshal(raw, &bundle); err != nil {
		return Task{}, err
	}
	if candidate := lineageTask(bundle, task); candidate.ID != "" {
		return candidate, nil
	}
	return Task{}, ErrNotFound
}

func validateStartCheckpoints(command StartExecutionCommand, members []ScopeTaskRef) error {
	selected := make(map[TaskID]bool)
	for _, checkpoint := range command.Checkpoints {
		if selected[checkpoint.Task] || blank(checkpoint.Reference) || blank(command.ResolvedCommits[checkpoint.Task]) {
			return ErrInvalidResult
		}
		if !slices.Contains(members, ScopeTaskRef{Goal: checkpoint.Goal, Task: checkpoint.Task}) {
			return ErrInvalidResult
		}
		selected[checkpoint.Task] = true
	}
	return nil
}
