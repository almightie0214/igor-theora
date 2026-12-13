package conversation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

const placeholderRecord = "git-placeholders"
const scopeRecord = "write-scope.json"

func (x *executor) openBox(life context.Context, scope writeScope) (result *shellBox, err error) {
	l := x.l
	// Reopening also revisits earlier approvals. Do not follow a newly substituted link.
	for _, root := range scope.paths() {
		actual, err := gitops.PhysicalPath(root)
		if err != nil {
			return nil, err
		}
		if !sameDirectory(actual, root) {
			return nil, fmt.Errorf("%s: %s", root, boundaryChanged)
		}
	}
	if err = fileio.EnsurePrivateDirectory(filepath.Join(l.Home, "archive")); err != nil {
		return nil, err
	}
	parent := filepath.Join(l.Home, "sandbox")
	if err = os.MkdirAll(parent, 0700); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(parent, l.c.ID+"-")
	if err != nil {
		return nil, err
	}
	b := &shellBox{dir: dir, scope: scope}
	defer func() {
		if err != nil {
			if cleanup := l.dropBox(context.WithoutCancel(x.life), b); cleanup != nil {
				err = &startError{err, cleanup}
			}
		}
	}()
	env := sandbox.Env{State: filepath.Join(dir, "state"), Cache: filepath.Join(dir, "cache"), Profile: l.Profile}
	policy, err := l.boxPolicy(b)
	if err != nil {
		return nil, err
	}
	for _, path := range []string{env.State, env.Cache} {
		if err := os.Mkdir(path, 0700); err != nil {
			return nil, err
		}
	}
	policy.Network = x.decideNetwork
	policy.AllowWrite = append(slices.Clip(scope.Write), env.State, env.Cache)
	policy.AllowCreate = scope.Create
	// Do not grant writes on the parent containing the recovery records.
	b.worker, err = sandbox.Start(life, l.Worker, l.c.Repo, policy, env)
	if err != nil {
		return nil, err
	}
	x.watchJobs(b.worker)
	return b, nil
}

type startError struct{ start, cleanup error }

func (e *startError) Error() string {
	return e.start.Error() + " · 정리 실패: " + e.cleanup.Error()
}
func (e *startError) Unwrap() error { return e.start }

// Register every root before creating placeholders. A concurrent close cannot
// release the grant or remove a placeholder between inspection and startup.
func (l *live) boxPolicy(b *shellBox) (sandbox.Policy, error) {
	l.boxMu.Lock()
	defer l.boxMu.Unlock()
	var policy sandbox.Policy
	for _, root := range b.scope.paths() {
		l.boxes[root]++
	}
	data, err := json.Marshal(b.scope)
	if err == nil {
		err = fileio.WriteFile(filepath.Join(b.dir, scopeRecord), data, 0600)
	}
	if err != nil {
		return policy, err
	}
	l.settings.Lock()
	rules, err := l.loadRules()
	l.settings.Unlock()
	if err != nil {
		return policy, err
	}
	var marks []string
	for _, repo := range b.scope.Write {
		missing, err := permission.GitPlaceholders(repo)
		if err != nil {
			return policy, err
		}
		l.marks[repo] = append(l.marks[repo], missing...)
		marks = append(marks, l.marks[repo]...)
	}
	if err = fileio.WriteFile(filepath.Join(b.dir, placeholderRecord), []byte(strings.Join(marks, "\n")), 0600); err != nil {
		return policy, err
	}
	if err = permission.MakePlaceholders(marks); err != nil {
		return policy, err
	}
	return l.protectPaths(b, policy, rules)
}

func (l *live) protectPaths(b *shellBox, policy sandbox.Policy, rules *permission.Rules) (sandbox.Policy, error) {
	var err error
	policy.DenyRead, policy.DenyWrite, err = rules.SandboxPaths(b.scope.Write...)
	if err != nil {
		return policy, err
	}
	if slices.ContainsFunc(b.scope.Write, func(repo string) bool { return inside(repo, l.Home) }) {
		entries, err := os.ReadDir(l.Home)
		if err != nil {
			return policy, err
		}
		for _, entry := range entries {
			if entry.Name() != "sandbox" {
				policy.DenyWrite = append(policy.DenyWrite, filepath.Join(l.Home, entry.Name()))
			}
		}
		policy.DenyWrite = append(policy.DenyWrite, filepath.Join(b.dir, scopeRecord), filepath.Join(b.dir, placeholderRecord))
	}
	return policy, nil
}

// Revoke releases create grants, but srt keeps persistent writes until forget.
func (e *Engine) dropBox(ctx context.Context, b *shellBox) error {
	e.boxMu.Lock()
	defer e.boxMu.Unlock()
	var roots, marks []string
	for _, root := range b.scope.paths() {
		e.boxes[root]--
		if e.boxes[root] > 0 {
			continue
		}
		delete(e.boxes, root)
		roots = append(roots, root)
		marks = append(marks, e.marks[root]...)
		delete(e.marks, root)
	}
	return removeBox(ctx, b.dir, roots, marks, b.worker == nil)
}

func removeBox(ctx context.Context, dir string, roots, marks []string, failedStart bool) error {
	err := sandbox.Forget(ctx, append(roots, filepath.Join(dir, "state"), filepath.Join(dir, "cache"))...)
	if failedStart && errors.Is(err, exec.ErrNotFound) {
		err = nil
	}
	if err = errors.Join(err, permission.RemovePlaceholders(marks)); err != nil {
		return fmt.Errorf("%s: %w", dir, err)
	}
	return fileio.RemoveAll(dir)
}
