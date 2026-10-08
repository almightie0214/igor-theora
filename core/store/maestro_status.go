package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/almightie0214/igor-theora/core/graph"
)

// MaestroNotice is the latest reply, decision or escalation and current limit.
// Event order matters: a limit may be appended to a much older run.
type MaestroNotice struct {
	Task             graph.TaskRef
	Action, Text, At string
	Limit            bool
	RunID, LimitSeq  int64
}

func (s *Store) MaestroNotices(ctx context.Context, goalID string) ([]MaestroNotice, error) {
	rows, err := s.db.QueryContext(ctx, `WITH notices AS (
		SELECT t.goal_id,t.id,CASE WHEN r.status='succeeded' THEN COALESCE(r.result,'') ELSE '' END AS result,
		COALESCE((SELECT MAX(e.seq) FROM events e JOIN runs n ON n.id=e.run_id
		 WHERE n.goal_id=t.goal_id AND n.task_id=t.id AND e.kind='note'
		 AND CASE WHEN json_valid(e.payload) THEN json_extract(e.payload,'$.maestro') END='limit reached'),0) AS limit_seq,
		COALESCE((SELECT MAX(seq) FROM events WHERE run_id=r.id),0) AS last_seq,
		COALESCE(r.id,0) AS run_id,COALESCE(r.finished_at,r.started_at,'') AS run_at
		FROM tasks t LEFT JOIN runs r ON r.id=(SELECT MAX(id) FROM runs
		 WHERE goal_id=t.goal_id AND task_id=t.id AND stage='maestro')
		WHERE (?='' OR t.goal_id=?))
		SELECT goal_id,id,result,limit_seq,last_seq,run_id,
		CASE WHEN limit_seq>last_seq THEN COALESCE((SELECT at FROM events WHERE seq=limit_seq),'') ELSE run_at END
		FROM notices ORDER BY goal_id,id`, goalID, goalID)
	if err != nil {
		return nil, fmt.Errorf("query maestro notices: %w", err)
	}
	defer rows.Close()
	var notices []MaestroNotice
	for rows.Next() {
		var notice MaestroNotice
		var result string
		var lastSeq int64
		if err := rows.Scan(&notice.Task.GoalID, &notice.Task.ID, &result, &notice.LimitSeq, &lastSeq, &notice.RunID, &notice.At); err != nil {
			return nil, fmt.Errorf("read maestro notice: %w", err)
		}
		notice.Limit = notice.LimitSeq > lastSeq
		if !notice.Limit {
			notice.LimitSeq = 0
		}
		var value struct{ Action, Text, Reason string }
		if json.Unmarshal([]byte(result), &value) == nil {
			switch value.Action {
			case "reply", "answer":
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

// MaestroHandedOver reports whether blocking was given to a person.
// A succeeded Maestro run after blocking that ended with escalate counts,
// as does a limit note on blocking itself. MaestroNotice.RunID is the
// escalate run, not the run that carries the limit note.
func (s *Store) MaestroHandedOver(ctx context.Context, blocking Run) (bool, error) {
	if blocking.ID == 0 {
		return false, nil
	}
	var handed bool
	err := s.db.QueryRowContext(ctx, `SELECT
		EXISTS(SELECT 1 FROM runs WHERE goal_id=? AND task_id=? AND stage='maestro' AND id>? AND status='succeeded'
			AND CASE WHEN json_valid(result) THEN json_extract(result,'$.action') END='escalate')
		OR EXISTS(SELECT 1 FROM events WHERE run_id=? AND kind='note'
			AND CASE WHEN json_valid(payload) THEN json_extract(payload,'$.maestro') END='limit reached')`,
		blocking.GoalID, blocking.TaskID, blocking.ID, blocking.ID).Scan(&handed)
	if err != nil {
		return false, fmt.Errorf("read maestro handover: %w", err)
	}
	return handed, nil
}
