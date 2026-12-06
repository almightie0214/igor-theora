package store

const upsertHandoff = `INSERT INTO handoffs(task_id, round, facts, interpretation) VALUES(?, ?, ?, ?)
	ON CONFLICT(task_id, round) DO UPDATE SET facts=excluded.facts, interpretation=excluded.interpretation`

func (s *Store) Handoff(task string, round int, facts any, interpretation string) error {
	return changedOne(s.db.Exec(upsertHandoff, task, round, jsonText{facts}, interpretation))
}

type Decision struct {
	Round                                        int
	RecordedAt, Actor, Situation, Choice, Reason string
}

const insertDecision = `INSERT INTO decisions(task_id, round, actor, situation, choice, reason, recorded_at, notified)
	VALUES(?, NULLIF(?, 0), ?, ?, ?, ?, ?, 0)`

func (d Decision) values(task string) []any {
	return []any{task, d.Round, d.Actor, d.Situation, d.Choice, d.Reason, d.RecordedAt}
}

func (s *Store) Decision(task string, d Decision) error {
	return changedOne(s.db.Exec(insertDecision, d.values(task)...))
}

func (s *Store) Event(task string, round int, piece, role, kind, summary, transcript string) error {
	return changedOne(s.db.Exec(`INSERT INTO events(task_id, round, piece_id, role, kind, summary, transcript_path, recorded_at, sequence)
		SELECT ?, NULLIF(?, 0), NULLIF(?, ''), ?, ?, ?, NULLIF(?, ''), ?, coalesce(max(sequence), 0)+1
		FROM events WHERE task_id=?`, task, round, piece, role, kind, summary, transcript, stamp(), task))
}

func (s *Store) Usage(task string, round int, piece, role, provider, model, account string, tokens int) error {
	return changedOne(s.db.Exec(`INSERT INTO usage(task_id, round, piece_id, role, provider, model, account, tokens, recorded_at)
		VALUES(?, NULLIF(?, 0), NULLIF(?, ''), ?, ?, ?, ?, ?, ?)`, task, round, piece, role, provider, model, account, tokens, stamp()))
}
