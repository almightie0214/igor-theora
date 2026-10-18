package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/gitops"
)

func (f *fixture) openGit() {
	if err := copyDir(fixtureTemplate, f.dir); err != nil {
		f.t.Fatal(err)
	}
	f.base = f.gitCmd("rev-parse", "HEAD")
	f.fixtureRemote = f.t.TempDir()
	f.gitCmd("init", "--bare", f.fixtureRemote)
	f.gitCmd("remote", "add", "fixture", f.fixtureRemote)
	f.gitCmd("push", "-u", "fixture", "main")
	repo, err := gitops.Open(f.ctx, f.dir, "main")
	if err != nil {
		f.t.Fatal(err)
	}
	f.git = RepoGit{Repo: repo}
}

func (f *fixture) commit(files map[string]string) string {
	return f.commitNamed(files, "Fixture change")
}

func (f *fixture) commitNamed(files map[string]string, summary string) string {
	for name, body := range files {
		f.write(name, body)
	}
	if _, ok := f.git.(*fakeGit); !ok {
		f.gitCmd("add", "-A")
		f.gitCmd("commit", "-qm", summary)
		return f.head()
	}
	id, err := f.git.Capture(f.ctx, f.dir, gitops.Message{Summary: summary, Task: "g1/t1", Attempt: 1, Round: 1})
	if err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f *fixture) head() string {
	if _, ok := f.git.(*fakeGit); !ok {
		return f.gitCmd("rev-parse", "HEAD")
	}
	id, err := f.git.Head(f.ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f *fixture) branchHead(branch string) string {
	id, ok, err := f.git.BranchHead(f.ctx, branch)
	if err != nil || !ok {
		f.t.Fatalf("branch %s: %v (exists %t)", branch, err, ok)
	}
	return id
}

func (f *fixture) fileAt(commit, path string) string {
	data, err := f.git.FileAt(f.ctx, commit, path)
	if err != nil {
		f.t.Fatal(err)
	}
	return string(data)
}

func (f *fixture) emptyCommit() string {
	g, ok := f.git.(*fakeGit)
	if !ok {
		f.gitCmd("commit", "--allow-empty", "-qm", "Move fixture head")
		return f.head()
	}
	g.state.mu.Lock()
	defer g.state.mu.Unlock()
	old := g.state.worktrees[f.dir].head
	next := g.state.commit([]string{old}, g.state.commits[old].files)
	g.state.setHead(f.dir, next)
	return next
}

func (f *fixture) resetHead(commit string) {
	g, ok := f.git.(*fakeGit)
	if !ok {
		f.gitCmd("reset", "--hard", commit)
		return
	}
	g.state.mu.Lock()
	defer g.state.mu.Unlock()
	record, ok := g.state.commits[commit]
	if !ok {
		f.t.Fatal("unknown reset commit")
	}
	if err := fakeWriteTree(f.dir, record.files); err != nil {
		f.t.Fatal(err)
	}
	g.state.setHead(f.dir, commit)
}

func (f *fixture) remoteHead() string {
	id, err := f.git.RemoteHead(context.Background(), "fixture", "main")
	if err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f *fixture) publishedHead() string {
	g, ok := f.git.(*fakeGit)
	if !ok {
		return f.gitCmd("--git-dir="+f.fixtureRemote, "rev-parse", "main")
	}
	g.state.mu.Lock()
	defer g.state.mu.Unlock()
	return g.state.remote["main"]
}

func (f *fixture) treeHead(path string) string {
	id, err := f.git.WorktreeHead(f.ctx, path)
	if err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f *fixture) parents(commit string) []string {
	ids, err := f.git.CommitParents(f.ctx, commit)
	if err != nil {
		f.t.Fatal(err)
	}
	return ids
}

func (f *fixture) commitCount(base, head string) string {
	return fmt.Sprint(countCommits(f.t, f.ctx, f.git, base, head))
}

// countCommits counts every ancestor of head that is not an ancestor of base.
func countCommits(t *testing.T, ctx context.Context, git Git, base, head string) int {
	seen := map[string]bool{}
	pending := []string{head}
	count := 0
	for len(pending) > 0 {
		id := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if seen[id] {
			continue
		}
		seen[id] = true
		before, err := git.IsAncestor(ctx, id, base)
		if err != nil {
			t.Fatal(err)
		}
		if before {
			continue
		}
		parents, err := git.CommitParents(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		count++
		pending = append(pending, parents...)
	}
	return count
}

func (f *fixture) commitMessage(commit string) string {
	g, ok := f.git.(*fakeGit)
	if !ok {
		return f.gitCmd("show", "-s", "--format=%B", commit)
	}
	g.state.mu.Lock()
	defer g.state.mu.Unlock()
	return strings.TrimSpace(g.state.commits[commit].message)
}

func (f *fixture) commitSubject(commit string) string {
	subject, _, _ := strings.Cut(f.commitMessage(commit), "\n")
	return subject
}

func (f *fixture) subjectLog(head string) string {
	lines, err := f.git.UpstreamLog(f.ctx, f.base, head)
	if err != nil {
		f.t.Fatal(err)
	}
	var subjects []string
	for _, line := range lines {
		_, subject, _ := strings.Cut(line, " ")
		subjects = append(subjects, subject)
	}
	return strings.Join(subjects, "\n")
}

func (f *fixture) calls(method string) []string {
	g, ok := f.git.(*fakeGit)
	if !ok {
		f.t.Fatal("fake git fixture required")
	}
	g.state.mu.Lock()
	defer g.state.mu.Unlock()
	var calls []string
	for _, call := range g.state.calls {
		if strings.HasPrefix(call, method+" ") {
			calls = append(calls, call)
		}
	}
	return calls
}

func (f *fixture) failNext(method string, err error) {
	g, ok := f.git.(*fakeGit)
	if !ok {
		f.t.Fatal("fake git fixture required")
	}
	g.failNext(method, err)
}

func TestFixtureDefaultsToFakeGit(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	if _, ok := f.git.(*fakeGit); !ok {
		t.Fatalf("Git type = %T", f.git)
	}
	if _, err := os.Stat(filepath.Join(f.dir, ".git")); !os.IsNotExist(err) {
		t.Fatalf("fixture .git: %v", err)
	}
	g := f.git.(*fakeGit)
	if len(f.base) != 40 || f.base != f.head() || f.base != f.branchHead("main") {
		t.Fatal("initial refs differ")
	}
	g.state.mu.Lock()
	remote, tracking := g.state.remote["main"], g.state.tracking["main"]
	g.state.mu.Unlock()
	if remote != f.base || tracking != f.base || f.fixtureRemote != "" {
		t.Fatal("initial remote differs or real remote created")
	}
	files, err := fakeReadTree(fixtureTemplate)
	if err != nil {
		t.Fatal(err)
	}
	actual, err := fakeReadTree(f.dir)
	if err != nil || !reflect.DeepEqual(actual, files) {
		t.Fatalf("template files: %v", err)
	}
	for name, data := range files {
		if f.fileAt(f.base, name) != string(data) {
			t.Fatal(name)
		}
	}
}

func TestFixtureFakeAccessors(t *testing.T) {
	t.Parallel()
	f := newIssueFixture(t, oneTask(), nil, 0)
	if _, ok := f.git.(*fakeGit); !ok || f.task("t1").GoalID != "g1" {
		t.Fatal("issue fixture is not fake")
	}
	base := f.base
	id := f.commit(map[string]string{"nested/task.txt": "changed\n"})
	if id == base || f.head() != id || f.branchHead("main") != id || f.fileAt(id, "nested/task.txt") != "changed\n" {
		t.Fatal("commit did not update main and files")
	}
	if len(f.calls("Capture")) != 1 || len(f.calls("Capt")) != 0 {
		t.Fatal("method filtering")
	}
	calls := f.calls("Capture")
	calls[0] = "modified"
	if f.calls("Capture")[0] == "modified" {
		t.Fatal("calls aliases stored state")
	}
	errHead := errors.New("head unavailable")
	f.failNext("Head", errHead)
	if _, err := f.git.Head(f.ctx); !errors.Is(err, errHead) {
		t.Fatal(err)
	}
	if f.head() != id {
		t.Fatal("failure was not consumed once")
	}
}

func TestFixtureFakeRevisionAccessors(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	first := f.commit(map[string]string{"note.txt": "unchanged file\n"})
	next := f.emptyCommit()
	if next == first || f.head() != next || f.treeHead(f.dir) != next || f.branchHead("main") != next {
		t.Fatal("empty commit did not advance the checkout")
	}
	if got := f.parents(next); len(got) != 1 || got[0] != first || f.commitCount(f.base, next) != "2" {
		t.Fatal("wrong revision ancestry", got)
	}
	if f.fileAt(first, "note.txt") != f.fileAt(next, "note.txt") {
		t.Fatal("empty commit changed files")
	}
	f.moveMain("HEAD")
	f.resetHead(first)
	if f.head() != first || f.treeHead(f.dir) != first || f.branchHead("main") != first || f.remoteHead() != next {
		t.Fatal("reset changed the wrong refs")
	}
	f.cancel()
	if f.remoteHead() != next {
		t.Fatal("published head cannot be inspected after cancellation")
	}
}

func TestFixtureFakeGate(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.setGate(childArgs("pass"), childArgs("pass"))
	if f.base != f.head() || f.fileAt(f.base, "theora.gate.json") != gateFile(childArgs("pass"), childArgs("pass")) {
		t.Fatal("gate definition not committed")
	}
	remote, err := f.git.RemoteHead(f.ctx, "fixture", "main")
	if err != nil || remote != f.base {
		t.Fatal("gate definition not published", err)
	}
	f.done()
	if f.task("t1").MergedCommit == "" || len(f.calls("PushCommit")) == 0 {
		t.Fatal("fake lifecycle did not publish task")
	}
}
