package store

import (
	"database/sql"
	"encoding/json"
	"strings"
)

type Event struct {
	ID           int64           `json:"id"`
	Task         string          `json:"task"`
	Conversation string          `json:"conversation,omitempty"`
	Data         json.RawMessage `json:"data,omitempty"`
	Round        *int            `json:"round"`
	Piece        *string         `json:"piece"`
	Role         string          `json:"role"`
	Kind         string          `json:"kind"`
	Summary      string          `json:"summary"`
	RecordedAt   string          `json:"recorded_at"`
}

func (s *Store) Events(after int64, limit int) ([]Event, error) {
	return s.events("id>? ORDER BY id LIMIT ?", after, limit)
}

func (s *Store) ConversationEvents(id string, before int64, limit int) ([]Event, error) {
	return s.events("conversation_id=?1 AND kind IN ('turn','permission') AND (?2=0 OR id<?2) ORDER BY id DESC LIMIT ?3", id, before, limit)
}

func (s *Store) events(where string, args ...any) ([]Event, error) {
	rows, err := s.db.Query("SELECT id,coalesce(task_id,''),coalesce(conversation_id,''),round,piece_id,role,kind,summary,recorded_at,cast(data as blob) FROM events WHERE "+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []Event{}
	for rows.Next() {
		var e Event
		var data []byte
		if err := rows.Scan(&e.ID, &e.Task, &e.Conversation, &e.Round, &e.Piece, &e.Role, &e.Kind, &e.Summary, &e.RecordedAt, &data); err != nil {
			return nil, err
		}
		e.Data = data
		events = append(events, e)
	}
	return events, rows.Err()
}
func (s *Store) LastEventID() (int64, error) {
	var id int64
	err := s.db.QueryRow("SELECT coalesce(max(id),0) FROM events").Scan(&id)
	return id, err
}

func (s *Store) LastAssistantOffset(id string) (int64, error) {
	var offset int64
	err := s.db.QueryRow(`SELECT coalesce((SELECT data->>'offset' FROM events
 WHERE conversation_id=? AND role='assistant' AND kind='turn' AND data->>'offset' IS NOT NULL ORDER BY id DESC LIMIT 1),-1)`, id).Scan(&offset)
	return offset, err
}

func (s *Store) exec(query string, args ...any) (sql.Result, error) {
	res, err := s.db.Exec(query, args...)
	return res, s.written(err)
}
func (s *Store) commit(tx *sql.Tx) error { return s.written(tx.Commit()) }
func (s *Store) write(fn func(*sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return s.commit(tx)
}

const insertEvent = `INSERT INTO events(task_id,round,piece_id,role,kind,summary,transcript_path,recorded_at,sequence)
 SELECT ?1,coalesce(nullif(?2,0),(SELECT round FROM pieces WHERE task_id=?1 AND id=?3)),nullif(?3,''),?4,?5,?6,nullif(?7,''),?8,coalesce(max(sequence),0)+1 FROM events WHERE task_id=?1`

func harnessEvent(tx *sql.Tx, task string, round int, piece, kind, summary string) error {
	return changedOne(tx.Exec(insertEvent, task, round, piece, "harness", kind, strings.Join(strings.Fields(summary), " "), "", stamp()))
}

func (s *Store) updateEvent(task string, round int, piece, kind, summary, query string, args ...any) error {
	return s.write(func(tx *sql.Tx) error {
		if err := changedOne(tx.Exec(query, args...)); err != nil {
			return err
		}
		return harnessEvent(tx, task, round, piece, kind, summary)
	})
}
