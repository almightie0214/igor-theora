package conversation

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/snapshot"
	"github.com/almightie0214/igor-theora/core/taskloop"
)

// leftover shows the conversation what its ended session could not clean up.
func (l *live) leftover(err error) {
	if err == nil {
		return
	}
	l.cleanupNotice(l.c.ID, err)
}

// cleanupNotice tells the conversation what could not be cleaned up after a model's session.
func (e *Engine) cleanupNotice(id string, err error) {
	e.recordSandboxNotice(id, lang.Errorf("세션 정리 실패: %w", err), e.access.cleanupTickets(err)...)
}

// notice records a sentence once for the conversation and the next request.
func (e *Engine) notice(id string, line string, data map[string]any) error {
	if data == nil {
		data = map[string]any{}
	}
	data["text"] = line
	return e.Store.ConversationEvent(id, "notice", "turn", line, data)
}

func (l *live) sandboxNotice(line error, tickets ...string) {
	l.recordSandboxNotice(l.c.ID, line, tickets...)
}

func (e *Engine) recordSandboxNotice(id string, line error, tickets ...string) {
	if record := e.notice(id, line.Error(), map[string]any{"grants": tickets}); record != nil {
		e.Report(line, record)
	}
}

// Sweep runs once under the home cleanup lock. Once the shared folders
// are clear, host workers can serve the model while grants are reclaimed.
func (e *Engine) Sweep(ctx context.Context, other error) {
	projects := filepath.Join(e.Home, "projects")
	folders := errors.Join(sweepDrafts(e.newDrafts(), e.Store), e.removeSides(time.Now()), e.sweepFolders(projects))
	e.resumePulls(ctx)
	close(e.foldersReady)
	stale, err := taskloop.Sweep(e.Home, e.Store)
	startup := errors.Join(other, folders, err, snapshot.Sweep(ctx, projects))
	if ctx.Err() != nil {
		return
	}
	e.access.update("startup", startup, true)
	e.boxMu.Lock()
	defer e.boxMu.Unlock()
	e.staleTasks = stale
	settings, _ := config.ReadSettings(e.Home, sandbox.DefaultStall)
	e.releaseTaskGrants(ctx, settings.Stall)
	e.scanBoxes(ctx, settings.Stall)
	// Only a finished sweep admits new sandboxes. On shutdown, waiters
	// are canceled and the watcher must still recover unfinished work.
	if ctx.Err() == nil {
		close(e.swept)
	}
}

// A lock failure must not expose another session's files to new workers.
func (e *Engine) CleanupBlocked(err error) {
	e.access.update("startup", err, true)
	e.blocked = err
	close(e.foldersReady)
	close(e.swept)
}

func (e *Engine) WaitForFolders(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-e.foldersReady:
		return e.blocked
	}
}

func (e *Engine) waitForSweep(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-e.swept:
		return e.blocked
	}
}

func (e *Engine) Cleaning() bool {
	select {
	case <-e.swept:
		return false
	default:
		return true
	}
}

func (e *Engine) releaseTaskGrants(ctx context.Context, stall time.Duration) {
	if e.staleTasks == nil {
		return
	}
	err := e.staleTasks.Remove(ctx, stall)
	e.access.update("task-workspaces", err, true)
	if e.CleanupChanged != nil {
		e.CleanupChanged()
	}
	if err == nil {
		e.staleTasks = nil
	}
}

func (e *Engine) scanBoxes(ctx context.Context, stall time.Duration) {
	parent := e.records()
	entries, err := os.ReadDir(parent)
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	e.cleanupResult(parent, errors.Join(err, fileio.SweepWrites(parent)))
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".json") || !entry.Type().IsRegular() {
			continue
		}
		name := filepath.Join(parent, entry.Name())
		if _, active := e.activeRecords[name]; !active {
			e.sweepBox(ctx, name, stall)
		}
	}
}

// Retry only failed records. A retry must never revoke a currently held grant.
func (e *Engine) retryCleanup(ctx context.Context, stall time.Duration) {
	e.retryFolders()
	if stall == 0 {
		settings, _ := config.ReadSettings(e.Home, sandbox.DefaultStall)
		stall = settings.Stall
	}
	e.releaseTaskGrants(ctx, stall)
	if _, scan := e.pendingCleanup[e.records()]; scan {
		e.scanBoxes(ctx, stall)
		return
	}
	for _, name := range slices.Sorted(maps.Keys(e.pendingCleanup)) {
		if ctx.Err() != nil {
			return
		}
		e.sweepBox(ctx, name, stall)
	}
}

func (e *Engine) cleanupResult(name string, err error) error {
	previous := e.pendingCleanup[name]
	if err == nil {
		delete(e.pendingCleanup, name)
	} else {
		e.pendingCleanup[name] = err
	}
	e.access.update(name, err, true)
	if e.CleanupChanged != nil && (err != nil || previous != nil) {
		e.CleanupChanged()
	}
	return err
}

func (e *Engine) sweepBox(ctx context.Context, name string, stall time.Duration) {
	data, err := fileio.ReadFile(name)
	if strings.HasPrefix(filepath.Base(name), retainedPrefix) {
		var roots []string
		if err == nil {
			err = json.Unmarshal(data, &roots)
		}
		if err != nil {
			e.cleanupResult(name, fmt.Errorf("%s: %w", name, err))
			return
		}
		e.forgetRepos(ctx, name, roots, stall)
		return
	}
	var r boxRecord
	if err == nil {
		err = json.Unmarshal(data, &r)
	}
	if err == nil && (!filepath.IsAbs(r.Dir) || filepath.Base(r.Dir)+".json" != filepath.Base(name) || !strings.HasPrefix(filepath.Base(r.Dir), "theora-sandbox-")) {
		err = lang.Errorf("잘못된 샌드박스 상태 경로")
	}
	if err != nil {
		e.cleanupResult(name, fmt.Errorf("%s: %w", name, err))
		return
	}
	e.cleanupBox(ctx, name, r, false, stall)
}

// sweepFolders clears what a stopped console left in the conversation folders.
func (e *Engine) sweepFolders(root string) error {
	info, err := os.Lstat(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return lang.Errorf("잘못된 프로젝트 폴더: %s", root)
	}
	// Walk only projects/<project>/conversations/<id>. Glob would suppress
	// permission errors, and a linked intermediate directory must not be followed.
	walk := fs.WalkDir(os.DirFS(root), ".", func(path string, d fs.DirEntry, readErr error) error {
		if readErr != nil {
			if !errors.Is(readErr, os.ErrNotExist) {
				err = errors.Join(err, fmt.Errorf("%s: %w", root, readErr))
			}
			return nil
		}
		if !d.IsDir() || path == "." {
			return nil
		}
		switch strings.Count(path, "/") {
		case 1:
			if d.Name() != "conversations" {
				return fs.SkipDir
			}
		case 2:
			dir := filepath.Join(root, filepath.FromSlash(path))
			if strings.HasPrefix(d.Name(), forkFolder) {
				e.removeStaleFolder(dir)
				return fs.SkipDir
			}
			for _, kind := range []string{"workers", "readers", reviewFolder} {
				e.removeStaleFolder(filepath.Join(dir, kind))
			}
			drafts := filepath.Join(dir, draftFolder)
			if _, none := os.Lstat(drafts); none == nil {
				// The words of an archived one are in its archive, which still lacks their files while it is not compressed.
				item, unread := e.Store.ArchiveItem(d.Name())
				if unread != nil && !errors.Is(unread, sql.ErrNoRows) {
					err = errors.Join(err, unread)
				} else if item.ArchivedAt == "" {
					err = errors.Join(err, sweepDrafts(drafts, e.Store))
				}
			}
			return fs.SkipDir
		}
		return nil
	})
	return errors.Join(err, walk)
}

// Only directories found at startup enter this set. A session claims its
// failed paths before opening files; no retry can walk them while in use.
func (e *Engine) removeStaleFolder(path string) {
	err := fileio.RemoveAll(path)
	if _, pending := e.staleFolders[path]; err == nil && !pending {
		return
	}
	if err == nil {
		delete(e.staleFolders, path)
	} else {
		e.staleFolders[path] = false
	}
	e.access.update(path, err, true)
}

func (e *Engine) retryFolders() {
	e.folderMu.Lock()
	defer e.folderMu.Unlock()
	for path, busy := range e.staleFolders {
		if !busy {
			e.removeStaleFolder(path)
			if e.CleanupChanged != nil {
				e.CleanupChanged()
			}
		}
	}
}

func (l *live) reserveFolders() func() {
	l.folderMu.Lock()
	defer l.folderMu.Unlock()
	var pending []string
	for path := range l.staleFolders {
		if !sameDirectory(filepath.Dir(path), l.c.Dir) {
			continue
		}
		l.removeStaleFolder(path)
		if _, failed := l.staleFolders[path]; failed {
			l.staleFolders[path] = true
			pending = append(pending, path)
		} else if l.CleanupChanged != nil {
			l.CleanupChanged()
		}
	}
	return func() {
		l.folderMu.Lock()
		defer l.folderMu.Unlock()
		for _, path := range pending {
			if _, left := l.staleFolders[path]; !left {
				continue // another one uses its folder by now
			}
			l.removeStaleFolder(path)
			if l.CleanupChanged != nil {
				l.CleanupChanged()
			}
		}
	}
}
