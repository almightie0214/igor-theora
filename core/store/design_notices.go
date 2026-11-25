package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

type FailureChoiceNotice struct {
	Key       string
	GoalID    string
	TaskID    string
	TaskSeq   int
	TaskTitle string
	SourceRun int64
	Choice    string
	Failure   string
	Tasks     int
	Fallback  bool
	Keep      bool
	At        time.Time
}

const failureChoiceNoticesSQL = `SELECT e.seq,r.goal_id,r.task_id,task.seq,task.title,e.run_id,
 json_extract(e.payload,'$.failure_choice.choice'),json_extract(e.payload,'$.failure_choice.failure'),
 COALESCE(json_extract(e.payload,'$.failure_choice.tasks'),0),COALESCE(json_extract(e.payload,'$.failure_choice.fallback'),0),
 COALESCE((SELECT json_extract(m.payload,'$.model_turn.keep') FROM events m WHERE m.run_id=e.run_id AND m.kind='note' AND CASE WHEN json_valid(m.payload) THEN json_type(m.payload,'$.model_turn')='object' ELSE 0 END ORDER BY m.seq LIMIT 1), 0),e.at
 FROM events e JOIN runs r ON r.id=e.run_id JOIN tasks task ON task.goal_id=r.goal_id AND task.id=r.task_id
 WHERE e.kind='note' AND CASE WHEN json_valid(e.payload) THEN json_type(e.payload,'$.failure_choice')='object' ELSE 0 END`

// The event sequence, not mutable Task metadata, identifies one choice.
func (s *Store) FailureChoiceNotices(ctx context.Context) ([]FailureChoiceNotice, error) {
	return s.failureChoiceNotices(ctx, failureChoiceNoticesSQL+` ORDER BY e.seq`)
}

// Inbox and push drop failure-choice notices once their Task is done or closed.
func (s *Store) OpenFailureChoiceNotices(ctx context.Context) ([]FailureChoiceNotice, error) {
	return s.failureChoiceNotices(ctx, failureChoiceNoticesSQL+` AND `+taskUnfinishedSQL+` ORDER BY e.seq`)
}

func (s *Store) failureChoiceNotices(ctx context.Context, query string) ([]FailureChoiceNotice, error) {
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("query failure choice notices: %w", err)
	}
	defer rows.Close()
	var notices []FailureChoiceNotice
	for rows.Next() {
		var n FailureChoiceNotice
		var seq int64
		var at string
		if err := rows.Scan(&seq, &n.GoalID, &n.TaskID, &n.TaskSeq, &n.TaskTitle, &n.SourceRun, &n.Choice, &n.Failure, &n.Tasks, &n.Fallback, &n.Keep, &at); err != nil {
			return nil, fmt.Errorf("read failure choice notice: %w", err)
		}
		if n.At, err = time.Parse(time.RFC3339, at); err != nil {
			return nil, fmt.Errorf("read failure choice notice time: %w", err)
		}
		n.Key = fmt.Sprintf("failure-choice:%d", seq)
		notices = append(notices, n)
	}
	return notices, rows.Err()
}

// An existing Goal room may still be missing a requested question's display.
func (s *Store) TaskQuestionChats(ctx context.Context, refs map[int64]graph.TaskRef) (map[int64]int64, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	seqs := make([]int64, 0, len(refs))
	for seq := range refs {
		seqs = append(seqs, seq)
	}
	ids, err := json.Marshal(seqs)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT h.id,h.goal_id,h.task_id,c.id`+goalRoomQuestionDisplaySQL+
		` AND t.task_question_seq IN (SELECT value FROM json_each(?))`, string(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[int64]int64)
	for rows.Next() {
		var seq, chat int64
		var ref graph.TaskRef
		if err := rows.Scan(&seq, &ref.GoalID, &ref.ID, &chat); err != nil {
			return nil, err
		}
		// A display only links the question whose own Task and Goal it recorded.
		if requested := refs[seq]; ref.GoalID == requested.GoalID && ref.ID == requested.ID {
			out[seq] = chat
		}
	}
	return out, rows.Err()
}

type DesignNotice struct {
	Key      string
	ChatID   int64
	Title    string
	Text     string
	Baseline bool
}

// A snapshot prevents an approval from being paired with a different turn state.
func (s *Store) DesignNotices(ctx context.Context) (notices []DesignNotice, err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer rollback(tx, &err)
	notices, err = designNoticeTurns(ctx, tx)
	if err != nil {
		return nil, err
	}
	asks, err := designNoticeAsks(ctx, tx)
	if err != nil {
		return nil, err
	}
	return append(notices, asks...), tx.Commit()
}

const designNoticeDeliverySQL = `EXISTS(SELECT 1 FROM chat_marks m WHERE m.key='delivery:'||t.chat_id||':'||t.id)`

func designNoticeTurns(ctx context.Context, tx *sql.Tx) ([]DesignNotice, error) {
	rows, err := tx.QueryContext(ctx, `SELECT t.id,t.chat_id,COALESCE(g.title,c.title),t.text,COALESCE(t.answer,''),t.notice,t.error,t.delivery,`+designNoticeDeliverySQL+`,
 t.kind='task_question' AND NOT EXISTS(SELECT 1 FROM human_questions q WHERE q.id=t.task_question_seq AND q.category IN ('login','account','outcome'))
 FROM design_turns t JOIN design_chats c ON c.id=t.chat_id LEFT JOIN goals g ON g.id=c.goal_id
 WHERE (t.delivery NOT IN ('steered','cancelled') AND t.error<>? AND
 (COALESCE(t.answer,'')<>'' OR t.notice<>'' OR t.error<>'')) OR `+designNoticeDeliverySQL+` ORDER BY t.id`, DesignTurnStopped)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var notices []DesignNotice
	for rows.Next() {
		var n DesignNotice
		var id int64
		var input, status string
		var delivered bool
		var turn DesignTurn
		if err := rows.Scan(&id, &n.ChatID, &n.Title, &input, &turn.Answer, &turn.Notice, &turn.Error, &status, &delivered, &n.Baseline); err != nil {
			return nil, err
		}
		if delivered {
			delivery := n
			delivery.Key, delivery.Text = fmt.Sprintf("delivery:%d", id), input
			notices = append(notices, delivery)
		}
		if turn.Complete() && turn.Error != DesignTurnStopped && status != "steered" && status != "cancelled" {
			n.Key = fmt.Sprintf("turn:%d", id)
			n.Text = turn.DisplayAnswer()
			if n.Text == "" {
				n.Text = turn.Error
			}
			notices = append(notices, n)
		}
	}
	return notices, rows.Err()
}

func designNoticeAsks(ctx context.Context, tx *sql.Tx) ([]DesignNotice, error) {
	rows, err := tx.QueryContext(ctx, `SELECT t.chat_id,COALESCE(g.title,c.title),e.run_id,json_extract(e.payload,'$.assistant_ask')
 FROM runs r JOIN design_turns t ON t.run_id=r.id JOIN design_chats c ON c.id=t.chat_id
 LEFT JOIN goals g ON g.id=c.goal_id JOIN events e ON e.run_id=r.id AND e.kind='note'
 WHERE r.status='running' AND r.stage='design' AND t.answer IS NULL AND t.error=''
 AND json_valid(e.payload) AND json_type(e.payload,'$.assistant_ask')='object'
 AND NOT EXISTS(SELECT 1 FROM events d WHERE d.run_id=e.run_id AND d.kind='note' AND json_valid(d.payload)
 AND json_extract(d.payload,'$.assistant_decision.seq')=json_extract(e.payload,'$.assistant_ask.seq')) ORDER BY e.seq`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var notices []DesignNotice
	for rows.Next() {
		var n DesignNotice
		var run int64
		var raw string
		if err := rows.Scan(&n.ChatID, &n.Title, &run, &raw); err != nil {
			return nil, err
		}
		var ask AssistantAsk
		if err := json.Unmarshal([]byte(raw), &ask); err != nil {
			return nil, err
		}
		n.Key = fmt.Sprintf("approval:%d:%d", run, ask.Seq)
		n.Text = ask.Reason
		notices = append(notices, n)
	}
	return notices, rows.Err()
}
