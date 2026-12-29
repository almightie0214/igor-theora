package taskloop

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/store"
)

// Sweep runs with the cleanup lock. Detached Task processes can still own workspaces.
func Sweep(home string, db *store.Store) (*StaleWorkspaces, error) {
	parent := filepath.Join(home, "theora-work")
	// List before reading ownership. Every live workspace has a registered owner
	// before its directory appears, and each new run gets a fresh random name.
	entries, err := readRunDirectory(home, parent)
	tasks, query := db.RunFolders()
	if query != nil {
		return nil, errors.Join(err, query)
	}
	active := make(map[string]bool)
	for _, task := range tasks {
		release, held, lockErr := db.TryLockTask(task.ID)
		if !held {
			active[task.Workspace] = true
			err = errors.Join(err, lockErr)
			continue
		}
		state, e := endDeadRun(db, task.ID)
		if e == nil && state != nil && !state.Pending {
			task.Reason = state.EndReason
			e = sweepTask(home, task)
		}
		err = errors.Join(err, e, release())
	}
	var stale []string
	for _, entry := range entries {
		name := entry.Name()
		if active[name] {
			continue
		}
		path := filepath.Join(parent, name)
		stale = append(stale, path)
	}
	if len(stale) == 0 {
		return nil, err
	}
	return &StaleWorkspaces{dirs: stale}, err
}

// EndDeadRun stops a Task whose process died before it could record its end. A run that is starting holds the lock and stays.
// A Task taken away meanwhile has no end to record.
func EndDeadRun(db *store.Store, id string) error {
	if running, err := db.Running(id); running || err != nil {
		return err
	}
	release, held, err := db.TryLockTask(id)
	if errors.Is(err, store.ErrTaskMissing) {
		return nil
	}
	if !held {
		return err
	}
	_, err = endDeadRun(db, id)
	return errors.Join(err, release())
}

func endDeadRun(db *store.Store, id string) (*store.TaskRun, error) {
	state, err := db.TaskRun(id)
	if err != nil || state == nil {
		return nil, err
	}
	if state.Pending {
		return state, recordInterruption(db, id, state)
	}
	return state, recordDeath(db, id, state)
}

// recordDeath writes down the end of a run that died, if it did not itself.
func recordDeath(db *store.Store, id string, state *store.TaskRun) error {
	if err := recordInterruption(db, id, state); err != nil {
		return err
	}
	if state.Status != "running" && state.Status != "landing" {
		return nil
	}
	state.EndReason = cmp.Or(state.EndReason, "interrupted") // It can die after the result was saved.
	return db.StopTask(id, state.EndReason, lang.Say("실행 프로세스가 기록을 남기지 못하고 끝남"), "")
}

// Only retry the abandoned workspace names captured under the startup lock.
// A new sweep could remove files of Tasks or conversations opened since then.
type StaleWorkspaces struct{ dirs []string }

func (w *StaleWorkspaces) Remove(ctx context.Context, stall time.Duration) error {
	var err error
	// The directory is the next process's only record of an abandoned
	// workspace. Keep it until its persistent grants have been revoked.
	var remaining []string
	for _, dir := range w.dirs {
		failure := sandbox.ForgetUnder(ctx, stall, dir)
		if failure == nil || errors.Is(failure, exec.ErrNotFound) {
			failure = removeWorkspace(dir, failure)
		}
		if failure != nil {
			remaining = append(remaining, dir)
			err = errors.Join(err, failure)
		}
	}
	w.dirs = remaining
	return err
}

// Never walk private contents as the host if the helper could not release them.
func removeWorkspace(dir string, grantErr error) error {
	if grantErr != nil {
		entries, err := os.ReadDir(dir)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), "temp-") {
				return fmt.Errorf("%s: %w", filepath.Join(dir, entry.Name()), grantErr)
			}
		}
	}
	return fileio.RemoveAll(dir)
}

func sweepTask(home string, task store.RunFolders) error {
	// The specification can move to a new repository after this run was recorded.
	root := filepath.Join(home, "projects")
	rel, err := filepath.Rel(root, task.Run)
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if err != nil || !filepath.IsLocal(rel) || len(parts) != 3 || parts[1] != "runs" || !strings.HasPrefix(parts[2], task.ID+"-") {
		return lang.Errorf("잘못된 Task 실행 경로: %s", task.Run)
	}
	entries, err := readRunDirectory(home, task.Run)
	if err != nil {
		return err
	}
	return removeRunFiles(task.Run, entries, finishedRun(task.Reason))
}

func readRunDirectory(home, dir string) ([]os.DirEntry, error) {
	real, err := filepath.EvalSymlinks(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	base, err := filepath.EvalSymlinks(home)
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(home, dir)
	if err != nil || !filepath.IsLocal(rel) || fileio.NormalizedPath(real) != fileio.NormalizedPath(filepath.Join(base, rel)) {
		return nil, lang.Errorf("잘못된 정리 경로: %s", dir)
	}
	return os.ReadDir(dir)
}

func cleanRunFiles(dir string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return removeRunFiles(dir, entries, true)
}

func removeRunFiles(dir string, entries []os.DirEntry, finished bool) (err error) {
	for _, entry := range entries {
		name := entry.Name()
		if finished {
			if name == "result.json" || strings.HasPrefix(name, "transcript-") && (strings.HasSuffix(name, ".jsonl") || strings.HasSuffix(name, ".history.md")) {
				continue
			}
		} else if !temporaryRunFile(name) {
			continue
		}
		err = errors.Join(err, fileio.RemoveAll(filepath.Join(dir, name)))
	}
	return err
}

func temporaryRunFile(name string) bool {
	for _, prefix := range []string{"landing-", "resolved-", "comparison-", "reapply-", "index-copy-", ".fileio-"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return name == "conflict-index"
}

func finishedRun(reason string) bool {
	return reason == "passed" || reason == "no_progress" || reason == "discarded" || reason == "usage_unknown"
}
