package taskloop

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/fileio"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/snapshot"
	"github.com/almightie0214/igor-theora/core/store"
)

func (r *run) resolveWorktree(ctx context.Context, actual, tree string, paths []string) (string, error) {
	root := filepath.Dir(r.work)
	dir, err := os.MkdirTemp(root, "conflict-")
	if err != nil {
		return "", err
	}
	defer fileio.RemoveAll(dir)
	cache, err := os.MkdirTemp(root, "conflict-cache-")
	if err != nil {
		return "", err
	}
	defer fileio.RemoveAll(cache)
	index := filepath.Join(r.dir, "conflict-index")
	env := r.copyEnv(index)
	if _, err = userGit(ctx, actual, env, nil, "read-tree", tree); err != nil {
		return "", err
	}
	if _, err = userGit(ctx, actual, env, nil, "checkout-index", "--all", "--prefix="+filepath.ToSlash(dir)+"/"); err != nil {
		return "", err
	}
	secrets, err := config.SecretsDir()
	if err != nil {
		return "", err
	}
	var deny []string
	for _, p := range append([]string{secrets}, r.task.DenyRead...) {
		rel, err := filepath.Rel(actual, p)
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
	defer fileio.RemoveAll(safe)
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
	return r.treeInCopy(ctx, actual, safe, index, tree)
}

func (r *run) conflictSessions(ctx context.Context, dir, cache string, paths, deny []string) error {
	p := r.opts.Implementer
	var last error
	var dest codex.Destination
	for attempt := range 3 {
		if attempt > 0 {
			if role, ok := r.opts.Implementer.(*provider.Role); ok {
				selected := role.RetryTarget(dest, attempt == 2)
				if selected != nil {
					p = selected
				} else if attempt == 2 {
					return fmt.Errorf("다음 순위 구현자 없음: %w", last)
				}
			} else if attempt == 2 {
				return fmt.Errorf("다음 순위 구현자 없음: %w", last)
			}
		}
		res, err := r.conflictSession(ctx, dir, cache, p, paths, deny)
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
			err = fmt.Errorf("구현자 세션 %s: %v", res.Reason, res.Report)
		}
		last = err
	}
	return fmt.Errorf("실제 폴더 충돌 %s: %w", strings.Join(paths, ", "), last)
}

func (r *run) conflictSession(ctx context.Context, dir, cache string, p session.Provider, paths, deny []string) (res session.Result, err error) {
	w, err := r.workerWithDeny(ctx, dir, cache, false, deny)
	if err != nil {
		return res, err
	}
	defer func() { err = errors.Join(err, w.Close()) }()
	s := session.Session{Role: "implementer", Provider: p, Contract: implementerContract, AgentsMD: r.agents, ClaudeMD: r.claude, Brief: "사람의 작업과 착륙한 변경을 모두 살려 충돌 표시를 없애라. 충돌 파일: " + strings.Join(paths, ", "), Tools: session.Tools{Executor: w}}
	return r.session(ctx, "", s, nil, store.Checkpoint{})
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
				return fmt.Errorf("%s: 충돌 표시 남음", p)
			}
		}
	}
	return nil
}
