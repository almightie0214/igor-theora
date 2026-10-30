package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
)

type DecisionResponse struct {
	Seq         string `json:"seq"`
	RunID       string `json:"run_id"`
	At          string `json:"at"`
	Situation   string `json:"situation"`
	Choice      string `json:"choice"`
	Reason      string `json:"reason"`
	SourceInput string `json:"source_input,omitempty"`
}

type DecisionQuestion struct {
	Seq      string           `json:"seq"`
	RunID    string           `json:"run_id"`
	Question string           `json:"question"`
	Context  string           `json:"context"`
	Advice   []DecisionAdvice `json:"advice"`
}

type DecisionHumanQuestion struct {
	Seq     string                `json:"seq"`
	Body    string                `json:"body"`
	At      string                `json:"at"`
	ChatID  string                `json:"chat_id,omitempty"`
	TurnID  string                `json:"turn_id,omitempty"`
	Answers []DecisionHumanAnswer `json:"answers"`
}

type DecisionHumanAnswer struct {
	InputID     string `json:"input_id"`
	SourceEvent string `json:"source_event"`
	Body        string `json:"body"`
	At          string `json:"at"`
}

func decisionIdentity(id int64) string {
	if id == 0 {
		return ""
	}
	return strconv.FormatInt(id, 10)
}

func decisionHistory(ctx context.Context, tx *sql.Tx, d Decision, view *DecisionView) (err error) {
	if d.SourceDecision >= d.Seq {
		return errors.New("decision source must precede its response")
	}
	if err = decisionReferences(ctx, tx, d); err != nil {
		return err
	}
	view.SourceDecision, view.SourceInput = decisionIdentity(d.SourceDecision), decisionIdentity(d.SourceInput)
	view.Responses, err = decisionResponses(ctx, tx, d)
	if err != nil {
		return err
	}
	view.Questions, err = decisionQuestions(ctx, tx, d)
	if err != nil {
		return err
	}
	view.ResponseStatus, view.QuestionStatus = "unrecorded", "unlinked"
	if len(view.Responses) != 0 {
		view.ResponseStatus = "recorded"
	}
	if len(view.Questions) != 0 {
		view.QuestionStatus = "linked"
	}
	return nil
}

func decisionResponses(ctx context.Context, tx *sql.Tx, source Decision) ([]DecisionResponse, error) {
	decisions, err := decisionRows(ctx, tx, ` AND e.run_id IN (`+scopedRunsSQL("r.id", humanTaskSQL)+`SELECT id FROM attributed_runs)
 AND e.payload->>'$.decision.source_decision'=?3`, source.Goal, source.Task, source.Seq)
	if err != nil {
		return nil, err
	}
	out := []DecisionResponse{}
	for _, d := range decisions {
		if d.Seq <= source.Seq {
			return nil, errors.New("decision response must follow its source")
		}
		if err := decisionReferences(ctx, tx, d); err != nil {
			return nil, err
		}
		var at, payload string
		if err := tx.QueryRowContext(ctx, `SELECT at,payload FROM events WHERE seq=? AND run_id=?`, d.Seq, d.RunID).Scan(&at, &payload); err != nil {
			return nil, err
		}
		if err := checkAdvisorSource(ctx, tx, d.RunID, "decision", payload); err != nil {
			return nil, err
		}
		out = append(out, DecisionResponse{Seq: decisionIdentity(d.Seq), RunID: decisionIdentity(d.RunID), At: at, Situation: d.Situation, Choice: d.Choice, Reason: d.Reason, SourceInput: decisionIdentity(d.SourceInput)})
	}
	return out, nil
}

func decisionQuestions(ctx context.Context, tx *sql.Tx, d Decision) ([]DecisionQuestion, error) {
	rows, err := tx.QueryContext(ctx, scopedRunsSQL("r.id", humanTaskSQL)+`SELECT e.seq,e.run_id,e.payload
 FROM attributed_runs r CROSS JOIN events e ON e.run_id=r.id WHERE e.kind='note'
 AND CASE WHEN json_valid(e.payload) THEN e.payload->>'$.source_decision' END=?3 ORDER BY e.seq`, d.Goal, d.Task, d.Seq)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type source struct {
		seq, run int64
		payload  string
	}
	var sources []source
	for rows.Next() {
		var s source
		if err := rows.Scan(&s.seq, &s.run, &s.payload); err != nil {
			return nil, err
		}
		sources = append(sources, s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	out := []DecisionQuestion{}
	for _, s := range sources {
		if err := decisionSource(ctx, tx, d.Seq, s.run); err != nil {
			return nil, err
		}
		parent, err := advisorParent(ctx, tx, s.run, s.seq, "question", s.payload)
		if err != nil {
			return nil, err
		}
		if parent.ParentRun != 0 || s.seq <= d.Seq {
			return nil, errors.New("decision question requires a parent implement run and an earlier decision")
		}
		var note struct {
			Question string `json:"advisor_question"`
			Context  string `json:"context"`
		}
		if err := json.Unmarshal([]byte(s.payload), &note); err != nil {
			return nil, err
		}
		advice, err := decisionAdvice(ctx, tx, s.run, s.seq, "question", s.payload)
		if err != nil {
			return nil, err
		}
		out = append(out, DecisionQuestion{Seq: decisionIdentity(s.seq), RunID: decisionIdentity(s.run), Question: note.Question, Context: note.Context, Advice: advice})
	}
	return out, nil
}

func decisionHumanQuestion(ctx context.Context, tx *sql.Tx, run int64, result string) (*DecisionHumanQuestion, error) {
	q := &DecisionHumanQuestion{Answers: []DecisionHumanAnswer{}}
	var seq int64
	err := tx.QueryRowContext(ctx, `SELECT seq,payload,at FROM events WHERE run_id=? AND kind='note'
 AND CASE WHEN json_valid(payload) THEN payload->>'$.human_question' END=json(?) ORDER BY seq LIMIT 1`, run, result).Scan(&seq, &q.Body, &q.At)
	if err != nil {
		return nil, err
	}
	q.Seq = decisionIdentity(seq)
	// Only a completed display in the actual Task room is a conversation link.
	err = tx.QueryRowContext(ctx, `SELECT CAST(c.id AS TEXT),CAST(t.id AS TEXT) FROM design_turns t
 JOIN design_chats c ON c.id=t.chat_id CROSS JOIN (`+runTaskSQL("?1")+`) owner
 WHERE t.task_question_seq=?2 AND t.kind='task_question' AND t.delivery='done'
 AND t.answer IS NOT NULL AND t.answered_at IS NOT NULL AND t.error=''
 AND c.task_goal_id=owner.goal_id AND c.task_id=owner.task_id`, run, seq).Scan(&q.ChatID, &q.TurnID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	q.Answers, err = decisionHumanAnswers(ctx, tx, seq)
	return q, err
}

func decisionHumanAnswers(ctx context.Context, tx *sql.Tx, seq int64) ([]DecisionHumanAnswer, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id,CAST(source_event AS TEXT),body,created_at FROM task_inputs
 WHERE kind='human_answer' AND source_question=? ORDER BY id`, seq)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DecisionHumanAnswer{}
	var ids []int64
	for rows.Next() {
		var a DecisionHumanAnswer
		var id int64
		if err := rows.Scan(&id, &a.SourceEvent, &a.Body, &a.At); err != nil {
			return nil, err
		}
		a.InputID = decisionIdentity(id)
		out, ids = append(out, a), append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for _, id := range ids {
		d, err := decisionInputSource(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if d == 0 {
			return nil, errors.New("human answer differs from its decision question source")
		}
	}
	return out, nil
}
