package conversation

import (
	"context"
	"encoding/json"
	"errors"
	"iter"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/snapshot"
	"github.com/almightie0214/igor-theora/core/store"
)

var (
	errSessionEnd = lang.Errorf("대화 세션 끝내기")
	// errSessionAnew ends a session for another that opens the MCP servers the person has now.
	errSessionAnew = lang.Errorf("대화 세션 다시 열기")
)

func turnPath(dir, name string) string {
	return filepath.Join(dir, "turns.git", "turns", name+".json")
}

// backupsNamed finds the backups of a name: a turn has one, and a copy may have both kinds.
func backupsNamed(dir, name string) (list []backup, err error) {
	seq, _ := strconv.Atoi(name)
	for _, files := range []bool{true, false} {
		b := backup{name, seq, files}
		if _, err := os.Stat(b.path(dir)); err == nil {
			list = append(list, b)
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	return list, nil
}

// restorable tells whether a turn has a backup, and whether it is one of single files.
func restorable(dir string, seq int) (ok, files bool, err error) {
	list, err := backupsNamed(dir, strconv.Itoa(seq))
	return len(list) > 0, len(list) > 0 && list[0].files, err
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
	// An earlier session may have tried this turn already, also for an answer that was given up for another. A late backup would
	// not hold the state before the turn's first change.
	lost, err := l.Store.TurnsWithoutBackup(l.c.ID)
	if err != nil {
		return err
	}
	if slices.Contains(lost, seq) {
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
	saved, files, err := restorable(l.c.Dir, seq)
	if err != nil || saved {
		return files, err
	}
	whole, err := l.wholeCheckout(ctx, l.c.Folder)
	if err != nil || !whole {
		return !whole, err
	}
	protect, err := l.protectedPaths(l.c.Folder)
	if err != nil {
		return false, err
	}
	tracked, err := snapshot.TrackedFiles(ctx, l.c.Folder)
	if err != nil {
		return false, err
	}
	excludes, err := snapshot.OutsideFolders(ctx, l.c.Folder, tracked, protect...)
	if err != nil {
		return false, err
	}
	return false, capture(ctx, l.c, strconv.Itoa(seq), excludes, slices.Values(tracked), (*snapshot.Repo).CaptureTurn)
}

// wholeCheckout tells whether a project is all of what a repository checks out, so that its backup takes the Git too.
func (e *Engine) wholeCheckout(ctx context.Context, repo string) (bool, error) {
	root, branch, err := e.resolveProject(ctx, repo)
	return branch != "" && root == repo, err
}

// loseTurn tells the human once that the current turn has no backup. The
// notice also reaches the model with its next request, and its turn number
// keeps later sessions of the same turn from trying again.
func (l *live) loseTurn(cause error) error {
	l.fileTurn = false
	return l.notice(l.c.ID, lang.Textf("이 턴은 되돌릴 수 없음 · 턴 백업 실패: %w", cause), map[string]any{"lost_turn": l.backedUp})
}

// capturing saves the files of a project under a name, and more or less of its Git.
type capturing func(r *snapshot.Repo, ctx context.Context, name string) (snapshot.Turn, error)

// capture removes the refs of a capture that did not finish, so that no partial backup is kept. The record is written last.
func capture(ctx context.Context, c store.Conversation, name string, excludes []string, files iter.Seq[string], take capturing) (err error) {
	r, err := snapshot.Open(ctx, c.Folder, filepath.Join(c.Dir, "turns.git"), "refs/snapshots/"+name, excludes)
	if err != nil {
		return err
	}
	defer func() {
		if err == nil {
			return
		}
		if drop := snapshot.DropTurn(context.WithoutCancel(ctx), filepath.Join(c.Dir, "turns.git"), name); drop != nil {
			err = lang.Errorf("%w · 남은 백업 정리 실패: %w", err, drop)
		}
	}()
	r.Project(files)
	turn, err := take(r, ctx, name)
	if err != nil {
		return err
	}
	return writeTurn(c.Dir, name, turn)
}

func writeTurn(dir, name string, turn snapshot.Turn) error {
	data, err := json.Marshal(turn)
	if err != nil {
		return err
	}
	dest := turnPath(dir, name)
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
