package store

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
)

// ReserveRun covers both the launcher's pre-Start interval and the
// worker through its final database write. Check admission AFTER joining
// the active set so a concurrent shutdown cannot miss the new member.
func (s *Store) ReserveRun() (func() error, error) {
	leave, ok, err := fileio.TrySharedLockFile(filepath.Join(s.home, "data", "runs.lock"))
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrStopping
	}
	release, open, err := fileio.TrySharedLockFile(s.stopGate())
	if open {
		err = release()
	} else if err == nil {
		err = ErrStopping
	}
	if err != nil {
		return nil, errors.Join(err, leave())
	}
	return leave, nil
}

var ErrStopping = errors.New("앱을 끝내는 중입니다")

func (s *Store) stopGate() string { return filepath.Join(s.home, "data", "stopping.lock") }

func (s *Store) BlockRuns(ctx context.Context) (func() error, error) {
	return fileio.LockFile(ctx, s.stopGate(), true)
}

func (s *Store) StartTask(id string) (func() error, error) {
	leave, err := s.ReserveRun()
	if err != nil {
		return nil, err
	}
	release, err := s.startTask(id)
	if err != nil {
		return nil, errors.Join(err, leave())
	}
	return func() error { return errors.Join(release(), leave()) }, nil
}

func (s *Store) TaskIDs() ([]string, error) {
	return readRows(s.db, "SELECT id FROM tasks ORDER BY id", func(r *sql.Rows, id *string) error { return r.Scan(id) })
}

func (s *Store) startTask(id string) (func() error, error) {
	release, acquired, err := s.TryLockTask(id)
	if err != nil {
		return nil, err
	}
	if !acquired {
		return nil, fmt.Errorf("Task %s 잠금을 이미 사용 중입니다(실행, 보관 또는 정리)", id)
	}
	// Clear stale requests before this run opens its stop event.
	if _, err := s.exec("UPDATE tasks SET stop_request=NULL WHERE id=? AND stop_request IS NOT NULL", id); err != nil {
		return nil, errors.Join(err, release())
	}
	return release, nil
}

func (s *Store) TryLockTask(id string) (func() error, bool, error) {
	// The writer reservation keeps a new opener from racing the removal of the
	// old lock inode. Only an item with a live Task row may create that inode.
	tx, err := s.db.Begin()
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()
	var exists bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM tasks WHERE id=?)", id).Scan(&exists); err != nil {
		return nil, false, err
	}
	if !exists {
		return nil, false, fmt.Errorf("없는 Task: %s", id)
	}
	release, ok, err := fileio.TryLockFile(s.taskLockPath(id))
	if !ok {
		return nil, false, err
	}
	return func() error { return errors.Join(release(), s.CleanArchivedTaskLock(id)) }, true, nil
}

func (s *Store) taskLockPath(id string) string {
	name := fmt.Sprintf("%x.lock", sha256.Sum256([]byte(id)))
	return filepath.Join(s.home, "data", "task-locks", name)
}

func (s *Store) CleanArchivedTaskLock(id string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	return s.removeArchivedTaskLock(tx, id)
}

func (s *Store) removeArchivedTaskLock(tx *sql.Tx, id string) error {
	if !strings.HasPrefix(id, "T-") {
		return nil
	}
	var archived bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM item_lifetimes WHERE id=? AND archived_at IS NOT NULL)", id).Scan(&archived); err != nil {
		return err
	}
	if !archived {
		return nil
	}
	err := os.Remove(s.taskLockPath(id))
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	return errors.Join(err, fileio.RemoveEvent(s.home, "stop", id))
}

func (s *Store) Running(id string) (bool, error) {
	event, err := fileio.OpenEventSender(s.home, "stop", id)
	if err != nil || event == nil {
		return false, err
	}
	return true, event.Close()
}

func (s *Store) UpdateTask(id, repo, base string, spec any) (string, error) {
	data, err := json.Marshal(spec)
	if err != nil {
		return "", err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	running, err := s.Running(id)
	if err != nil {
		return "", err
	}
	if running {
		return "", fmt.Errorf("Task %s 이미 도는 중", id)
	}
	old, err := readTaskRun(tx, id)
	if err != nil {
		return "", err
	}
	if old == nil {
		return "", fmt.Errorf("없는 Task: %s", id)
	}
	if err := old.Finished(id); err != nil {
		return "", err
	}
	diffs, err := specChanges(old.Spec, data)
	if err != nil || diffs == "" {
		return "변경 없음", err
	}
	var notice string
	if old.Status != "waiting" {
		change := Decision{Kind: "decision", Actor: "harness", Situation: "Task 명세 변경", Choice: diffs, Reason: "새 명세를 적용하고 인수 테스트 고정을 풀었음", RecordedAt: stamp()}
		if err := recordSpecChange(tx, id, change); err != nil {
			return "", err
		}
		notice = "\n" + change.Choice + "\n" + change.Reason
	}
	if err := changedOne(tx.Exec("UPDATE tasks SET repo=?,base=?,spec=?,spec_notice=spec_notice||? WHERE id=?", repo, base, string(data), notice, id)); err != nil {
		return "", err
	}
	if err := harnessEvent(tx, id, 0, "", "task_status", "명세를 바꿈"); err != nil {
		return "", err
	}
	return "명세를 바꿈", s.commit(tx)
}

func (s *Store) AddTask(repo, base string, spec any) (string, error) {
	var id string
	err := s.write(func(tx *sql.Tx) error {
		var err error
		id, err = addTask(tx, repo, base, spec, "", nil)
		return err
	})
	return id, err
}

func addTask(tx *sql.Tx, repo, base string, spec any, conversation string, words []int) (string, error) {
	id, err := nextItem(tx, "T-", stamp())
	if err != nil {
		return "", err
	}
	_, err = tx.Exec(`INSERT INTO tasks(id,repo,base,spec,status,origin_conversation,origin_words)
	VALUES(?,?,?,?,'waiting',nullif(?,''),nullif(?,'null'))`, id, repo, base, jsonText{spec}, conversation, jsonText{words})
	if err != nil {
		return "", err
	}
	if err := harnessEvent(tx, id, 0, "", "task_status", "등록함"); err != nil {
		return "", err
	}
	return id, nil
}

func recordSpecChange(tx *sql.Tx, id string, change Decision) error {
	if err := tx.QueryRow("SELECT coalesce(max(number),0) FROM rounds WHERE task_id=?", id).Scan(&change.Round); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM acceptance WHERE task_id=?", id); err != nil {
		return err
	}
	return change.insert(tx, id)
}

func specChanges(old, newSpec json.RawMessage) (string, error) {
	var before, after map[string]json.RawMessage
	if err := json.Unmarshal(old, &before); err != nil {
		return "", err
	}
	if err := json.Unmarshal(newSpec, &after); err != nil {
		return "", err
	}
	for field := range before {
		if _, ok := after[field]; !ok {
			after[field] = nil
		}
	}
	var changes []string
	for _, field := range slices.Sorted(maps.Keys(after)) {
		if !bytes.Equal(before[field], after[field]) {
			changes = append(changes, fmt.Sprintf("%s: %s → %s", field, cmp.Or(string(before[field]), "없음"), cmp.Or(string(after[field]), "없음")))
		}
	}
	return strings.Join(changes, "\n"), nil
}
