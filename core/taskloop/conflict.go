package taskloop

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/snapshot"
	"github.com/almightie0214/igor-theora/core/store"
)

func (r *run) resolveWorktree(ctx context.Context, f localFolder, tree string, paths []string) (resolved string, err error) {
	root := filepath.Dir(r.work)
	dir, err := os.MkdirTemp(root, "conflict-")
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, fileio.RemoveAll(dir)) }()
	cache, err := os.MkdirTemp(root, "conflict-cache-")
	if err != nil {
		return "", r.startFailure(ctx, err)
	}
	defer func() { err = errors.Join(err, fileio.RemoveAll(cache)) }()
	index := filepath.Join(r.dir, "conflict-index")
	env := f.copyEnv(index)
	if _, err = userGit(ctx, f.dir, env, nil, "read-tree", tree); err != nil {
		return "", err
	}
	if _, err = userGit(ctx, f.dir, env, nil, "checkout-index", "--all", "--prefix="+filepath.ToSlash(dir)+"/"); err != nil {
		return "", err
	}
	secrets, err := config.SecretsDir(r.opts.Profile)
	if err != nil {
		return "", err
	}
	var deny []string
	for _, p := range append([]string{secrets}, r.task.DenyRead...) {
		rel, err := filepath.Rel(f.dir, p)
		if err == nil && filepath.IsLocal(rel) {
			deny = append(deny, filepath.Join(dir, rel))
		}
	}
	if err = r.conflictSessions(ctx, dir, cache, paths, deny); err != nil {
		return "", err
	}
	// Discard all worker-controlled Git metadata before using the host's filters.
	safe, err := os.MkdirTemp(r.dir, "resolved-")
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, fileio.RemoveAll(safe)) }()
	s, err := snapshot.Open(ctx, dir, r.storeDir(), r.ref+"-resolution", nil)
	if err != nil {
		return "", err
	}
	id, err := s.Snapshot(ctx)
	if err != nil {
		return "", err
	}
	if err = s.Materialize(ctx, id, safe, false); err != nil {
		return "", err
	}
	return f.treeInCopy(ctx, safe, index, tree)
}

func (r *run) conflictSessions(ctx context.Context, dir, cache string, paths, deny []string) error {
	p := r.opts.roles.Implementer
	var last error
	var dest codex.Destination
	for attempt := range 3 {
		if attempt > 0 {
			if selected := r.opts.roles.Implementer.RetryTarget(dest, attempt == 2); selected != nil {
				p = selected
			} else if attempt == 2 {
				return lang.Errorf("다음 순위 작업 모델 없음: %w", last)
			}
		}
		w, err := r.workerWithDeny(ctx, dir, cache, filepath.Join(cache, "state"), false, deny)
		if err != nil {
			return err
		}
		s := session.Session{Role: "implementer", WorkDir: dir, Provider: p, Contract: implementerContract.Text(), AgentsMD: r.agents, ClaudeMD: r.claude,
			Brief: lang.Say("사람의 작업과 반영한 변경을 모두 살려 충돌 표시를 없애라. 충돌 파일: %s", strings.Join(paths, ", "))}
		res, err := r.runImplementer(ctx, "", s, nil, store.Checkpoint{}, w)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if res.Destination.Model != "" {
			dest = res.Destination
		}
		if err == nil && res.Report != nil && res.Report.Status == "done" {
			err = checkConflictFiles(dir, paths)
			if err == nil {
				return nil
			}
		}
		if err == nil {
			err = lang.Errorf("작업 모델 세션 %s: %v", res.Reason, res.Report)
		}
		last = err
	}
	return lang.Errorf("실제 폴더 충돌 %s: %w", strings.Join(paths, ", "), last)
}

func checkConflictFiles(dir string, paths []string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, p := range paths {
		info, err := root.Lstat(p)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		data, err := root.ReadFile(p)
		if err != nil {
			return err
		}
		for line := range bytes.SplitSeq(data, []byte("\n")) {
			if bytes.HasPrefix(line, []byte("<<<<<<<")) || bytes.HasPrefix(line, []byte(">>>>>>>")) {
				return lang.Errorf("%s: 충돌 표시 남음", p)
			}
		}
	}
	return nil
}
