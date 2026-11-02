package store

import (
	"context"
	"database/sql"
	"fmt"
)

func attemptAdviceAdmission(ctx context.Context, tx *sql.Tx, source Run, generation int64) (AttemptAdvice, error) {
	identity, err := attemptAdviceIdentity(ctx, tx, source)
	if err != nil {
		return identity, err
	}
	var selected bool
	var status string
	var attempt int
	var current int64
	if err := tx.QueryRowContext(ctx, `SELECT execution_selected,status,attempt,command_generation FROM tasks WHERE goal_id=? AND id=?`, source.GoalID, source.TaskID).Scan(&selected, &status, &attempt, &current); err != nil {
		return identity, err
	}
	if status != "running" || attempt != source.Attempt {
		return identity, fmt.Errorf("failure admission requires its running Task attempt")
	}
	if !selected {
		return identity, ErrTaskInputStopped
	}
	if current != generation {
		return identity, fmt.Errorf("failure admission generation changed")
	}
	return identity, nil
}
