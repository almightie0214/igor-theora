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
	Task                 graph.TaskRef
	Action, Text, At, To string
	Limit                bool
	RunID, LimitSeq      int64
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
			notices = append(notices, notice)
		}
	}
	return notices, rows.Err()
}

// ConsultDecision remains visible independently of later Maestro runs.
type ConsultDecision struct {
	Task     graph.TaskRef
	RunID    int64
	Text, At string
}

func (s *Store) ConsultDecisions(ctx context.Context, goalID string) ([]ConsultDecision, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT r.goal_id,r.task_id,r.id,json_extract(r.result,'$.text'),r.finished_at
 FROM runs r WHERE (?='' OR r.goal_id=?) AND r.status='succeeded' AND `+consultRunSQL+`
 AND CASE WHEN json_valid(r.result) THEN json_extract(r.result,'$.action') END='reply' ORDER BY r.id`, goalID, goalID)
	if err != nil {
		return nil, fmt.Errorf("query consult decisions: %w", err)
	}
	defer rows.Close()
	var decisions []ConsultDecision
	for rows.Next() {
		var decision ConsultDecision
		if err := rows.Scan(&decision.Task.GoalID, &decision.Task.ID, &decision.RunID, &decision.Text, &decision.At); err != nil {
			return nil, fmt.Errorf("read consult decision: %w", err)
		}
		decisions = append(decisions, decision)
	}
	return decisions, rows.Err()
}

// MaestroHandedOver reports whether blocking was given to a person.
// Human escalations and exhausted consultation limits count. A designer
// escalation already linked to a consultation is not a pending handover.
func (s *Store) MaestroHandedOver(ctx context.Context, blocking Run) (bool, error) {
	if blocking.ID == 0 {
		return false, nil
	}
	var handed bool
	err := s.db.QueryRowContext(ctx, `WITH later AS (
 SELECT * FROM runs WHERE goal_id=? AND task_id=? AND stage='maestro' AND id>?),
 consults AS (SELECT r.* FROM later r WHERE `+consultRunSQL+`),
 latest AS (SELECT r.* FROM later r WHERE r.status='succeeded' AND NOT EXISTS(
 SELECT 1 FROM events e WHERE e.run_id=r.id AND e.kind='note'
 AND CASE WHEN json_valid(e.payload) THEN json_extract(e.payload,'$.maestro_trigger.kind') END='consult')
 ORDER BY r.id DESC LIMIT 1)
 SELECT EXISTS(SELECT 1 FROM later h WHERE h.status='succeeded'
 AND CASE WHEN json_valid(h.result) THEN json_extract(h.result,'$.action') END='escalate'
 AND CASE WHEN json_valid(h.result) THEN COALESCE(json_extract(h.result,'$.to'),'human') END='human'
 AND NOT EXISTS(SELECT 1 FROM events q JOIN events e ON e.run_id=q.run_id
 WHERE q.kind='note' AND e.kind='note' AND json_valid(q.payload) AND json_valid(e.payload)
 AND json_extract(q.payload,'$.run_request.maestro_run')=h.id
 AND (json_extract(e.payload,'$.run_result.request')=q.seq OR
 (json_extract(e.payload,'$.run_approval.request')=q.seq AND json_extract(e.payload,'$.run_approval.approve')=0))))
 OR EXISTS(SELECT 1 FROM latest m WHERE json_valid(m.result)
 AND json_extract(m.result,'$.action')='escalate' AND json_extract(m.result,'$.to')='designer'
 AND (SELECT COUNT(*) FROM consults)>=2 AND NOT EXISTS(
 SELECT 1 FROM consults c JOIN events e ON e.run_id=c.id WHERE e.kind='note'
 AND CASE WHEN json_valid(e.payload) THEN json_extract(e.payload,'$.maestro_trigger.consult_of') END=m.id))
 OR EXISTS(SELECT 1 FROM events e JOIN runs r ON r.id=e.run_id
 WHERE r.goal_id=? AND r.task_id=? AND r.id>=? AND e.kind='note'
 AND CASE WHEN json_valid(e.payload) THEN json_extract(e.payload,'$.maestro') END='limit reached')`,
		blocking.GoalID, blocking.TaskID, blocking.ID, blocking.GoalID, blocking.TaskID, blocking.ID).Scan(&handed)
	if err != nil {
		return false, fmt.Errorf("read maestro handover: %w", err)
	}
	return handed, nil
}
