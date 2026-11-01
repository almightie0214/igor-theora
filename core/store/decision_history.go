package store

import (
	"context"
	"database/sql"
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

// A human answer names the accepted design turn; Tell and advisor answers have none.
type DecisionHumanAnswer struct {
	InputID    string `json:"input_id"`
	SourceTurn string `json:"source_turn,omitempty"`
	Body       string `json:"body"`
	At         string `json:"at"`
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
	view.SourceDecision, view.SourceInput = decisionIdentity(d.SourceDecision), decisionIdentity(d.SourceInput)
	if view.Responses, err = decisionResponses(ctx, tx, d); err != nil {
		return err
	}
	if view.Questions, err = decisionQuestions(ctx, tx, d); err != nil {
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
	decisions, err := decisionRows(ctx, tx, ` AND d.source_decision=? AND d.goal_id=? AND d.task_id=?`, source.Seq, source.Goal, source.Task)
	if err != nil {
		return nil, err
	}
	out := []DecisionResponse{}
	for _, d := range decisions {
		if d.Seq <= source.Seq {
			return nil, errors.New("decision response must follow its source")
		}
		if err := decisionOwner(ctx, tx, d); err != nil {
			return nil, err
		}
		if err := decisionReferences(ctx, tx, d); err != nil {
			return nil, err
		}
		var at string
		if err := tx.QueryRowContext(ctx, `SELECT at FROM decisions WHERE id=?`, d.Seq).Scan(&at); err != nil {
			return nil, err
		}
		out = append(out, DecisionResponse{Seq: decisionIdentity(d.Seq), RunID: decisionIdentity(d.RunID), At: at, Situation: d.Situation, Choice: d.Choice, Reason: d.Reason, SourceInput: decisionIdentity(d.SourceInput)})
	}
	return out, nil
}

func decisionQuestions(ctx context.Context, tx *sql.Tx, d Decision) ([]DecisionQuestion, error) {
	rows, err := tx.QueryContext(ctx, scopedRunsSQL("r.id", humanTaskSQL)+`SELECT q.id,q.run_id,q.question,q.context
 FROM advisor_questions q JOIN attributed_runs r ON r.id=q.run_id
 WHERE q.source_decision=?3 ORDER BY q.id`, d.Goal, d.Task, d.Seq)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DecisionQuestion{}
	for rows.Next() {
		var qn DecisionQuestion
		var id, run int64
		if err := rows.Scan(&id, &run, &qn.Question, &qn.Context); err != nil {
			return nil, err
		}
		owner, err := advisorParent(ctx, tx, run, id, "question", "")
		if err != nil {
			return nil, err
		}
		if owner.ParentRun != 0 {
			return nil, errors.New("decision question requires a parent implement run")
		}
		qn.Seq, qn.RunID = decisionIdentity(id), decisionIdentity(run)
		advice, err := decisionAdvice(ctx, tx, run, id, "question", "")
		if err != nil {
			return nil, err
		}
		qn.Advice = advice
		out = append(out, qn)
	}
	return out, rows.Err()
}

func decisionHumanQuestion(ctx context.Context, tx *sql.Tx, advisorRun int64) (*DecisionHumanQuestion, error) {
	q := &DecisionHumanQuestion{Answers: []DecisionHumanAnswer{}}
	err := tx.QueryRowContext(ctx, `SELECT h.id,h.at,COALESCE(r.result,'')
 FROM human_questions h JOIN runs r ON r.id=h.advisor_run WHERE h.advisor_run=?`, advisorRun).Scan(&q.Seq, &q.At, &q.Body)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errors.New("advisor human result has no recorded question")
	}
	if err != nil {
		return nil, err
	}
	// Only a completed display in the actual Task room is a conversation link.
	err = tx.QueryRowContext(ctx, `SELECT CAST(c.id AS TEXT),CAST(t.id AS TEXT) FROM design_turns t
 JOIN design_chats c ON c.id=t.chat_id CROSS JOIN (`+runTaskSQL("?1")+`) owner
 WHERE t.task_question_seq=?2 AND t.kind='task_question' AND t.delivery='done'
 AND t.answer IS NOT NULL AND t.answered_at IS NOT NULL AND t.error=''
 AND c.task_goal_id=owner.goal_id AND c.task_id=owner.task_id`, advisorRun, q.Seq).Scan(&q.ChatID, &q.TurnID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	q.Answers, err = decisionHumanAnswers(ctx, tx, q.Seq)
	return q, err
}

func decisionHumanAnswers(ctx context.Context, tx *sql.Tx, question string) ([]DecisionHumanAnswer, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id,source_turn,body,created_at FROM task_inputs
 WHERE kind='human_answer' AND source_question=? ORDER BY id`, question)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DecisionHumanAnswer{}
	for rows.Next() {
		var a DecisionHumanAnswer
		var input int64
		var turn sql.NullInt64
		if err := rows.Scan(&input, &turn, &a.Body, &a.At); err != nil {
			return nil, err
		}
		source, err := decisionInputSource(ctx, tx, input)
		if err != nil {
			return nil, err
		}
		if source == 0 {
			return nil, errors.New("human answer differs from its decision question source")
		}
		a.InputID, a.SourceTurn = decisionIdentity(input), decisionIdentity(turn.Int64)
		out = append(out, a)
	}
	return out, rows.Err()
}
