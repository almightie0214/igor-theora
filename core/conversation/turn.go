package conversation

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/snapshot"
	"github.com/almightie0214/igor-theora/core/store"
)

var errSessionEnd = lang.Errorf("대화 세션 끝내기")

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

// backupTurn tries once per turn, before its first change. A failed backup
// leaves the turn unrestorable and the call runs anyway; only cancellation
// or a missing turn ends the call.
func (l *live) backupTurn(ctx context.Context) error {
	l.mu.Lock()
	seq := l.turnSeq
	l.mu.Unlock()
	if seq <= 0 {
		return lang.Errorf("백업할 턴을 찾을 수 없음")
	}
	if l.backedUp == seq {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// An earlier session may have tried this turn already. A late backup would
	// not hold the state before the turn's first change.
	lost, err := l.Store.TurnWithoutBackup(l.c.ID, seq)
	if err != nil {
		return err
	}
	if lost {
		l.backedUp, l.fileTurn = seq, false
		return nil
	}
	files, err := l.prepareTurnBackup(ctx, seq)
	if err != nil && ctx.Err() != nil {
		return lang.Errorf("턴 백업 실패: %w", err)
	}
	l.backedUp, l.fileTurn = seq, files
	if err != nil {
		return l.loseTurn(err)
	}
	return nil
}

func (l *live) prepareTurnBackup(ctx context.Context, seq int) (files bool, err error) {
	path, files, err := turnBackupPath(l.c.Dir, seq)
	if err != nil || path != "" {
		return files, err
	}
	root, branch, err := l.resolveProject(ctx, l.c.Repo)
	if err != nil {
		return false, err
	}
	if branch == "" || root != l.c.Repo {
		return true, nil
	}
	return false, l.captureTurn(ctx, seq)
}

// loseTurn tells the human once that the current turn has no backup. The
// notice also reaches the model with its next request, and its turn number
// keeps later sessions of the same turn from trying again.
func (l *live) loseTurn(cause error) error {
	l.fileTurn = false
	return l.notice(l.c.ID, lang.Textf("이 턴은 되돌릴 수 없음 · 턴 백업 실패: %w", cause), map[string]any{"lost_turn": l.backedUp})
}

// captureTurn removes the refs of a capture that did not finish, so the
// failed turn keeps no partial backup. The turn record is written last.
func (l *live) captureTurn(ctx context.Context, seq int) (err error) {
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
	defer func() {
		if err == nil {
			return
		}
		if drop := r.DropTurn(context.WithoutCancel(ctx), seq); drop != nil {
			err = lang.Errorf("%w · 남은 백업 정리 실패: %w", err, drop)
		}
	}()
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

func (e *Engine) protectedPaths(repo string) ([]string, error) {
	work, err := gitops.PhysicalPath(repo)
	if err != nil {
		return nil, err
	}
	home, err := gitops.PhysicalPath(e.Home)
	if err != nil {
		return nil, err
	}
	e.settings.Lock()
	defer e.settings.Unlock()
	rules, err := e.loadRules()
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
				return nil, lang.Errorf("보호 경로 안의 프로젝트: %s", root)
			}
			continue
		}
		if rel == "." {
			return nil, lang.Errorf("프로젝트와 보호 경로가 같음: %s", root)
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
	if _, _, err := e.freeIndex(projectFolder(c)); err != nil {
		return err
	}
	e.mu.Lock()
	l := e.active[id]
	if l != nil {
		l.cancel(errSessionEnd)
	}
	e.mu.Unlock()
	if l != nil {
		select {
		case <-l.done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	// Half of it would be left if it ended with the request, and Git's locks with it.
	ctx = context.WithoutCancel(ctx)
	e.projects.Lock()
	err = e.restoreAndUnstage(ctx, c, seq, path, files)
	e.projects.Unlock()
	if err == nil {
		e.changedFiles(ctx, c)
	}
	return err
}

// restoreAndUnstage also takes the files that a restore changes out of what is staged: the next commit would bring back what
// the person took back. What is staged of other files stays.
func (e *Engine) restoreAndUnstage(ctx context.Context, c store.Conversation, seq int, path string, files bool) error {
	index, git, err := e.freeIndex(projectFolder(c))
	if err != nil {
		return err
	}
	var changed []ChangedFile
	if git {
		d, err := e.turnDifference(c, "since", strconv.Itoa(seq))
		if err != nil {
			return err
		}
		if changed, err = d.files(ctx); err != nil {
			return err
		}
	}
	if err := e.restoreFrom(ctx, c, seq, path, files); err != nil {
		return err
	}
	if err := index.leave(ctx, changed); err != nil {
		return lang.Errorf("턴은 되돌렸지만 되돌린 파일을 스테이지에서 내리지 못함: %w", err)
	}
	return nil
}

func (e *Engine) restoreFrom(ctx context.Context, c store.Conversation, seq int, path string, files bool) error {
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
