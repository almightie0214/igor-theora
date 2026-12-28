package store

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
)

type Target struct {
	AddressHash string `json:"address_hash"`
	Ref         string `json:"ref"`
	Expected    string `json:"expected"`
	Local       string `json:"local"`
}

// Unchanged is the push of a Task whose result is what the branch already holds: it has no commit either.
const Unchanged = "unchanged"

type Landing struct {
	Target   Target `json:"targets"`
	Complete bool   `json:"-"`
	Commit   string `json:"commit,omitempty"`
	Push     string `json:"push,omitempty"`
	Worktree string `json:"worktree,omitempty"`
	Backup   string `json:"backup,omitempty"`
}

// Summary names each landing step once and leaves out steps with no value.
func (l Landing) Summary() string {
	if l.Push == Unchanged {
		return lang.Say("바꿀 것이 없었음")
	}
	push := map[string]string{"pushed": lang.Say("성공"), "no_origin": lang.Say("origin 없음")}[l.Push]
	parts := []string{lang.Say("commit %s, %s", l.Commit, lang.Say("push %s", cmp.Or(push, StateText(l.Push))))}
	if l.Worktree != "" {
		parts = append(parts, lang.Say("실제 폴더 %s", l.Worktree))
	}
	if l.Backup != "" {
		parts = append(parts, lang.Say("백업 %s", l.Backup))
	}
	return strings.Join(parts, lang.Say(", "))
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
	var raw []byte
	err := db.QueryRow("SELECT targets,complete,commit_hash,push_result,worktree_action,coalesce(backup_snapshot,'') FROM landings WHERE "+where, args...).Scan(&raw, &l.Complete, &l.Commit, &l.Push, &l.Worktree, &l.Backup)
	if err == nil {
		err = json.Unmarshal(raw, &l.Target)
	}
	return l, err
}

func (s *Store) SaveLanding(task, repo, base string, round int, l Landing, d *Decision) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = changedOne(tx.Exec(`INSERT INTO landings(targets,task_id,repository,complete,base_branch,round,commit_hash,push_result,worktree_action,backup_snapshot,recorded_at)
 VALUES(?,?,?,?,?,?,?,?,?,NULLIF(?,''),?) ON CONFLICT(task_id) DO UPDATE SET targets=excluded.targets,repository=excluded.repository,complete=excluded.complete,round=excluded.round,base_branch=excluded.base_branch,commit_hash=excluded.commit_hash,push_result=excluded.push_result,worktree_action=excluded.worktree_action,backup_snapshot=excluded.backup_snapshot,recorded_at=excluded.recorded_at`, jsonText{l.Target}, task, repo, l.Complete, base, round, l.Commit, l.Push, l.Worktree, l.Backup, stamp())); err != nil {
		return err
	}
	pending := !l.Complete && l.Push != "rejected"
	if err = changedOne(tx.Exec("UPDATE item_lifetimes SET landing_pending=? WHERE id=? AND archived_at IS NULL", pending, task)); err != nil {
		return err
	}
	if l.Complete {
		if err = changedOne(tx.Exec("UPDATE tasks SET review='{}',end_reason=CASE WHEN end_reason='usage_unknown' THEN end_reason WHEN EXISTS(SELECT 1 FROM json_each(meter,'$.calls')) THEN 'usage_pending' ELSE 'passed' END WHERE id=?", task)); err != nil {
			return err
		}
	}
	if d != nil {
		if err = d.insert(tx, task); err != nil {
			return err
		}
	}
	if err := harnessEvent(tx, task, round, "", "landing", l.Commit+" "+StateText(l.Push)); err != nil {
		return err
	}
	return s.commit(tx)
}

func (s *Store) TaskStatus(task, status string) error {
	return s.updateStatus(task, "", status, "UPDATE tasks SET status=? WHERE id=?", status, task)
}

func (s *Store) SaveReview(id string, v any) error {
	return changedOne(s.exec("UPDATE tasks SET review=? WHERE id=?", jsonText{v}, id))
}

// Read only the immutable review inputs, without opening a run lock.
func (s *Store) ReviewData(id string) (string, []byte, error) {
	var dir string
	var data []byte
	var pending bool
	err := s.db.QueryRow("SELECT coalesce(run_dir,''),review,landing_pending FROM tasks JOIN item_lifetimes USING(id) WHERE id=?", id).Scan(&dir, &data, &pending)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, ErrTaskMissing
	}
	if err != nil {
		return "", nil, err
	}
	running, err := s.Running(id)
	if running || pending {
		return "", nil, lang.Errorf("실행 또는 반영 중인 Task입니다")
	}
	return dir, data, err
}

func (s *Store) CompletedLanding(id string) (Landing, error) {
	return readLanding(s.db, "task_id=? AND complete=1", id)
}
