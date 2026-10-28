package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/almightie0214/igor-theora/core/graph"
)

// A limit may be appended to a much older run, so event order matters.
// Stored consultation runs are history, not current notices.
type MaestroNotice struct {
	Task                 graph.TaskRef
	Action, Text, At, To string
	Limit                bool
	RunID, LimitSeq      int64
}

func (s *Store) MaestroNotices(ctx context.Context, goalID string) ([]MaestroNotice, error) {
	return s.maestroNotices(ctx, goalID, false)
}

const maestroNoticesSQL = `WITH notices AS MATERIALIZED (
		SELECT t.goal_id,t.id,CASE WHEN h.status='succeeded' THEN COALESCE(h.result,'') ELSE '' END AS result,
		COALESCE((SELECT MAX(e.seq) FROM runs n CROSS JOIN events e ON e.run_id=n.id
		 WHERE n.goal_id=t.goal_id AND n.task_id=t.id AND e.kind='note'
		 AND CASE WHEN json_valid(e.payload) THEN json_extract(e.payload,'$.maestro') END='limit reached'),0) AS limit_seq,
		COALESCE((SELECT MAX(seq) FROM events WHERE run_id=h.id),0) AS last_seq,
		COALESCE(h.id,0) AS run_id,COALESCE(h.finished_at,h.started_at,'') AS run_at,
		CASE WHEN ? AND h.status='succeeded' AND COALESCE(h.result,'')<>'' THEN ` + noTaskCommandSQL + ` ELSE 1 END AS no_command
		FROM tasks t LEFT JOIN runs h ON h.id=(SELECT MAX(r.id) FROM runs r
		 WHERE goal_id=t.goal_id AND task_id=t.id AND stage='maestro' AND NOT EXISTS(SELECT 1 FROM events c WHERE c.run_id=r.id AND c.kind='note'
 AND CASE WHEN json_valid(c.payload) THEN json_extract(c.payload,'$.maestro_trigger.kind') END='consult'))
		WHERE (?='' OR t.goal_id=?))
		SELECT goal_id,id,result,limit_seq,last_seq,run_id,no_command,
		CASE WHEN limit_seq>last_seq THEN COALESCE((SELECT at FROM events WHERE seq=limit_seq),'') ELSE run_at END
		FROM notices ORDER BY goal_id,id`

func (s *Store) maestroNotices(ctx context.Context, goalID string, human bool) ([]MaestroNotice, error) {
	rows, err := s.db.QueryContext(ctx, maestroNoticesSQL, human, goalID, goalID)
	if err != nil {
		return nil, fmt.Errorf("query maestro notices: %w", err)
	}
	defer rows.Close()
	var notices []MaestroNotice
	for rows.Next() {
		var notice MaestroNotice
		var result string
		var lastSeq int64
		var noCommand bool
		if err := rows.Scan(&notice.Task.GoalID, &notice.Task.ID, &result, &notice.LimitSeq, &lastSeq, &notice.RunID, &noCommand, &notice.At); err != nil {
			return nil, fmt.Errorf("read maestro notice: %w", err)
		}
		notice.Limit = notice.LimitSeq > lastSeq
		if !notice.Limit {
			notice.LimitSeq = 0
		}
		var value struct{ Action, Text, Reason, To string }
		if json.Unmarshal([]byte(result), &value) == nil {
			switch value.Action {
			case "reply", "answer":
				notice.Action, notice.Text = value.Action, value.Text
			case "escalate":
				notice.Action, notice.Text, notice.To = value.Action, value.Reason, value.To
			}
		}
		if notice.Action != "" || notice.Limit {
			if human && notice.Action == "escalate" && (!noCommand || (notice.To != "human" && notice.To != "")) {
				notice.Action, notice.Text, notice.To = "", "", ""
			}
			notices = append(notices, notice)
		}
	}
	return notices, rows.Err()
}

func (s *Store) HumanMaestroNotices(ctx context.Context, goalID string) ([]MaestroNotice, error) {
	return s.maestroNotices(ctx, goalID, true)
}

const noTaskCommandSQL = `NOT EXISTS(SELECT 1 FROM runs b CROSS JOIN events q ON q.run_id=b.id AND q.kind='note'
 WHERE b.goal_id=h.goal_id AND b.task_id=h.task_id AND json_valid(q.payload)
 AND json_type(q.payload,'$.run_request')='object'
 AND json_extract(q.payload,'$.run_request.maestro_run')=h.id)`

const maestroHumanEscalate = `h.status='succeeded'
 AND CASE WHEN json_valid(h.result) THEN json_extract(h.result,'$.action') END='escalate'
 AND CASE WHEN json_valid(h.result) THEN COALESCE(json_extract(h.result,'$.to'),'human') END='human'
 AND ` + noTaskCommandSQL

const maestroHandoverSQL = `WITH latest AS (
 SELECT r.* FROM runs r WHERE goal_id=? AND task_id=? AND stage='maestro' AND id>?
 AND NOT EXISTS(SELECT 1 FROM events c WHERE c.run_id=r.id AND c.kind='note'
 AND CASE WHEN json_valid(c.payload) THEN json_extract(c.payload,'$.maestro_trigger.kind') END='consult')
 ORDER BY id DESC LIMIT 1)
 SELECT COALESCE((SELECT h.id FROM latest h WHERE ` + maestroHumanEscalate + `),0)`

func (s *Store) MaestroHandover(ctx context.Context, blocking Run) (int64, error) {
	if blocking.ID == 0 {
		return 0, nil
	}
	return maestroHandover(s.db.QueryRowContext(ctx, maestroHandoverSQL, blocking.GoalID, blocking.TaskID, blocking.ID))
}

func maestroHandover(row *sql.Row) (int64, error) {
	var run int64
	err := row.Scan(&run)
	if err != nil {
		return 0, fmt.Errorf("read current maestro handover: %w", err)
	}
	return run, nil
}

func (s *Store) MaestroHandedOver(ctx context.Context, blocking Run) (bool, error) {
	if blocking.ID == 0 {
		return false, nil
	}
	var handed bool
	err := s.db.QueryRowContext(ctx, `WITH later AS (
 SELECT r.* FROM runs r WHERE goal_id=? AND task_id=? AND stage='maestro' AND id>? AND NOT EXISTS(SELECT 1 FROM events c WHERE c.run_id=r.id AND c.kind='note'
 AND CASE WHEN json_valid(c.payload) THEN json_extract(c.payload,'$.maestro_trigger.kind') END='consult'))
 SELECT EXISTS(SELECT 1 FROM later h WHERE `+maestroHumanEscalate+`)
 OR EXISTS(SELECT 1 FROM runs r CROSS JOIN events e ON e.run_id=r.id
 WHERE r.goal_id=? AND r.task_id=? AND r.id>=? AND e.kind='note'
 AND CASE WHEN json_valid(e.payload) THEN json_extract(e.payload,'$.maestro') END='limit reached')`,
		blocking.GoalID, blocking.TaskID, blocking.ID, blocking.GoalID, blocking.TaskID, blocking.ID).Scan(&handed)
	if err != nil {
		return false, fmt.Errorf("read maestro handover: %w", err)
	}
	return handed, nil
}
