package store

import (
	"database/sql"

	"github.com/almightie0214/igor-theora/core/codex"
)

const upsertHandoff = `INSERT INTO handoffs(task_id, round, facts, interpretation) VALUES(?, ?, ?, ?)
	ON CONFLICT(task_id, round) DO UPDATE SET facts=excluded.facts, interpretation=excluded.interpretation`

func (s *Store) Handoff(task string, round int, facts any, interpretation string) error {
	return changedOne(s.exec(upsertHandoff, task, round, jsonText{facts}, interpretation))
}

type Decision struct {
	Round                                              int
	RecordedAt, Kind, Actor, Situation, Choice, Reason string
}

const insertDecision = `INSERT INTO decisions(task_id, kind, round, actor, situation, choice, reason, recorded_at, notified)
	VALUES(?, ?, NULLIF(?, 0), ?, ?, ?, ?, ?, 0)`

func (s *Store) Decision(task string, d Decision) error {
	return s.write(func(tx *sql.Tx) error { return d.insert(tx, task) })
}

func (d Decision) insert(tx *sql.Tx, task string) error {
	if err := changedOne(tx.Exec(insertDecision, task, d.Kind, d.Round, d.Actor, d.Situation, d.Choice, d.Reason, d.RecordedAt)); err != nil {
		return err
	}
	return harnessEvent(tx, task, d.Round, "", "decision", d.Situation+" → "+d.Choice)
}

func (s *Store) Event(task string, round int, piece, role, kind, summary, transcript string) error {
	return changedOne(s.exec(insertEvent, task, round, piece, role, kind, summary, transcript, stamp()))
}

func (s *Store) Usage(task string, round int, piece, role string, sessionID int64, provider, model, account string, usage codex.Usage) error {
	var cached *int
	if usage.Known.CachedInput {
		cached = &usage.CachedInput
	}
	return changedOne(s.exec(`INSERT INTO usage(task_id,round,piece_id,role,session_id,provider,model,account,input,cached_input,output,recorded_at)
		VALUES(?, NULLIF(?,0), NULLIF(?,''), ?, NULLIF(?,0), ?, ?, ?, ?, ?, ?, ?)`,
		task, round, piece, role, sessionID, provider, model, account, usage.Input, cached, usage.Output, stamp()))
}
