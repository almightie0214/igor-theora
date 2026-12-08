package store

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
)

func (s *Store) tryTaskLock(id string) (func() error, bool, error) {
	name := fmt.Sprintf("%x.lock", sha256.Sum256([]byte(id)))
	return fileio.TryLockFile(filepath.Join(s.home, "data", "task-locks", name))
}

func (s *Store) LockTask(id string) (func() error, error) {
	release, acquired, err := s.tryTaskLock(id)
	if err == nil && !acquired {
		err = fmt.Errorf("Task %s 이미 도는 중", id)
	}
	return release, err
}

func (s *Store) Running(id string) (bool, error) {
	release, acquired, err := s.tryTaskLock(id)
	if err != nil || !acquired {
		return !acquired, err
	}
	return false, release()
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
	if old.EndReason == "passed" {
		return "", fmt.Errorf("이미 착륙한 Task: %s", id)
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
	var id string
	err := tx.QueryRow(`INSERT INTO tasks(id,repo,base,spec,status,origin_conversation,origin_words)
		SELECT 'T-' || (coalesce(max(CAST(substr(id,3) AS INTEGER)),0)+1),?,?,?,'waiting',nullif(?,''),nullif(?,'null')
		FROM tasks WHERE id GLOB 'T-[0-9]*' AND substr(id,3) NOT GLOB '*[^0-9]*'
		RETURNING id`, repo, base, jsonText{spec}, conversation, jsonText{words}).Scan(&id)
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
