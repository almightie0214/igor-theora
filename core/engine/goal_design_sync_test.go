package engine

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
)

// Count only the design queries, delegating every operation to real Git.
type countedDesignGit struct {
	Git
	mu                  sync.Mutex
	heads, files, bases map[string]int
	readErr, baseErr    error
}

func (g *countedDesignGit) GitRepo() *gitops.Repo { return repoFromGit(g.Git) }

func (g *countedDesignGit) BranchHead(ctx context.Context, branch string) (string, bool, error) {
	g.mu.Lock()
	g.heads[branch]++
	g.mu.Unlock()
	return g.Git.BranchHead(ctx, branch)
}

func (g *countedDesignGit) FileAt(ctx context.Context, head, name string) ([]byte, error) {
	data, err := g.Git.FileAt(ctx, head, name)
	g.mu.Lock()
	defer g.mu.Unlock()
	g.files[name]++
	if g.readErr != nil {
		return nil, g.readErr
	}
	return data, err
}

func (g *countedDesignGit) GoalDesignBase(ctx context.Context, goal, head, main string) (string, bool, error) {
	base, managed, err := g.Git.GoalDesignBase(ctx, goal, head, main)
	g.mu.Lock()
	defer g.mu.Unlock()
	g.bases[goal]++
	if g.baseErr != nil {
		return "", false, g.baseErr
	}
	return base, managed, err
}

func (g *countedDesignGit) counts(goal string) (int, int, int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.heads["goal/"+goal], g.files["docs/design/"+goal+".md"], g.bases[goal]
}

func newDesignSyncFixture(t *testing.T, design string) (*fixture, *countedDesignGit) {
	f := newFixture(t, oneTask(), nil)
	updateDesign(t, f, design)
	prepareRelease(f)
	// A fresh instance has no synchronization memory, just like process startup.
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	g := &countedDesignGit{Git: f.git, heads: map[string]int{}, files: map[string]int{}, bases: map[string]int{}}
	f.e.deps.Git = g
	return f, g
}

func TestGoalDesignSyncSkipsUnchangedHead(t *testing.T) {
	t.Parallel()
	f, g := newDesignSyncFixture(t, "")
	if err := f.db.AddGoal(f.ctx, graph.Goal{ID: "g2", Title: "Second", Spec: "No design"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	f.gitCmd("branch", "goal/g2", f.base)
	for range 5 {
		f.tick()
	}
	for _, goal := range []string{"g1", "g2"} {
		heads, files, bases := g.counts(goal)
		if heads != 5 || files != 1 || bases != 1 {
			t.Fatalf("%s: heads=%d files=%d bases=%d; want 5,1,1", goal, heads, files, bases)
		}
	}
}

func TestGoalDesignSyncAfterHeadMove(t *testing.T) {
	t.Parallel()
	f, g := newDesignSyncFixture(t, "Card design\n")
	f.tick()
	before := f.gitCmd("rev-parse", "goal/g1")
	f.gitCmd("checkout", "goal/g1")
	f.write("docs/design/g1.md", "Changed outside the card\n")
	f.gitCmd("add", "docs/design/g1.md")
	f.gitCmd("commit", "-m", "Change Goal design")
	moved := f.gitCmd("rev-parse", "HEAD")
	f.gitCmd("checkout", "main")
	f.tick()
	if moved == before || f.gitCmd("rev-parse", "goal/g1^") != moved || f.gitCmd("show", "goal/g1:docs/design/g1.md") != "Card design" {
		t.Fatal("new head was not checked and corrected in a separate design commit")
	}
	if _, files, bases := g.counts("g1"); files != 2 || bases != 0 {
		t.Fatalf("head move queries: files=%d bases=%d; want 2,0", files, bases)
	}
	corrected := f.gitCmd("rev-parse", "goal/g1")
	// Undo the automatic design commit before the next observation. The head
	// that needed correction must not be remembered as already synchronized.
	f.gitCmd("update-ref", "refs/heads/goal/g1", moved, corrected)
	f.tick()
	if f.gitCmd("rev-parse", "goal/g1^") != moved || f.gitCmd("show", "goal/g1:docs/design/g1.md") != "Card design" {
		t.Fatal("rolled-back design commit was skipped instead of corrected again")
	}
	if _, files, _ := g.counts("g1"); files != 3 {
		t.Fatalf("rolled-back head was not queried again: files=%d", files)
	}
	corrected = f.gitCmd("rev-parse", "goal/g1")
	for range 3 {
		f.tick()
	}
	if _, files, _ := g.counts("g1"); files != 4 || f.gitCmd("rev-parse", "goal/g1") != corrected {
		t.Fatalf("corrected head was not checked once then skipped: files=%d", files)
	}
}

func TestGoalDesignSyncAfterCardUpdate(t *testing.T) {
	t.Parallel()
	f, g := newDesignSyncFixture(t, "")
	f.tick()
	head := f.gitCmd("rev-parse", "goal/g1")
	updateDesign(t, f, "Updated card design\n")
	if f.gitCmd("rev-parse", "goal/g1") != head {
		t.Fatal("card update unexpectedly moved head before tick")
	}
	f.tick()
	if f.gitCmd("rev-parse", "goal/g1^") != head || f.gitCmd("show", "goal/g1:docs/design/g1.md") != "Updated card design" {
		t.Fatal("same-head card update was not committed")
	}
	if _, files, bases := g.counts("g1"); files != 2 || bases != 1 {
		t.Fatalf("card update queries: files=%d bases=%d; want 2,1", files, bases)
	}
	f.tick() // Inspect the new head, then remember it.
	f.tick()
	if _, files, _ := g.counts("g1"); files != 3 {
		t.Fatalf("updated head was not checked once: files=%d", files)
	}
	updateDesign(t, f, "")
	f.tick()
	if f.gitOK("cat-file", "-e", "goal/g1:docs/design/g1.md") {
		t.Fatal("clearing the cached design did not remove its file")
	}
	f.tick()
	f.tick()
	if _, files, bases := g.counts("g1"); files != 7 || bases != 3 {
		t.Fatalf("clear and new-head queries: files=%d bases=%d; want 7,3", files, bases)
	}
}

func TestGoalDesignSyncAfterReset(t *testing.T) {
	t.Parallel()
	f, g := newDesignSyncFixture(t, "")
	f.tick()
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.tick()
	f.tick()
	if heads, files, bases := g.counts("g1"); heads != 3 || files != 2 || bases != 2 {
		t.Fatalf("reset queries: heads=%d files=%d bases=%d; want 3,2,2", heads, files, bases)
	}
}

func TestGoalDesignSyncAfterWriteWithSameHead(t *testing.T) {
	t.Parallel()
	f, g := newDesignSyncFixture(t, "Unchanged design\n")
	f.tick()
	head := f.gitCmd("rev-parse", "goal/g1")
	next, err := f.e.commitGoalDesign(f.ctx, "g1", head)
	if err != nil || next != head {
		t.Fatal("matching design write should succeed without another commit", next, err)
	}
	f.tick()
	f.tick()
	if _, files, _ := g.counts("g1"); files != 2 {
		t.Fatalf("successful no-op write did not invalidate synchronization: files=%d", files)
	}
}

func TestGoalDesignSyncWaitsForBranch(t *testing.T) {
	t.Parallel()
	f, g := newDesignSyncFixture(t, "")
	if err := f.db.AddGoal(f.ctx, graph.Goal{ID: "g2", Title: "Second", Spec: "No design"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	f.tick()
	if _, files, bases := g.counts("g2"); files != 0 || bases != 0 {
		t.Fatal("missing branch queried design", files, bases)
	}
	f.gitCmd("branch", "goal/g2", f.base)
	f.tick()
	f.tick()
	if heads, files, bases := g.counts("g2"); heads != 3 || files != 1 || bases != 1 {
		t.Fatalf("new branch queries: heads=%d files=%d bases=%d; want 3,1,1", heads, files, bases)
	}
}

func TestGoalDesignSyncDoesNotRememberFailure(t *testing.T) {
	t.Parallel()
	for _, point := range []string{"file", "base", "busy"} {
		t.Run(point, func(t *testing.T) {
			t.Parallel()
			f, g := newDesignSyncFixture(t, "")
			cause := errors.New("design query denied")
			switch point {
			case "file":
				g.readErr = cause
			case "base":
				g.baseErr = cause
			case "busy":
				updateDesign(t, f, "Pending design\n")
				f.e.mergeMu.Lock()
			}
			err := f.e.Tick(f.ctx)
			if point == "busy" {
				f.e.mergeMu.Unlock()
				if err != nil || f.gitOK("cat-file", "-e", "goal/g1:docs/design/g1.md") {
					t.Fatal("busy merge did not leave design pending", err)
				}
			} else if !errors.Is(err, cause) {
				t.Fatal("query failure was hidden", err)
			}
			g.readErr, g.baseErr = nil, nil
			f.tick()
			if _, files, _ := g.counts("g1"); files != 2 {
				t.Fatalf("failed or pending sync was skipped: files=%d", files)
			}
			if point == "busy" && !strings.Contains(f.gitCmd("show", "goal/g1:docs/design/g1.md"), "Pending design") {
				t.Fatal("pending design was not written on retry")
			}
		})
	}
}
