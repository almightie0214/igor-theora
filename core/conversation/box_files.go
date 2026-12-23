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
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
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

func (x *executor) openBox(life context.Context, scope writeScope, policy sandbox.Policy) (result *shellBox, err error) {
	l := x.l
	if err := l.waitForSweep(life); err != nil {
		return nil, err
	}
	l.boxMu.Lock()
	defer l.boxMu.Unlock()
	l.retryCleanup(life, x.stall)
	if err = life.Err(); err != nil {
		return nil, err
	}
	if err = fileio.EnsurePrivateDirectory(filepath.Join(l.Home, "archive")); err != nil {
		return nil, err
	}
	home, err := gitops.PhysicalPath(l.Home)
	if err != nil {
		return nil, err
	}
	record, err := l.boxPolicy(home, scope, &policy)
	if err != nil {
		return nil, err
	}
	name := filepath.Join(l.records(), filepath.Base(record.Dir)+".json")
	parent, err := record.openParent(home)
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	if err = record.prepare(name, parent); err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			if cleanup := l.cleanupBox(context.WithoutCancel(life), name, record, true, x.stall); cleanup != nil {
				err = &startError{err, cleanup}
			}
		}
	}()
	if err = record.protect(&policy, l); err != nil {
		return nil, err
	}
	env := record.folders()
	env.Home, env.Profile = l.Home, l.Profile
	policy.AllowWrite = append(slices.Clip(record.Write), env.State, env.Cache)
	policy.AllowCreate = record.Create
	policy.Stall = x.stall
	worker, err := sandbox.Start(life, l.Worker, l.c.Repo, policy, env)
	if err != nil {
		return nil, err
	}
	if err = l.retainRepos(record.Write, x.stall); err != nil {
		return nil, errors.Join(err, worker.Close())
	}
	for _, root := range record.paths() {
		l.boxes[root]++
	}
	for repo, marks := range record.Marks {
		l.marks[repo] = marks
	}
	box := &shellBox{worker: worker, record: record, name: name, scope: scope}
	l.activeRecords[name] = box
	x.watchJobs(worker)
	return box, nil
}

type startError struct{ start, cleanup error }

func (e *startError) Error() string {
	return e.start.Error() + " · 정리 실패: " + e.cleanup.Error()
}
func (e *startError) Unwrap() []error { return []error{e.start, e.cleanup} }

func (l *live) boxPolicy(home string, scope writeScope, policy *sandbox.Policy) (boxRecord, error) {
	var record boxRecord
	for _, root := range scope.paths() {
		actual, err := gitops.PhysicalPath(root)
		if err != nil {
			return record, err
		}
		if !sameDirectory(actual, root) {
			return record, fmt.Errorf("%s: %s", root, boundaryChanged)
		}
		if inside(home, root) || inside(root, home) {
			policy.DenyWrite = []string{home}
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
	parent, err := scope.stateParent(home, len(policy.DenyWrite) > 0)
	if err != nil {
		return record, err
	}
	record.Dir = filepath.Join(parent, "theora-sandbox-"+l.c.ID+"-"+rand.Text())
	record.Marks = make(map[string][]string)
	for _, repo := range record.Write {
		missing, err := permission.GitPlaceholders(repo)
		if err != nil {
			return record, err
		}
		record.Marks[repo] = slices.Concat(l.marks[repo], missing)
	}
	return record, nil
}

func (r boxRecord) openParent(home string) (*os.Root, error) {
	path := filepath.Dir(r.Dir)
	if !sameDirectory(path, filepath.Join(home, "sandbox")) {
		return sandbox.OpenStateParent(home, path, true)
	}
	return os.OpenRoot(path)
}

func (r boxRecord) prepare(name string, parent *os.Root) error {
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
	folder := filepath.Base(r.Dir)
	if err = parent.Mkdir(folder, 0700); err != nil {
		return errors.Join(err, os.Remove(name))
	}
	if err = r.makeFolders(parent); err != nil {
		if drop := parent.RemoveAll(folder); drop != nil {
			return errors.Join(err, drop)
		}
		return errors.Join(err, os.Remove(name))
	}
	return nil
}

func (r boxRecord) folders() sandbox.Env {
	env := sandbox.Env{State: filepath.Join(r.Dir, "state"), Cache: filepath.Join(r.Dir, "cache")}
	if runtime.GOOS == "windows" {
		env.Temp = filepath.Join(r.Dir, "temp")
	}
	return env
}

func (r boxRecord) makeFolders(parent *os.Root) error {
	worker, err := parent.OpenRoot(filepath.Base(r.Dir))
	if err != nil {
		return err
	}
	defer worker.Close()
	for _, child := range r.folders().Roots() {
		if err = worker.Mkdir(filepath.Base(child), 0700); err != nil {
			return err
		}
	}
	if err := sandbox.VerifyStatePath(worker); err != nil {
		return err
	}
	return sandbox.VerifyStatePath(parent)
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

// Hook workers have disjoint state and no project grants. Shut them down
// together while excluding new launches and serializing grant bookkeeping.
func (x *executor) closeWorkers(boxes ...*shellBox) {
	if len(boxes) == 0 {
		return
	}
	x.l.boxMu.Lock()
	errs := make([]error, len(boxes))
	var wg sync.WaitGroup
	for i, b := range boxes {
		closeWorker := func() {
			b.worker.BeginClose()
			x.saveOutputs(b.worker)
			x.endJobs(b.worker, 0, sandbox.Result{Stopped: "closed"})
			if err := b.worker.Close(); err != nil {
				errs[i] = lang.Errorf("샌드박스 %s · 쓰기 범위 %v: %w", b.record.Dir, b.scope.paths(), err)
			}
			b.cancel()
		}
		if len(boxes) == 1 {
			closeWorker()
		} else {
			wg.Go(closeWorker)
		}
	}
	wg.Wait()
	for i, b := range boxes {
		errs[i] = errors.Join(errs[i], x.l.dropBox(context.WithoutCancel(x.life), b, x.stall))
	}
	x.l.boxMu.Unlock()
	x.l.leftover(errors.Join(errs...))
}

// acl forget does not count holders. These counts protect workers of this
// engine only. Another console with a different home can lose its grant.
func (e *Engine) dropBox(ctx context.Context, b *shellBox, stall time.Duration) error {
	delete(e.activeRecords, b.name)
	for _, root := range b.record.paths() {
		e.boxes[root]--
		if e.boxes[root] == 0 {
			delete(e.boxes, root)
			delete(e.marks, root)
		}
	}
	return e.cleanupBox(ctx, b.name, b.record, false, stall)
}

func (e *Engine) cleanupBox(ctx context.Context, name string, r boxRecord, failedStart bool, stall time.Duration) error {
	if err := e.verifyCleanupParent(r.Dir); err != nil {
		return e.cleanupResult(name, err)
	}
	roots := r.folders().Roots()
	var marks []string
	for _, root := range r.paths() {
		if e.boxes[root] == 0 {
			if !e.keepsRepo(root) {
				roots = append(roots, root)
			}
			marks = append(marks, r.Marks[root]...)
		}
	}
	err := sandbox.Forget(ctx, stall, roots...)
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

func (scope writeScope) stateParent(home string, external bool) (string, error) {
	// A later conversation may grant a repository containing the home.
	// Windows rejects overlaps even with another live session's private temp.
	if external || runtime.GOOS == "windows" {
		parent, err := fileio.SandboxStateParent()
		if err != nil {
			return "", err
		}
		if !inside(home, parent) && !slices.ContainsFunc(scope.paths(), func(root string) bool { return inside(root, parent) }) {
			return parent, nil
		}
		if external {
			return "", lang.Errorf("쓰기 범위가 Theora 홈과 워커 상태 폴더에 함께 겹쳐 격리할 수 없음: %s · %s", home, parent)
		}
	}
	parent := filepath.Join(home, "sandbox")
	return parent, os.MkdirAll(parent, 0700)
}

// A stale record may be replayed after the temp tree changed. Never
// remove a worker directory through a different external parent.
func (e *Engine) verifyCleanupParent(dir string) error {
	home, err := gitops.PhysicalPath(e.Home)
	if err != nil {
		return err
	}
	parent := filepath.Dir(dir)
	if sameDirectory(parent, filepath.Join(home, "sandbox")) {
		return nil
	}
	if _, err := os.Lstat(parent); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	root, err := sandbox.OpenStateParent(home, parent, false)
	if err != nil {
		return err
	}
	return root.Close()
}
