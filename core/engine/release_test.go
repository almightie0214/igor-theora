package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestE2ELandMergesGoalAfterReview(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	head := f.task("t1").MergedCommit
	f.provider.set("/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, req.Items[0].Text, "# Landing", "# Goal", "Goal g1", "Offline task lifecycle")
		if got := f.gitCmd("--git-dir="+f.fixtureRemote, "rev-parse", "main"); got == head {
			t.Error("push happened before review")
		}
		return passReview(), nil
	})
	enableRelease(f)
	run := waitRelease(f, 1)
	value := releaseValue(t, run)
	goal, err := f.db.Goal(f.ctx, "g1")
	if err != nil || goal.LandedCommit != head || value.MergedCommit != head || value.Gate != "pass" || value.Verdict == nil || *value.Verdict != "pass" || run.Status != "succeeded" {
		t.Fatalf("goal=%+v run=%+v result=%+v err=%v", goal, run, value, err)
	}
	if got := f.gitCmd("--git-dir="+f.fixtureRemote, "rev-parse", "main"); got != head {
		t.Fatalf("remote main %s", got)
	}
	if got := f.gitCmd("rev-parse", "main"); got != head {
		t.Fatalf("local main %s", got)
	}
	children := runsAt(f.runs("t1"), "gate")
	if children[len(children)-1].Worktree != run.Worktree {
		t.Fatal("land gate did not use detached land tree")
	}
	assertReleaseTreeGone(t, f)
}

func moveRemoteMain(f *fixture, path string) string {
	f.gitCmd("checkout", "-b", "external-"+strings.ReplaceAll(path, "/", "-"), "main")
	f.write(path, "external main change\n")
	f.gitCmd("add", path)
	f.gitCmd("commit", "-qm", "external main")
	head := f.gitCmd("rev-parse", "HEAD")
	f.gitCmd("push", "fixture", "HEAD:main")
	f.gitCmd("checkout", "main")
	return head
}
func TestE2ELandSyncsMainBeforeGate(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	main := moveRemoteMain(f, "external.txt")
	f.e.deps.Gate = inspectLandGate{t: t, check: func(dir string) {
		data, err := os.ReadFile(filepath.Join(dir, "external.txt"))
		if err != nil || string(data) != "external main change\n" {
			t.Fatalf("gate missed main: %s %v", data, err)
		}
	}}
	enableRelease(f)
	run := waitRelease(f, 1)
	value := releaseValue(t, run)
	yes, err := f.git.IsAncestor(f.ctx, main, value.MergedCommit)
	if err != nil || !yes || !value.Synced || run.CandidateCommit != value.Head {
		t.Fatalf("sync %s %v", run.Result, err)
	}
}

type inspectLandGate struct {
	t     *testing.T
	check func(string)
}

func (g inspectLandGate) Run(_ context.Context, dir string, _ [][]string, _ gate.Options) (gate.Report, error) {
	g.check(dir)
	return gate.Report{Passed: true}, nil
}

func TestE2ELandPushRejectedWhenMainMoved(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	var moved string
	f.provider.set("/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
		if moved == "" {
			moved = moveRemoteMain(f, "raced.txt")
		}
		return passReview(), nil
	})
	enableRelease(f)
	run := waitRelease(f, 1)
	value := releaseValue(t, run)
	if run.Status != "succeeded" || !value.Synced {
		t.Fatalf("run %s %s", run.Status, run.Result)
	}
	yes, err := f.git.IsAncestor(f.ctx, moved, value.MergedCommit)
	if err != nil || !yes {
		t.Fatalf("raced main missing: %v", err)
	}
	assertLandRetries(t, f, run)
}

func assertLandRetries(t *testing.T, f *fixture, run store.Run) {
	events, err := f.db.Events(f.ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	pushes, failed, syncs := 0, 0, 0
	for _, event := range events {
		var record struct {
			Argv []string `json:"argv"`
			Exit int      `json:"exit_code"`
			Step string   `json:"land_step"`
		}
		if err := json.Unmarshal([]byte(event.Payload), &record); err != nil {
			continue
		}
		if record.Step == "sync" {
			syncs++
		}
		if event.Kind == "tool_result" && len(record.Argv) == 5 && record.Argv[1] == "push" && strings.HasSuffix(record.Argv[4], ":refs/heads/main") {
			pushes++
			if record.Exit != 0 {
				failed++
			}
		}
	}
	if pushes != 2 || failed != 1 || syncs != 2 || len(runsAt(f.runs("t1"), "gate")) != 3 {
		t.Fatalf("pushes=%d failed=%d syncs=%d", pushes, failed, syncs)
	}
}
func TestE2ELandDeletesGoalBranch(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	enableRelease(f)
	waitRelease(f, 1)
	if _, exists, err := f.git.BranchHead(f.ctx, "goal/g1"); err != nil || exists {
		t.Fatalf("local Goal exists=%v err=%v", exists, err)
	}
	if got := f.gitCmd("--git-dir="+f.fixtureRemote, "for-each-ref", "refs/heads/goal/g1"); got != "" {
		t.Fatal("remote Goal remains", got)
	}
}
func TestE2ELocalMainAdvanceRetried(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	f.write("t1.txt", "user untracked content\n")
	enableRelease(f)
	run := waitRelease(f, 1)
	if f.gitCmd("rev-parse", "main") != f.base || releaseValue(t, run).MergedCommit == "" {
		t.Fatalf("failed advance %s", run.Result)
	}
	// Keep the user's file in place while an independent Goal lands remotely.
	addLandGoal(t, f)
	var second graph.Goal
	f.until(func() bool {
		var err error
		second, err = f.db.Goal(f.ctx, "g2")
		return err == nil && second.LandedCommit != ""
	})
	f.waitJobs()
	if got := f.gitCmd("--git-dir="+f.fixtureRemote, "rev-parse", "main"); got != second.LandedCommit {
		t.Fatalf("second Goal did not land remotely: %s want %s", got, second.LandedCommit)
	}
	if f.gitCmd("rev-parse", "main") != f.base {
		t.Fatal("dirty local main advanced")
	}
	data, err := os.ReadFile(filepath.Join(f.dir, "t1.txt"))
	if err != nil || string(data) != "user untracked content\n" {
		t.Fatalf("user content changed: %q %v", data, err)
	}
	if err := os.Remove(filepath.Join(f.dir, "t1.txt")); err != nil {
		t.Fatal(err)
	}
	f.until(func() bool { return f.gitCmd("rev-parse", "main") == second.LandedCommit })
	if len(releaseRuns(f)) != 1 {
		t.Fatal("local retry opened another land run")
	}
}
func TestE2EPastGoalsMarkedLanded(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	head := f.task("t1").MergedCommit
	f.gitCmd("merge", "--ff-only", "goal/g1")
	f.gitCmd("branch", "-D", "goal/g1")
	seedPastGoal(t, f, "g2", head)
	seedPastGoal(t, f, "g3", "")
	f.e = New(f.deps)
	f.tick()
	goal, err := f.db.Goal(f.ctx, "g1")
	if err != nil || goal.LandedCommit != head {
		t.Fatalf("past Goal %+v %v", goal, err)
	}
	for _, id := range []string{"g2", "g3"} {
		goal, err := f.db.Goal(f.ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		want := head
		if id == "g3" {
			want = ""
		}
		if goal.LandedCommit != want {
			t.Fatalf("historical %s: %q want %q", id, goal.LandedCommit, want)
		}
	}
	if len(releaseRuns(f)) != 0 {
		t.Fatal("past Goal attempted landing")
	}
}
func TestE2ELandOneAtATime(t *testing.T) {
	// Sequential: Both Goals share the landing slot; the second must wait for the first to finish.
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	entered, finish := make(chan struct{}, 1), make(chan struct{})
	f.e.deps.Gate = holdGate{entered, finish}
	addLandGoal(t, f)
	enableRelease(f)
	f.e.releaser().Publish(f.ctx) // Both Goals are published before landing admission.
	f.tick()
	awaitSignal(t, entered)
	for i := 0; i < 3; i++ {
		f.tick()
	}
	second, err := f.db.Runs(f.ctx, graph.TaskRef{GoalID: "g2", ID: "t2"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(releaseRuns(f)) != 1 || f.e.release == nil || len(runsAt(second, "land")) != 0 {
		t.Fatal("concurrent landing admitted or candidate order changed")
	}
	close(finish)
	waitRelease(f, 1)
	f.until(func() bool { goal, err := f.db.Goal(f.ctx, "g2"); return err == nil && goal.LandedCommit != "" })
}
func seedPastGoal(t *testing.T, f *fixture, id, commit string) {
	task := graph.Task{GoalID: id, ID: "past", Title: "past", Spec: "past", Status: graph.ReadyStatus}
	if err := f.db.AddGoal(f.ctx, graph.Goal{ID: id, Title: id, Spec: id}, []graph.Task{task}, nil); err != nil {
		t.Fatal(err)
	}
	if commit == "" {
		if err := f.e.transition(f.ctx, task, graph.Event{Kind: graph.Close, Reason: "past closed Goal"}); err != nil {
			t.Fatal(err)
		}
		return
	}
	if err := f.e.transition(f.ctx, task, graph.Event{Kind: graph.AttemptStarted}); err != nil {
		t.Fatal(err)
	}
	task, err := f.db.Task(f.ctx, ref(task))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.e.transition(f.ctx, task, graph.Event{Kind: graph.AttemptMerged, Commit: commit}); err != nil {
		t.Fatal(err)
	}
}
func TestLandBranchWriteFailureClosesRun(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	f.provider.set("/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
		moveRemoteMain(f, "raced.txt")
		f.gitCmd("branch", "-D", "goal/g1")
		return passReview(), nil
	})
	enableRelease(f)
	run := waitRelease(f, 1)
	if run.Status != "failed" || run.Failure != "release_failed" {
		t.Fatalf("git error: %+v", run)
	}
	goal, err := f.db.Goal(f.ctx, "g1")
	if err != nil || goal.LandedCommit != "" {
		t.Fatalf("failed push marked landed: %+v %v", goal, err)
	}
	assertReleaseTreeGone(t, f)
}
func TestLandResetClosesOpenGate(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	path := filepath.Join(f.dir, ".theora", "worktrees", "land")
	var ids []int64
	for _, stage := range []string{"land", "gate"} {
		id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Attempt: 1, Round: 2, Stage: stage, Worktree: path, StartedAt: f.clock.Now()})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	f.e = New(f.deps)
	f.tick()
	runs := f.runs("t1")
	for _, run := range runs {
		if run.ID == ids[0] || run.ID == ids[1] {
			if run.Status != "interrupted" || run.Failure != graph.Interrupted {
				t.Fatalf("open run not reset: %+v", run)
			}
		}
	}
}
func addLandGoal(t *testing.T, f *fixture) {
	f.gitCmd("checkout", "-b", "goal/g2", "main")
	f.write("t2.txt", "second Goal\n")
	f.gitCmd("add", "t2.txt")
	f.gitCmd("commit", "-qm", "second Goal")
	head := f.gitCmd("rev-parse", "HEAD")
	f.gitCmd("checkout", "main")
	task := graph.Task{GoalID: "g2", ID: "t2", Title: "t2", Spec: "t2", Status: graph.ReadyStatus}
	if err := f.db.AddGoal(f.ctx, graph.Goal{ID: "g2", Title: "g2", Spec: "g2"}, []graph.Task{task}, nil); err != nil {
		t.Fatal(err)
	}
	if err := f.e.transition(f.ctx, task, graph.Event{Kind: graph.AttemptStarted}); err != nil {
		t.Fatal(err)
	}
	task, err := f.db.Task(f.ctx, ref(task))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.e.transition(f.ctx, task, graph.Event{Kind: graph.AttemptMerged, Commit: head}); err != nil {
		t.Fatal(err)
	}
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g2", TaskID: "t2", Attempt: 1, Round: 1, Stage: "merge", StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, id, "succeeded", "", `{}`, store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
}
func TestLandFailureRecordsNeeds(t *testing.T) {
	t.Parallel()
	for _, which := range []string{"gate", "review", "sync"} {
		t.Run(which, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, oneTask(), nil)
			prepareRelease(f)
			// Generated Tasks are separate work; hold them for this run-result test.
			for _, id := range []string{"fix-1", "sync-1"} {
				f.provider.set(id+"/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
					return response(toolCall("ask_user", map[string]any{"question": "Choose the correction"})), nil
				})
			}
			if which == "gate" {
				f.e.deps.Gate = failedLandGate{}
			}
			if which == "review" {
				f.provider.set("/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) { return rejectReview(), nil })
			}
			if which == "sync" {
				moveRemoteMain(f, "t1.txt")
			}
			enableRelease(f)
			run := waitRelease(f, 1)
			want := "fix"
			if which == "sync" {
				want = "sync"
			}
			value := releaseValue(t, run)
			if value.Needs != want || value.MergedCommit != "" {
				t.Fatalf("result %s", run.Result)
			}
			goals, err := f.db.Goals(f.ctx)
			if err != nil || len(goals) != 1 {
				t.Fatalf("created fix Goal: %+v %v", goals, err)
			}
			if got := f.gitCmd("--git-dir="+f.fixtureRemote, "rev-parse", "main"); got == value.Head {
				t.Fatal("failure pushed head")
			}
		})
	}
}

type failedLandGate struct{}

func (failedLandGate) Run(context.Context, string, [][]string, gate.Options) (gate.Report, error) {
	return gate.Report{Passed: false}, nil
}
