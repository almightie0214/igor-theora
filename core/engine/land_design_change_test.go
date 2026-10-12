package engine

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/release"
	"github.com/almightie0214/igor-theora/core/store"
)

// Seed the retained worker's old-flow branch explicitly. The engine no longer
// resets Goal design refs; production design updates are tested on main.
func updateLandDesign(t *testing.T, f *fixture, body string) {
	// Publish this retained worker fixture's card and Goal snapshot together,
	// without letting main design admission observe the intermediate update.
	f.e.mergeMu.Lock()
	defer f.e.mergeMu.Unlock()
	updateDesign(t, f, body)
	head, ok, err := f.git.BranchHead(f.ctx, "goal/g1")
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		return
	}
	tree, err := f.git.PrepareGoalDesign(f.ctx, head)
	if err != nil {
		t.Fatal(err)
	}
	next, err := f.git.CommitGoalDesign(f.ctx, tree, "g1", body)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.git.CasBranch(f.ctx, "goal/g1", next, head); err != nil {
		t.Fatal(err)
	}
	if err := f.db.SetGoalDesignPublished(f.ctx, "g1", body, store.DesignHash(body)); err != nil {
		t.Fatal(err)
	}
}

func checkUpdatedLanding(t *testing.T, f *fixture, firstHead string) {
	run := waitRelease(f, 2)
	goal, err := f.db.Goal(f.ctx, "g1")
	if err != nil || run.Status != "succeeded" || goal.Design != "Design B\n" || goal.LandedCommit == firstHead || goal.LandedCommit == "" {
		t.Fatal("updated Goal did not land", goal, run, err)
	}
	if f.gitCmd("show", "main:docs/design/g1.md") != "Design B" || f.gitCmd("--git-dir="+f.fixtureRemote, "show", "main:docs/design/g1.md") != "Design B" {
		t.Fatal("accepted design update was lost from main")
	}
	if f.provider.count("/reviewer") != 2 {
		t.Fatal("updated design did not receive independent Goal review")
	}
	if _, exists, err := f.git.BranchHead(f.ctx, "goal/g1"); err != nil || exists {
		t.Fatal("completed Goal branch remains", err)
	}
}

func TestE2EGoalDesignUpdateWhileLandingReviewWaits(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	updateLandDesign(t, f, "Design A\n")
	prepareRelease(f)
	head := f.gitCmd("rev-parse", "goal/g1")
	entered, proceed := make(chan struct{}), make(chan struct{})
	f.provider.set("/reviewer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		if strings.Contains(req.Items[0].Text, "Design A") {
			close(entered)
			select {
			case <-proceed:
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			}
		} else {
			requireText(t, req.Items[0].Text, "Design B")
		}
		return passReview(), nil
	})
	enableRelease(f)
	f.until(func() bool { return f.provider.count("/reviewer") == 1 })
	awaitSignal(t, entered)
	updateLandDesign(t, f, "Design B\n") // Must succeed while reviewer is waiting.
	close(proceed)
	first := waitRelease(f, 1)
	if first.Status != "interrupted" || releaseValue(t, first).MergedCommit != "" {
		t.Fatal("stale validation was accepted", first)
	}
	if f.gitCmd("--git-dir="+f.fixtureRemote, "rev-parse", "main") == head {
		t.Fatal("stale reviewed design was pushed")
	}
	checkUpdatedLanding(t, f, head)
}

func TestLandRejectsDesignChangedAfterCandidateSelection(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	updateDesign(t, f, "Design A\n")
	prepareRelease(f)
	head := f.gitCmd("rev-parse", "goal/g1")
	enableRelease(f)
	updateLandDesign(t, f, "Design B\n")
	if err := f.e.releaser().Release(f.ctx, release.Target{Task: f.task("t1"), Head: head}, func(int64) {}); err != nil {
		t.Fatal(err)
	}
	first := releaseRuns(f)[0]
	goal, err := f.db.Goal(f.ctx, "g1")
	if err != nil || first.Status != "interrupted" || goal.LandedCommit != "" || f.provider.count("/reviewer") != 0 {
		t.Fatal("card/tree mismatch reached review or landed", first, goal, err)
	}
	run := waitRelease(f, 2)
	if run.Status != "succeeded" || f.gitCmd("show", "main:docs/design/g1.md") != "Design B" {
		t.Fatal("updated candidate was not landed", run)
	}
}

type changedDesignPushGit struct {
	Git
	once   sync.Once
	change func()
}

func (g *changedDesignPushGit) PushCommit(ctx context.Context, remote, head, branch string) error {
	err := g.Git.PushCommit(ctx, remote, head, branch)
	if err == nil && branch == "main" {
		g.once.Do(g.change)
	}
	return err
}

func TestE2EGoalDesignUpdateDuringAcceptedLandingPush(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	updateDesign(t, f, "Design A\n")
	prepareRelease(f)
	head := f.gitCmd("rev-parse", "goal/g1")
	f.provider.set("/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		text := req.Items[0].Text
		if !strings.Contains(text, "Design A") && !strings.Contains(text, "Design B") {
			t.Error("review omitted Goal design")
		}
		return passReview(), nil
	})
	h := enableRelease(f)
	f.e.deps.Hosting = h
	f.e.deps.Git = &changedDesignPushGit{Git: f.git, change: func() { updateLandDesign(t, f, "Design B\n") }}
	first := waitRelease(f, 1)
	if first.Status != "interrupted" || releaseValue(t, first).MergedCommit != "" {
		t.Fatal("push recorded landing despite a newer accepted design", first)
	}
	checkUpdatedLanding(t, f, head)
}

func (g *changedDesignPushGit) GitRepo() *gitops.Repo { return repoFromGit(g.Git) }
