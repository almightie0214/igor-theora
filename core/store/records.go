package store

const upsertHandoff = `INSERT INTO handoffs(goal_id, wheel, facts, interpretation) VALUES(?, ?, ?, ?)
	ON CONFLICT(goal_id, wheel) DO UPDATE SET facts=excluded.facts, interpretation=excluded.interpretation`

func (s *Store) Handoff(goal string, wheel int, facts any, interpretation string) error {
	return changedOne(s.db.Exec(upsertHandoff, goal, wheel, jsonText{facts}, interpretation))
}

type Decision struct {
	Wheel                                        int
	RecordedAt, Actor, Situation, Choice, Reason string
}

const insertDecision = `INSERT INTO decisions(goal_id, wheel, actor, situation, choice, reason, recorded_at, notified)
	VALUES(?, NULLIF(?, 0), ?, ?, ?, ?, ?, 0)`

func (d Decision) values(goal string) []any {
	return []any{goal, d.Wheel, d.Actor, d.Situation, d.Choice, d.Reason, d.RecordedAt}
}

func (s *Store) Decision(goal string, d Decision) error {
	return changedOne(s.db.Exec(insertDecision, d.values(goal)...))
}

func (s *Store) Event(goal string, wheel int, piece, role, kind, summary, transcript string) error {
	return changedOne(s.db.Exec(`INSERT INTO events(goal_id, wheel, piece_id, role, kind, summary, transcript_path, recorded_at, sequence)
		SELECT ?, NULLIF(?, 0), NULLIF(?, ''), ?, ?, ?, NULLIF(?, ''), ?, coalesce(max(sequence), 0)+1
		FROM events WHERE goal_id=?`, goal, wheel, piece, role, kind, summary, transcript, stamp(), goal))
}

func (s *Store) Usage(goal string, wheel int, piece, role, provider, model, account string, tokens int) error {
	return changedOne(s.db.Exec(`INSERT INTO usage(goal_id, wheel, piece_id, role, provider, model, account, tokens, recorded_at)
		VALUES(?, NULLIF(?, 0), NULLIF(?, ''), ?, ?, ?, ?, ?, ?)`, goal, wheel, piece, role, provider, model, account, tokens, stamp()))
}

func (s *Store) PinAcceptance(goal, command string, hashes map[string]string, snapshot string) error {
	return changedOne(s.db.Exec(`INSERT INTO acceptance(goal_id, command, file_hashes, snapshot, pinned_at) VALUES(?, ?, ?, ?, ?)`,
		goal, command, jsonText{hashes}, snapshot, stamp()))
}
