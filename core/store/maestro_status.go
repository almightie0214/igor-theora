package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/almightie0214/igor-theora/core/graph"
)

// MaestroNotice is the latest reply/escalation and any still-current limit.
// Event order matters: a limit may be appended to a much older run.
type MaestroNotice struct {
	Task         graph.TaskRef
	Action, Text string
	Limit        bool
}

func (s *Store) MaestroNotices(ctx context.Context, goalID string) ([]MaestroNotice, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT t.goal_id,t.id,CASE WHEN r.status='succeeded' THEN COALESCE(r.result,'') ELSE '' END,
		COALESCE((SELECT MAX(e.seq) FROM events e JOIN runs n ON n.id=e.run_id
		 WHERE n.goal_id=t.goal_id AND n.task_id=t.id AND e.kind='note'
		 AND CASE WHEN json_valid(e.payload) THEN json_extract(e.payload,'$.maestro') END='limit reached'),0)
		> COALESCE((SELECT MAX(seq) FROM events WHERE run_id=r.id),0)
		FROM tasks t LEFT JOIN runs r ON r.id=(SELECT MAX(id) FROM runs
		 WHERE goal_id=t.goal_id AND task_id=t.id AND stage='maestro')
		WHERE (?='' OR t.goal_id=?) ORDER BY t.goal_id,t.id`, goalID, goalID)
	if err != nil {
		return nil, fmt.Errorf("query maestro notices: %w", err)
	}
	defer rows.Close()
	var notices []MaestroNotice
	for rows.Next() {
		var notice MaestroNotice
		var result string
		if err := rows.Scan(&notice.Task.GoalID, &notice.Task.ID, &result, &notice.Limit); err != nil {
			return nil, fmt.Errorf("read maestro notice: %w", err)
		}
		var value struct{ Action, Text, Reason string }
		if json.Unmarshal([]byte(result), &value) == nil {
			switch value.Action {
			case "reply":
				notice.Action, notice.Text = value.Action, value.Text
			case "escalate":
				notice.Action, notice.Text = value.Action, value.Reason
			}
		}
		if notice.Action != "" || notice.Limit {
			notices = append(notices, notice)
		}
	}
	return notices, rows.Err()
}
