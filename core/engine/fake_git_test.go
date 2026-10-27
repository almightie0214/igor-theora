package engine

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/gitops"
)

func repeatCaptureAbort(t *testing.T, f *fixture, a *attemptState, phase string, run bool) {
	f.e.deps.Git = stopFailureAbortGit{Git: f.git, after: true}
	out := f.e.runAttempt(f.ctx, a, false)
	if !errors.Is(out.err, context.Canceled) {
		t.Fatal("second abort not interrupted", out.err)
	}
	next := strings.TrimPrefix(phase, "repeat_")
	if next == "repeat" {
		next = "after"
	}
	checkCaptureAbortRestart(t, f, a, next, run)
	if bad, err := f.e.changedTaskAttempts(f.ctx, f.runs("t1")); next == "after" && (err != nil || len(bad) != 0) {
		t.Fatal("repeated normal abort marked changed", bad, err)
	}
}

type fakeCommit struct {
	parents []string
	files   map[string][]byte
	message string
	order   int
}
type fakeWorktree struct {
	branch, head, dir string
	pending           bool
	target            string
	files             []string
}
type fakeGitState struct {
	mu                         sync.Mutex
	commits                    map[string]fakeCommit
	branches, remote, tracking map[string]string
	worktrees                  map[string]fakeWorktree
	calls                      []string
	sequence                   int
	dir                        string
}
type fakeGitBound struct {
	state  *fakeGitState
	branch string
}
type fakeGit struct{ *fakeGitBound }

var _ Git = (*fakeGit)(nil)
var _ Git = (*fakeGitBound)(nil)

func newFakeGit(dir, branch string, files map[string][]byte) (*fakeGit, error) {
	s := &fakeGitState{commits: map[string]fakeCommit{}, branches: map[string]string{}, remote: map[string]string{}, tracking: map[string]string{}, worktrees: map[string]fakeWorktree{}, dir: dir}
	id := s.commit(nil, files)
	s.branches[branch], s.remote[branch], s.tracking[branch] = id, id, id
	s.worktrees[dir] = fakeWorktree{branch: branch, head: id, dir: dir}
	return &fakeGit{&fakeGitBound{state: s, branch: branch}}, fakeWriteTree(dir, files)
}

// Holds the single state lock through filesystem and map changes; every public operation records its name before checking cancellation.
func (g *fakeGitBound) begin(ctx context.Context, method string, args ...any) error {
	g.state.mu.Lock()
	g.state.calls = append(g.state.calls, fmt.Sprintf("%s %v", method, args))
	return ctx.Err()
}
func (g *fakeGitBound) moveRemote(branch, commit string) {
	g.state.mu.Lock()
	defer g.state.mu.Unlock()
	g.state.remote[branch] = commit
}
func fakeClone(files map[string][]byte) map[string][]byte {
	out := map[string][]byte{}
	for name, data := range files {
		out[name] = bytes.Clone(data)
	}
	return out
}
func (s *fakeGitState) commit(parents []string, files map[string][]byte, messages ...string) string {
	s.sequence++
	id := fmt.Sprintf("%x", sha1.Sum([]byte(fmt.Sprintf("fake commit %d", s.sequence))))
	message := ""
	if len(messages) > 0 {
		message = messages[0]
	}
	s.commits[id] = fakeCommit{parents: slices.Clone(parents), files: fakeClone(files), message: message, order: s.sequence}
	return id
}
func fakeReadTree(dir string) (map[string][]byte, error) {
	files := map[string][]byte{}
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == dir {
			return nil
		}
		if entry.Name() == ".theora" || entry.Name() == ".git" {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.IsDir() || entry.Name() == ".owner" {
			return nil
		}
		name, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err == nil {
			files[filepath.ToSlash(name)] = data
		}
		return err
	})
	return files, err
}
func fakeWriteTree(dir string, files map[string][]byte) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	old, err := fakeReadTree(dir)
	if err != nil {
		return err
	}
	for name := range old {
		if _, ok := files[name]; !ok {
			if err := fakeDeleteFile(dir, name); err != nil {
				return err
			}
		}
	}
	for name, data := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			return err
		}
	}
	return nil
}

// Remove only empty parents of a removed tree file, never unrelated contents.
func fakeDeleteFile(dir, name string) error {
	path := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.Remove(path); err != nil {
		return err
	}
	for path = filepath.Dir(path); path != dir; path = filepath.Dir(path) {
		entries, err := os.ReadDir(path)
		if err != nil {
			return err
		}
		if len(entries) != 0 {
			return nil
		}
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	return nil
}
func fakeChanges(a, b map[string][]byte) []string {
	names := map[string]bool{}
	for name := range a {
		names[name] = true
	}
	for name := range b {
		names[name] = true
	}
	var out []string
	for name := range names {
		av, ap := a[name]
		bv, bp := b[name]
		if ap != bp || !bytes.Equal(av, bv) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}
func (s *fakeGitState) ancestors(id string) map[string]bool {
	found := map[string]bool{}
	queue := []string{id}
	for len(queue) > 0 {
		next := queue[0]
		queue = queue[1:]
		if found[next] {
			continue
		}
		if _, ok := s.commits[next]; !ok {
			continue
		}
		found[next] = true
		queue = append(queue, s.commits[next].parents...)
	}
	return found
}
func (s *fakeGitState) base(a, b string) string {
	left, right := s.ancestors(a), s.ancestors(b)
	// Choose a shared ancestor with no shared descendant (not an older root).
	for id := range left {
		if !right[id] {
			continue
		}
		newest := true
		for other := range left {
			if other != id && right[other] && s.ancestors(other)[id] {
				newest = false
				break
			}
		}
		if newest {
			return id
		}
	}
	return ""
}
func (s *fakeGitState) tree(path string) (fakeWorktree, error) {
	w, ok := s.worktrees[path]
	if !ok {
		return w, fmt.Errorf("unregistered worktree %s", path)
	}
	return w, nil
}
func (s *fakeGitState) setHead(path, id string) {
	w := s.worktrees[path]
	w.head, w.pending, w.target, w.files = id, false, "", nil
	s.worktrees[path] = w
	if w.branch != "" {
		s.branches[w.branch] = id
	}
}
func (s *fakeGitState) capture(path string, messages ...string) (string, error) {
	w, err := s.tree(path)
	if err != nil {
		return "", err
	}
	files, err := fakeReadTree(w.dir)
	if err != nil {
		return "", err
	}
	if len(fakeChanges(s.commits[w.head].files, files)) == 0 && !w.pending {
		return "", gitops.ErrNothingToCommit
	}
	parents := []string{w.head}
	if w.pending {
		parents = append(parents, w.target)
	}
	id := s.commit(parents, files, messages...)
	s.setHead(path, id)
	return id, nil
}
func (g *fakeGitBound) Bind(ctx context.Context, branch string) (Git, error) {
	err := g.begin(ctx, "Bind", branch)
	defer g.state.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if _, ok := g.state.branches[branch]; !ok {
		return nil, fmt.Errorf("unknown branch %s", branch)
	}
	return &fakeGitBound{state: g.state, branch: branch}, nil
}
func (g *fakeGitBound) Head(ctx context.Context) (string, error) {
	err := g.begin(ctx, "Head", g.branch)
	defer g.state.mu.Unlock()
	return g.state.branches[g.branch], err
}
func (g *fakeGitBound) IntegrationHead(ctx context.Context) (string, error) {
	err := g.begin(ctx, "IntegrationHead", g.branch)
	defer g.state.mu.Unlock()
	if head, ok := g.state.tracking[g.branch]; ok {
		return head, err
	}
	return g.state.branches[g.branch], err
}
func (g *fakeGitBound) BranchHead(ctx context.Context, branch string) (string, bool, error) {
	err := g.begin(ctx, "BranchHead", branch)
	defer g.state.mu.Unlock()
	id, ok := g.state.branches[branch]
	return id, ok, err
}
func (g *fakeGitBound) BranchExists(ctx context.Context, branch string) (bool, error) {
	err := g.begin(ctx, "BranchExists", branch)
	defer g.state.mu.Unlock()
	_, ok := g.state.branches[branch]
	return ok, err
}
func (g *fakeGitBound) CommitExists(ctx context.Context, id string) (bool, error) {
	err := g.begin(ctx, "CommitExists", id)
	defer g.state.mu.Unlock()
	_, ok := g.state.commits[id]
	return ok, err
}
func (g *fakeGitBound) CommitParents(ctx context.Context, id string) ([]string, error) {
	err := g.begin(ctx, "CommitParents", id)
	defer g.state.mu.Unlock()
	if err != nil {
		return nil, err
	}
	commit, ok := g.state.commits[id]
	if !ok {
		return nil, errors.New("unknown parent commit")
	}
	return slices.Clone(commit.parents), nil
}
func (g *fakeGitBound) IsAncestor(ctx context.Context, a, b string) (bool, error) {
	err := g.begin(ctx, "IsAncestor", a, b)
	defer g.state.mu.Unlock()
	if err != nil {
		return false, err
	}
	if _, ok := g.state.commits[a]; !ok {
		return false, errors.New("unknown ancestor commit")
	}
	if _, ok := g.state.commits[b]; !ok {
		return false, errors.New("unknown descendant commit")
	}
	return g.state.ancestors(b)[a], nil
}
func (g *fakeGitBound) RevertCommit(ctx context.Context, from, to, message string) (string, error) {
	err := g.begin(ctx, "RevertCommit", from, to, message)
	defer g.state.mu.Unlock()
	if err != nil {
		return "", err
	}
	before, ok := g.state.commits[from]
	if !ok {
		return "", errors.New("unknown revert start")
	}
	after, ok := g.state.commits[to]
	if !ok {
		return "", errors.New("unknown revert end")
	}
	files := fakeClone(before.files)
	for name := range files {
		if name == "theora.budget.json" || strings.HasPrefix(name, "docs/design/") {
			delete(files, name)
		}
	}
	for name, data := range after.files {
		if name == "theora.budget.json" || strings.HasPrefix(name, "docs/design/") {
			files[name] = data
		}
	}
	return g.state.commit([]string{to}, files, message), nil
}

func (g *fakeGitBound) AddWorktree(ctx context.Context, path, branch, base string) error {
	err := g.begin(ctx, "AddWorktree", path, branch, base)
	defer g.state.mu.Unlock()
	if err != nil {
		return err
	}
	if _, ok := g.state.commits[base]; !ok {
		return errors.New("unknown base commit")
	}
	if _, ok := g.state.branches[branch]; ok {
		return errors.New("task branch already exists")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		return errors.New("worktree path already exists")
	}
	if err := fakeWriteTree(path, g.state.commits[base].files); err != nil {
		return err
	}
	if err := os.WriteFile(path+".owner", []byte(branch), 0600); err != nil {
		return err
	}
	g.state.worktrees[path] = fakeWorktree{branch: branch, head: base, dir: path}
	if branch != "" {
		g.state.branches[branch] = base
	}
	return nil
}
func (g *fakeGitBound) CheckoutDetached(ctx context.Context, path, head string) error {
	err := g.begin(ctx, "CheckoutDetached", path, head)
	defer g.state.mu.Unlock()
	if err != nil {
		return err
	}
	w, err := g.state.tree(path)
	if err != nil {
		return err
	}
	owner, err := os.ReadFile(path + ".owner")
	if err != nil {
		return err
	}
	if w.branch != "" || len(owner) != 0 {
		return errors.New("checkout requires an owned detached worktree")
	}
	commit, ok := g.state.commits[head]
	if !ok {
		return errors.New("unknown checkout commit")
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := os.RemoveAll(filepath.Join(path, entry.Name())); err != nil {
			return err
		}
	}
	if err := fakeWriteTree(path, commit.files); err != nil {
		return err
	}
	g.state.setHead(path, head)
	return nil
}

func (g *fakeGitBound) RemoveWorktree(ctx context.Context, path, branch string) error {
	err := g.begin(ctx, "RemoveWorktree", path, branch)
	defer g.state.mu.Unlock()
	if err != nil {
		return err
	}
	if err := os.RemoveAll(path); err != nil {
		return err
	}
	if err := os.Remove(path + ".owner"); err != nil && !os.IsNotExist(err) {
		return err
	}
	delete(g.state.worktrees, path)
	delete(g.state.branches, branch)
	return nil
}
func (g *fakeGitBound) PrepareIntegration(ctx context.Context) (string, error) {
	err := g.begin(ctx, "PrepareIntegration")
	defer g.state.mu.Unlock()
	if err != nil {
		return "", err
	}
	path := filepath.Join(g.state.dir, ".theora", "worktrees", "integration")
	head := g.state.branches[g.branch]
	if err := fakeWriteTree(path, g.state.commits[head].files); err != nil {
		return "", err
	}
	if err := os.WriteFile(path+".owner", nil, 0600); err != nil {
		return "", err
	}
	g.state.worktrees[path] = fakeWorktree{head: head, dir: path}
	return path, nil
}
func (g *fakeGitBound) Capture(ctx context.Context, path string, message gitops.Message) (string, error) {
	err := g.begin(ctx, "Capture", path, message)
	defer g.state.mu.Unlock()
	if err != nil {
		return "", err
	}
	text, err := fakeCaptureMessage(message)
	if err != nil {
		return "", err
	}
	return g.state.capture(path, text)
}
func (g *fakeGitBound) TaskState(ctx context.Context, path, branch string) (gitops.TaskState, error) {
	err := g.begin(ctx, "TaskState", path, branch)
	defer g.state.mu.Unlock()
	if err != nil {
		return gitops.TaskState{}, err
	}
	if !strings.HasPrefix(branch, "theora/") {
		return gitops.TaskState{}, errors.New("task state requires a task branch")
	}
	w, err := g.state.tree(path)
	if err != nil {
		return gitops.TaskState{}, err
	}
	owner, err := os.ReadFile(path + ".owner")
	if err != nil {
		return gitops.TaskState{}, err
	}
	if string(owner) != branch || w.branch != branch {
		return gitops.TaskState{}, errors.New("worktree ownership or branch mismatch")
	}
	if info, err := os.Stat(path); err != nil {
		return gitops.TaskState{}, err
	} else if !info.IsDir() {
		return gitops.TaskState{}, errors.New("worktree path is not a directory")
	}
	state := gitops.TaskState{Head: w.head}
	if w.pending {
		state.Operations = []string{"MERGE_HEAD=" + w.target}
	}
	return state, nil
}

func (g *fakeGitBound) TaskCommitTree(ctx context.Context, commit string) (string, error) {
	err := g.begin(ctx, "TaskCommitTree", commit)
	defer g.state.mu.Unlock()
	if err != nil {
		return "", err
	}
	value, ok := g.state.commits[commit]
	if !ok {
		return "", errors.New("unknown commit")
	}
	data, err := json.Marshal(value.files)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha1.Sum(data)), nil
}

func (g *fakeGitBound) TaskMoveState(ctx context.Context, path, branch string) (gitops.TaskState, error) {
	err := g.begin(ctx, "TaskMoveState", path, branch)
	defer g.state.mu.Unlock()
	if err != nil {
		return gitops.TaskState{}, err
	}
	if !strings.HasPrefix(branch, "theora/") {
		return gitops.TaskState{}, errors.New("task state requires a task branch")
	}
	w, err := g.state.tree(path)
	if err != nil {
		return gitops.TaskState{}, err
	}
	if w.branch != branch {
		return gitops.TaskState{}, errors.New("move registration branch mismatch")
	}
	info, err := os.Stat(path)
	if err != nil {
		return gitops.TaskState{}, err
	}
	if !info.IsDir() {
		return gitops.TaskState{}, errors.New("worktree path is not a directory")
	}
	state := gitops.TaskState{Head: w.head}
	if w.pending {
		state.Operations = []string{"MERGE_HEAD=" + w.target}
	}
	return state, nil
}

func (g *fakeGitBound) WorktreeHead(ctx context.Context, path string) (string, error) {
	err := g.begin(ctx, "WorktreeHead", path)
	defer g.state.mu.Unlock()
	if err != nil {
		return "", err
	}
	w, err := g.state.tree(path)
	return w.head, err
}
func (g *fakeGitBound) Dirty(ctx context.Context, path string) (bool, error) {
	err := g.begin(ctx, "Dirty", path)
	defer g.state.mu.Unlock()
	if err != nil {
		return false, err
	}
	w, err := g.state.tree(path)
	if err != nil {
		return false, err
	}
	files, err := fakeReadTree(path)
	return w.pending || len(fakeChanges(g.state.commits[w.head].files, files)) > 0, err
}
func (g *fakeGitBound) Local(ctx context.Context, path string, args ...string) (string, error) {
	err := g.begin(ctx, "Local", path, args)
	defer g.state.mu.Unlock()
	if err != nil {
		return "", err
	}
	switch {
	case len(args) == 8 && slices.Equal(args[:6], []string{"diff", "--numstat", "--no-renames", "--no-ext-diff", "--no-textconv", "-z"}) && args[7] == "--":
		return g.localGradeStat(args[6])
	case len(args) == 6 && slices.Equal(args[:3], []string{"diff", "--name-only", "-z"}) && slices.Equal(args[4:], []string{"--", "theora.budget.json"}):
		return g.localBudgetDiff(path, args[3])
	case len(args) == 3 && slices.Equal(args[:2], []string{"checkout", "--detach"}):
		return g.localCheckout(path, args[2])
	case slices.Equal(args, []string{"status", "--porcelain"}):
		return g.localStatus(path)
	case slices.Equal(args, []string{"rev-parse", "--verify", "MERGE_HEAD"}):
		return g.localPending(path)
	}
	return "", fmt.Errorf("unsupported Local argv %v", args)
}

// One line per uncommitted change, like git status --porcelain.
func (g *fakeGitBound) localStatus(path string) (string, error) {
	w, err := g.state.tree(path)
	if err != nil {
		return "", err
	}
	files, err := fakeReadTree(path)
	if err != nil {
		return "", err
	}
	var lines []string
	for _, name := range fakeChanges(g.state.commits[w.head].files, files) {
		lines = append(lines, " M "+name)
	}
	if len(lines) == 0 {
		return "", nil
	}
	return strings.Join(lines, "\n") + "\n", nil
}

func (g *fakeGitBound) localPending(path string) (string, error) {
	w, err := g.state.tree(path)
	if err != nil {
		return "", err
	}
	if !w.pending {
		return "", errors.New("no MERGE_HEAD")
	}
	return w.target, nil
}

func (g *fakeGitBound) localCheckout(path, id string) (string, error) {
	w, err := g.state.tree(path)
	if err != nil {
		return "", err
	}
	c, ok := g.state.commits[id]
	if !ok {
		return "", errors.New("unknown checkout commit")
	}
	if err := fakeWriteTree(path, c.files); err != nil {
		return "", err
	}
	w.branch, w.head = "", id
	g.state.worktrees[path] = w
	return "", nil
}
func (s *fakeGitState) push(commit, branch string) error {
	if _, ok := s.commits[commit]; !ok {
		return errors.New("unknown pushed commit")
	}
	if old := s.remote[branch]; old != "" && !s.ancestors(commit)[old] {
		return errors.New("non-fast-forward")
	}
	s.remote[branch], s.tracking[branch] = commit, commit
	return nil
}
func (g *fakeGitBound) PushCommit(ctx context.Context, remote, commit, branch string) error {
	err := g.begin(ctx, "PushCommit", remote, commit, branch)
	defer g.state.mu.Unlock()
	if err != nil {
		return err
	}
	return g.state.push(commit, branch)
}
func (g *fakeGitBound) Fetch(ctx context.Context, remote, branch string) (gitops.CommandResult, error) {
	err := g.begin(ctx, "Fetch", remote, branch)
	defer g.state.mu.Unlock()
	if err == nil {
		g.state.tracking[branch] = g.state.remote[branch]
	}
	return gitops.CommandResult{}, err
}
func (g *fakeGitBound) RemoteHead(ctx context.Context, remote, branch string) (string, error) {
	err := g.begin(ctx, "RemoteHead", remote, branch)
	defer g.state.mu.Unlock()
	return g.state.tracking[branch], err
}
func (g *fakeGitBound) Upstream(ctx context.Context, branch string) (string, bool, error) {
	err := g.begin(ctx, "Upstream", branch)
	defer g.state.mu.Unlock()
	_, ok := g.state.tracking[branch]
	return "fixture", ok, err
}
func (g *fakeGitBound) FileAt(ctx context.Context, commit, name string) ([]byte, error) {
	err := g.begin(ctx, "FileAt", commit, name)
	defer g.state.mu.Unlock()
	if err != nil {
		return nil, err
	}
	data, ok := g.state.commits[commit].files[name]
	if !ok {
		return nil, gitops.ErrFileNotFound
	}
	return bytes.Clone(data), nil
}
func (g *fakeGitBound) BaseTreeFiles(ctx context.Context, commit string) ([]string, error) {
	err := g.begin(ctx, "BaseTreeFiles", commit)
	defer g.state.mu.Unlock()
	var names []string
	for name := range g.state.commits[commit].files {
		names = append(names, name)
	}
	slices.Sort(names)
	return names, err
}
func (g *fakeGitBound) ChangedFiles(ctx context.Context, base, head string) ([]string, error) {
	err := g.begin(ctx, "ChangedFiles", base, head)
	defer g.state.mu.Unlock()
	return fakeChanges(g.state.commits[base].files, g.state.commits[head].files), err
}
func (g *fakeGitBound) DiffStat(ctx context.Context, base, head string) ([]byte, error) {
	err := g.begin(ctx, "DiffStat", base, head)
	defer g.state.mu.Unlock()
	names := fakeChanges(g.state.commits[base].files, g.state.commits[head].files)
	return []byte(strings.Join(names, "\n")), err
}
func (g *fakeGitBound) RenameBranch(ctx context.Context, from, to string) error {
	err := g.begin(ctx, "RenameBranch", from, to)
	defer g.state.mu.Unlock()
	if err != nil {
		return err
	}
	id, ok := g.state.branches[from]
	if !ok {
		return errors.New("unknown renamed branch")
	}
	if _, ok := g.state.branches[to]; ok {
		return errors.New("rename target already exists")
	}
	g.state.branches[to] = id
	delete(g.state.branches, from)
	for path, w := range g.state.worktrees {
		if w.branch == from {
			w.branch = to
			g.state.worktrees[path] = w
		}
	}
	return nil
}
func (g *fakeGitBound) MoveWorktree(ctx context.Context, from, to string) error {
	err := g.begin(ctx, "MoveWorktree", from, to)
	defer g.state.mu.Unlock()
	if err != nil {
		return err
	}
	w, err := g.state.tree(from)
	if err != nil {
		return err
	}
	if err := os.Rename(from, to); err != nil {
		return err
	}
	w.dir = to
	g.state.worktrees[to] = w
	delete(g.state.worktrees, from)
	return nil
}
func (g *fakeGitBound) Registration(ctx context.Context, path string) (string, string, error) {
	err := g.begin(ctx, "Registration", path)
	defer g.state.mu.Unlock()
	if err != nil {
		return "", "", err
	}
	data, err := os.ReadFile(path + ".owner")
	if os.IsNotExist(err) {
		err = nil
	}
	return g.state.worktrees[path].branch, string(data), err
}
func (g *fakeGitBound) RegisteredBranch(ctx context.Context, path string) (string, bool, error) {
	err := g.begin(ctx, "RegisteredBranch", path)
	defer g.state.mu.Unlock()
	w, ok := g.state.worktrees[path]
	return w.branch, ok, err
}
func (g *fakeGitBound) WriteOwner(path, branch string) error {
	err := g.begin(context.Background(), "WriteOwner", path, branch)
	defer g.state.mu.Unlock()
	if err != nil {
		return err
	}
	return os.WriteFile(path+".owner", []byte(branch), 0600)
}
func (g *fakeGitBound) RemoveOwner(path string) error {
	err := g.begin(context.Background(), "RemoveOwner", path)
	defer g.state.mu.Unlock()
	if err != nil {
		return err
	}
	err = os.Remove(path + ".owner")
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
func (g *fakeGitBound) RemoveRegistered(ctx context.Context, path string) error {
	err := g.begin(ctx, "RemoveRegistered", path)
	defer g.state.mu.Unlock()
	if err != nil {
		return err
	}
	if err := os.RemoveAll(path); err != nil {
		return err
	}
	delete(g.state.worktrees, path)
	return nil
}
func (g *fakeGitBound) DeleteTaskBranch(ctx context.Context, branch string) error {
	err := g.begin(ctx, "DeleteTaskBranch", branch)
	defer g.state.mu.Unlock()
	if err == nil {
		delete(g.state.branches, branch)
	}
	return err
}
func (g *fakeGitBound) Confirmed(ctx context.Context, path, branch string) bool {
	err := g.begin(ctx, "Confirmed", path, branch)
	defer g.state.mu.Unlock()
	data, readErr := os.ReadFile(path + ".owner")
	w, ok := g.state.worktrees[path]
	return err == nil && readErr == nil && ok && w.branch == branch && string(data) == branch
}
func (g *fakeGitBound) Carry(ctx context.Context, path, goal, task string, attempt int) (string, error) {
	err := g.begin(ctx, "Carry", path, goal, task, attempt)
	defer g.state.mu.Unlock()
	if err != nil {
		return "", err
	}
	id, err := g.state.capture(path)
	if errors.Is(err, gitops.ErrNothingToCommit) {
		return g.state.worktrees[path].head, nil
	}
	return id, err
}
func (g *fakeGitBound) AdvanceBranch(ctx context.Context, branch, next, old string) (gitops.CommandResult, error) {
	err := g.begin(ctx, "AdvanceBranch", branch, next, old)
	defer g.state.mu.Unlock()
	if err != nil {
		return gitops.CommandResult{}, err
	}
	for path, tree := range g.state.worktrees {
		if tree.branch == branch {
			return gitops.CommandResult{}, g.state.checkout(path, next, old)
		}
	}
	return gitops.CommandResult{ExitCode: -1}, gitops.ErrBranchNotCheckedOut
}
func (s *fakeGitState) checkout(path, next, old string) error {
	w, err := s.tree(path)
	if err != nil {
		return err
	}
	if w.head != old {
		return &gitops.ErrBranchMoved{Actual: w.head}
	}
	if !s.ancestors(next)[old] {
		return errors.New("checkout cannot fast-forward")
	}
	if err := fakeWriteTree(path, s.commits[next].files); err != nil {
		return err
	}
	s.setHead(path, next)
	return nil
}
func (g *fakeGitBound) FastForwardTask(ctx context.Context, path, next, old string) error {
	err := g.begin(ctx, "FastForwardTask", path, next, old)
	defer g.state.mu.Unlock()
	if err != nil {
		return err
	}
	w, err := g.state.tree(path)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(g.branch, "theora/") || w.branch != g.branch {
		return errors.New("fast-forward requires the owned task branch")
	}
	if g.state.ancestors(w.head)[next] {
		return nil
	}
	return g.state.checkout(path, next, old)
}
func (g *fakeGitBound) StageFiles(ctx context.Context, path string) ([]string, error) {
	err := g.begin(ctx, "StageFiles", path)
	defer g.state.mu.Unlock()
	if err != nil {
		return nil, err
	}
	files, err := fakeReadTree(path)
	names := fakeChanges(g.state.commits[g.state.worktrees[path].head].files, files)
	return slices.DeleteFunc(names, func(name string) bool { _, ok := files[name]; return !ok }), err
}
func (g *fakeGitBound) StagedData(ctx context.Context, path, name string) ([]byte, error) {
	err := g.begin(ctx, "StagedData", path, name)
	defer g.state.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return os.ReadFile(filepath.Join(path, filepath.FromSlash(name)))
}
func (g *fakeGitBound) DropStagedFile(ctx context.Context, path, name string) error {
	err := g.begin(ctx, "DropStagedFile", path, name)
	defer g.state.mu.Unlock()
	if err != nil {
		return err
	}
	err = os.Remove(filepath.Join(path, filepath.FromSlash(name)))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
func (g *fakeGitBound) BuildChanged(ctx context.Context, base, head string) (bool, error) {
	err := g.begin(ctx, "BuildChanged", base, head)
	defer g.state.mu.Unlock()
	for _, name := range fakeChanges(g.state.commits[base].files, g.state.commits[head].files) {
		if strings.HasSuffix(name, ".go") || name == "go.mod" || name == "go.sum" {
			return true, err
		}
	}
	return false, err
}
