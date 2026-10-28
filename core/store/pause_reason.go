package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/almightie0214/igor-theora/core/graph"
)

// Selection writers may predate pause reasons, including an already open connection.
const taskPauseStop = `CREATE TRIGGER IF NOT EXISTS task_pause_stop
 AFTER UPDATE OF execution_selected,command_generation ON tasks
 WHEN NEW.execution_selected=0 AND NEW.status='paused' AND NEW.pause_reason='answer_wait' BEGIN
 UPDATE tasks SET pause_reason='user_stop' WHERE goal_id=NEW.goal_id AND id=NEW.id;
 END`

const taskPauseState = `CREATE TRIGGER IF NOT EXISTS task_pause_state
 AFTER UPDATE OF status ON tasks
 WHEN (NEW.status<>'paused' AND NEW.pause_reason<>'') OR (NEW.status='paused' AND NEW.pause_reason='') BEGIN
 UPDATE tasks SET pause_reason=CASE WHEN NEW.status='paused' THEN 'user_stop' ELSE '' END
 WHERE goal_id=NEW.goal_id AND id=NEW.id;
 END`

func ensurePauseReason(db *sql.DB) (err error) {
	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin pause reason schema: %w", err)
	}
	defer rollback(tx, &err)
	var found bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pragma_table_info('tasks') WHERE name='pause_reason')`).Scan(&found); err != nil {
		return err
	}
	if !found {
		if _, err = tx.ExecContext(ctx, `ALTER TABLE tasks ADD COLUMN pause_reason TEXT NOT NULL DEFAULT '' CHECK (pause_reason IN ('','user_stop','answer_wait'))`); err != nil {
			return fmt.Errorf("add pause reason: %w", err)
		}
	}
	for _, query := range []string{
		`UPDATE tasks SET pause_reason=CASE WHEN status='paused' THEN 'user_stop' ELSE '' END
 WHERE (status='paused' AND pause_reason='') OR (status<>'paused' AND pause_reason<>'')
 OR (status='paused' AND pause_reason='answer_wait' AND execution_selected=0)`,
		taskPauseStop, taskPauseState,
		`CREATE TRIGGER IF NOT EXISTS task_pause_insert AFTER INSERT ON tasks
 WHEN NEW.status='paused' AND NEW.pause_reason='' BEGIN
 UPDATE tasks SET pause_reason='user_stop' WHERE goal_id=NEW.goal_id AND id=NEW.id;
 END`,
	} {
		if _, err = tx.ExecContext(ctx, query); err != nil {
			return fmt.Errorf("install pause reason: %w", err)
		}
	}
	return tx.Commit()
}

func (s *Store) taskReadColumns() (string, error) {
	if s.pauseReasonAbsent {
		// A long-lived reader must see reasons added by a later writer Open.
		found, err := columnExists(s.db, "tasks", "pause_reason")
		if err != nil {
			return "", err
		}
		if !found {
			return taskBaseColumns + ",CASE WHEN status='paused' THEN 'user_stop' ELSE '' END", nil
		}
	}
	return taskColumns, nil
}

// Recheck intent under the same writer lock as the lifecycle update.
func checkPauseSelection(ctx context.Context, tx *sql.Tx, task graph.Task, tr graph.Transition) error {
	if tr.PauseReason != graph.AnswerWait && !(task.PauseReason == graph.AnswerWait && tr.To == graph.Running) {
		return nil
	}
	var selected bool
	if err := tx.QueryRowContext(ctx, `SELECT execution_selected FROM tasks WHERE goal_id=? AND id=?`, task.GoalID, task.ID).Scan(&selected); err != nil {
		return fmt.Errorf("read pause selection: %w", err)
	}
	if !selected {
		return fmt.Errorf("answer wait requires execution selection: %w", graph.ErrTransitionNotAllowed)
	}
	return nil
}
