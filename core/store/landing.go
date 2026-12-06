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

func (s *Store) Landing(goal, repo, base string, wheel int) (Landing, error) {
	var l Landing
	err := s.db.QueryRow("SELECT complete,commit_hash,push_result,worktree_action,coalesce(backup_snapshot,'') FROM landings WHERE goal_id=? AND repository=? AND base_branch=? AND wheel=?", goal, repo, base, wheel).Scan(&l.Complete, &l.Commit, &l.Push, &l.Worktree, &l.Backup)
	if errors.Is(err, sql.ErrNoRows) {
		return l, nil
	}
	return l, err
}

func (s *Store) SaveLanding(goal, repo, base string, wheel int, l Landing, d *Decision) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = changedOne(tx.Exec(`INSERT INTO landings(goal_id,repository,complete,base_branch,wheel,commit_hash,push_result,worktree_action,backup_snapshot,recorded_at)
 VALUES(?,?,?,?,?,?,?,?,NULLIF(?,''),?) ON CONFLICT(goal_id) DO UPDATE SET repository=excluded.repository,complete=excluded.complete,wheel=excluded.wheel,base_branch=excluded.base_branch,commit_hash=excluded.commit_hash,push_result=excluded.push_result,worktree_action=excluded.worktree_action,backup_snapshot=excluded.backup_snapshot,recorded_at=excluded.recorded_at`, goal, repo, l.Complete, base, wheel, l.Commit, l.Push, l.Worktree, l.Backup, stamp())); err != nil {
		return err
	}
	if d != nil {
		if err = changedOne(tx.Exec(insertDecision, d.values(goal)...)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) GoalStatus(goal, status string) error {
	return changedOne(s.db.Exec("UPDATE goals SET status=? WHERE id=?", status, goal))
}
