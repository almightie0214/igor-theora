package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
)

func localFixture(t *testing.T, tasks []graph.Task) *fixture {
	f := newFixture(t, tasks, nil)
	g := f.git.(*fakeGit)
	g.state.mu.Lock()
	delete(g.state.tracking, "main")
	g.state.mu.Unlock()
	return f
}

func localHead(t *testing.T, f *fixture) string {
	head, err := f.git.RefHead(f.ctx, "refs/theora/main")
	if err != nil {
		t.Fatal(err)
	}
	return head
}

func TestMergeLandsOnTheoraRefWithoutUpstream(t *testing.T) {
	t.Parallel()
	f := localFixture(t, oneTask())
	f.done()
	task := f.task("t1")
	if task.Status != graph.Done || task.MergedCommit != localHead(t, f) || f.head() != task.MergedCommit {
		t.Fatal(task, f.head())
	}
	if len(f.calls("PushCommit")) != 0 || len(f.calls("Fetch")) != 0 || f.e.state.PushFailed != nil {
		t.Fatal("local publication used remote")
	}
	run := runsAt(f.runs("t1"), "merge")[0]
	var result mergeResult
	if err := json.Unmarshal([]byte(run.Result), &result); err != nil || result.ExpectedOld != f.base || result.New != task.MergedCommit || result.PushError != nil {
		t.Fatal(run, err)
	}
}

func TestLocalModeDirtyCheckoutDelaysAdvance(t *testing.T) {
	t.Parallel()
	f := localFixture(t, oneTask())
	g := localAdvanceGit{Git: f.git, dirty: true}
	f.e.deps.Git = &g
	f.done()
	task := f.task("t1")
	if task.Status != graph.Done || localHead(t, f) != task.MergedCommit || f.head() != f.base {
		t.Fatal(task)
	}
	if !strings.Contains(f.log.String(), "local main not advanced") {
		t.Fatal(f.log.String())
	}
	g.dirty = false
	f.clock.advance(time.Minute)
	f.tick()
	if f.head() != task.MergedCommit {
		t.Fatal("clean checkout did not advance")
	}
}

type localAdvanceGit struct {
	Git
	dirty     bool
	unchecked bool
}

func (g *localAdvanceGit) AdvanceBranch(ctx context.Context, branch, next, old string) (gitops.CommandResult, error) {
	if g.unchecked {
		return gitops.CommandResult{}, gitops.ErrBranchNotCheckedOut
	}
	if g.dirty {
		return gitops.CommandResult{}, errors.New("dirty checkout")
	}
	return g.Git.AdvanceBranch(ctx, branch, next, old)
}

func TestLocalModeUserCommitFastForwardsTheoraRef(t *testing.T) {
	t.Parallel()
	f := localFixture(t, oneTask())
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	next := f.commit(map[string]string{"user.txt": "user\n"})
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, req.Items[0].Text, "base_commit: "+next)
		return writeSubmit("t1.txt", "implemented\n"), nil
	})
	f.done()
	run := runsAt(f.runs("t1"), "prepare")[0]
	if !strings.Contains(run.Result, `"base_commit":"`+next+`"`) {
		t.Fatal(run)
	}
	included, err := f.git.IsAncestor(f.ctx, next, localHead(t, f))
	if err != nil || !included {
		t.Fatal(included, err)
	}
}

func TestLocalModeDivergedMainWarns(t *testing.T) {
	t.Parallel()
	f := localFixture(t, oneTask())
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	engineHead := f.commit(map[string]string{"engine.txt": "engine\n"})
	f.resetHead(f.base)
	userHead := f.commit(map[string]string{"user.txt": "user\n"})
	if _, err := f.git.CasRef(f.ctx, "refs/theora/main", engineHead, f.base); err != nil {
		t.Fatal(err)
	}
	f.done()
	f.tick()
	f.tick()
	if got := f.e.state.LocalMainDiverged; got == nil || got.Local != userHead || got.Theora != localHead(t, f) {
		t.Fatal(got)
	}
	if got := readState(t, f).LocalMainDiverged; got == nil || got.Local != userHead || got.Theora != localHead(t, f) {
		t.Fatal("divergence missing from run.state", got)
	}
	if strings.Count(f.log.String(), `"msg":"local main diverged"`) != 1 {
		t.Fatal(f.log.String())
	}
	if f.head() != userHead || f.task("t1").Status != graph.Done {
		t.Fatal(f.task("t1"))
	}
	data := f.fileAt(localHead(t, f), "engine.txt")
	if data != "engine\n" {
		t.Fatal(data)
	}
	f.resetHead(localHead(t, f))
	f.tick()
	if f.e.state.LocalMainDiverged != nil || readState(t, f).LocalMainDiverged != nil {
		t.Fatal("divergence not cleared")
	}
}

type localCasGit struct {
	Git
	cas func(context.Context, string, string, string) (gitops.CommandResult, error)
}

func (g localCasGit) CasRef(ctx context.Context, ref, next, old string) (gitops.CommandResult, error) {
	return g.cas(ctx, ref, next, old)
}

func TestMergeLocalRaceRetries(t *testing.T) {
	t.Parallel()
	for _, exhaust := range []bool{false, true} {
		t.Run(map[bool]string{false: "retry", true: "exhaust"}[exhaust], func(t *testing.T) {
			t.Parallel()
			f := localFixture(t, oneTask())
			f.e.deps.Limits.MaxAttempts = 1
			var moved []string
			for i := 0; i < 4; i++ {
				moved = append(moved, f.emptyCommit())
			}
			f.resetHead(f.base)
			calls := 0
			g := localCasGit{Git: f.git}
			g.cas = func(ctx context.Context, ref, next, old string) (gitops.CommandResult, error) {
				if old != "" {
					calls++
					if exhaust || calls == 1 {
						if _, err := f.git.CasRef(ctx, ref, moved[calls-1], old); err != nil {
							t.Fatal(err)
						}
					}
				}
				return f.git.CasRef(ctx, ref, next, old)
			}
			f.e.deps.Git = g
			f.tick()
			f.waitJobs()
			f.tick()
			run := runsAt(f.runs("t1"), "merge")[0]
			if exhaust {
				if calls != 4 || run.Failure != graph.MergeRaced || f.task("t1").Status != graph.Blocked || strings.Contains(run.Result, "push_error") || f.e.state.PushFailed != nil {
					t.Fatal(calls, run, f.task("t1"))
				}
				return
			}
			if calls != 2 || f.task("t1").Status != graph.Done || localHead(t, f) != f.task("t1").MergedCommit {
				t.Fatal(calls, run, f.task("t1"))
			}
			included, err := f.git.IsAncestor(f.ctx, moved[0], localHead(t, f))
			if err != nil || !included {
				t.Fatal(included, err)
			}
		})
	}
}

func TestMergeLocalCatchUpRace(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"competing-tick", "four-ticks", "command-error"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			race, exhaust := mode != "command-error", mode == "four-ticks"
			f := localFixture(t, oneTask())
			f.e.deps.Limits.MaxAttempts = 1
			start := make(chan struct{})
			f.provider.set("t1/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
				select {
				case <-start:
					return writeSubmit("t1.txt", "implemented\n"), nil
				case <-ctx.Done():
					return codex.Response{}, ctx.Err()
				}
			})
			var user string
			f.provider.set("t1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
				user = f.commit(map[string]string{"user.txt": "user\n"})
				return passReview(), nil
			})
			injected := 0
			fault := errors.New("catch-up update-ref failed")
			g := localCasGit{Git: f.git}
			g.cas = func(ctx context.Context, ref, next, old string) (gitops.CommandResult, error) {
				if user != "" && next == user && (injected == 0 || exhaust && injected < 4) {
					injected++
					if race {
						// Tick wins H->U between the worker's RefHead and CAS.
						if _, err := f.git.CasRef(ctx, ref, next, old); err != nil {
							t.Fatal(err)
						}
						if exhaust {
							user = f.commit(map[string]string{"user.txt": fmt.Sprint(injected)})
						}
					}
					// Actual Git reports an ordinary command error, not a typed race.
					return gitops.CommandResult{ExitCode: 1}, fault
				}
				return f.git.CasRef(ctx, ref, next, old)
			}
			f.e.deps.Git = g
			f.tick()
			close(start)
			f.waitJobs()
			f.tick()
			merges := runsAt(f.runs("t1"), "merge")
			task := f.task("t1")
			if injected == 0 || len(merges) != 1 || task.Attempt != 1 {
				t.Fatal(injected, merges, task)
			}
			if exhaust {
				if injected != 4 || task.Status != graph.Blocked || merges[0].Failure != graph.MergeRaced {
					t.Fatal(injected, merges, task)
				}
				return
			}
			if !race {
				if task.Status != graph.Blocked || merges[0].Status == "succeeded" || !strings.Contains(merges[0].Result, fault.Error()) {
					t.Fatal(merges, task)
				}
				return
			}
			checkLocalCatchUpPublished(t, f, user)
		})
	}
}

func checkLocalCatchUpPublished(t *testing.T, f *fixture, user string) {
	run := runsAt(f.runs("t1"), "merge")[0]
	task := f.task("t1")
	var result mergeResult
	if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
		t.Fatal(err)
	}
	if task.Status != graph.Done || run.Status != "succeeded" || result.ExpectedOld != user || result.New != localHead(t, f) || result.New != task.MergedCommit {
		t.Fatal(result, run, task)
	}
	if got := f.fileAt(result.New, "user.txt"); got != "user\n" {
		t.Fatal(got)
	}
}

func TestDesignPublishesOnTheoraRef(t *testing.T) {
	t.Parallel()
	f := localFixture(t, oneTask())
	updateDesign(t, f, "# Local design\n")
	f.done()
	head := localHead(t, f)
	if got := f.fileAt(head, "docs/design/g1.md"); got != "# Local design\n" {
		t.Fatal(got)
	}
	hash, err := f.git.LatestDesignHash(f.ctx, "g1", head)
	if err != nil || hash == "" {
		t.Fatal(hash, err)
	}
	goal, err := f.db.Goal(f.ctx, "g1")
	if err != nil || goal.DesignPublished != hash {
		t.Fatal(goal, err)
	}
	if len(f.calls("PushCommit")) != 0 {
		t.Fatal(f.calls("PushCommit"))
	}
}

func TestMergeStillPushesWithUpstream(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.done()
	if len(f.calls("PushCommit")) == 0 || len(f.calls("Fetch")) == 0 {
		t.Fatal("remote publication missing")
	}
	if head := localHead(t, f); head != "" {
		t.Fatal("remote mode created local ref", head)
	}
}

func TestLocalUncheckedBranchWarnsOnce(t *testing.T) {
	t.Parallel()
	f := localFixture(t, oneTask())
	g := &localAdvanceGit{Git: f.git, unchecked: true}
	f.e.deps.Git = g
	f.done()
	f.tick()
	f.tick()
	if strings.Count(f.log.String(), "local main not checked out; not advanced") != 1 || f.head() != f.base {
		t.Fatal(f.log.String())
	}
	g.unchecked = false
	f.tick()
	if f.head() != localHead(t, f) {
		t.Fatal("checkout did not advance")
	}
}
