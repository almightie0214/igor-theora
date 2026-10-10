package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

const edgesNextSQL = `CREATE TABLE task_edges_next (
  goal_id TEXT NOT NULL, from_goal TEXT NOT NULL, from_task TEXT NOT NULL, to_task TEXT NOT NULL,
  PRIMARY KEY (goal_id, from_goal, from_task, to_task),
  FOREIGN KEY (from_goal, from_task) REFERENCES tasks(goal_id, id),
  FOREIGN KEY (goal_id, to_task) REFERENCES tasks(goal_id, id))`

func rebuildEdges(db *sql.DB) (err error) {
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("connect for edges rebuild: %w", err)
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	present, err := edgesHaveSource(ctx, conn)
	if err != nil || present {
		return err
	}
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys=OFF"); err != nil {
		return fmt.Errorf("disable foreign keys for edges rebuild: %w", err)
	}
	defer func() {
		_, failure := conn.ExecContext(ctx, "PRAGMA foreign_keys=ON")
		err = errors.Join(err, failure)
	}()
	if err := rebuildEdgesTable(ctx, conn); err != nil {
		present, readErr := edgesHaveSource(ctx, conn)
		if readErr == nil && present {
			return nil
		}
		return errors.Join(fmt.Errorf("rebuild edges: %w", err), readErr)
	}
	return nil
}

func edgesHaveSource(ctx context.Context, q rowReader) (bool, error) {
	var present bool
	err := q.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pragma_table_info('task_edges') WHERE name='from_goal')").Scan(&present)
	return present, err
}

func rebuildEdgesTable(ctx context.Context, conn *sql.Conn) (err error) {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	// The first write serializes concurrent openers before inspecting again.
	if _, err := tx.ExecContext(ctx, edgesNextSQL); err != nil {
		return err
	}
	present, err := edgesHaveSource(ctx, tx)
	if err != nil || present {
		return err
	}
	for _, statement := range []string{
		"INSERT INTO task_edges_next(goal_id,from_goal,from_task,to_task) SELECT goal_id,goal_id,from_task,to_task FROM task_edges",
		"DROP TABLE task_edges",
		"ALTER TABLE task_edges_next RENAME TO task_edges",
	} {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	return tx.Commit()
}
