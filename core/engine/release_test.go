package engine

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestE2EReleaseMergesOnPass(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	h := enableRelease(f)
	h.draft = true
	f.done()
	run := waitRelease(f, 1)
	value := releaseValue(t, run)
	head := f.task("t1").MergedCommit
	if run.Status != "succeeded" || run.BaseCommit != f.base || run.CandidateCommit != head || value.MergedCommit != head || value.Gate != "pass" || value.Verdict == nil || *value.Verdict != "pass" {
		t.Fatalf("release: %+v %s", run, run.Result)
	}
	calls, body := h.snapshot()
	if calls != "list,create,comment,view,ready,merge" || h.title != "Fixture" {
		t.Fatalf("hosting calls: %s title: %s", calls, h.title)
	}
	requireText(t, body, "## Verdict: PASS", "g1", "t1", head[:12], "## Usage")
	f.provider.mu.Lock()
	packet := f.provider.requests[len(f.provider.requests)-1].Items[0].Text
	f.provider.mu.Unlock()
	requireText(t, packet, "# Release", "# Goals", "Offline task lifecycle", "Implement t1")
	gates := runsAt(f.runs("t1"), "gate")
	child := gates[len(gates)-1]
	if child.ID <= run.ID || child.Worktree != run.Worktree || child.Status != "succeeded" {
		t.Fatalf("nested gate: %+v", child)
	}
	events, err := f.db.Events(f.ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	var recorded strings.Builder
	for _, event := range events {
		kinds = append(kinds, event.Kind)
		recorded.WriteString(event.Payload)
	}
	requireText(t, strings.Join(kinds, ","), "tool_call,tool_result,tool_call,tool_result", "model_request")
	requireText(t, recorded.String(), "fixture stdout", "fixture stderr")
	assertReleaseTreeGone(t, f)
}

func TestE2EReleaseRegistersFixGoal(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	h := enableRelease(f)
	f.provider.set("/reviewer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return rejectReview(), nil
		}
		requireText(t, req.Items[0].Text, "# Prior findings", "Check behavior", "# Implementer claims", "Implement task")
		return passReview(), nil
	})
	first := waitRelease(f, 1)
	value := releaseValue(t, first)
	if value.FixGoal != "fix-7-1" || value.MergedCommit != "" {
		t.Fatalf("first release: %s", first.Result)
	}
	tasks, err := f.db.Tasks(f.ctx, value.FixGoal)
	if err != nil || len(tasks) != 1 {
		t.Fatalf("fix tasks: %+v %v", tasks, err)
	}
	requireText(t, tasks[0].Spec, "1. [blocking]", "Check behavior", "Needs evidence")
	assertReleaseTreeGone(t, f)
	f.e.deps.Hosting = nil // Do not release the old project head before the fix is brought in.
	f.until(func() bool {
		fixed, err := f.db.Tasks(f.ctx, value.FixGoal)
		return err == nil && len(fixed) == 1 && fixed[0].Status == graph.Done
	})
	f.gitCmd("merge", "--no-edit", "goal/"+value.FixGoal)
	f.e = New(f.deps)
	f.until(func() bool {
		run, err := f.db.LatestReleaseRun(f.ctx)
		return err == nil && run.ID > first.ID && run.Status == "succeeded" && releaseValue(t, run).MergedCommit != ""
	})
	calls, _ := h.snapshot()
	if strings.Count(calls, "create") != 1 || strings.Count(calls, "merge") != 1 {
		t.Fatalf("PR not reused: %s", calls)
	}
	tasks, _ = f.db.Tasks(f.ctx, value.FixGoal)
	if tasks[0].Status != graph.Done {
		t.Fatalf("fix task not done: %+v", tasks)
	}
	assertReleaseTreeGone(t, f)
}

func TestReleaseGateFailureRegistersFixGoal(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	h := enableRelease(f)
	f.setGate(childArgs("fail"))
	f.e = New(f.deps)
	run := waitRelease(f, 1)
	value := releaseValue(t, run)
	if value.FixGoal != "fix-7-1" || value.Gate != "fail" || value.Verdict != nil {
		t.Fatalf("gate result: %s", run.Result)
	}
	tasks, err := f.db.Tasks(f.ctx, value.FixGoal)
	if err != nil {
		t.Fatal(err)
	}
	requireText(t, tasks[0].Spec, "# Gate output", "exit 1")
	if f.provider.count("/reviewer") != 0 {
		t.Fatal("review ran after failed gate")
	}
	calls, body := h.snapshot()
	if strings.Contains(calls, "merge") {
		t.Fatal(calls)
	}
	requireText(t, body, "CHANGES_REQUESTED", "exit 1")
}

func TestReleaseWaitsForOpenGoals(t *testing.T) {
	t.Parallel()
	for _, status := range []string{"open", "blocked"} {
		t.Run(status, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			prepareRelease(f)
			enableRelease(f)
			if err := f.db.AddGoal(f.ctx, graph.Goal{ID: "other", Title: "Other", Spec: "Other"}, []graph.Task{{GoalID: "other", ID: "wait", Title: "wait", Spec: "wait", Status: graph.Pending}}, nil); err != nil {
				t.Fatal(err)
			}
			if status == "blocked" {
				if _, err := f.db.CloseGoal(f.ctx, "other", "closed", "human"); err != nil {
					t.Fatal(err)
				}
			}
			f.e = New(f.deps)
			if status == "blocked" {
				// Use a genuine blocked Task rather than a closed one.
				task, _ := f.db.Task(f.ctx, graph.TaskRef{GoalID: "other", ID: "wait"})
				tr, _ := graph.Next(task, graph.Event{Kind: graph.Retry, AllDependenciesDone: true})
				if err := f.db.ApplyTransition(f.ctx, ref(task), tr, f.clock.Now()); err != nil {
					t.Fatal(err)
				}
				task, _ = f.db.Task(f.ctx, ref(task))
				tr, _ = graph.Next(task, graph.Event{Kind: graph.AttemptStarted})
				if err := f.db.ApplyTransition(f.ctx, ref(task), tr, f.clock.Now()); err != nil {
					t.Fatal(err)
				}
				task, _ = f.db.Task(f.ctx, ref(task))
				tr, _ = graph.Next(task, graph.Event{Kind: graph.AttemptFailed, Failure: graph.GateFailed, MaxAttempts: 1})
				if err := f.db.ApplyTransition(f.ctx, ref(task), tr, f.clock.Now()); err != nil {
					t.Fatal(err)
				}
			}
			if err := f.e.Reset(f.ctx); err != nil {
				t.Fatal(err)
			}
			if err := f.e.checkRelease(f.ctx); err != nil {
				t.Fatal(err)
			}
			if f.e.release != nil {
				t.Fatal("unfinished Goal admitted release")
			}
			f.e.startAfter = f.clock.Now().Add(time.Minute)
			f.tick()
			if len(releaseRuns(f)) != 0 {
				t.Fatal("release while another Goal is unfinished")
			}
			// Human closing the remaining Goal triggers release without a new merge.
			if _, err := f.db.CloseGoal(f.ctx, "other", "not needed", "human"); err != nil {
				t.Fatal(err)
			}
			f.clock.advance(time.Minute)
			run := waitRelease(f, 1)
			if releaseValue(t, run).MergedCommit == "" {
				t.Fatalf("close did not trigger release: %+v", run)
			}
		})
	}
}

func TestReleaseSkipsReleasedHead(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	h := enableRelease(f)
	f.gitCmd("push", "origin", "refs/heads/goal/g1:release")
	f.e = New(f.deps)
	run := waitRelease(f, 1)
	if run.Status != "succeeded" || !releaseValue(t, run).NothingToRelease {
		t.Fatal(run)
	}
	if calls, _ := h.snapshot(); calls != "" {
		t.Fatal(calls)
	}
	if len(runsAt(f.runs("t1"), "gate")) != 1 {
		t.Fatal("gate ran for released head")
	}
}

func TestReleaseHeadMovedSkipsMerge(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	h := enableRelease(f)
	h.moved = f.base
	run := waitRelease(f, 1)
	if !releaseValue(t, run).HeadMoved || run.Status != "succeeded" {
		t.Fatal(run)
	}
	if calls, _ := h.snapshot(); strings.Contains(calls, "merge") {
		t.Fatal(calls)
	}
}

func TestReleaseFixLimit(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	enableRelease(f)
	for _, id := range []string{"fix-7-1", "fix-7-2", "fix-7-4"} {
		if err := f.db.AddGoal(f.ctx, graph.Goal{ID: id, Title: id, Spec: id}, []graph.Task{{GoalID: id, ID: "fix", Title: "fix", Spec: "fix", Status: graph.Pending}}, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := f.db.CloseGoal(f.ctx, id, "not needed", "human"); err != nil {
			t.Fatal(err)
		}
	}
	f.provider.set("/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) { return rejectReview(), nil })
	run := waitRelease(f, 1)
	if !releaseValue(t, run).FixLimit || run.Status != "succeeded" {
		t.Fatal(run)
	}
	ids, err := f.db.GoalIDsWithPrefix(f.ctx, "fix-7-")
	if err != nil || len(ids) != 3 {
		t.Fatalf("fix count: %v %v", ids, err)
	}
	assertReleaseTreeGone(t, f)
	f.e = New(f.deps)
	for range 3 {
		f.tick()
	}
	if len(releaseRuns(f)) != 1 {
		t.Fatal("fix_limit repeated on restart")
	}
}

func TestReleaseRestartRedoes(t *testing.T) {
	// Chdir is process-wide, so this test stays outside the parallel set.
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	enableRelease(f)
	head := f.task("t1").MergedCommit
	path := f.e.releaser().Path()
	if err := f.git.AddWorktree(f.ctx, path, "", head); err != nil {
		t.Fatal(err)
	}
	old, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Attempt: 1, Round: 1, Stage: "release", CandidateCommit: head, Worktree: path, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Attempt: 1, Round: 1, Stage: "gate", Worktree: path, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	// Reopen the same database and repository through a relative project root.
	// Unlike a symlink or Windows casing fixture, this alias works everywhere.
	t.Chdir(f.dir)
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	f.db, err = store.Open(filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	f.git, err = gitops.Open(f.ctx, ".", "main")
	if err != nil {
		t.Fatal(err)
	}
	f.deps.Store, f.deps.Git, f.deps.ProjectPath = f.db, f.git, "."
	f.e = New(f.deps)
	if f.e.releaser().Path() == path {
		t.Fatal("project alias did not change the worktree spelling")
	}
	run := waitRelease(f, 2)
	runs := releaseRuns(f)
	if runs[0].ID != old || runs[0].Status != "interrupted" || run.Round != 2 || releaseValue(t, run).MergedCommit != head {
		t.Fatalf("restart: %+v", runs)
	}
	gates := runsAt(f.runs("t1"), "gate")
	if gates[1].Status != "interrupted" {
		t.Fatalf("nested gate left open: %+v", gates)
	}
	assertReleaseTreeGone(t, f)
}

func TestReleaseGhFailureIsReleaseFailed(t *testing.T) {
	t.Parallel()
	for _, operation := range []string{"list", "create", "comment", "view", "ready", "merge"} {
		t.Run(operation, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			prepareRelease(f)
			h := enableRelease(f)
			h.fail, h.draft = operation, true
			run := waitRelease(f, 1)
			if run.Status != "failed" || run.Failure != "release_failed" {
				t.Fatal(run)
			}
			if f.task("t1").Status != graph.Done || f.task("t1").Attempt != 1 {
				t.Fatal("release changed Task")
			}
			assertReleaseTreeGone(t, f)
			for range 3 {
				f.tick()
			}
			if len(releaseRuns(f)) != 1 {
				t.Fatal("gh failure polled")
			}
		})
	}
}

func TestReleasePushesBeforePR(t *testing.T) {
	t.Parallel()
	for _, reject := range []bool{false, true} {
		t.Run(map[bool]string{false: "behind", true: "rejected"}[reject], func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			prepareRelease(f)
			h := enableRelease(f)
			f.gitCmd("--git-dir="+h.remote, "update-ref", "refs/heads/main", f.base)
			if reject {
				other := t.TempDir()
				f.gitCmd("clone", h.remote, other)
				f.gitCmd("-C", other, "config", "user.name", "Other")
				f.gitCmd("-C", other, "config", "user.email", "other@local")
				f.gitCmd("-C", other, "commit", "--allow-empty", "-qm", "Remote change")
				f.gitCmd("-C", other, "push", "origin", "main")
			}
			f.e = New(f.deps)
			f.e.statePush(true)
			run := waitRelease(f, 1)
			if reject {
				if run.Failure != "release_failed" {
					t.Fatal(run)
				}
				if calls, _ := h.snapshot(); calls != "" {
					t.Fatal(calls)
				}
			} else {
				if releaseValue(t, run).MergedCommit == "" {
					t.Fatal(run)
				}
				f.e.stateMu.Lock()
				failed := f.e.state.PushFailed != nil
				f.e.stateMu.Unlock()
				if failed {
					t.Fatal("successful push did not clear state")
				}
			}
			events, err := f.db.Events(f.ctx, run.ID)
			if err != nil {
				t.Fatal(err)
			}
			push := -1
			for i, event := range events {
				if event.Kind == "note" && strings.Contains(event.Payload, `"release_step":"push"`) {
					push = i
					break
				}
			}
			if push < 0 || push+2 >= len(events) {
				t.Fatalf("push events absent: %+v", events)
			}
			requireText(t, events[push+1].Payload, "push", "origin", "main")
			requireText(t, events[push+2].Payload, "exit_code")
			if strings.Contains(events[push+2].Payload, "stderr") || strings.Contains(events[push+2].Payload, "stdout") {
				t.Fatal("git diagnostics recorded")
			}
		})
	}
}

func TestReleaseRetriesAfterProviderBackoff(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	enableRelease(f)
	f.provider.set("/reviewer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return codex.Response{}, codex.ErrProviderUnavailable
		}
		return passReview(), nil
	})
	first := waitRelease(f, 1)
	if first.Failure != graph.ProviderUnavailable {
		t.Fatal(first)
	}
	for range 3 {
		f.tick()
	}
	if len(releaseRuns(f)) != 1 {
		t.Fatal("release retried during backoff")
	}
	assertReleaseTreeGone(t, f)
	f.clock.advance(time.Minute)
	second := waitRelease(f, 2)
	if second.Status != "succeeded" || releaseValue(t, second).MergedCommit == "" {
		t.Fatal(second)
	}
	assertReleaseTreeGone(t, f)
	for range 3 {
		f.tick()
	}
	if len(releaseRuns(f)) != 2 {
		t.Fatal("provider retry not once per failure")
	}
}
