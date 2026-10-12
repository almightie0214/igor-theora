package engine

import (
	"bytes"
	"context"
	"crypto/sha1"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/almightie0214/igor-theora/core/gitops"
)

type fakeCommit struct {
	parents []string
	files   map[string][]byte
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
	fail                       map[string]error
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
	s := &fakeGitState{commits: map[string]fakeCommit{}, branches: map[string]string{}, remote: map[string]string{}, tracking: map[string]string{}, worktrees: map[string]fakeWorktree{}, fail: map[string]error{}, dir: dir}
	id := s.commit(nil, files)
	s.branches[branch], s.remote[branch], s.tracking[branch] = id, id, id
	s.worktrees[dir] = fakeWorktree{branch: branch, head: id, dir: dir}
	return &fakeGit{&fakeGitBound{state: s, branch: branch}}, fakeWriteTree(dir, files)
}

// begin holds the single state lock through filesystem and map changes.
// Every public operation records its own name, including one-shot failures.
func (g *fakeGitBound) begin(ctx context.Context, method string, args ...any) error {
	g.state.mu.Lock()
	g.state.calls = append(g.state.calls, fmt.Sprintf("%s %v", method, args))
	err := g.state.fail[method]
	delete(g.state.fail, method)
	if err != nil {
		return err
	}
	return ctx.Err()
}
func (g *fakeGitBound) failNext(method string, err error) {
	g.state.mu.Lock()
	defer g.state.mu.Unlock()
	g.state.fail[method] = err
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
func (s *fakeGitState) commit(parents []string, files map[string][]byte) string {
	s.sequence++
	id := fmt.Sprintf("%x", sha1.Sum([]byte(fmt.Sprintf("fake commit %d", s.sequence))))
	s.commits[id] = fakeCommit{parents: slices.Clone(parents), files: fakeClone(files)}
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
func (s *fakeGitState) mergeFiles(head, candidate string) (map[string][]byte, []string) {
	base := s.commits[s.base(head, candidate)].files
	left, right := s.commits[head].files, s.commits[candidate].files
	out := fakeClone(left)
	var conflicts []string
	for _, name := range fakeChanges(base, right) {
		lv, lp := left[name]
		rv, rp := right[name]
		bv, bp := base[name]
		changed := lp != bp || !bytes.Equal(lv, bv)
		if changed && (lp != rp || !bytes.Equal(lv, rv)) {
			conflicts = append(conflicts, name)
			continue
		}
		if rp {
			out[name] = bytes.Clone(rv)
		} else {
			delete(out, name)
		}
	}
	return out, conflicts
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
func (s *fakeGitState) capture(path string) (string, error) {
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
	id := s.commit(parents, files)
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
	return slices.Clone(g.state.commits[id].parents), err
}
func (g *fakeGitBound) IsAncestor(ctx context.Context, a, b string) (bool, error) {
	err := g.begin(ctx, "IsAncestor", a, b)
	defer g.state.mu.Unlock()
	return g.state.ancestors(b)[a], err
}
func (g *fakeGitBound) MergeBase(ctx context.Context, a, b string) (string, gitops.CommandResult, error) {
	err := g.begin(ctx, "MergeBase", a, b)
	defer g.state.mu.Unlock()
	id := g.state.base(a, b)
	if err == nil && id == "" {
		err = errors.New("no merge base")
	}
	return id, gitops.CommandResult{}, err
}
func (g *fakeGitBound) RevList(ctx context.Context, from, to string) ([]string, gitops.CommandResult, error) {
	err := g.begin(ctx, "RevList", from, to)
	defer g.state.mu.Unlock()
	left, right := g.state.ancestors(from), g.state.ancestors(to)
	var ids []string
	for id := range right {
		if !left[id] {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids, gitops.CommandResult{}, err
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
	return g.state.capture(path)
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
func (g *fakeGitBound) Merge(ctx context.Context, path, head, candidate string) (string, error) {
	err := g.begin(ctx, "Merge", path, head, candidate)
	defer g.state.mu.Unlock()
	if err != nil {
		return "", err
	}
	if g.state.ancestors(candidate)[head] {
		return candidate, nil
	}
	if err := fakeWriteTree(path, g.state.commits[head].files); err != nil {
		return "", err
	}
	g.state.setHead(path, head)
	if g.state.ancestors(head)[candidate] {
		return "", errors.New("empty merge commit")
	}
	files, conflicts := g.state.mergeFiles(head, candidate)
	if len(conflicts) > 0 {
		return "", &gitops.ErrMergeConflict{Files: conflicts}
	}
	if err := fakeWriteTree(path, files); err != nil {
		return "", err
	}
	id := g.state.commit([]string{head, candidate}, files)
	g.state.setHead(path, id)
	return id, nil
}
func (g *fakeGitBound) Local(ctx context.Context, path string, args ...string) (string, error) {
	err := g.begin(ctx, "Local", path, args)
	defer g.state.mu.Unlock()
	if len(args) != 3 {
		return "", fmt.Errorf("unsupported Local argv %v", args)
	}
	checkout := args[0] == "checkout" && args[1] == "--detach"
	pending := slices.Equal(args, []string{"rev-parse", "--verify", "MERGE_HEAD"})
	if !checkout && !pending {
		return "", fmt.Errorf("unsupported Local argv %v", args)
	}
	if err != nil {
		return "", err
	}
	w, err := g.state.tree(path)
	if err != nil {
		return "", err
	}
	if pending {
		if w.pending {
			return w.target, nil
		}
		return "", errors.New("no MERGE_HEAD")
	}
	c, ok := g.state.commits[args[2]]
	if !ok {
		return "", errors.New("unknown checkout commit")
	}
	if err := fakeWriteTree(path, c.files); err != nil {
		return "", err
	}
	w.branch, w.head = "", args[2]
	g.state.worktrees[path] = w
	return "", nil
}
func (g *fakeGitBound) MergeHead(ctx context.Context, path, commit string) ([]string, error) {
	err := g.begin(ctx, "MergeHead", path, commit)
	defer g.state.mu.Unlock()
	if err != nil {
		return nil, err
	}
	w, err := g.state.tree(path)
	if err != nil {
		return nil, err
	}
	if w.pending {
		return slices.Clone(w.files), nil
	}
	files, err := fakeReadTree(path)
	if err != nil {
		return nil, err
	}
	if len(fakeChanges(g.state.commits[w.head].files, files)) > 0 {
		return nil, gitops.ErrMergeRefused
	}
	if g.state.ancestors(w.head)[commit] {
		return nil, nil
	}
	merged, conflicts := g.state.mergeFiles(w.head, commit)
	if err := fakeWriteTree(path, merged); err != nil {
		return nil, err
	}
	if len(conflicts) > 0 {
		w.pending, w.target, w.files = true, commit, slices.Clone(conflicts)
		g.state.worktrees[path] = w
		return conflicts, nil
	}
	id := g.state.commit([]string{w.head, commit}, merged)
	g.state.setHead(path, id)
	return nil, nil
}
func (g *fakeGitBound) PendingMerge(ctx context.Context, path string) bool {
	err := g.begin(ctx, "PendingMerge", path)
	defer g.state.mu.Unlock()
	return err == nil && g.state.worktrees[path].pending
}
func (g *fakeGitBound) ConflictFiles(ctx context.Context, path string) ([]string, error) {
	err := g.begin(ctx, "ConflictFiles", path)
	defer g.state.mu.Unlock()
	return slices.Clone(g.state.worktrees[path].files), err
}
func (g *fakeGitBound) AbortMerge(ctx context.Context, path string) error {
	err := g.begin(ctx, "AbortMerge", path)
	defer g.state.mu.Unlock()
	if err != nil {
		return err
	}
	w, err := g.state.tree(path)
	if err != nil {
		return err
	}
	if !w.pending {
		return errors.New("no merge to abort")
	}
	if err := fakeWriteTree(path, g.state.commits[w.head].files); err != nil {
		return err
	}
	g.state.setHead(path, w.head)
	return nil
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
func (g *fakeGitBound) Push(ctx context.Context, remote, branch string) error {
	err := g.begin(ctx, "Push", remote, branch)
	defer g.state.mu.Unlock()
	if err != nil {
		return err
	}
	return g.state.push(g.state.branches[branch], branch)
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
func (s *fakeGitState) forward(branch, next, old string) error {
	if actual := s.branches[branch]; actual != old {
		return &gitops.ErrBranchMoved{Actual: actual}
	}
	if old != "" && !s.ancestors(next)[old] {
		return errors.New("branch cannot fast-forward")
	}
	s.branches[branch] = next
	return nil
}
func (g *fakeGitBound) UpdateBranch(ctx context.Context, next, old string) error {
	err := g.begin(ctx, "UpdateBranch", next, old)
	defer g.state.mu.Unlock()
	if err != nil {
		return err
	}
	return g.state.forward(g.branch, next, old)
}
func (g *fakeGitBound) AdvanceBranch(ctx context.Context, branch, next, old string) (gitops.CommandResult, error) {
	err := g.begin(ctx, "AdvanceBranch", branch, next, old)
	defer g.state.mu.Unlock()
	if err == nil {
		err = g.state.forward(branch, next, old)
	}
	return gitops.CommandResult{}, err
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
func (g *fakeGitBound) FastForwardCheckout(ctx context.Context, path, next, old string) error {
	err := g.begin(ctx, "FastForwardCheckout", path, next, old)
	defer g.state.mu.Unlock()
	if err != nil {
		return err
	}
	return g.state.checkout(path, next, old)
}
func (g *fakeGitBound) FastForwardTask(ctx context.Context, path, next, old string) error {
	err := g.begin(ctx, "FastForwardTask", path, next, old)
	defer g.state.mu.Unlock()
	if err != nil {
		return err
	}
	return g.state.checkout(path, next, old)
}
func (g *fakeGitBound) PrimaryCheckout(ctx context.Context) (string, bool, error) {
	err := g.begin(ctx, "PrimaryCheckout")
	defer g.state.mu.Unlock()
	for path, w := range g.state.worktrees {
		if w.branch == g.branch {
			return path, true, err
		}
	}
	return "", false, err
}
func (g *fakeGitBound) StashCheckout(ctx context.Context, path string) error {
	err := g.begin(ctx, "StashCheckout", path)
	defer g.state.mu.Unlock()
	if err != nil {
		return err
	}
	w, err := g.state.tree(path)
	if err != nil {
		return err
	}
	return fakeWriteTree(path, g.state.commits[w.head].files)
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

// The following operations are not used for Git-result assertions on the fake.
// They remain recorded and fault-injectable; their disk-specific tests use Git.
func (g *fakeGitBound) Salvage(ctx context.Context, path, base, patch string) (int, error) {
	err := g.begin(ctx, "Salvage", path, base, patch)
	defer g.state.mu.Unlock()
	return 0, err
}
func (g *fakeGitBound) UpstreamLog(ctx context.Context, from, to string) ([]string, error) {
	err := g.begin(ctx, "UpstreamLog", from, to)
	defer g.state.mu.Unlock()
	return nil, err
}
func (g *fakeGitBound) ResolveBudgetConflict(ctx context.Context, path string) (bool, error) {
	err := g.begin(ctx, "ResolveBudgetConflict", path)
	defer g.state.mu.Unlock()
	return false, err
}
func (g *fakeGitBound) PrepareGoalDesign(ctx context.Context, goal string) (string, error) {
	err := g.begin(ctx, "PrepareGoalDesign", goal)
	defer g.state.mu.Unlock()
	return "", err
}
func (g *fakeGitBound) CommitGoalDesign(ctx context.Context, path, goal, hash string) (string, error) {
	err := g.begin(ctx, "CommitGoalDesign", path, goal, hash)
	defer g.state.mu.Unlock()
	return "", err
}
func (g *fakeGitBound) LatestDesignHash(ctx context.Context, head, goal string) (string, error) {
	err := g.begin(ctx, "LatestDesignHash", head, goal)
	defer g.state.mu.Unlock()
	return "", err
}
