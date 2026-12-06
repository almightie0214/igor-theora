package store

import (
	"database/sql"
	"encoding/json"
	"errors"
)

type GoalRun struct {
	Dir, Ref, Workspace, EndReason, SpecNotice string
	Spec, Checkout                             json.RawMessage
}

func (s *Store) GoalRun(id string) (*GoalRun, error) {
	var g GoalRun
	var spec, checkout []byte
	err := s.db.QueryRow(`SELECT run_dir,snapshot_ref,workspace,coalesce(end_reason,''),spec,checkout,spec_notice FROM goals WHERE id=?`, id).
		Scan(&g.Dir, &g.Ref, &g.Workspace, &g.EndReason, &spec, &checkout, &g.SpecNotice)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	g.Spec, g.Checkout = spec, checkout
	return &g, err
}

func (s *Store) SaveCheckout(id string, checkout any, decision *Decision) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := changedOne(tx.Exec("UPDATE goals SET checkout=? WHERE id=?", jsonText{checkout}, id)); err != nil {
		return err
	}
	if decision != nil {
		if err := changedOne(tx.Exec(insertDecision, decision.values(id)...)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) ResumeGoal(id, repo, base, workspace, notice string, spec any, reset Decision, change *Decision) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := changedOne(tx.Exec("UPDATE goals SET status='running',end_reason=NULL,workspace=?,repo=?,base=?,spec=?,spec_notice=? WHERE id=?", workspace, repo, base, jsonText{spec}, notice, id)); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE wheels SET ended_at=NULL WHERE goal_id=? AND verdict IS NULL", id); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE sessions SET ended_at=?,end_reason='interrupted' WHERE goal_id=? AND ended_at IS NULL", stamp(), id); err != nil {
		return err
	}
	if err := changedOne(tx.Exec(insertDecision, reset.values(id)...)); err != nil {
		return err
	}
	if change != nil {
		if _, err := tx.Exec("DELETE FROM acceptance WHERE goal_id=?", id); err != nil {
			return err
		}
		if err := changedOne(tx.Exec(insertDecision, change.values(id)...)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

type History struct {
	Wheel          int
	Judged         bool
	Facts          json.RawMessage
	Interpretation string
	Decisions      []Decision
	Pieces         []SavedPiece
	Command        string
	Hashes         json.RawMessage
}

type SavedPiece struct {
	ID, Description, Status, Start string
	Wheel                          int
	Acceptance, Delivered          bool
	Report, Commands               []byte
	Order                          int
	DeliveryPath                   string
	DeliveryOffset                 int64
	Tokens                         int
}

func (s *Store) History(goal string) (History, error) {
	var h History
	err := s.db.QueryRow(`SELECT number,verdict IS NOT NULL FROM wheels WHERE goal_id=? ORDER BY number DESC LIMIT 1`, goal).Scan(&h.Wheel, &h.Judged)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return h, err
	}
	var facts, hashes []byte
	err = s.db.QueryRow(`SELECT facts,interpretation FROM handoffs WHERE goal_id=? ORDER BY wheel DESC LIMIT 1`, goal).Scan(&facts, &h.Interpretation)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return h, err
	}
	err = s.db.QueryRow("SELECT command,file_hashes FROM acceptance WHERE goal_id=?", goal).Scan(&h.Command, &hashes)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return h, err
	}
	h.Facts, h.Hashes = facts, hashes
	h.Decisions, err = readRows(s.db, goal, `SELECT coalesce(wheel,0),recorded_at,actor,situation,choice,reason FROM decisions WHERE goal_id=? ORDER BY rowid`, func(row *sql.Rows, d *Decision) error {
		return row.Scan(&d.Wheel, &d.RecordedAt, &d.Actor, &d.Situation, &d.Choice, &d.Reason)
	})
	if err != nil {
		return h, err
	}
	h.Pieces, err = readRows(s.db, goal, `SELECT id,wheel,description,acceptance,status,start_snapshot,report,commands,coalesce(finished_order,0),delivered,coalesce(delivery_path,''),coalesce(delivery_offset,0),
		(SELECT coalesce(sum(tokens),0) FROM usage u WHERE u.goal_id=p.goal_id AND u.piece_id=p.id AND u.role='implementer')
		FROM pieces p WHERE goal_id=? ORDER BY rowid`, func(row *sql.Rows, p *SavedPiece) error {
		return row.Scan(&p.ID, &p.Wheel, &p.Description, &p.Acceptance, &p.Status, &p.Start, &p.Report, &p.Commands, &p.Order, &p.Delivered, &p.DeliveryPath, &p.DeliveryOffset, &p.Tokens)
	})
	return h, err
}

func readRows[T any](db *sql.DB, goal, query string, scan func(*sql.Rows, *T) error) ([]T, error) {
	rows, err := db.Query(query, goal)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var values []T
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

func (s *Store) LastSession(goal, piece, role string) (Checkpoint, error) {
	var c Checkpoint
	err := s.db.QueryRow(`SELECT id,checkpoint_path,coalesce(end_reason,''),
		EXISTS(SELECT 1 FROM events WHERE goal_id=s.goal_id AND transcript_path=s.checkpoint_path AND kind='model_request')
		FROM sessions s WHERE goal_id=? AND coalesce(piece_id,'')=? AND role=? ORDER BY id DESC LIMIT 1`, goal, piece, role).Scan(&c.ID, &c.Path, &c.Reason, &c.Requested)
	if errors.Is(err, sql.ErrNoRows) {
		return c, nil
	}
	return c, err
}
func (s *Store) ReopenSession(id int64) error {
	return changedOne(s.db.Exec("UPDATE sessions SET ended_at=NULL,end_reason=NULL WHERE id=?", id))
}
func (s *Store) Delivering(goal, id, path string, offset int64) error {
	return changedOne(s.db.Exec("UPDATE pieces SET delivery_path=?,delivery_offset=? WHERE goal_id=? AND id=?", path, offset, goal, id))
}
func (s *Store) Delivered(goal, id string) error {
	return changedOne(s.db.Exec("UPDATE pieces SET delivered=1,delivery_path=NULL,delivery_offset=NULL WHERE goal_id=? AND id=?", goal, id))
}

func (s *Store) RestartPiece(goal, id string) error {
	return changedOne(s.db.Exec("UPDATE pieces SET status='running',end_snapshot=NULL,report=NULL,finished_order=NULL WHERE goal_id=? AND id=?", goal, id))
}
func (s *Store) PieceCommands(goal, id string, commands any) error {
	return changedOne(s.db.Exec("UPDATE pieces SET commands=? WHERE goal_id=? AND id=?", jsonText{commands}, goal, id))
}

func (s *Store) SpecNotified(goal string) error {
	return changedOne(s.db.Exec("UPDATE goals SET spec_notice='' WHERE id=?", goal))
}
