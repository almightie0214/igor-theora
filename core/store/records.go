package store

import (
	"database/sql"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
)

const upsertHandoff = `INSERT INTO handoffs(task_id, round, facts, interpretation) VALUES(?, ?, ?, ?)
	ON CONFLICT(task_id) DO UPDATE SET round=excluded.round, facts=excluded.facts, interpretation=excluded.interpretation`

func (s *Store) Handoff(task string, round int, facts any, interpretation string) error {
	return changedOne(s.exec(upsertHandoff, task, round, jsonText{facts}, interpretation))
}

type Decision struct {
	Round                                              int
	RecordedAt, Kind, Actor, Situation, Choice, Reason string
}

const insertDecision = `INSERT INTO decisions(task_id, kind, round, actor, situation, choice, reason, recorded_at, notified)
	VALUES(?, ?, NULLIF(?, 0), ?, ?, ?, ?, ?, ?)`

func (s *Store) Decision(task string, d Decision) error {
	return s.write(func(tx *sql.Tx) error { return d.insert(tx, task) })
}

func GateDefinitionPass(l lang.Language, digest string) (situation, choice string) {
	return l.Say("검사 정의 확인"), l.Say("통과 %s", digest)
}

func (s *Store) GateDefinitionPassed(repo, digest string) (bool, error) {
	// A translation change can only miss an old pass and safely rerun the checks.
	for _, l := range lang.Languages() {
		situation, choice := GateDefinitionPass(l, digest)
		var passed bool
		err := s.db.QueryRow(`SELECT EXISTS(
			SELECT 1 FROM tasks t JOIN decisions d ON d.task_id=t.id
			WHERE t.repo=? AND d.kind='decision' AND d.actor='harness' AND d.situation=? AND d.choice=?
		)`, repo, situation, choice).Scan(&passed)
		if err != nil || passed {
			return passed, err
		}
	}
	return false, nil
}

// insert records the decision. Applying changes or stopping is news for the conversations of its Task to report. Without any it waits
// for the person to look, unless the person stopped the Task and knows.
func (d Decision) insert(tx *sql.Tx, task string) error {
	canceled, ends := d.Kind == "stop" && d.Choice == "canceled", d.Kind == "landing" || d.Kind == "stop"
	var conversations []string
	if ends {
		var err error
		if conversations, err = readRows(tx, `SELECT id FROM conversations
 WHERE (task_id=?1 OR id=(SELECT origin_conversation FROM tasks WHERE id=?1)) AND id`+notOnSide, func(r *sql.Rows, id *string) error {
			return r.Scan(id)
		}, task); err != nil {
			return err
		}
	}
	notified, err := d.quiet(tx, task)
	if err != nil {
		return err
	}
	notified = notified || !ends || canceled || len(conversations) > 0
	if err := changedOne(tx.Exec(insertDecision, task, d.Kind, d.Round, d.Actor, d.Situation, d.Choice, d.Reason, d.RecordedAt, notified)); err != nil {
		return err
	}
	summary := d.Situation + " → " + d.ChoiceAfterSituation()
	if canceled {
		summary = lang.Say("멈춤")
	} else if d.Actor == "provider" {
		summary = d.Reason + " → " + ChoiceText(d.Kind, d.Choice)
	}
	if err := harnessEvent(tx, task, d.Round, "", "decision", summary); err != nil {
		return err
	}
	for _, id := range conversations {
		if err := d.recordTaskNotice(tx, id, task); err != nil {
			return err
		}
	}
	return nil
}

// quiet tells that a Task which a schedule began had nothing to change. Nobody is told of a turn like that.
func (d Decision) quiet(tx *sql.Tx, task string) (began bool, err error) {
	if d.Kind == "landing" {
		err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM schedule_runs s JOIN landings l ON s.item=l.task_id WHERE s.item=? AND l.complete AND l.push_result='unchanged')", task).Scan(&began)
	}
	return began, err
}

func (s *Store) Event(task string, round int, piece, role, kind, summary, transcript string, data any) error {
	if data != nil {
		data = jsonText{data}
	}
	return changedOne(s.exec(insertEvent, task, round, piece, role, kind, summary, transcript, stamp(), data))
}

// Usage records a Task session's answer. The session's first answer names its model, so it is also an event.
func (s *Store) Usage(task string, round int, piece, role string, sessionID int64, provider, model, account string, usage codex.Usage, meter any) error {
	return s.write(func(tx *sql.Tx) error {
		if err := changedOne(tx.Exec("UPDATE tasks SET meter=? WHERE id=?", jsonText{meter}, task)); err != nil {
			return err
		}
		if err := changedOne(insertUsage(tx.Exec, task, "", &round, piece, role, sessionID, provider, model, account, usage)); err != nil || sessionID == 0 {
			return err
		}
		var rows int
		if err := tx.QueryRow("SELECT count(*) FROM (SELECT 1 FROM usage WHERE session_id=? LIMIT 2)", sessionID).Scan(&rows); err != nil || rows > 1 {
			return err
		}
		return sessionEvent(tx, sessionID)
	})
}

// A row belongs to a task or a conversation; the other is left empty.
func insertUsage(exec func(string, ...any) (sql.Result, error), task, conversation string, round *int, piece, role string, sessionID int64, provider, model, account string, u codex.Usage) (sql.Result, error) {
	input, output := &u.Input, &u.Output
	if !u.Known.Input && u.Input == 0 {
		input = nil
	}
	if !u.Known.Output && u.Output == 0 {
		output = nil
	}
	var cached, written *int
	if u.Known.CachedInput {
		cached = &u.CachedInput
	}
	if u.Known.CacheWrite {
		written = &u.CacheWrite
	}
	return exec(`INSERT INTO usage(task_id,conversation_id,round,piece_id,role,session_id,provider,model,account,input,cached_input,cache_write,output,recorded_at,host_cli)
		VALUES(NULLIF(?,''), NULLIF(?,''), ?, NULLIF(?,''), ?, NULLIF(?,0), ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		task, conversation, round, piece, role, sessionID, provider, model, account, input, cached, written, output, stamp(), u.HostCLI || provider == "claude-cli")
}

func (s *Store) SaveMeter(id string, meter any) error {
	return changedOne(s.exec("UPDATE tasks SET meter=? WHERE id=?", jsonText{meter}, id))
}

func (s *Store) ChangeLimits(id string, spec, meter any, reason string) error {
	return s.write(func(tx *sql.Tx) error {
		if err := changedOne(tx.Exec("UPDATE tasks SET spec=?,meter=? WHERE id=?", jsonText{spec}, jsonText{meter}, id)); err != nil {
			return err
		}
		d := Decision{Kind: "decision", Actor: "user", Situation: lang.Say("Task 상한 변경"), Choice: reason, Reason: lang.Say("누적 사용량 유지"), RecordedAt: stamp()}
		return d.insert(tx, id)
	})
}

// Terminal usage loss and removal of the unresolved call must survive together,
// even if the process dies before the normal stop notification.
func (s *Store) UnknownUsage(id string, meter any) error {
	return changedOne(s.exec("UPDATE tasks SET meter=?,end_reason='usage_unknown',status='stopped' WHERE id=?", jsonText{meter}, id))
}
