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
		return errors.New("expected to write exactly one Task record")
	}
	return err
}

func (s *Store) StartTask(id, repo, base, dir, ref, workspace string, spec any) error {
	return changedOne(s.db.Exec(`INSERT INTO tasks(id, repo, base, spec, run_dir, snapshot_ref, workspace, status)
		VALUES(?, ?, ?, ?, ?, ?, ?, 'running')`, id, repo, base, jsonText{spec}, dir, ref, workspace))
}

func (s *Store) StopTask(id, reason string) error {
	_, err := s.db.Exec(`UPDATE rounds SET ended_at=? WHERE task_id=? AND ended_at IS NULL`, stamp(), id)
	if err != nil {
		reason = "error"
	}
	// A failed round write must still stop the Task if its row is writable.
	return errors.Join(err, changedOne(s.db.Exec(`UPDATE tasks SET status='stopped', end_reason=? WHERE id=?`, reason, id)))
}

func (s *Store) StartRound(task string, round int) error {
	return changedOne(s.db.Exec(`INSERT INTO rounds(task_id, number, started_at) VALUES(?, ?, ?)`, task, round, stamp()))
}

type RoundResult struct {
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

func (s *Store) FinishRound(task string, round int, result RoundResult) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := stamp()
	if _, err := tx.Exec(`INSERT INTO verdicts(task_id, round, snapshot, verdict, recorded_at) VALUES(?, ?, ?, ?, ?)`,
		task, round, result.Snapshot, jsonText{result.Verdict}, now); err != nil {
		return err
	}
	if err := changedOne(tx.Exec(`UPDATE rounds SET ended_at=?, candidate_snapshot=?, verdict=?, intervention_stage=NULLIF(?, '')
		WHERE task_id=? AND number=?`, now, result.Snapshot, jsonText{result.Verdict}, result.Stage, task, round)); err != nil {
		return err
	}
	if result.PairMetrics != nil {
		if _, err := tx.Exec("INSERT INTO pair_metrics(project, task_id, metrics, recorded_at) VALUES(?, ?, ?, ?)",
			result.Project, task, jsonText{result.PairMetrics}, now); err != nil {
			return err
		}
	}
	if d := result.Decision; d != nil {
		if err := changedOne(tx.Exec(insertDecision, d.values(task)...)); err != nil {
			return err
		}
	}
	if err := changedOne(tx.Exec(upsertHandoff, task, round, jsonText{result.Facts}, result.Interpretation)); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) StartPiece(task string, round int, id, description string, acceptance bool, start string) error {
	return changedOne(s.db.Exec(`INSERT INTO pieces(task_id, round, id, description, acceptance, start_snapshot, status)
		VALUES(?, ?, ?, ?, ?, ?, 'running')`, task, round, id, description, acceptance, start))
}

func (s *Store) PieceStatus(task, id, status string) error {
	return changedOne(s.db.Exec(`UPDATE pieces SET status=? WHERE task_id=? AND id=?`, status, task, id))
}

type Pin struct {
	Command  string
	Hashes   map[string]string
	Decision Decision
}

func (s *Store) FinishPiece(task, id, status, end string, report any, pin *Pin) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if pin != nil {
		if err := changedOne(tx.Exec("INSERT INTO acceptance(task_id,command,file_hashes,snapshot,pinned_at) VALUES(?,?,?,?,?)", task, pin.Command, jsonText{pin.Hashes}, end, stamp())); err != nil {
			return err
		}
		if err := changedOne(tx.Exec(insertDecision, pin.Decision.values(task)...)); err != nil {
			return err
		}
	}
	if err := changedOne(tx.Exec(`UPDATE pieces SET status=?, end_snapshot=?, report=? WHERE task_id=? AND id=?`, status, end, jsonText{report}, task, id)); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) StartSession(task string, round int, piece, role, dir string) (Checkpoint, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Checkpoint{}, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`INSERT INTO sessions(task_id,round,piece_id,role,started_at,checkpoint_path)
		VALUES(?,NULLIF(?,0),NULLIF(?,''),?,?,'')`, task, round, piece, role, stamp())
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
