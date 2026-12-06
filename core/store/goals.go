package store

import (
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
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

func (s *Store) StartGoal(id, repo, base, dir, ref, workspace string, spec any) error {
	return changedOne(s.db.Exec(`INSERT INTO goals(id, repo, base, spec, run_dir, snapshot_ref, workspace, status)
		VALUES(?, ?, ?, ?, ?, ?, ?, 'running')`, id, repo, base, jsonText{spec}, dir, ref, workspace))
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

type WheelResult struct {
	Snapshot, Stage string
	Verdict         any
	Project         string
	PairMetrics     any
	Facts           any
	Interpretation  string
	Decision        *Decision
}

func (s *Store) LatestPairMetrics(project string) ([]byte, error) {
	var data []byte
	err := s.db.QueryRow("SELECT metrics FROM pair_metrics WHERE project=? ORDER BY rowid DESC LIMIT 1", project).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return data, err
}

func (s *Store) FinishWheel(goal string, wheel int, result WheelResult) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := stamp()
	if _, err := tx.Exec(`INSERT INTO verdicts(goal_id, wheel, snapshot, verdict, recorded_at) VALUES(?, ?, ?, ?, ?)`,
		goal, wheel, result.Snapshot, jsonText{result.Verdict}, now); err != nil {
		return err
	}
	if err := changedOne(tx.Exec(`UPDATE wheels SET ended_at=?, candidate_snapshot=?, verdict=?, intervention_stage=NULLIF(?, '')
		WHERE goal_id=? AND number=?`, now, result.Snapshot, jsonText{result.Verdict}, result.Stage, goal, wheel)); err != nil {
		return err
	}
	if result.PairMetrics != nil {
		if _, err := tx.Exec("INSERT INTO pair_metrics(project, goal_id, metrics, recorded_at) VALUES(?, ?, ?, ?)",
			result.Project, goal, jsonText{result.PairMetrics}, now); err != nil {
			return err
		}
	}
	if d := result.Decision; d != nil {
		if err := changedOne(tx.Exec(insertDecision, d.values(goal)...)); err != nil {
			return err
		}
	}
	if err := changedOne(tx.Exec(upsertHandoff, goal, wheel, jsonText{result.Facts}, result.Interpretation)); err != nil {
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

type Pin struct {
	Command  string
	Hashes   map[string]string
	Decision Decision
}

func (s *Store) FinishPiece(goal, id, status, end string, report any, pin *Pin) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if pin != nil {
		if err := changedOne(tx.Exec("INSERT INTO acceptance(goal_id,command,file_hashes,snapshot,pinned_at) VALUES(?,?,?,?,?)", goal, pin.Command, jsonText{pin.Hashes}, end, stamp())); err != nil {
			return err
		}
		if err := changedOne(tx.Exec(insertDecision, pin.Decision.values(goal)...)); err != nil {
			return err
		}
	}
	if err := changedOne(tx.Exec(`UPDATE pieces SET status=?, end_snapshot=?, report=?, finished_order=(SELECT coalesce(max(finished_order),0)+1 FROM pieces WHERE goal_id=?) WHERE goal_id=? AND id=?`, status, end, jsonText{report}, goal, goal, id)); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) StartSession(goal string, wheel int, piece, role, dir string) (Checkpoint, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Checkpoint{}, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`INSERT INTO sessions(goal_id,wheel,piece_id,role,started_at,checkpoint_path)
		VALUES(?,NULLIF(?,0),NULLIF(?,''),?,?,'')`, goal, wheel, piece, role, stamp())
	if err != nil {
		return Checkpoint{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Checkpoint{}, err
	}
	c := Checkpoint{ID: id, Path: filepath.Join(dir, fmt.Sprintf("transcript-%s-%03d.jsonl", role, id))}
	if err := changedOne(tx.Exec("UPDATE sessions SET checkpoint_path=? WHERE id=?", c.Path, id)); err != nil {
		return c, err
	}
	return c, tx.Commit()
}

func (s *Store) EndSession(id int64, reason string) error {
	return changedOne(s.db.Exec(`UPDATE sessions SET ended_at=?, end_reason=? WHERE id=?`, stamp(), reason, id))
}
