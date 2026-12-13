package conversation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/taskloop"
)

// leftover shows the conversation what its ended session could not clean up.
func (l *live) leftover(err error) {
	if err == nil {
		return
	}
	line := "세션 정리 실패: " + err.Error()
	l.sandboxNotice(line, l.access.cleanupTicket(err))
}

func (l *live) sandboxNotice(line, ticket string) {
	if record := l.Store.ConversationEvent(l.c.ID, "notice", "turn", line, map[string]string{"text": line, "grant": ticket}); record != nil {
		fmt.Fprintln(os.Stderr, line, record)
	}
}

// Sweep runs after the console lock is taken and before any worker can open.
func (e *Engine) Sweep(ctx context.Context, other error) {
	e.srtStall = sandbox.DefaultStall
	if settings, err := config.ReadSettings(e.Home, sandbox.DefaultStall); err == nil {
		e.srtStall = settings.Stall
	}
	stale, err := taskloop.Sweep(e.Home, e.Store)
	e.staleTasks = stale
	e.access.update("startup", errors.Join(other, err, sweepWorkers(filepath.Join(e.Home, "projects"))), true)
	e.boxMu.Lock()
	defer e.boxMu.Unlock()
	e.releaseTaskGrants(ctx)
	e.scanBoxes(ctx)
}

func (e *Engine) releaseTaskGrants(ctx context.Context) {
	if e.staleTasks == nil {
		return
	}
	err := e.staleTasks.Remove(ctx, e.srtStall)
	e.access.update("task-workspaces", err, true)
	if e.CleanupChanged != nil {
		e.CleanupChanged()
	}
	if err == nil {
		e.staleTasks = nil
	}
}

func (e *Engine) scanBoxes(ctx context.Context) {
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
		if !e.activeRecords[name] {
			e.sweepBox(ctx, name)
		}
	}
}

// Retry only failed records. A retry must never revoke a currently held grant.
func (e *Engine) retryCleanup(ctx context.Context) {
	e.releaseTaskGrants(ctx)
	if e.pendingCleanup[e.records()] != nil {
		e.scanBoxes(ctx)
		return
	}
	for _, name := range slices.Sorted(maps.Keys(e.pendingCleanup)) {
		if ctx.Err() != nil {
			return
		}
		e.sweepBox(ctx, name)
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

func (e *Engine) sweepBox(ctx context.Context, name string) {
	data, err := fileio.ReadFile(name)
	var r boxRecord
	if err == nil {
		err = json.Unmarshal(data, &r)
	}
	if err == nil && (!filepath.IsAbs(r.Dir) || filepath.Base(r.Dir)+".json" != filepath.Base(name) || !strings.HasPrefix(filepath.Base(r.Dir), "theora-sandbox-")) {
		err = errors.New("잘못된 샌드박스 상태 경로")
	}
	if err != nil {
		e.cleanupResult(name, fmt.Errorf("%s: %w", name, err))
		return
	}
	e.cleanupBox(ctx, name, r, false)
}

func sweepWorkers(root string) error {
	info, err := os.Lstat(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("잘못된 프로젝트 폴더: %s", root)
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
			err = errors.Join(err, fileio.RemoveAll(filepath.Join(dir, "workers")), fileio.RemoveAll(filepath.Join(dir, "readers")))
			return fs.SkipDir
		}
		return nil
	})
	return errors.Join(err, walk)
}
