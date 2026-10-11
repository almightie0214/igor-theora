package engine

import (
	"context"
	"errors"
	"testing"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
)

type designGit struct {
	Git
	commit  func(context.Context, string, string, string) (string, error)
	publish func(context.Context, string, string) (string, error)
	read    func(string)
}

func (g designGit) CommitGoalDesign(ctx context.Context, tree, goal, body string) (string, error) {
	return g.commit(ctx, tree, goal, body)
}

func (g designGit) CreateGoalBranch(ctx context.Context, branch, head string) (string, error) {
	if g.publish != nil {
		return g.publish(ctx, branch, head)
	}
	return g.Git.CreateGoalBranch(ctx, branch, head)
}

func (g designGit) BranchHead(ctx context.Context, branch string) (string, bool, error) {
	if g.read != nil {
		g.read(branch)
	}
	return g.Git.BranchHead(ctx, branch)
}

func TestE2EGoalDesignInterruptedBeforePublication(t *testing.T) {
	t.Parallel()
	for _, point := range []string{"commit failure", "after commit", "before publish", "after publish"} {
		t.Run(point, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			execGoal(t, f, "UPDATE goals SET design='required design' WHERE id='g1'")
			ctx, cancel := context.WithCancel(f.ctx)
			defer cancel()
			g := designGit{Git: f.git}
			g.commit = func(ctx context.Context, tree, goal, body string) (string, error) {
				if point == "commit failure" {
					return "", errors.New("design commit failed")
				}
				head, err := f.git.CommitGoalDesign(ctx, tree, goal, body)
				if point == "after commit" && err == nil {
					cancel()
					return "", ctx.Err()
				}
				return head, err
			}
			if point == "before publish" || point == "after publish" {
				g.publish = func(ctx context.Context, branch, head string) (string, error) {
					if point == "after publish" {
						if _, err := f.git.CreateGoalBranch(ctx, branch, head); err != nil {
							return "", err
						}
					}
					cancel()
					return "", ctx.Err()
				}
			}
			f.deps.Git = g
			f.e = New(f.deps)
			task := f.task("t1")
			task.Attempt = 1
			if err := f.e.prepare(ctx, f.e.newAttempt(task, nil)); err == nil {
				t.Fatal("injected interruption or failure was ignored")
			}
			head, exists, err := f.git.BranchHead(f.ctx, "goal/g1")
			if err != nil || exists != (point == "after publish") {
				t.Fatalf("partial Goal ref published: exists=%v err=%v", exists, err)
			}
			if exists && f.gitCmd("show", head+":docs/design/g1.md") != "required design" {
				t.Fatal("published head lacked design")
			}
			f.deps.Git = f.git
			f.e = New(f.deps)
			a := f.e.newAttempt(task, nil)
			if err := f.e.prepare(f.ctx, a); err != nil {
				t.Fatal(err)
			}
			if f.gitCmd("show", a.base+":docs/design/g1.md") != "required design" || f.gitCmd("rev-parse", a.base+"^") != f.base {
				t.Fatal("restart did not start with the first design commit")
			}
		})
	}
}

func TestE2EGoalDesignParallelPrepare(t *testing.T) {
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}}, {ID: "t2", Touches: []string{"t2.txt"}}}, nil)
	execGoal(t, f, "UPDATE goals SET design='parallel design' WHERE id='g1'")
	entered, release := make(chan struct{}), make(chan struct{})
	reads := make(chan struct{}, 8)
	calls := 0
	g := designGit{Git: f.git, read: func(branch string) {
		if branch == "goal/g1" {
			reads <- struct{}{}
		}
	}}
	g.commit = func(ctx context.Context, tree, goal, body string) (string, error) {
		calls++ // Design creation is serialized by the engine's merge mutex.
		close(entered)
		select {
		case <-release:
		case <-ctx.Done():
			return "", ctx.Err()
		}
		return f.git.CommitGoalDesign(ctx, tree, goal, body)
	}
	f.deps.Git = g
	f.e = New(f.deps)
	first, second := f.task("t1"), f.task("t2")
	first.Attempt, second.Attempt = 1, 1
	a, b := f.e.newAttempt(first, nil), f.e.newAttempt(second, nil)
	done := make(chan error, 2)
	go func() { done <- f.e.prepare(f.ctx, a) }()
	awaitSignal(t, entered)
	awaitSignal(t, reads)
	awaitSignal(t, reads)
	go func() { done <- f.e.prepare(f.ctx, b) }()
	awaitSignal(t, reads)
	if _, exists, err := f.git.BranchHead(f.ctx, "goal/g1"); err != nil || exists {
		t.Fatalf("design-in-progress became visible: %v %v", exists, err)
	}
	close(release)
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 || a.base != b.base || f.gitCmd("rev-parse", a.base+"^") != f.base {
		t.Fatalf("parallel prepare heads %s %s, commits %d", a.base, b.base, calls)
	}
	for _, tree := range []string{a.worktree, b.worktree} {
		if f.gitCmd("-C", tree, "show", "HEAD:docs/design/g1.md") != "parallel design" {
			t.Fatal("Task prepared without design")
		}
	}
}

func (g designGit) GitRepo() *gitops.Repo { return repoFromGit(g.Git) }
