package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func grantLines(ctx context.Context, tx *sql.Tx, task graph.Task, tr graph.Transition, reason, by string) error {
	var runID int64
	var result string
	err := tx.QueryRowContext(ctx, `SELECT id,result FROM runs WHERE goal_id=? AND task_id=? AND attempt=? AND stage='gate' AND status='failed' AND failure='line_budget' ORDER BY id DESC LIMIT 1`, task.GoalID, task.ID, task.Attempt).Scan(&runID, &result)
	if err != nil {
		return fmt.Errorf("read line budget gate: %w", err)
	}
	var value struct {
		Stop *struct {
			Stage string         `json:"stage"`
			Over  map[string]int `json:"over"`
		} `json:"line_budget"`
	}
	if err := json.Unmarshal([]byte(result), &value); err != nil {
		return err
	}
	if value.Stop == nil || len(value.Stop.Over) == 0 || value.Stop.Stage != "candidate" && value.Stop.Stage != "merged" {
		return fmt.Errorf("line budget gate %d has no overage", runID)
	}
	for key, count := range value.Stop.Over {
		switch key {
		case "core_lines", "core_package_lines", "cmd_theora_lines", "core_packages", "sqlite_tables":
		default:
			return fmt.Errorf("invalid line budget key %s", key)
		}
		if count <= 0 {
			return fmt.Errorf("invalid line budget overage %s", key)
		}
	}
	now := time.Now()
	if err := appendNote(ctx, tx, runID, map[string]any{"line_grant": map[string]any{"by": by, "reason": reason, "over": value.Stop.Over}}, now); err != nil {
		return err
	}
	if err := applyTransition(ctx, tx, task, tr, now); err != nil {
		return err
	}
	return tx.Commit()
}
