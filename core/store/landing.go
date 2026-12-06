package store

import (
	"database/sql"
	"errors"
)

type Landing struct {
	Complete bool   `json:"-"`
	Commit   string `json:"commit,omitempty"`
	Push     string `json:"push,omitempty"`
	Worktree string `json:"worktree,omitempty"`
	Backup   string `json:"backup,omitempty"`
}

func (s *Store) Landing(task, repo, base string, round int) (Landing, error) {
	var l Landing
	err := s.db.QueryRow("SELECT complete,commit_hash,push_result,worktree_action,coalesce(backup_snapshot,'') FROM landings WHERE task_id=? AND repository=? AND base_branch=? AND round=?", task, repo, base, round).Scan(&l.Complete, &l.Commit, &l.Push, &l.Worktree, &l.Backup)
	if errors.Is(err, sql.ErrNoRows) {
		return l, nil
	}
	return l, err
}

func (s *Store) SaveLanding(task, repo, base string, round int, l Landing, d *Decision) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = changedOne(tx.Exec(`INSERT INTO landings(task_id,repository,complete,base_branch,round,commit_hash,push_result,worktree_action,backup_snapshot,recorded_at)
 VALUES(?,?,?,?,?,?,?,?,NULLIF(?,''),?) ON CONFLICT(task_id) DO UPDATE SET repository=excluded.repository,complete=excluded.complete,round=excluded.round,base_branch=excluded.base_branch,commit_hash=excluded.commit_hash,push_result=excluded.push_result,worktree_action=excluded.worktree_action,backup_snapshot=excluded.backup_snapshot,recorded_at=excluded.recorded_at`, task, repo, l.Complete, base, round, l.Commit, l.Push, l.Worktree, l.Backup, stamp())); err != nil {
		return err
	}
	if d != nil {
		if err = d.insert(tx, task); err != nil {
			return err
		}
	}
	if err := harnessEvent(tx, task, round, "", "landing", l.Commit+" "+l.Push); err != nil {
		return err
	}
	return s.commit(tx)
}

func (s *Store) TaskStatus(task, status string) error {
	return s.updateEvent(task, 0, "", "task_status", status, "UPDATE tasks SET status=? WHERE id=?", status, task)
}
