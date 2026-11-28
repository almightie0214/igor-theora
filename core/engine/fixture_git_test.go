package engine

import (
	"context"
	"fmt"
	"github.com/almightie0214/igor-theora/core/gitops"
	"strings"
	"testing"
)

func (f *fixture) commit(files map[string]string) string {
	return f.commitNamed(files, "Fixture change")
}

func (f *fixture) commitNamed(files map[string]string, summary string) string {
	for name, body := range files {
		f.write(name, body)
	}
	id, err := f.git.Capture(f.ctx, f.dir, gitops.Message{Summary: summary, Task: "G-1/T-1", Attempt: 1, Round: 1})
	if err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f *fixture) head() string {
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

func (f *fixture) resetHead(commit string) {
	f.resetTree(f.dir, commit)
}

func (f *fixture) resetTree(path, commit string) {
	g := f.git.(*fakeGit)
	g.state.mu.Lock()
	defer g.state.mu.Unlock()
	record, ok := g.state.commits[commit]
	if !ok {
		f.t.Error("unknown reset commit")
		return
	}
	if err := fakeWriteTree(path, record.files); err != nil {
		f.t.Error(err)
		return
	}
	g.state.setHead(path, commit)
}

func (f *fixture) orphanCommit(files map[string]string) string {
	g := f.git.(*fakeGit)
	g.state.mu.Lock()
	defer g.state.mu.Unlock()
	tree := fakeClone(g.state.commits[f.base].files)
	for name, body := range files {
		tree[name] = []byte(body)
	}
	return g.state.commit(nil, tree, "orphan")
}

func (f *fixture) captureTree(path string) string {
	id, err := f.git.Capture(f.ctx, path, gitops.Message{Summary: "Implementer commit", Task: "G-1/T-1", Attempt: 1, Round: 1})
	if err != nil {
		f.t.Error(err)
	}
	return id
}

func (f *fixture) remoteHead() string {
	id, err := f.git.RemoteHead(context.Background(), "fixture", "main")
	if err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f *fixture) publishedHead() string {
	g := f.git.(*fakeGit)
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
	g := f.git.(*fakeGit)
	g.state.mu.Lock()
	defer g.state.mu.Unlock()
	return strings.TrimSpace(g.state.commits[commit].message)
}

func (f *fixture) commitSubject(commit string) string {
	subject, _, _ := strings.Cut(f.commitMessage(commit), "\n")
	return subject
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
