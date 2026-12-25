package store

import (
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/almightie0214/igor-theora/core/lang"
)

type TaskRun struct {
	Landed                                             bool
	Pending                                            bool
	Meter, Review                                      json.RawMessage
	Status, Dir, Ref, Workspace, EndReason, SpecNotice string
	Spec, Checkout                                     json.RawMessage
}

// Finished reports why this Task can no longer be changed or resumed.
func (g *TaskRun) Finished(id string) error {
	switch g.EndReason {
	case "passed":
		return lang.Errorf("이미 착륙한 Task: %s", id)
	case "discarded", "usage_unknown":
		return lang.Errorf("다시 실행할 수 없는 Task %s (%s)", id, g.EndReason)
	case "no_progress":
		return lang.Errorf("무진전으로 끝난 Task: %s", id)
	}
	return nil
}

func (s *Store) TaskRun(id string) (*TaskRun, error) {
	// A spec update may have checked liveness just before this run started.
	// Wait for its SQLite writer reservation before selecting the run input.
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	task, err := readTaskRun(tx, id)
	if err != nil {
		return nil, err
	}
	return task, tx.Commit()
}

func readTaskRun(tx *sql.Tx, id string) (*TaskRun, error) {
	var g TaskRun
	var spec, checkout []byte
	err := tx.QueryRow(`SELECT tasks.status,coalesce(run_dir,''),coalesce(snapshot_ref,''),coalesce(workspace,''),coalesce(end_reason,''),spec,checkout,spec_notice,CAST(meter AS BLOB),CAST(review AS BLOB),landing_pending,EXISTS(SELECT 1 FROM landings WHERE task_id=tasks.id AND complete=1) FROM tasks JOIN item_lifetimes USING(id) WHERE id=?`, id).
		Scan(&g.Status, &g.Dir, &g.Ref, &g.Workspace, &g.EndReason, &spec, &checkout, &g.SpecNotice, &g.Meter, &g.Review, &g.Pending, &g.Landed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	g.Spec, g.Checkout = spec, checkout
	return &g, err
}

func (s *Store) SaveCheckout(id string, checkout any) error {
	return changedOne(s.exec("UPDATE tasks SET checkout=? WHERE id=?", jsonText{checkout}, id))
}

func (s *Store) ResumeTask(id, workspace string, reset Decision) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := changedOne(tx.Exec("UPDATE tasks SET "+clearStage+",status='running',end_reason=CASE WHEN end_reason='usage_unknown' THEN end_reason END,workspace=? WHERE id=?", workspace, id)); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE rounds SET ended_at=NULL WHERE task_id=? AND verdict IS NULL", id); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE sessions SET ended_at=?,end_reason='interrupted' WHERE task_id=? AND ended_at IS NULL", stamp(), id); err != nil {
		return err
	}
	if err := reset.insert(tx, id); err != nil {
		return err
	}
	if err := harnessEvent(tx, id, reset.Round, "", "task_status", "running"); err != nil {
		return err
	}
	return s.commit(tx)
}

type History struct {
	Round          int
	Judged         bool
	Facts          json.RawMessage
	Interpretation string
	Decisions      []Decision
	Pieces         []SavedPiece
	Orchestrators  []Checkpoint
}

type SavedPiece struct {
	ID, Description, Status, Start string
	Rounds                         []int
	Report, Commands               []byte
	Tokens                         int
}

func (s *Store) History(task string) (History, error) {
	var h History
	err := s.db.QueryRow(`SELECT number,verdict IS NOT NULL FROM rounds WHERE task_id=? ORDER BY number DESC LIMIT 1`, task).Scan(&h.Round, &h.Judged)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return h, err
	}
	var facts []byte
	err = s.db.QueryRow(`SELECT facts,interpretation FROM handoffs WHERE task_id=?`, task).Scan(&facts, &h.Interpretation)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return h, err
	}
	h.Facts = facts
	h.Decisions, err = readRows(s.db, `SELECT kind,coalesce(round,0),recorded_at,actor,situation,choice,reason FROM decisions WHERE task_id=? ORDER BY rowid`, func(row *sql.Rows, d *Decision) error {
		return row.Scan(&d.Kind, &d.Round, &d.RecordedAt, &d.Actor, &d.Situation, &d.Choice, &d.Reason)
	}, task)
	if err != nil {
		return h, err
	}
	h.Orchestrators, err = readRows(s.db, `SELECT checkpoint_path,`+sessionRequested+` FROM sessions s WHERE task_id=? AND role='orchestrator' ORDER BY id`, func(row *sql.Rows, c *Checkpoint) error {
		return row.Scan(&c.Path, &c.Requested)
	}, task)
	if err != nil {
		return h, err
	}
	h.Pieces, err = readRows(s.db, `SELECT id,`+pieceRounds+`,description,status,start_snapshot,report,commands,
		(SELECT coalesce(sum(input+output),0) FROM usage u WHERE u.task_id=p.task_id AND u.piece_id=p.id AND u.role='implementer')
		FROM pieces p WHERE task_id=? ORDER BY rowid`, func(row *sql.Rows, p *SavedPiece) error {
		var rounds []byte
		if err := row.Scan(&p.ID, &rounds, &p.Description, &p.Status, &p.Start, &p.Report, &p.Commands, &p.Tokens); err != nil {
			return err
		}
		return json.Unmarshal(rounds, &p.Rounds)
	}, task)
	return h, err
}

type queryer interface {
	Query(string, ...any) (*sql.Rows, error)
}

func readRows[T any](db queryer, query string, scan func(*sql.Rows, *T) error, args ...any) ([]T, error) {
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []T{}
	for rows.Next() {
		var v T
		if err := scan(rows, &v); err != nil {
			return nil, err
		}
		values = append(values, v)
	}
	return values, rows.Err()
}

type Checkpoint struct {
	ID           int64
	Path, Reason string
	Requested    bool
}

const sessionRequested = `EXISTS(SELECT 1 FROM events WHERE task_id=s.task_id AND transcript_path=s.checkpoint_path AND kind='model_request')`

func (s *Store) LastSession(task, piece, role string) (Checkpoint, error) {
	var c Checkpoint
	err := s.db.QueryRow(`SELECT id,checkpoint_path,coalesce(end_reason,''),`+sessionRequested+`
		FROM sessions s WHERE task_id=? AND coalesce(piece_id,'')=? AND role=? ORDER BY id DESC LIMIT 1`, task, piece, role).Scan(&c.ID, &c.Path, &c.Reason, &c.Requested)
	if errors.Is(err, sql.ErrNoRows) {
		return c, nil
	}
	return c, err
}
func (s *Store) ReopenSession(id int64) error {
	return s.write(func(tx *sql.Tx) error {
		if err := changedOne(tx.Exec("UPDATE sessions SET ended_at=NULL,end_reason=NULL WHERE id=?", id)); err != nil {
			return err
		}
		return sessionEvent(tx, id)
	})
}

func (s *Store) RestartPiece(task, id string) error {
	return s.updateStatus(task, id, "running", "UPDATE pieces SET status='running',end_snapshot=NULL WHERE task_id=? AND id=?", task, id)
}
func (s *Store) PieceCommands(task, id string, commands any) error {
	return changedOne(s.exec("UPDATE pieces SET commands=? WHERE task_id=? AND id=?", jsonText{commands}, task, id))
}

func (s *Store) SpecNotified(task string) error {
	return changedOne(s.exec("UPDATE tasks SET spec_notice='' WHERE id=?", task))
}

// SavePieceReview stores the review and its next runnable state together.
func (s *Store) SavePieceReview(task, id, status string, report any) error {
	return s.updateStatus(task, id, status, `UPDATE pieces SET status=?,end_snapshot=CASE WHEN ?='running' THEN NULL ELSE end_snapshot END,report=? WHERE task_id=? AND id=?`,
		status, status, jsonText{report}, task, id)
}

func (t *TaskRun) protected() bool { return t.Pending || t.Landed || string(t.Review) != "{}" }
