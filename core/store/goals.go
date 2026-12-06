package store

import (
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"time"
)

// Bind JSON as SQLite TEXT. Marshal failures propagate through Exec.
type jsonText struct{ value any }

func (j jsonText) Value() (driver.Value, error) {
	b, err := json.Marshal(j.value)
	return string(b), err
}

func stamp() string { return time.Now().UTC().Format(time.RFC3339Nano) }

func changedOne(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		return errors.New("expected to write exactly one Goal record")
	}
	return err
}

func (s *Store) StartGoal(id, repo, base string, spec any) error {
	return changedOne(s.db.Exec(`INSERT INTO goals(id, repo, base, spec, status)
		VALUES(?, ?, ?, ?, 'running')`, id, repo, base, jsonText{spec}))
}

func (s *Store) StopGoal(id, reason string) error {
	_, err := s.db.Exec(`UPDATE wheels SET ended_at=? WHERE goal_id=? AND ended_at IS NULL`, stamp(), id)
	if err != nil {
		reason = "error"
	}
	// A failed wheel write must still stop the Goal if its row is writable.
	return errors.Join(err, changedOne(s.db.Exec(`UPDATE goals SET status='stopped', end_reason=? WHERE id=?`, reason, id)))
}

func (s *Store) StartWheel(goal string, wheel int) error {
	return changedOne(s.db.Exec(`INSERT INTO wheels(goal_id, number, started_at) VALUES(?, ?, ?)`, goal, wheel, stamp()))
}

func (s *Store) FinishWheel(goal string, wheel int, snapshot string, verdict any) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := stamp()
	if _, err := tx.Exec(`INSERT INTO verdicts(goal_id, wheel, snapshot, verdict, recorded_at) VALUES(?, ?, ?, ?, ?)`,
		goal, wheel, snapshot, jsonText{verdict}, now); err != nil {
		return err
	}
	if err := changedOne(tx.Exec(`UPDATE wheels SET ended_at=?, candidate_snapshot=?, verdict=?
		WHERE goal_id=? AND number=?`, now, snapshot, jsonText{verdict}, goal, wheel)); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) StartPiece(goal string, wheel int, id, description string, acceptance bool, start string) error {
	return changedOne(s.db.Exec(`INSERT INTO pieces(goal_id, wheel, id, description, acceptance, start_snapshot, status)
		VALUES(?, ?, ?, ?, ?, ?, 'running')`, goal, wheel, id, description, acceptance, start))
}

func (s *Store) PieceStatus(goal, id, status string) error {
	return changedOne(s.db.Exec(`UPDATE pieces SET status=? WHERE goal_id=? AND id=?`, status, goal, id))
}

func (s *Store) FinishPiece(goal, id, status, end string, report any) error {
	return changedOne(s.db.Exec(`UPDATE pieces SET status=?, end_snapshot=?, report=? WHERE goal_id=? AND id=?`,
		status, end, jsonText{report}, goal, id))
}

func (s *Store) StartSession(goal string, wheel int, piece, role string) (int64, error) {
	res, err := s.db.Exec(`INSERT INTO sessions(goal_id, wheel, piece_id, role, started_at)
		VALUES(?, NULLIF(?, 0), NULLIF(?, ''), ?, ?)`, goal, wheel, piece, role, stamp())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) EndSession(id int64, reason string) error {
	return changedOne(s.db.Exec(`UPDATE sessions SET ended_at=?, end_reason=? WHERE id=?`, stamp(), reason, id))
}
