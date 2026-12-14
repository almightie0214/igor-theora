package conversation

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

const retainedPrefix = "repos-"

// A conversation can outlive its workers and even its current session.
// Worker records cover crashes before the successful grant is recorded here.
type repoGrants struct {
	name     string
	roots    []string
	stall    time.Duration
	warnings []string
}

// Called under boxMu after a worker starts. Read-only and hook workers
// must never acquire an earlier worker's repository access.
func (l *live) retainRepos(roots []string, stall time.Duration) error {
	if runtime.GOOS != "windows" || len(roots) == 0 {
		return nil
	}
	g := l.retained[l.c.ID]
	if g == nil {
		g = &repoGrants{name: filepath.Join(l.records(), retainedPrefix+rand.Text()+".json")}
	}
	g.stall = stall
	next := slices.Clip(g.roots)
	for _, root := range roots {
		if !slices.Contains(next, root) {
			next = append(next, root)
		}
	}
	if len(next) == len(g.roots) {
		return nil
	}
	data, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if err = fileio.WriteFile(g.name, data, 0600); err != nil {
		return fmt.Errorf("저장소 권한 회수 기록 %s: %w", g.name, err)
	}
	g.roots = next
	l.retained[l.c.ID] = g
	l.activeRecords[g.name] = true
	return nil
}

func (e *Engine) keepsRepo(root string) bool {
	for _, g := range e.retained {
		if slices.Contains(g.roots, root) {
			return true
		}
	}
	return false
}

func (e *Engine) releaseRepos(id string) {
	e.boxMu.Lock()
	defer e.boxMu.Unlock()
	e.releaseReposLocked(id)
}

func (e *Engine) releaseReposLocked(id string) {
	g := e.retained[id]
	if g == nil {
		return
	}
	delete(e.retained, id)
	delete(e.activeRecords, g.name)
	if err := e.forgetRepos(context.WithoutCancel(e.ctx), g.name, g.roots, g.stall); err != nil {
		line := "저장소 쓰기 권한 회수 실패: " + err.Error()
		e.recordSandboxNotice(id, line, e.access.cleanupTickets(err)...)
		if e.ctx.Err() != nil {
			fmt.Fprintln(os.Stderr, line)
		}
	}
}

func (e *Engine) forgetRepos(ctx context.Context, name string, roots []string, stall time.Duration) error {
	var unused []string
	for _, root := range roots {
		if e.boxes[root] == 0 && !e.keepsRepo(root) {
			unused = append(unused, root)
		}
	}
	err := sandbox.Forget(ctx, stall, unused...)
	if err == nil {
		err = os.Remove(name)
	}
	if err != nil {
		err = fmt.Errorf("%s: %w", name, err)
	}
	return e.cleanupResult(name, err)
}

func (l *live) reportWarnings(w *sandbox.Worker, roots []string) {
	g := l.retained[l.c.ID]
	var known []string
	if g != nil && len(roots) > 0 {
		known = g.warnings
	}
	all, fresh := w.MergeWriteWarnings(known)
	if g != nil && len(roots) > 0 {
		g.warnings = all
	}
	if len(fresh) > 0 {
		l.sandboxNotice(sandbox.WriteLimit + " · " + strings.Join(fresh, "\n"))
	}
}
