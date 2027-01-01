package conversation

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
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
	Dir string `json:"dir"`
	// Marks lists the placeholders in the Git folders of each checkout whose Git settings the sandbox may not change.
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
	var held heldGit
	defer func() {
		if err != nil {
			held.release()
			if cleanup := l.cleanupBox(context.WithoutCancel(life), name, record, true, x.stall); cleanup != nil {
				err = &startError{err, cleanup}
			}
		}
	}()
	if err = record.protect(&policy, l); err != nil {
		return nil, err
	}
	if err = l.openToModel(record, policy.DenyWrite); err != nil {
		return nil, err
	}
	if held, err = record.holdGit(); err != nil {
		return nil, err
	}
	env := record.folders()
	env.Home, env.Profile = l.Home, l.Profile
	policy.AllowWrite = append(slices.Clip(record.Write), env.State, env.Cache)
	policy.AllowCreate = record.Create
	policy.ReadOnly = l.readGrants(home, record, policy)
	policy.Stall = x.stall
	worker, err := sandbox.Start(life, l.Worker, l.c.Folder, policy, env)
	if err != nil {
		return nil, err
	}
	if err = l.retainRepos(record.Write, x.stall); err != nil {
		return nil, errors.Join(err, worker.Close())
	}
	for _, root := range record.paths() {
		l.boxes[root]++
	}
	box := &shellBox{worker: worker, record: record, held: held, name: name, scope: scope}
	l.activeRecords[name] = box
	x.watchJobs(worker)
	return box, nil
}

type startError struct{ start, cleanup error }

func (e *startError) Error() string { return e.Unwrap().Error() }
func (e *startError) Unwrap() error {
	return lang.Errorf("%w · 정리 실패: %w", e.start, e.cleanup)
}

func (l *live) boxPolicy(home string, scope writeScope, policy *sandbox.Policy) (boxRecord, error) {
	var record boxRecord
	for _, root := range scope.paths() {
		actual, err := gitops.PhysicalPath(root)
		if err != nil {
			return record, err
		}
		if !sameDirectory(actual, root) {
			return record, fmt.Errorf("%s: %w", root, errBoundaryChanged)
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
	folders, err := l.gitFolders(record.writeScope)
	if err != nil {
		return record, err
	}
	for _, folder := range folders {
		if record.Marks[folder], err = l.marksIn(folder); err != nil {
			return record, err
		}
	}
	record.Write, err = withGitWrites(record.Write)
	return record, err
}

// withGitWrites adds what Git must write elsewhere for a commit in the linked checkouts among some folders.
func withGitWrites(folders []string) ([]string, error) {
	all := slices.Clone(folders)
	for _, folder := range folders {
		dirs, err := permission.GitWrites(folder)
		if err != nil {
			return nil, err
		}
		for _, dir := range dirs {
			if !slices.ContainsFunc(all, func(other string) bool { return inside(other, dir) }) {
				all = append(all, dir)
			}
		}
	}
	return all, nil
}

// gitFolders lists the folders in a scope whose Git settings the sandbox leaves alone: its roots, and the projects and
// worktrees that lie in them.
func (e *Engine) gitFolders(scope writeScope) ([]string, error) {
	folders := scope.paths()
	projects, err := e.Store.Projects()
	worktrees, listed := e.Store.Worktrees()
	checkouts := make([]string, 0, len(projects)+len(worktrees))
	for _, p := range projects {
		checkouts = append(checkouts, p.Repo)
	}
	for _, w := range worktrees {
		checkouts = append(checkouts, w.Folder)
	}
	for _, checkout := range checkouts {
		dir, err := gitops.PhysicalPath(checkout)
		if err != nil {
			continue // Its folder is gone.
		}
		if !slices.ContainsFunc(folders, func(root string) bool { return sameDirectory(root, dir) }) && slices.ContainsFunc(scope.Write, func(root string) bool { return inside(root, dir) }) {
			folders = append(folders, dir)
		}
	}
	return folders, errors.Join(err, listed)
}

// openToModel tells Theora's own Git which files in a scope a model can write from now on: all but those the sandbox
// denies, and those in the repositories that a folder has when it takes only new entries.
func (e *Engine) openToModel(r boxRecord, denied []string) error {
	for _, root := range r.Create {
		repos, err := e.gitFolders(writeScope{Write: []string{root}})
		if err != nil {
			return err
		}
		entries, err := os.ReadDir(root)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			repos = append(repos, filepath.Join(root, entry.Name()))
		}
		for _, repo := range repos {
			if git, err := gitops.HasGit(repo); err != nil || !git || repo == root {
				continue
			}
			names, err := permission.GitNames(repo)
			if err != nil {
				return err
			}
			denied = append(denied, names...)
		}
	}
	return gitops.OpenToModel(append(r.paths(), r.folders().Roots()...), denied)
}

// marksIn lists the placeholders that a folder's Git needs: the missing ones, and those that other open sandboxes made,
// also for another checkout of the same repository.
func (e *Engine) marksIn(folder string) ([]string, error) {
	names, err := permission.GitNames(folder)
	if err != nil {
		return nil, err
	}
	missing, err := permission.GitPlaceholders(folder)
	for _, list := range [][]string{names, missing} { // One name for a file, whichever checkout led to it.
		for i := range list {
			list[i] = fileio.NormalizedPath(list[i])
		}
	}
	made := slices.DeleteFunc(e.marks(), func(mark string) bool { return !slices.Contains(names, mark) })
	return append(made, missing...), err
}

// marks lists the placeholders that open sandboxes still need.
func (e *Engine) marks() (marks []string) {
	for _, box := range e.activeRecords {
		if box != nil {
			for _, made := range box.record.Marks {
				marks = append(marks, made...)
			}
		}
	}
	slices.Sort(marks)
	return slices.Compact(marks)
}

// heldGit are the Git folders that a sandbox must leave where they are. On Windows it can rename a folder of which it may
// not change the entries, and put one of its own there, unless the folder or something in it is open: Go opens files
// without letting others delete or rename them. Linux keeps the folders above a denied path itself.
type heldGit []*os.File

func (r boxRecord) holdGit() (held heldGit, err error) {
	for folder := range r.Marks {
		dot := filepath.Join(folder, ".git")
		paths := []string{dot, filepath.Join(dot, "objects", "info")}
		link, err := permission.ReadLink(folder)
		if err != nil {
			return held, err
		}
		if link.Own != "" {
			paths = []string{dot, link.Own}
		}
		if link.Shared != "" {
			paths = append(paths, filepath.Join(link.Shared, "objects", "info"))
		}
		for _, path := range paths {
			f, err := os.Open(path)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return held, err
			}
			held = append(held, f)
		}
	}
	return held, nil
}

func (h heldGit) release() {
	for _, f := range h {
		f.Close()
	}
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
	read, write, err := rules.SandboxPaths(slices.Collect(maps.Keys(r.Marks))...)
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
	b.held.release()
	for _, root := range b.record.paths() {
		e.boxes[root]--
		if e.boxes[root] == 0 {
			delete(e.boxes, root)
		}
	}
	return e.cleanupBox(ctx, b.name, b.record, false, stall)
}

func (e *Engine) cleanupBox(ctx context.Context, name string, r boxRecord, failedStart bool, stall time.Duration) error {
	if err := e.verifyCleanupParent(r.Dir); err != nil {
		return e.cleanupResult(name, err)
	}
	roots := r.folders().Roots()
	for _, root := range r.paths() {
		if e.boxes[root] == 0 && !e.keepsRepo(root) {
			roots = append(roots, root)
		}
	}
	needed := e.marks()
	var marks []string
	for _, made := range r.Marks {
		marks = append(marks, slices.DeleteFunc(slices.Clone(made), func(mark string) bool { return slices.Contains(needed, mark) })...)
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
