package conversation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/snapshot"
)

var errRestoreTurn = errors.New("턴 되돌리기")

func (l *live) turnWork() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.turnTexts, "\n")
}

func turnPath(dir string, seq int) string {
	return filepath.Join(dir, "turns.git", "turns", strconv.Itoa(seq)+".json")
}

func turnBackupPath(dir string, seq int) (string, bool, error) {
	path := turnPath(dir, seq)
	for _, files := range []bool{false, true} {
		p := path
		if files {
			p = fileTurnPath(dir, seq)
		}
		if _, err := os.Stat(p); err == nil {
			return p, files, nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", false, err
		}
	}
	return "", false, nil
}

func (l *live) backupTurn(ctx context.Context) error {
	l.mu.Lock()
	seq := l.turnSeq
	l.mu.Unlock()
	if seq <= 0 {
		return errors.New("백업할 턴을 찾을 수 없음")
	}
	if l.backedUp == seq {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	path, files, err := turnBackupPath(l.c.Dir, seq)
	if err != nil {
		return err
	}
	if path == "" {
		root, branch, err := l.resolveProject(ctx, l.c.Repo)
		if err != nil {
			return err
		}
		files = branch == "" || root != l.c.Repo
		if !files {
			if err := l.captureTurn(ctx, seq); err != nil {
				return fmt.Errorf("턴 백업 실패: %w", err)
			}
		}
	}
	l.backedUp, l.fileTurn = seq, files
	return nil
}

func (l *live) captureTurn(ctx context.Context, seq int) error {
	protect, err := l.protectedPaths(l.c.Repo)
	if err != nil {
		return err
	}
	excludes, err := snapshot.IgnoredFolders(ctx, l.c.Repo, protect...)
	if err != nil {
		return err
	}
	r, err := snapshot.Open(ctx, l.c.Repo, filepath.Join(l.c.Dir, "turns.git"), "refs/snapshots/"+strconv.Itoa(seq), excludes)
	if err != nil {
		return err
	}
	turn, err := r.CaptureTurn(ctx, seq)
	if err != nil {
		return err
	}
	turn.Excludes = excludes
	data, err := json.Marshal(turn)
	if err != nil {
		return err
	}
	dest := turnPath(l.c.Dir, seq)
	if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
		return err
	}
	return fileio.WriteFile(dest, data, 0600)
}

func (l *live) protectedPaths(repo string) ([]string, error) {
	work, err := gitops.PhysicalPath(repo)
	if err != nil {
		return nil, err
	}
	home, err := gitops.PhysicalPath(l.Home)
	if err != nil {
		return nil, err
	}
	l.settings.Lock()
	defer l.settings.Unlock()
	rules, err := l.loadRules()
	if err != nil {
		return nil, err
	}
	roots := rules.LockedReadPaths()
	if rel, err := filepath.Rel(work, home); err == nil && filepath.IsLocal(rel) {
		roots = append(roots, home)
	}
	var protect []string
	for _, root := range roots {
		rel, err := filepath.Rel(work, root)
		if err != nil || !filepath.IsLocal(rel) {
			if fromRoot, err := filepath.Rel(root, work); err == nil && filepath.IsLocal(fromRoot) {
				return nil, fmt.Errorf("보호 경로 안의 프로젝트: %s", root)
			}
			continue
		}
		if rel == "." {
			return nil, fmt.Errorf("프로젝트와 보호 경로가 같음: %s", root)
		}
		protect = append(protect, rel)
	}
	return protect, nil
}

// RestoreTurn ends the worker before restoring, including any background jobs.
func (e *Engine) RestoreTurn(ctx context.Context, id string, seq int) error {
	c, err := e.Store.Conversation(id)
	if err != nil {
		return err
	}
	path, files, err := turnBackupPath(c.Dir, seq)
	if err != nil {
		return err
	}
	if path == "" {
		return os.ErrNotExist
	}
	e.mu.Lock()
	l := e.active[id]
	if l != nil {
		l.cancel(errRestoreTurn)
	}
	e.mu.Unlock()
	if l != nil {
		select {
		case <-l.done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	e.projects.Lock()
	defer e.projects.Unlock()
	if files {
		return e.restoreFileTurn(c.Repo, path)
	}
	data, err := fileio.ReadFile(path)
	if err != nil {
		return err
	}
	var turn snapshot.Turn
	if err := json.Unmarshal(data, &turn); err != nil {
		return err
	}
	r, err := snapshot.Open(ctx, c.Repo, filepath.Join(c.Dir, "turns.git"), "refs/snapshots/"+strconv.Itoa(seq), turn.Excludes)
	if err != nil {
		return err
	}
	return r.RestoreTurn(ctx, seq, turn)
}
