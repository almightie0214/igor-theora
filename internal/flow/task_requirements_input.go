package flow

import (
	"context"
	"database/sql"
)

type TaskInputCandidate struct {
	RunID    string
	WorkUnit WorkID
	Name     string
}
type TaskInputBoundary struct {
	Project              ProjectKey
	Goal                 GoalID
	Task                 TaskID
	RequirementsRevision uint64
	Effective            string
	Candidates           []TaskInputCandidate
}

// WithTaskInputBoundary serializes packet binding and material adoption. The
// callback must commit locally and must not reenter Flow or perform effects.
func (r Root) WithTaskInputBoundary(ctx context.Context, claim ExecutionClaim, apply func(TaskInputBoundary) error) error {
	if r.store == nil || apply == nil {
		return ErrRuntimeUnavailable
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	var out TaskInputBoundary
	err := r.store.write(ctx, func(tx *sql.Tx) error {
		if e := r.store.validateExecutionClaim(ctx, tx, claim); e != nil {
			return e
		}
		var goal GoalID
		var task TaskID
		if e := tx.QueryRowContext(ctx, `SELECT w.goal_id,w.task_id FROM flow_execution_records r JOIN flow_workflows w ON w.project=r.project AND w.id=r.workflow_id WHERE r.project=? AND r.id=?`, claim.Project, claim.RunID).Scan(&goal, &task); e != nil {
			return e
		}
		var e error
		out, e = readTaskInputBoundary(ctx, tx, claim.Project, goal, task)
		return e
	})
	if err != nil {
		return err
	}
	return apply(out)
}

func (r Root) QueryTaskInputBoundary(ctx context.Context, project ProjectKey, goal GoalID, task TaskID) (out TaskInputBoundary, err error) {
	err = r.WithTaskInputSelection(ctx, project, goal, task, func(boundary TaskInputBoundary) error { out = boundary; return nil })
	return
}

// WithTaskInputSelection freezes current recipient facts while Studio stores an
// explicit target selection. The callback cannot reenter Flow or perform effects.
func (r Root) WithTaskInputSelection(ctx context.Context, project ProjectKey, goal GoalID, task TaskID, apply func(TaskInputBoundary) error) error {
	if r.store == nil || apply == nil {
		return ErrRuntimeUnavailable
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	var out TaskInputBoundary
	err := r.store.write(ctx, func(tx *sql.Tx) error {
		var e error
		out, e = readTaskInputBoundary(ctx, tx, project, goal, task)
		return e
	})
	if err != nil {
		return err
	}
	return apply(out)
}

func readTaskInputBoundary(ctx context.Context, tx *sql.Tx, project ProjectKey, goal GoalID, task TaskID) (out TaskInputBoundary, err error) {
	b, _, err := requirementsBundles(ctx, tx, project, goal, task)
	if err != nil {
		return out, err
	}
	t := lineageTask(b, task)
	out = TaskInputBoundary{Project: project, Goal: goal, Task: task, RequirementsRevision: b.Graph.Revision, Effective: objectiveMaterial(t.Objective, t.Description)}
	held, err := effectiveExecutionHold(ctx, tx, project, goal, task)
	if err != nil || held {
		return out, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT r.id,r.work_unit FROM flow_execution_records r JOIN flow_work_progress p ON p.project=r.project AND p.workflow_id=r.workflow_id AND p.id=r.work_unit WHERE r.project=? AND r.workflow_id=? AND p.state='running' AND p.current_execution=r.id AND r.state='running' ORDER BY r.id`, project, t.Workflow.WorkflowRun)
	if err != nil {
		return out, err
	}
	var candidates []TaskInputCandidate
	for rows.Next() {
		var c TaskInputCandidate
		if err = rows.Scan(&c.RunID, &c.WorkUnit); err != nil {
			rows.Close()
			return out, err
		}
		u := lineageNode(t.Workflow, c.WorkUnit)
		c.Name = u.Meaning
		if c.Name == "" {
			c.Name = string(u.Key)
		}
		candidates = append(candidates, c)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	for _, c := range candidates {
		if validateSelectedWorkClaim(ctx, tx, project, c.RunID) == nil {
			out.Candidates = append(out.Candidates, c)
		}
	}
	return out, nil
}

// ValidateTaskRequirementsRevision authenticates provenance without replacing
// the submitted baseline with today's effective requirements.
func (r Root) ValidateTaskRequirementsRevision(ctx context.Context, project ProjectKey, goal GoalID, task TaskID, revision uint64) error {
	if revision == 0 {
		return ErrRequirementsStale
	}
	b, err := r.QueryBundle(ctx, project, goal, revision)
	if err != nil {
		return err
	}
	if lineageTask(b, task).ID == "" {
		return ErrNotFound
	}
	return nil
}
