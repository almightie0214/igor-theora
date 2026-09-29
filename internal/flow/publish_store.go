package flow

import (
	"context"
	"database/sql"
	"errors"
	"math"
)

func checkPublish(ctx context.Context, tx *sql.Tx, c PublishCommand) error {
	b := c.Bundle
	if c.ExpectedCurrentRevision >= math.MaxInt64 {
		return ErrRevisionConflict
	}
	var graph GraphID
	var revision uint64
	var key GoalKey
	err := tx.QueryRowContext(ctx, "SELECT graph_id,graph_revision,goal_key FROM flow_goals WHERE project=? AND id=?", b.Project, b.ID).Scan(&graph, &revision, &key)
	if errors.Is(err, sql.ErrNoRows) {
		if c.ExpectedCurrentRevision != 0 || b.Graph.Revision != 1 {
			return ErrRevisionConflict
		}
	} else if err != nil {
		return err
	} else {
		if c.ExpectedCurrentRevision == 0 {
			return ErrIdentityConflict
		}
		if err := checkUnstarted(ctx, tx, b.Project, b.ID); err != nil {
			return err
		}
		if revision != c.ExpectedCurrentRevision || b.Graph.Revision != revision+1 {
			return ErrRevisionConflict
		}
		if graph != b.Graph.ID || key != b.Key {
			return ErrIdentityConflict
		}
	}
	if err := checkGoalKeys(ctx, tx, b); err != nil {
		return err
	}
	for _, t := range b.Tasks {
		if err := checkTaskIdentity(ctx, tx, b, t); err != nil {
			return err
		}
	}
	return nil
}

func checkUnstarted(ctx context.Context, tx *sql.Tx, project ProjectKey, goal GoalID) error {
	var exists bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM flow_runs r JOIN flow_graphs g ON g.project=r.project AND g.id=r.task_graph_id AND g.revision=r.task_graph_revision WHERE g.project=? AND g.goal_id=?)`, project, goal).Scan(&exists)
	if err != nil {
		return err
	}
	if exists {
		return ErrRevisionLocked
	}
	return nil
}

func checkGoalKeys(ctx context.Context, tx *sql.Tx, b GoalBundle) error {
	var count int
	err := tx.QueryRowContext(ctx, "SELECT count(*) FROM flow_goals WHERE project=? AND goal_key=? AND id<>?", b.Project, b.Key, b.ID).Scan(&count)
	if err != nil {
		return err
	}
	if count != 0 {
		return ErrIdentityConflict
	}
	return checkGraphOwner(ctx, tx, b.Project, b.Graph, b.ID, "")
}

func checkGraphOwner(ctx context.Context, tx *sql.Tx, p ProjectKey, g GraphRevision, goal GoalID, task TaskID) error {
	var count int
	err := tx.QueryRowContext(ctx, "SELECT count(*) FROM flow_graphs WHERE project=? AND id=? AND (goal_id<>? OR COALESCE(task_id,'')<>?)", p, g.ID, goal, task).Scan(&count)
	if err != nil {
		return err
	}
	if count != 0 {
		return ErrIdentityConflict
	}
	var latest uint64
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(max(revision),0) FROM flow_graphs WHERE project=? AND id=?", p, g.ID).Scan(&latest); err != nil {
		return err
	}
	if g.Revision > math.MaxInt64 || g.Revision != latest+1 {
		return ErrRevisionConflict
	}
	return nil
}

func checkTaskIdentity(ctx context.Context, tx *sql.Tx, b GoalBundle, t Task) error {
	var count int
	err := tx.QueryRowContext(ctx, `SELECT count(*) FROM flow_tasks WHERE project=? AND
 ((id=? AND (goal_id<>? OR task_key<>?)) OR (goal_id=? AND task_key=? AND id<>?))`, b.Project, t.ID, b.ID, t.Key, b.ID, t.Key, t.ID).Scan(&count)
	if err != nil {
		return err
	}
	if count != 0 {
		return ErrIdentityConflict
	}
	// A task's graph identity is stable even while the task is absent from current.
	err = tx.QueryRowContext(ctx, "SELECT count(*) FROM flow_graphs WHERE project=? AND task_id=? AND id<>?", b.Project, t.ID, t.Graph.Revision.ID).Scan(&count)
	if err != nil {
		return err
	}
	if count != 0 {
		return ErrIdentityConflict
	}
	return checkGraphOwner(ctx, tx, b.Project, t.Graph.Revision, b.ID, t.ID)
}

func persistBundle(ctx context.Context, tx *sql.Tx, b GoalBundle) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO flow_goals(project,id,goal_key,objective,state,graph_id,graph_revision) VALUES(?,?,?,?,'active',?,?)
 ON CONFLICT(project,id) DO UPDATE SET objective=excluded.objective,graph_id=excluded.graph_id,graph_revision=excluded.graph_revision`, b.Project, b.ID, b.Key, b.Objective, b.Graph.ID, b.Graph.Revision)
	if err != nil {
		return err
	}
	// Keep identity rows for historical foreign keys, but remove obsolete current
	// references/projections. No Run can exist when replacement is admitted.
	if _, err := tx.ExecContext(ctx, "DELETE FROM flow_nodes WHERE project=? AND task_id IN (SELECT id FROM flow_tasks WHERE project=? AND goal_id=?)", b.Project, b.Project, b.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE flow_tasks SET graph_id=NULL,graph_revision=NULL WHERE project=? AND goal_id=?", b.Project, b.ID); err != nil {
		return err
	}
	for _, t := range b.Tasks {
		if err := persistTask(ctx, tx, b, t); err != nil {
			return err
		}
	}
	return insertGraph(ctx, tx, b.Project, b.Graph, "task", b.ID, nil, canonicalJSON(b))
}

func insertGraph(ctx context.Context, tx *sql.Tx, p ProjectKey, g GraphRevision, kind string, goal GoalID, task any, data []byte) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO flow_graphs VALUES(?,?,?,?,?,?,?,?)", p, g.ID, g.Revision, kind, goal, task, g.ContentDigest[:], data)
	return err
}

func persistTask(ctx context.Context, tx *sql.Tx, b GoalBundle, t Task) error {
	g := t.Graph
	_, err := tx.ExecContext(ctx, `INSERT INTO flow_tasks(project,id,goal_id,task_key,objective,priority,state,graph_id,graph_revision) VALUES(?,?,?,?,?,?,'pending',?,?)
 ON CONFLICT(project,id) DO UPDATE SET objective=excluded.objective,priority=excluded.priority,state='pending',graph_id=excluded.graph_id,graph_revision=excluded.graph_revision`, b.Project, t.ID, b.ID, t.Key, t.Objective, t.Priority, g.Revision.ID, g.Revision.Revision)
	if err != nil {
		return err
	}
	// Publication admits only unstarted Tasks. Record that known empty current
	// state; absent records in old storage remain explicitly unavailable.
	if _, err = tx.ExecContext(ctx, `INSERT INTO flow_current_execution(project,task_id,run_id,summary) VALUES(?,?,NULL,'{}') ON CONFLICT(project,task_id) DO NOTHING`, b.Project, t.ID); err != nil {
		return err
	}
	if err := insertGraph(ctx, tx, b.Project, g.Revision, "execution", b.ID, t.ID, canonicalJSON(g)); err != nil {
		return err
	}
	for _, n := range g.Nodes {
		state := NodePending
		if binding, ok := developmentBinding(g, n.ID); ok && binding.Stage == DevelopmentPublish {
			state = NodeParked
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO flow_nodes(project,graph_id,graph_revision,id,node_key,task_id,state,reason) VALUES(?,?,?,?,?,?,?,?)", b.Project, g.Revision.ID, g.Revision.Revision, n.ID, n.Key, t.ID, state, []byte("[]"))
		if err != nil {
			return err
		}
	}
	return nil
}
