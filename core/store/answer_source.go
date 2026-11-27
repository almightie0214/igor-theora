package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

var (
	ErrAnswerSourceNone = errors.New("task input has no Goal chat answer source")
	ErrAnswerSourceGone = errors.New("Goal chat answer source turn is no longer stored")
)

type AnswerSource struct {
	Chat     int64         `json:"chat"`
	Question int64         `json:"question"`
	Input    int64         `json:"input"`
	From     int64         `json:"from"`
	To       int64         `json:"to"`
	Entries  []AnswerEntry `json:"entries"`
}

type AnswerEntry struct {
	Turn        int64    `json:"turn"`
	Role        string   `json:"role"`
	Text        string   `json:"text"`
	Attachments []string `json:"attachments,omitempty"`
}

const answerSourceInputSQL = `SELECT i.goal_id,i.kind,i.source_turn,COALESCE(i.source_question,0),t.chat_id
 FROM task_inputs i LEFT JOIN design_turns t ON t.id=i.source_turn
 WHERE i.id=?`

const answerSourceQuestionSQL = `SELECT id FROM design_turns
 WHERE task_question_seq IS NOT NULL AND task_question_seq=? AND chat_id=? AND id<=?`

const answerSourceTurnsSQL = `SELECT t.id,t.kind,t.text,COALESCE(t.answer,''),
 (SELECT json_group_array(a.name ORDER BY a.id) FROM design_attachments a WHERE a.turn_id=t.id)
 FROM design_turns t
 WHERE t.chat_id=? AND t.id>=? AND t.id<=? AND t.delivery<>'cancelled' AND t.kind IN ('task_question','','answer')
 ORDER BY t.id`

func (s *Store) AnswerSource(ctx context.Context, goal string, input int64) (src AnswerSource, err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return AnswerSource{}, err
	}
	defer rollback(tx, &err)
	src, err = answerSource(ctx, tx, goal, input)
	if err != nil {
		return AnswerSource{}, err
	}
	return src, tx.Commit()
}

func answerSource(ctx context.Context, tx *sql.Tx, goal string, input int64) (AnswerSource, error) {
	var src AnswerSource
	var rowGoal, kind string
	var sourceTurn, chat sql.NullInt64
	err := tx.QueryRowContext(ctx, answerSourceInputSQL, input).Scan(&rowGoal, &kind, &sourceTurn, &src.Question, &chat)
	if errors.Is(err, sql.ErrNoRows) {
		return AnswerSource{}, ErrAnswerSourceNone
	}
	if err != nil {
		return AnswerSource{}, fmt.Errorf("read answer source input: %w", err)
	}
	if rowGoal != goal || kind != "human_answer" || !sourceTurn.Valid {
		return AnswerSource{}, ErrAnswerSourceNone
	}
	if !chat.Valid {
		return AnswerSource{}, ErrAnswerSourceGone
	}
	src.Chat, src.Input, src.From, src.To = chat.Int64, input, sourceTurn.Int64, sourceTurn.Int64
	if src.Question > 0 {
		var questionTurn int64
		err = tx.QueryRowContext(ctx, answerSourceQuestionSQL, src.Question, src.Chat, src.To).Scan(&questionTurn)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return AnswerSource{}, fmt.Errorf("read answer source question turn: %w", err)
		}
		if err == nil {
			src.From = questionTurn
		}
	}
	entries, err := answerSourceEntries(ctx, tx, src.Chat, src.From, src.To)
	if err != nil {
		return AnswerSource{}, err
	}
	src.Entries = entries
	return src, nil
}

func answerSourceEntries(ctx context.Context, tx *sql.Tx, chat, from, to int64) ([]AnswerEntry, error) {
	rows, err := tx.QueryContext(ctx, answerSourceTurnsSQL, chat, from, to)
	if err != nil {
		return nil, fmt.Errorf("query answer source turns: %w", err)
	}
	defer rows.Close()
	entries := []AnswerEntry{}
	for rows.Next() {
		var id int64
		var kind, text, answer, rawAttachments string
		if err := rows.Scan(&id, &kind, &text, &answer, &rawAttachments); err != nil {
			return nil, fmt.Errorf("read answer source turn: %w", err)
		}
		if kind == "task_question" {
			entries = append(entries, AnswerEntry{Turn: id, Role: "question", Text: answer})
			continue
		}
		var attachments []string
		if err := json.Unmarshal([]byte(rawAttachments), &attachments); err != nil {
			return nil, fmt.Errorf("decode answer source attachments: %w", err)
		}
		if len(attachments) == 0 {
			attachments = nil
		}
		entries = append(entries, AnswerEntry{Turn: id, Role: "human", Text: text, Attachments: attachments})
		if answer != "" {
			entries = append(entries, AnswerEntry{Turn: id, Role: "designer", Text: answer})
		}
	}
	return entries, rows.Err()
}
