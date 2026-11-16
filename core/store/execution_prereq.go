package store

import (
	"context"
	"database/sql"

	"github.com/almightie0214/igor-theora/core/graph"
)

type ExecutionPrerequisite struct {
	Status       graph.Status
	MergedCommit string
}

type ExecutionPrerequisiteState struct {
	Base          string
	Stale         bool
	Prerequisites []ExecutionPrerequisite
}

// ExecutionPrerequisites uses the same execution scope as questions and failure
// choices, so fix rounds retain their base and a split retires the old base.
func (s *Store) ExecutionPrerequisites(ctx context.Context, ref graph.TaskRef) (out ExecutionPrerequisiteState, err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer rollback(tx, &err)
	rows, err := tx.QueryContext(ctx, `SELECT t.status,COALESCE(t.merged_commit,'') FROM task_edges e
 JOIN tasks t ON t.goal_id=e.from_goal AND t.id=e.from_task
 WHERE e.goal_id=? AND e.to_task=? ORDER BY e.from_goal,e.from_task`, ref.GoalID, ref.ID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var item ExecutionPrerequisite
		if err := rows.Scan(&item.Status, &item.MergedCommit); err != nil {
			rows.Close()
			return out, err
		}
		out.Prerequisites = append(out.Prerequisites, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	if err := rows.Close(); err != nil {
		return out, err
	}
	if len(out.Prerequisites) == 0 {
		return out, nil
	}
	var source int64
	err = tx.QueryRowContext(ctx, humanExecutionSQL(humanTaskSQL)+`SELECT
 COALESCE((SELECT json_extract(p.result,'$.base_commit') FROM runs p JOIN execution_runs r ON r.id=p.id
 WHERE p.stage='prepare' AND p.status='succeeded' AND p.parent_run IS NULL
 AND p.id>COALESCE((SELECT MAX(a.run_id) FROM attempt_advice a JOIN execution_runs e ON e.id=a.run_id WHERE a.applied_verdict='split'),0)
 ORDER BY p.id DESC LIMIT 1),''),
 COALESCE((SELECT a.run_id FROM attempt_advice a JOIN execution_runs r ON r.id=a.run_id
 WHERE r.parent_run IS NULL AND a.applied_verdict IS NULL ORDER BY a.run_id DESC LIMIT 1),0)`, ref.GoalID, ref.ID).Scan(&out.Base, &source)
	if err != nil || source == 0 {
		return out, err
	}
	run := Run{ID: source, GoalID: ref.GoalID, TaskID: ref.ID}
	stored, err := readAttemptAdvice(ctx, tx, run)
	if err != nil {
		return out, err
	}
	current, err := attemptAdviceIdentity(ctx, tx, run)
	if err != nil {
		return out, err
	}
	out.Stale = stored.DefinitionHash != current.DefinitionHash
	return out, nil
}
