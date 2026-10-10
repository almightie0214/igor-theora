package engine

import (
	"testing"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestEngineReusesRepository(t *testing.T) {
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "t1"}}, nil)
	f.gitCmd("checkout", "-q", "-b", "other")
	f.gitCmd("-c", "user.name=Test", "-c", "user.email=test@local", "commit", "-q", "--allow-empty", "-m", "other")
	other := f.gitCmd("rev-parse", "HEAD")
	f.gitCmd("checkout", "-q", "main")
	if other == f.base {
		t.Fatal("other branch must have its own commit")
	}
	mainRepo, err := f.e.repo(f.ctx, "main")
	if err != nil {
		t.Fatal(err)
	}
	opened := f.e.opened
	if opened == nil {
		t.Fatal("first call did not keep the opened repository")
	}
	otherRepo, err := f.e.repo(f.ctx, "other")
	if err != nil {
		t.Fatal(err)
	}
	if f.e.opened != opened {
		t.Fatal("second call replaced the opened repository")
	}
	if head, err := mainRepo.Head(f.ctx); err != nil || head != f.base {
		t.Fatalf("main head = %q, %v; want %q", head, err, f.base)
	}
	if head, err := otherRepo.Head(f.ctx); err != nil || head != other {
		t.Fatalf("other head = %q, %v; want %q", head, err, other)
	}
	if repo, err := f.e.repo(f.ctx, "missing"); err == nil || repo != nil {
		t.Fatalf("missing branch = %v, %v; want error", repo, err)
	}
	if f.e.opened != opened {
		t.Fatal("missing branch dropped the opened repository")
	}
	if head, err := opened.Head(f.ctx); err != nil || head != f.base {
		t.Fatalf("opened head = %q, %v; want %q", head, err, f.base)
	}
}

func TestEngineUsesDepsRepository(t *testing.T) {
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "t1"}}, nil)
	f.gitCmd("checkout", "-q", "-b", "other")
	f.gitCmd("-c", "user.name=Test", "-c", "user.email=test@local", "commit", "-q", "--allow-empty", "-m", "other")
	other := f.gitCmd("rev-parse", "HEAD")
	f.gitCmd("checkout", "-q", "main")
	if other == f.base {
		t.Fatal("other branch must have its own commit")
	}
	heads := map[string]string{"main": f.base, "other": other}

	// A *gitops.Repo in Deps.Git is used as is. ProjectPath points at a
	// directory that is not a repository, so an Open here would fail.
	direct := New(Deps{Git: f.git, ProjectPath: t.TempDir(), Branch: "main"})
	checkBranchHeads(t, f, direct, heads)
	if direct.opened != f.git {
		t.Fatalf("direct: opened = %p, want Deps.Git %p", direct.opened, f.git)
	}
	if head, err := f.git.Head(f.ctx); err != nil || head != f.base {
		t.Fatalf("Deps.Git head = %q, %v; want %q", head, err, f.base)
	}

	// A wrapper is not a *gitops.Repo, so the project is opened afresh.
	wrapped := New(Deps{Git: &pushGit{Git: f.git}, ProjectPath: f.dir, Branch: "main"})
	checkBranchHeads(t, f, wrapped, heads)
	if wrapped.opened == nil || wrapped.opened == f.git {
		t.Fatalf("wrapped: opened = %p, want a new repository other than %p", wrapped.opened, f.git)
	}
	if head, err := wrapped.opened.Head(f.ctx); err != nil || head != f.base {
		t.Fatalf("wrapped opened head = %q, %v; want %q", head, err, f.base)
	}
}

// checkBranchHeads calls e.repo for each branch and checks that the returned
// repository's Head is that branch's commit and that opened stays the same.
func checkBranchHeads(t *testing.T, f *fixture, e *Engine, heads map[string]string) {
	var first *gitops.Repo
	for i, branch := range []string{"other", "main"} {
		repo, err := e.repo(f.ctx, branch)
		if err != nil {
			t.Fatalf("%s: %v", branch, err)
		}
		if i == 0 {
			first = e.opened
		} else if e.opened != first {
			t.Fatalf("%s: opened changed between calls", branch)
		}
		if head, err := repo.Head(f.ctx); err != nil || head != heads[branch] {
			t.Fatalf("%s head = %q, %v; want %q", branch, head, err, heads[branch])
		}
	}
}

func TestEngineRepositoryOpenFailureIsNotKept(t *testing.T) {
	t.Parallel()
	e := &Engine{deps: Deps{ProjectPath: t.TempDir(), Branch: "main"}}
	for i := 0; i < 2; i++ {
		if repo, err := e.repo(t.Context(), "main"); err == nil || repo != nil {
			t.Fatalf("call %d = %v, %v; want open error", i, repo, err)
		}
		if e.opened != nil {
			t.Fatalf("call %d kept a failed open", i)
		}
	}
}
