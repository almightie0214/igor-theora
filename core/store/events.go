package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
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
	return s.events("conversation_id=?1 AND kind IN ('turn','permission','question') AND (?2=0 OR id<?2) ORDER BY id DESC LIMIT ?3", id, before, limit)
}

// Keep the last five human words and the final visible reply between each pair.
func (s *Store) RecentConversationWords(id string) ([]Event, error) {
	return s.events(`id IN (
		WITH humans AS (
			SELECT id FROM events WHERE conversation_id=?1 AND kind='turn' AND role='human' ORDER BY id DESC LIMIT 5
		), pairs AS (
			SELECT id, lead(id) OVER (ORDER BY id) AS next_id FROM humans
		)
		SELECT id FROM humans UNION ALL
		SELECT (SELECT max(e.id) FROM events e WHERE e.conversation_id=?1 AND e.kind='turn'
			AND e.role='assistant' AND e.id>pairs.id AND e.id<pairs.next_id)
		FROM pairs WHERE next_id IS NOT NULL
	) ORDER BY id`, id)
}

// Allowance is something a person let a conversation do when it asked. Rule is the rule they made of it.
type Allowance struct {
	Action     string          `json:"action"`
	Target     string          `json:"target"`
	RecordedAt string          `json:"recorded_at"`
	Rule       json.RawMessage `json:"-"`
}

// Allowances reads them, the latest first. One card is asked at a time, so an answer's question is the row before it.
func (s *Store) Allowances(id string) ([]Allowance, error) {
	const asked = "(SELECT coalesce(q.data->>'$.%s',q.data->>'target') FROM events q WHERE q.conversation_id=a.conversation_id AND q.kind='permission' AND q.id<a.id ORDER BY q.id DESC LIMIT 1)"
	return readRows(s.db, "SELECT "+fmt.Sprintf(asked, "action")+","+fmt.Sprintf(asked, "spec.title")+`,a.recorded_at,cast(a.data->'rule' AS blob)
		FROM events a WHERE a.conversation_id=? AND a.kind='permission' AND a.role='answer' AND a.data->>'decision' IN ('allow_once','rule') ORDER BY a.id DESC`, func(r *sql.Rows, a *Allowance) error {
		return r.Scan(&a.Action, &a.Target, &a.RecordedAt, (*[]byte)(&a.Rule))
	}, id)
}

func (s *Store) LastActionDenials(id string) (int, error) {
	var denials int
	err := s.db.QueryRow(`SELECT coalesce((SELECT data->>'judge_denials' FROM events
		WHERE conversation_id=? AND role='tool' AND kind='turn' AND data->>'judge_denials' IS NOT NULL
		ORDER BY id DESC LIMIT 1),0)`, id).Scan(&denials)
	return denials, err
}

// TurnWithoutBackup reports whether the conversation's notice already marked
// turn seq as one that cannot be restored, so a later session does not retry it.
func (s *Store) TurnWithoutBackup(id string, seq int) (bool, error) {
	var lost bool
	err := s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM events
		WHERE conversation_id=? AND role='notice' AND kind='turn' AND data->>'lost_turn'=?)`, id, seq).Scan(&lost)
	return lost, err
}

func (s *Store) events(where string, args ...any) ([]Event, error) {
	return readRows(s.db, "SELECT id,coalesce(task_id,''),coalesce(conversation_id,''),round,piece_id,role,kind,summary,recorded_at,cast(data as blob) FROM events WHERE "+where, func(r *sql.Rows, e *Event) error {
		return r.Scan(&e.ID, &e.Task, &e.Conversation, &e.Round, &e.Piece, &e.Role, &e.Kind, &e.Summary, &e.RecordedAt, (*[]byte)(&e.Data))
	}, args...)
}
func (s *Store) LastEventID() (int64, error) {
	var id int64
	err := s.db.QueryRow("SELECT coalesce((SELECT seq FROM sqlite_sequence WHERE name='events'),0)").Scan(&id)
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

const insertEvent = `INSERT INTO events(task_id,round,piece_id,role,kind,summary,transcript_path,recorded_at,data,sequence)
 SELECT ?1,coalesce(nullif(?2,0),(SELECT max(number) FROM rounds WHERE task_id=?1 AND ?3!='')),nullif(?3,''),?4,?5,?6,nullif(?7,''),?8,?9,coalesce(max(sequence),0)+1 FROM events WHERE task_id=?1`

func harnessEvent(tx *sql.Tx, task string, round int, piece, kind, summary string) error {
	return changedOne(tx.Exec(insertEvent, task, round, piece, "harness", kind, strings.Join(strings.Fields(summary), " "), "", stamp(), nil))
}

const insertPieceRound = `INSERT OR IGNORE INTO piece_rounds(task_id,round,piece_id)
	VALUES(?1,coalesce(?3,(SELECT max(number) FROM rounds WHERE task_id=?1)),?2)`

func (s *Store) JoinPieceRound(task, piece string, round int) error {
	_, err := s.exec(insertPieceRound, task, piece, round)
	return err
}

func (s *Store) updateStatus(task, piece, status, query string, args ...any) error {
	return s.write(func(tx *sql.Tx) error {
		if err := changedOne(tx.Exec(query, args...)); err != nil {
			return err
		}
		if piece == "" {
			return harnessEvent(tx, task, 0, "", "task_status", status)
		}
		return pieceStatusEvent(tx, task, piece, status)
	})
}

func pieceStatusEvent(tx *sql.Tx, task, piece, status string) error {
	if status == "running" {
		if _, err := tx.Exec(insertPieceRound, task, piece, nil); err != nil {
			return err
		}
	}
	return harnessEvent(tx, task, 0, piece, "piece", status)
}
