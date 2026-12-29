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
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

const retainedPrefix = "repos-"

// A conversation can outlive its workers and even its current session.
// Worker records cover crashes before the successful grant is recorded here.
type repoGrants struct {
	name  string
	roots []string
	stall time.Duration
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
		return lang.Errorf("저장소 권한 회수 기록 %s: %w", g.name, err)
	}
	g.roots = next
	l.retained[l.c.ID] = g
	l.activeRecords[g.name] = nil // retained record, not a live worker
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

func (e *Engine) releaseRepos(id string) error {
	e.boxMu.Lock()
	defer e.boxMu.Unlock()
	return e.releaseReposLocked(id)
}

func (e *Engine) releaseReposLocked(id string) error {
	g := e.retained[id]
	if g == nil {
		return nil
	}
	delete(e.retained, id)
	delete(e.activeRecords, g.name)
	return e.forgetRepos(context.WithoutCancel(e.ctx), g.name, g.roots, g.stall)
}

func (e *Engine) forgetRepos(ctx context.Context, name string, roots []string, stall time.Duration) error {
	var unused []string
	for _, root := range roots {
		if e.boxes[root] == 0 && !e.keepsRepo(root) {
			unused = append(unused, root)
		}
	}
	if e.ctx.Err() != nil && len(unused) > 0 {
		e.Report(lang.Errorf("저장소 쓰기 권한 회수 중 · %s", strings.Join(unused, " · ")), nil)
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
