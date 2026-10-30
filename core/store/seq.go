package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func ensureDisplayColumns(db *sql.DB) error {
	for _, column := range []struct{ table, name, definition string }{
		{"goals", "summary", "TEXT NOT NULL DEFAULT ''"},
		{"goals", "defect_of", "TEXT NOT NULL DEFAULT ''"},
		{"goals", "priority", "INTEGER NOT NULL DEFAULT 0 CHECK (priority >= 0)"},
		{"goals", "design", "TEXT NOT NULL DEFAULT ''"},
		{"goals", "issue", "INTEGER NOT NULL DEFAULT 0"},
		{"goals", "pr", "INTEGER NOT NULL DEFAULT 0"},
		{"goals", "landed_commit", "TEXT NOT NULL DEFAULT ''"},
		{"goals", "seq", "INTEGER"},
		{"tasks", "seq", "INTEGER"},
		{"runs", "progress", "TEXT"},
		{"tasks", "brief", "TEXT NOT NULL DEFAULT ''"},
		{"tasks", "checks", "TEXT NOT NULL DEFAULT '[]'"},
		{"tasks", "switch_on_merge", "INTEGER NOT NULL DEFAULT 0 CHECK (switch_on_merge IN (0,1))"},
		{"quotas", "credit_state", "TEXT NOT NULL DEFAULT ''"},
		{"design_turns", "notice", "TEXT NOT NULL DEFAULT ''"},
		{"design_turns", "kind", "TEXT NOT NULL DEFAULT ''"},
		{"design_turns", "model", "TEXT NOT NULL DEFAULT ''"},
		{"design_turns", "answered_model", "TEXT NOT NULL DEFAULT ''"},
		{"design_turns", "context_used", "INTEGER NOT NULL DEFAULT 0"},
		{"design_turns", "context_window", "INTEGER NOT NULL DEFAULT 0"},
		{"design_turns", "delivery", "TEXT NOT NULL DEFAULT 'ready'"},
		{"design_turns", "request_id", "TEXT NOT NULL DEFAULT ''"},
		{"design_turns", "request_hash", "TEXT NOT NULL DEFAULT ''"},
		{"design_turns", "accepts_choices", "INTEGER NOT NULL DEFAULT 0"},
		{"design_turns", "edit_version", "INTEGER NOT NULL DEFAULT 0"},
		{"design_turns", "previous_turn_id", "INTEGER"},
		{"design_turns", "source_turn_id", "INTEGER"},
		{"design_turns", "decision", "TEXT"},
		{"design_turns", "answers", "TEXT"},
		{"design_turns", "choice_closed_at", "TEXT"},
		{"design_chats", "last_design_turn_id", "INTEGER"},
		{"design_chats", "queue_paused", "INTEGER NOT NULL DEFAULT 0"},
		{"design_chats", "registering_turn_id", "INTEGER"},
		{"design_chats", "mode", "TEXT NOT NULL DEFAULT 'sandbox'"},
		{"design_chats", "folders", "TEXT NOT NULL DEFAULT '[]'"},
		{"design_chats", "checkpoint", "TEXT NOT NULL DEFAULT ''"},
		{"design_chats", "checkpoint_tainted", "INTEGER NOT NULL DEFAULT 0"},
		{"design_turns", "compacted_at", "TEXT"},
		{"design_turns", "unread", "INTEGER NOT NULL DEFAULT 0"},
	} {
		found, err := columnExists(db, column.table, column.name)
		if err != nil {
			return err
		}
		if found {
			continue
		}
		err = retryLocked(func() error {
			_, err := db.Exec("ALTER TABLE " + column.table + " ADD COLUMN " + column.name + " " + column.definition)
			return err
		})
		if err != nil && !strings.Contains(err.Error(), "duplicate column name: "+column.name) {
			return fmt.Errorf("add %s.%s: %w", column.table, column.name, err)
		}
	}
	if err := ensureDesignColumn(db); err != nil {
		return err
	}
	return fillDesignFields(context.Background(), db)
}

func retryLocked(op func() error) error {
	var err error
	for attempt := 0; attempt < 8; attempt++ {
		err = op()
		if err == nil || !strings.Contains(err.Error(), "database is locked") {
			return err
		}
		time.Sleep(time.Duration(attempt+1) * 25 * time.Millisecond)
	}
	return err
}

func columnExists(db *sql.DB, table, column string) (bool, error) {
	rows, err := db.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return false, fmt.Errorf("inspect %s columns: %w", table, err)
	}
	found := false
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, columnType string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			return false, errors.Join(fmt.Errorf("read %s column: %w", table, err), rows.Close())
		}
		found = found || name == column
	}
	return found, errors.Join(rows.Err(), rows.Close())
}

func fillNullSeq(db *sql.DB) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("seq connection: %w", err)
	}
	defer conn.Close()
	if err := retryLocked(func() error {
		_, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE")
		return err
	}); err != nil {
		return fmt.Errorf("lock seq fill: %w", err)
	}
	defer conn.ExecContext(context.Background(), "ROLLBACK")
	if err := assignSeq(ctx, conn, "SELECT COALESCE(MAX(seq),0) FROM goals", "SELECT rowid FROM goals WHERE seq IS NULL ORDER BY created_at,rowid", "UPDATE goals SET seq=? WHERE rowid=?"); err != nil {
		return err
	}
	if err := assignSeq(ctx, conn, "SELECT COALESCE(MAX(seq),0) FROM tasks", "SELECT t.rowid FROM tasks t JOIN goals g ON g.id=t.goal_id WHERE t.seq IS NULL ORDER BY g.seq,t.created_at,t.rowid", "UPDATE tasks SET seq=? WHERE rowid=?"); err != nil {
		return err
	}
	for _, query := range []string{"CREATE UNIQUE INDEX IF NOT EXISTS goals_seq ON goals(seq)", "CREATE UNIQUE INDEX IF NOT EXISTS tasks_seq ON tasks(seq)", "COMMIT"} {
		if _, err := conn.ExecContext(ctx, query); err != nil {
			return fmt.Errorf("finish seq fill: %w", err)
		}
	}
	return nil
}

func assignSeq(ctx context.Context, conn *sql.Conn, maxQuery, orderQuery, update string) error {
	var max int
	if err := conn.QueryRowContext(ctx, maxQuery).Scan(&max); err != nil {
		return fmt.Errorf("read seq: %w", err)
	}
	rows, err := conn.QueryContext(ctx, orderQuery)
	if err != nil {
		return fmt.Errorf("list seq: %w", err)
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return errors.Join(fmt.Errorf("read seq row: %w", err), rows.Close())
		}
		ids = append(ids, id)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("list seq: %w", err)
	}
	for _, id := range ids {
		max++
		if _, err := conn.ExecContext(ctx, update, max, id); err != nil {
			return fmt.Errorf("assign seq: %w", err)
		}
	}
	return nil
}

func (s *Store) Goal(ctx context.Context, id string) (graph.Goal, error) {
	return scanGoal(s.db.QueryRowContext(ctx, "SELECT "+goalColumns+" FROM goals WHERE id=?", id))
}

func (s *Store) GoalBySeq(ctx context.Context, seq int) (graph.Goal, error) {
	return scanGoal(s.db.QueryRowContext(ctx, "SELECT "+goalColumns+" FROM goals WHERE seq=?", seq))
}

func (s *Store) TaskBySeq(ctx context.Context, seq int) (graph.Task, error) {
	columns, err := s.taskReadColumns()
	if err != nil {
		return graph.Task{}, err
	}
	return scanTask(s.db.QueryRowContext(ctx, "SELECT "+columns+" FROM tasks WHERE seq=?", seq))
}

func scanGoal(row interface{ Scan(...any) error }) (graph.Goal, error) {
	var goal graph.Goal
	var related string
	err := row.Scan(&goal.ID, &goal.Title, &goal.Spec, &goal.Summary, &goal.DefectOf, &goal.Seq, &goal.Design, &goal.Issue, &goal.DesignPublished, &goal.Stopped, &goal.Priority, &related)
	if errors.Is(err, sql.ErrNoRows) {
		return graph.Goal{}, fmt.Errorf("read goal: %w", ErrGoalNotFound)
	}
	if err != nil {
		return graph.Goal{}, fmt.Errorf("read goal: %w", err)
	}
	goal.RelatedGoals, err = parseGoalRelated(goal.ID, related)
	if err != nil {
		return graph.Goal{}, err
	}
	return goal, nil
}
