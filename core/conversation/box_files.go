package conversation

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

// Only the protected record, never anything under a worker directory, is
// authoritative for removing grants and Git placeholders after a crash.
type boxRecord struct {
	writeScope
	Dir   string              `json:"dir"`
	Marks map[string][]string `json:"git_placeholders,omitempty"`
}

func (e *Engine) records() string { return filepath.Join(e.Home, "data", "sandbox-records") }

func (x *executor) openBox(life context.Context, scope writeScope) (result *shellBox, err error) {
	l := x.l
	l.boxMu.Lock()
	defer l.boxMu.Unlock()
	l.retryCleanup(life)
	if err = life.Err(); err != nil {
		return nil, err
	}
	if err = fileio.EnsurePrivateDirectory(filepath.Join(l.Home, "archive")); err != nil {
		return nil, err
	}
	record, policy, err := l.boxPolicy(scope)
	if err != nil {
		return nil, err
	}
	name := filepath.Join(l.records(), filepath.Base(record.Dir)+".json")
	if err = record.prepare(name); err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			if cleanup := l.cleanupBox(context.WithoutCancel(life), name, record, true); cleanup != nil {
				err = &startError{err, cleanup}
			}
		}
	}()
	if err = record.protect(&policy, l); err != nil {
		return nil, err
	}
	env := sandbox.Env{State: filepath.Join(record.Dir, "state"), Cache: filepath.Join(record.Dir, "cache"), Profile: l.Profile}
	for _, path := range []string{env.State, env.Cache} {
		if err = os.Mkdir(path, 0700); err != nil {
			return nil, err
		}
	}
	policy.Network = x.decideNetwork
	policy.AllowWrite = append(slices.Clip(record.Write), env.State, env.Cache)
	policy.AllowCreate = record.Create
	worker, err := sandbox.Start(life, l.Worker, l.c.Repo, policy, env)
	if err != nil {
		return nil, err
	}
	for _, root := range record.paths() {
		l.boxes[root]++
	}
	for repo, marks := range record.Marks {
		l.marks[repo] = marks
	}
	l.activeRecords[name] = true
	x.watchJobs(worker)
	return &shellBox{worker: worker, record: record, name: name, scope: scope}, nil
}

type startError struct{ start, cleanup error }

func (e *startError) Error() string {
	return e.start.Error() + " · 정리 실패: " + e.cleanup.Error()
}
func (e *startError) Unwrap() []error { return []error{e.start, e.cleanup} }

func (l *live) boxPolicy(scope writeScope) (boxRecord, sandbox.Policy, error) {
	var policy sandbox.Policy
	var record boxRecord
	home, err := gitops.PhysicalPath(l.Home)
	if err != nil {
		return record, policy, err
	}
	parent := filepath.Join(home, "sandbox")
	for _, root := range scope.paths() {
		actual, err := gitops.PhysicalPath(root)
		if err != nil {
			return record, policy, err
		}
		if !sameDirectory(actual, root) {
			return record, policy, fmt.Errorf("%s: %s", root, boundaryChanged)
		}
		if inside(home, root) || inside(root, home) {
			// A write denial also covers nested worker directories. Keep state
			// outside the denial instead of punching a hole through the home.
			policy.DenyWrite = []string{home}
			parent, err = gitops.PhysicalPath(os.TempDir())
			if err != nil {
				return record, policy, err
			}
			if inside(home, parent) {
				return record, policy, fmt.Errorf("임시 폴더가 Theora 홈 안에 있음: %s", parent)
			}
		}
		if inside(home, root) {
			continue
		}
		if slices.Contains(scope.Write, root) {
			record.Write = append(record.Write, root)
		} else {
			record.Create = append(record.Create, root)
		}
	}
	if err = os.MkdirAll(parent, 0700); err != nil {
		return record, policy, err
	}
	record.Dir = filepath.Join(parent, "theora-sandbox-"+l.c.ID+"-"+rand.Text())
	record.Marks = make(map[string][]string)
	for _, repo := range record.Write {
		missing, err := permission.GitPlaceholders(repo)
		if err != nil {
			return record, policy, err
		}
		record.Marks[repo] = slices.Concat(l.marks[repo], missing)
	}
	return record, policy, nil
}

func (r boxRecord) prepare(name string) error {
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		return err
	}
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err = fileio.WriteFile(name, data, 0600); err != nil {
		return err
	}
	if err = os.Mkdir(r.Dir, 0700); err != nil {
		return errors.Join(err, os.Remove(name))
	}
	return nil
}

func (r boxRecord) protect(policy *sandbox.Policy, l *live) error {
	for _, marks := range r.Marks {
		if err := permission.MakePlaceholders(marks); err != nil {
			return err
		}
	}
	l.settings.Lock()
	rules, err := l.loadRules()
	l.settings.Unlock()
	if err != nil {
		return err
	}
	read, write, err := rules.SandboxPaths(r.Write...)
	policy.DenyRead = read
	policy.DenyWrite = append(policy.DenyWrite, write...)
	return err
}

// acl forget does not count holders. These counts protect workers of this
// engine only. Another console with a different home can lose its grant.
func (e *Engine) dropBox(ctx context.Context, b *shellBox) error {
	delete(e.activeRecords, b.name)
	for _, root := range b.record.paths() {
		e.boxes[root]--
		if e.boxes[root] == 0 {
			delete(e.boxes, root)
			delete(e.marks, root)
		}
	}
	return e.cleanupBox(ctx, b.name, b.record, false)
}

func (e *Engine) cleanupBox(ctx context.Context, name string, r boxRecord, failedStart bool) error {
	roots := []string{filepath.Join(r.Dir, "state"), filepath.Join(r.Dir, "cache")}
	var marks []string
	for _, root := range r.paths() {
		if e.boxes[root] == 0 {
			roots = append(roots, root)
			marks = append(marks, r.Marks[root]...)
		}
	}
	err := sandbox.Forget(ctx, roots...)
	if failedStart && errors.Is(err, exec.ErrNotFound) {
		err = nil
	}
	if err = errors.Join(err, permission.RemovePlaceholders(marks)); err == nil {
		err = fileio.RemoveAll(r.Dir)
	}
	if err == nil {
		err = os.Remove(name)
	}
	if err != nil {
		err = fmt.Errorf("%s: %w", r.Dir, err)
	}
	return e.cleanupResult(name, err)
}
