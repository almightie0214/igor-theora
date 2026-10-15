package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

var ErrDesignStreamRun = errors.New("design stream run does not match turn")
var ErrDesignStreamCursor = errors.New("design stream cursor does not belong to run")

// DesignStreamEvent contains presentation fields only, never provider payloads.
type DesignStreamEvent struct {
	Seq       int64  `json:"seq"`
	Request   int    `json:"request,omitempty"`
	Attempt   int    `json:"attempt,omitempty"`
	Item      int    `json:"item"`
	Kind      string `json:"kind"`
	Op        string `json:"op"`
	Text      string `json:"text,omitempty"`
	Provider  string `json:"provider,omitempty"`
	Model     string `json:"model,omitempty"`
	CallID    string `json:"call_id,omitempty"`
	Name      string `json:"name,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
}

type DesignStreamBatch struct {
	Cursor, Latest int64
	Active         bool
	Events         []DesignStreamEvent
}

// ReadDesignStream validates the exact turn link in the same read transaction as
// the bounded event query. Cursor advances over private/irrelevant rows as well.
func (s *Store) ReadDesignStream(ctx context.Context, chat, turn, run, after int64) (batch DesignStreamBatch, err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return batch, err
	}
	defer rollback(tx, &err)
	var owner, linked int64
	err = tx.QueryRowContext(ctx, `SELECT t.chat_id,COALESCE(r.id,0),
 COALESCE(t.answer IS NULL AND t.error='' AND t.delivery='running' AND r.status='running'
 AND NOT EXISTS(SELECT 1 FROM design_turns n WHERE n.chat_id=t.chat_id AND n.run_id>r.id),0)
 FROM design_turns t LEFT JOIN runs r ON r.id=t.run_id
 AND r.goal_id=? AND r.task_id=? AND r.stage IN ('design','design_review')
 WHERE t.id=?`, DesignGoal, DesignTask, turn).Scan(&owner, &linked, &batch.Active)
	if err != nil {
		return batch, err
	}
	if owner != chat {
		return batch, ErrDesignTurnChatMismatch
	}
	if linked != run || run <= 0 {
		return batch, ErrDesignStreamRun
	}
	var valid bool
	if err = tx.QueryRowContext(ctx, `SELECT ?=0 OR EXISTS(SELECT 1 FROM events WHERE run_id=? AND seq=?)`, after, run, after).Scan(&valid); err != nil {
		return batch, err
	}
	if after < 0 || !valid {
		return batch, ErrDesignStreamCursor
	}
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq),0) FROM events WHERE run_id=?`, run).Scan(&batch.Latest); err != nil {
		return batch, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT seq,kind,CASE
 WHEN NOT json_valid(payload) THEN '{}'
 WHEN kind='note' THEN COALESCE(json_extract(payload,'$.design_stream'),'{}')
 WHEN kind IN ('tool_call','tool_result') THEN json_object('call_id',json_extract(payload,'$.call_id'),'name',json_extract(payload,'$.name'))
 ELSE '{}' END FROM events WHERE run_id=? AND seq>? ORDER BY seq LIMIT 200`, run, after)
	if err != nil {
		return batch, err
	}
	batch.Cursor = after
	batch.Events = []DesignStreamEvent{}
	for rows.Next() {
		var seq int64
		var kind, payload string
		if err = rows.Scan(&seq, &kind, &payload); err != nil {
			break
		}
		batch.Cursor = seq
		if event, ok := designStreamEvent(seq, kind, payload); ok {
			batch.Events = append(batch.Events, event)
		}
	}
	err = errors.Join(err, rows.Err(), rows.Close())
	if err != nil {
		return batch, err
	}
	return batch, tx.Commit()
}

func designStreamEvent(seq int64, kind, payload string) (e DesignStreamEvent, ok bool) {
	if json.Unmarshal([]byte(payload), &e) != nil {
		return e, false
	}
	e.Seq = seq
	if kind == "tool_call" || kind == "tool_result" {
		e = DesignStreamEvent{Seq: seq, Kind: "tool", Op: kind, CallID: e.CallID, Name: e.Name}
		return e, e.CallID != ""
	}
	if kind != "note" || e.Request < 1 || e.Attempt < 1 || e.Item < 0 || (e.Kind != "reply" && e.Kind != "commentary") {
		return e, false
	}
	switch e.Op {
	case "begin":
		e.Text = ""
	case "append":
		e.Provider, e.Model = "", ""
	case "reset", "end", "truncated":
		e.Text, e.Provider, e.Model = "", "", ""
	default:
		return e, false
	}
	e.CallID, e.Name = "", ""
	e.Truncated = e.Op == "truncated"
	return e, true
}
