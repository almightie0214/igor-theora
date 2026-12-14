package store

import (
	"database/sql"

	"github.com/almightie0214/igor-theora/core/codex"
)

const upsertHandoff = `INSERT INTO handoffs(task_id, round, facts, interpretation) VALUES(?, ?, ?, ?)
	ON CONFLICT(task_id) DO UPDATE SET round=excluded.round, facts=excluded.facts, interpretation=excluded.interpretation`

func (s *Store) Handoff(task string, round int, facts any, interpretation string) error {
	return changedOne(s.exec(upsertHandoff, task, round, jsonText{facts}, interpretation))
}

const WriteLimitSituation = "격리 워커의 하위 경로 권한 확인"

type Decision struct {
	Round                                              int
	RecordedAt, Kind, Actor, Situation, Choice, Reason string
}

const insertDecision = `INSERT INTO decisions(task_id, kind, round, actor, situation, choice, reason, recorded_at, notified)
	VALUES(?, ?, NULLIF(?, 0), ?, ?, ?, ?, ?, 0)`

func (s *Store) Decision(task string, d Decision) error {
	return s.write(func(tx *sql.Tx) error { return d.insert(tx, task) })
}

func (s *Store) GateDefinitionPassed(repo, digest string) (bool, error) {
	var passed bool
	err := s.db.QueryRow(`SELECT EXISTS(
		SELECT 1 FROM tasks t JOIN decisions d ON d.task_id=t.id
		WHERE t.repo=? AND d.kind='decision' AND d.actor='harness'
			AND d.situation='검사 정의 확인' AND d.choice=?
	)`, repo, "통과 "+digest).Scan(&passed)
	return passed, err
}

func (d Decision) insert(tx *sql.Tx, task string) error {
	if err := changedOne(tx.Exec(insertDecision, task, d.Kind, d.Round, d.Actor, d.Situation, d.Choice, d.Reason, d.RecordedAt)); err != nil {
		return err
	}
	summary := d.Situation + " → " + d.Choice
	if d.Actor == "provider" {
		summary = d.Reason + " → " + d.Choice
	}
	if err := harnessEvent(tx, task, d.Round, "", "decision", summary); err != nil {
		return err
	}
	if d.Kind != "landing" && d.Kind != "stop" && !(d.Kind == "decision" && d.Actor == "harness" && d.Situation == WriteLimitSituation) {
		return nil
	}
	conversations, err := readRows(tx, `SELECT id FROM conversations
 WHERE task_id=?1 OR id=(SELECT origin_conversation FROM tasks WHERE id=?1)`, func(r *sql.Rows, id *string) error {
		return r.Scan(id)
	}, task)
	if err != nil {
		return err
	}
	for _, id := range conversations {
		if err := d.recordTaskNotice(tx, id, task); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Event(task string, round int, piece, role, kind, summary, transcript string, data any) error {
	if data != nil {
		data = jsonText{data}
	}
	return changedOne(s.exec(insertEvent, task, round, piece, role, kind, summary, transcript, stamp(), data))
}

// Usage records a Task session's answer. The session's first answer names its model, so it is also an event.
func (s *Store) Usage(task string, round int, piece, role string, sessionID int64, provider, model, account string, usage codex.Usage) error {
	return s.write(func(tx *sql.Tx) error {
		if err := changedOne(insertUsage(tx.Exec, task, "", &round, piece, role, sessionID, provider, model, account, usage)); err != nil || sessionID == 0 {
			return err
		}
		var rows int
		if err := tx.QueryRow("SELECT count(*) FROM (SELECT 1 FROM usage WHERE session_id=? LIMIT 2)", sessionID).Scan(&rows); err != nil || rows > 1 {
			return err
		}
		return sessionEvent(tx, sessionID, "모델 "+model)
	})
}

// A row belongs to a task or a conversation; the other is left empty.
func insertUsage(exec func(string, ...any) (sql.Result, error), task, conversation string, round *int, piece, role string, sessionID int64, provider, model, account string, u codex.Usage) (sql.Result, error) {
	var cached, written *int
	if u.Known.CachedInput {
		cached = &u.CachedInput
	}
	if u.Known.CacheWrite {
		written = &u.CacheWrite
	}
	return exec(`INSERT INTO usage(task_id,conversation_id,round,piece_id,role,session_id,provider,model,account,input,cached_input,cache_write,output,recorded_at)
		VALUES(NULLIF(?,''), NULLIF(?,''), ?, NULLIF(?,''), ?, NULLIF(?,0), ?, ?, ?, ?, ?, ?, ?, ?)`,
		task, conversation, round, piece, role, sessionID, provider, model, account, u.Input, cached, written, u.Output, stamp())
}
