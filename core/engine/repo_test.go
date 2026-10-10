package engine

import (
	"testing"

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
