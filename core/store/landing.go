package store

import (
	"cmp"
	"database/sql"
	"errors"
	"strings"
)

type Landing struct {
	Complete bool   `json:"-"`
	Commit   string `json:"commit,omitempty"`
	Push     string `json:"push,omitempty"`
	Worktree string `json:"worktree,omitempty"`
	Backup   string `json:"backup,omitempty"`
}

// Summary names each landing step once and leaves out steps with no value.
func (l Landing) Summary() string {
	push := map[string]string{"pushed": "성공", "no_origin": "origin 없음"}[l.Push]
	parts := []string{"commit " + l.Commit, "push " + cmp.Or(push, l.Push)}
	if l.Worktree != "" {
		parts = append(parts, "실제 폴더 "+l.Worktree)
	}
	if l.Backup != "" {
		parts = append(parts, "백업 "+l.Backup)
	}
	return strings.Join(parts, ", ")
}

func (s *Store) Landing(task, repo, base string, round int) (Landing, error) {
	l, err := readLanding(s.db, "task_id=? AND repository=? AND base_branch=? AND round=?", task, repo, base, round)
	if errors.Is(err, sql.ErrNoRows) {
		return l, nil
	}
	return l, err
}

func readLanding(db interface{ QueryRow(string, ...any) *sql.Row }, where string, args ...any) (Landing, error) {
	var l Landing
	err := db.QueryRow("SELECT complete,commit_hash,push_result,worktree_action,coalesce(backup_snapshot,'') FROM landings WHERE "+where, args...).Scan(&l.Complete, &l.Commit, &l.Push, &l.Worktree, &l.Backup)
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
