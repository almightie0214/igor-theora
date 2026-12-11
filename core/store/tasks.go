package store

import (
	"cmp"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
)

// Bind JSON as SQLite TEXT. Marshal failures propagate through Exec.
type jsonText struct{ value any }

func (j jsonText) Value() (driver.Value, error) {
	b, err := json.Marshal(j.value)
	return string(b), err
}

// The fixed-width fraction keeps SQLite TEXT order chronological.
const stampLayout = "2006-01-02T15:04:05.000000000Z"

func stamp() string { return time.Now().UTC().Format(stampLayout) }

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

func (s *Store) RegisterRun(id, dir, ref, workspace string) error {
	return s.updateStatus(id, "", "running", "UPDATE tasks SET run_dir=?,snapshot_ref=?,workspace=?,status='running',end_reason=NULL WHERE id=? AND run_dir IS NULL", dir, ref, workspace, id)
}

type StopRequest struct {
	By    string `json:"by"`
	Where string `json:"where"`
	Why   string `json:"why"`
	At    string `json:"at"`
}

func (r StopRequest) Error() string { return r.Where + " — " + r.Why }

func (s *Store) RequestStop(id string, req StopRequest) (bool, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	event, err := fileio.OpenEventSender(s.home, "stop", id)
	if err != nil || event == nil {
		return false, err
	}
	defer event.Close()
	req.At = stamp()
	if err := changedOne(tx.Exec("UPDATE tasks SET stop_request=coalesce(stop_request,?) WHERE id=?", jsonText{req}, id)); err != nil {
		return false, err
	}
	if err := s.commit(tx); err != nil {
		return false, err
	}
	err = event.Signal()
	return err == nil, err
}

func (s *Store) StopCause(id string) error {
	var data []byte
	if err := s.db.QueryRow("SELECT stop_request FROM tasks WHERE id=?", id).Scan(&data); err != nil {
		return err
	}
	var req StopRequest
	if err := json.Unmarshal(data, &req); err != nil {
		return err
	}
	return req
}

func (s *Store) StopTask(id, reason, detail, providerDetail string, cause error) error {
	var roundErr error
	err := s.write(func(tx *sql.Tx) error {
		_, roundErr = tx.Exec("UPDATE rounds SET ended_at=? WHERE task_id=? AND ended_at IS NULL", stamp(), id)
		if roundErr != nil {
			reason = "error"
			detail = errors.Join(errors.New(detail), roundErr).Error()
		}
		if err := changedOne(tx.Exec("UPDATE tasks SET "+clearStage+",status='stopped',stop_request=NULL,end_reason=? WHERE id=?", reason, id)); err != nil {
			return err
		}
		if reason != "passed" {
			d := Decision{Kind: "stop", Actor: "harness", Situation: "Task 끝남", Choice: reason, Reason: detail, RecordedAt: stamp()}
			if reason == "canceled" && cause != nil {
				d.Reason = cause.Error()
				if req, ok := errors.AsType[StopRequest](cause); ok {
					d.Actor, d.Situation, d.Reason = req.By, req.Where, req.Why
					d.RecordedAt = cmp.Or(req.At, d.RecordedAt)
				}
			} else if providerDetail != "" {
				d.Actor, d.Situation = "provider", providerDetail
			}
			if err := tx.QueryRow("SELECT coalesce(max(number),0) FROM rounds WHERE task_id=?", id).Scan(&d.Round); err != nil {
				return err
			}
			if err := d.insert(tx, id); err != nil {
				return err
			}
		}
		return harnessEvent(tx, id, 0, "", "task_status", reason)
	})
	return errors.Join(roundErr, err)
}

func (s *Store) StartRound(task string, round int) error {
	return changedOne(s.exec(`INSERT INTO rounds(task_id, number, started_at) VALUES(?, ?, ?)`, task, round, stamp()))
}

type RoundResult struct {
	Snapshot, Stage string
	Verdict         any
	Project         string
	CheckTimes      any // replaces the project's previous pass so the next pass can compare
	Facts           any
	Interpretation  string
	Decision        *Decision
}

func (s *Store) LatestCheckTimes(project string) ([]byte, error) {
	var data []byte
	err := s.db.QueryRow("SELECT times FROM last_pass_check_times WHERE project=?", project).Scan(&data)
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
	if err := changedOne(tx.Exec(`UPDATE rounds SET ended_at=?, candidate_snapshot=?, verdict=?, intervention_stage=NULLIF(?, '')
		WHERE task_id=? AND number=?`, now, result.Snapshot, jsonText{result.Verdict}, result.Stage, task, round)); err != nil {
		return err
	}
	if result.CheckTimes != nil {
		if _, err := tx.Exec(`INSERT INTO last_pass_check_times(project, times, recorded_at) VALUES(?, ?, ?)
			ON CONFLICT(project) DO UPDATE SET times=excluded.times, recorded_at=excluded.recorded_at`,
			result.Project, jsonText{result.CheckTimes}, now); err != nil {
			return err
		}
	}
	if d := result.Decision; d != nil {
		if err := d.insert(tx, task); err != nil {
			return err
		}
	}
	if err := changedOne(tx.Exec(upsertHandoff, task, round, jsonText{result.Facts}, result.Interpretation)); err != nil {
		return err
	}
	if err := harnessEvent(tx, task, round, "", "round_end", result.Snapshot); err != nil {
		return err
	}
	return s.commit(tx)
}

func (s *Store) StartPiece(task, id, description string, acceptance bool, start string) error {
	return s.updateStatus(task, id, "running", `INSERT INTO pieces(task_id, id, description, acceptance, start_snapshot, status)
		VALUES(?, ?, ?, ?, ?, 'running')`, task, id, description, acceptance, start)
}

func (s *Store) PieceStatus(task, id, status string) error {
	return s.updateStatus(task, id, status, `UPDATE pieces SET status=? WHERE task_id=? AND id=?`, status, task, id)
}

type Pin struct {
	Command  string
	Hashes   map[string]string
	Decision Decision
}

func (pin *Pin) save(tx *sql.Tx, task, end string) error {
	return changedOne(tx.Exec("INSERT INTO acceptance(task_id,command,file_hashes,snapshot,pinned_at) VALUES(?,?,?,?,?)", task, pin.Command, jsonText{pin.Hashes}, end, stamp()))
}

func (s *Store) FinishPiece(task, id, status, end string, report any, pin *Pin) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if pin != nil {
		if err := pin.save(tx, task, end); err != nil {
			return err
		}
		if err := pin.Decision.insert(tx, task); err != nil {
			return err
		}
	}
	if err := changedOne(tx.Exec(`UPDATE pieces SET status=?, end_snapshot=?, report=? WHERE task_id=? AND id=?`, status, end, jsonText{report}, task, id)); err != nil {
		return err
	}
	if err := harnessEvent(tx, task, 0, id, "piece", status+" "+end); err != nil {
		return err
	}
	return s.commit(tx)
}

func (s *Store) StartSession(task, piece, role, dir string) (Checkpoint, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Checkpoint{}, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`INSERT INTO sessions(task_id,piece_id,role,started_at,checkpoint_path)
		VALUES(?,NULLIF(?,''),?,?,'')`, task, piece, role, stamp())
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
	if err := sessionEvent(tx, id, "시작"); err != nil {
		return c, err
	}
	return c, s.commit(tx)
}

func (s *Store) EndSession(id int64, reason string) error {
	return s.write(func(tx *sql.Tx) error {
		if err := changedOne(tx.Exec(`UPDATE sessions SET ended_at=?, end_reason=? WHERE id=?`, stamp(), reason, id)); err != nil {
			return err
		}
		return sessionEvent(tx, id, "끝 "+reason)
	})
}

// sessionEvent records a session's change among its Task's events, which the console streams.
func sessionEvent(tx *sql.Tx, id int64, change string) error {
	var task, piece, role string
	if err := tx.QueryRow("SELECT task_id,coalesce(piece_id,''),role FROM sessions WHERE id=?", id).Scan(&task, &piece, &role); err != nil {
		return err
	}
	return harnessEvent(tx, task, 0, piece, "session", role+" "+change)
}
