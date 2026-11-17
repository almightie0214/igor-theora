package engine

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func caseClaimsPreventStart(t *testing.T) {
	t.Parallel()
	t.Run("jobless owner", parallelFixtureBubble(checkJoblessClaimOwner))
	t.Run("active owner", parallelFixtureBubble(func(t *testing.T) {
		f, release := claimWaitFixture(t)
		claimWaitPath(t, f)
		addExecutionGoal(t, f, "other", controlTasks("t2"), nil)
		entered, _ := holdVacant(f, "t2")
		f.tick()
		b := reviewTask(f, "other", "t2")
		if b.Status != graph.ReadyStatus || b.Attempt != 0 {
			t.Fatalf("claim did not keep candidate ready: %+v", b)
		}
		checkClaimWait(t, f, b)

		j := f.e.active[taskKey{"g1", "t1"}]
		release <- struct{}{}
		awaitAttempt(f, j)
		f.tick()
		awaitSignal(t, f.waitCtx, entered)
		if f.task("t1").Status != graph.Done || reviewTask(f, "other", "t2").Status != graph.Running {
			t.Fatal("claim owner completion did not admit waiting Task", f.task("t1"), reviewTask(f, "other", "t2"))
		}
		if len(readState(t, f).TouchWaits["other/t2"]) != 0 {
			t.Fatal("started Task retained a claim wait", readState(t, f).TouchWaits)
		}
	}))
}

func caseSharedClaimRestart(t *testing.T) {
	t.Parallel()
	for _, paused := range []bool{false, true} {
		name := "ready"
		if paused {
			name = "paused"
		}
		t.Run(name, parallelFixtureBubble(func(t *testing.T) { checkSharedClaimRestart(t, paused) }))
	}
}

func checkSharedClaimRestart(t *testing.T, paused bool) {
	f := sharedClaimRestartFixture(t)
	addExecutionGoal(t, f, "other", []graph.Task{{ID: "t3", Touches: []string{"vendor/shared.js"}, Allowed: []string{"t3.txt", "vendor/shared.js"}}}, nil)
	setSchedulingPriority(t, f, []string{"other"})
	if paused {
		for _, event := range []graph.Event{{Kind: graph.DependenciesDone, AllDependenciesDone: true}, {Kind: graph.AttemptStarted}, {Kind: graph.UserStopped}} {
			designOK(t, f.e.transition(f.ctx, reviewTask(f, "other", "t3"), event))
		}
	}
	a, releaseA := holdReviewFile(f, "t1", "t1.txt")
	b, releaseB := holdReviewFile(f, "t2", "t2.txt")
	c, releaseC := holdReviewFile(f, "t3", "t3.txt")
	f.tick()
	first := onlyClaimJob(t, f, "g1", "t1")
	awaitSignal(t, f.waitCtx, a)
	waiting := f.runs("t2")
	f.tick()
	if onlyClaimJob(t, f, "g1", "t1") != first || !reflect.DeepEqual(waiting, f.runs("t2")) {
		t.Fatal("running owner did not exclude other resumes and new starts", f.e.active)
	}
	if got := readState(t, f).TouchWaits["g1/t2"]; !reflect.DeepEqual(got, []string{"g1/t1"}) {
		t.Fatal("waiting resume did not report live owner", got)
	}
	close(releaseA)
	awaitAttempt(f, first)
	f.tick()
	second := onlyClaimJob(t, f, "g1", "t2")
	if f.task("t1").Status != graph.Done {
		t.Fatal("second owner did not resume ahead of higher-priority new start", f.e.active)
	}
	awaitSignal(t, f.waitCtx, b)
	close(releaseB)
	awaitAttempt(f, second)
	f.tick()
	third := onlyClaimJob(t, f, "other", "t3")
	if f.task("t2").Status != graph.Done {
		t.Fatal("new start did not follow completed owners", f.e.active)
	}
	awaitSignal(t, f.waitCtx, c)
	close(releaseC)
	awaitAttempt(f, third)
	f.done()
	for _, id := range []string{"t1", "t2"} {
		if task := f.task(id); task.Status != graph.Done || task.Attempt != 1 || len(task.Claims) != 0 {
			t.Fatal("sequential resume changed attempt or retained completed claims", task)
		}
	}
}

func onlyClaimJob(t *testing.T, f *fixture, goal, id string) *job {
	t.Helper()
	j := f.e.active[taskKey{goal, id}]
	if j == nil || len(f.e.active) != 1 {
		t.Fatalf("want only %s/%s running; active=%+v", goal, id, f.e.active)
	}
	return j
}

func sharedClaimRestartFixture(t *testing.T) *fixture {
	f := newFixture(t, []graph.Task{
		{ID: "t1", Touches: []string{"t1.txt"}, Allowed: []string{"t1.txt"}},
		{ID: "t2", Touches: []string{"t2.txt"}, Allowed: []string{"t2.txt"}},
	}, nil)
	f.write(".theora/roles/advisor/agent.md", strings.Repeat("Judge only this request. ", 180))
	f.write(".theora/roles/advisor/tools.md", "Read only; end with submit_advice.")
	f.e.deps.Limits.SharedPaths = []string{"vendor/"}
	started, ask := make(chan struct{}, 2), make(chan struct{})
	outputs := make([]chan string, 2)
	for i, id := range []string{"t1", "t2"} {
		outputs[i] = make(chan string, 1)
		f.provider.set(id+"/implementer", touchClaimScript(started, ask, outputs[i], []string{"vendor/shared.js"}))
		f.provider.set(id+"/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
			if request := flowRequestID(req); request != 0 {
				return advisorReply(request, "answer"), nil
			}
			return passPacketReview(req), nil
		})
	}
	f.tick()
	for range 2 {
		awaitSignal(t, f.waitCtx, started)
	}
	close(ask)
	for _, out := range outputs {
		checkTouchClaimReply(t, awaitSignal(t, f.waitCtx, out), "accepted")
	}
	checkTouchClaimTaskState(t, f, "shared", "vendor/shared.js")
	// Remove the shared exception, then simulate process replacement without
	// applying the old workers' returned outcomes to the durable running Tasks.
	f.e.settingsMu.Lock()
	f.e.deps.Limits.SharedPaths = nil
	f.e.settingsMu.Unlock()
	f.deps.Limits.SharedPaths = nil
	f.cancel()
	f.waitJobs()
	f.ctx, f.cancel = context.WithCancel(f.waitCtx)
	t.Cleanup(f.cancel)
	f.e = New(f.deps)
	return f
}

func checkJoblessClaimOwner(t *testing.T) {
	f, _ := claimWaitFixture(t)
	claimWaitPath(t, f)
	first := runsAt(f.runs("t1"), "implement")[0]
	j := f.e.active[taskKey{"g1", "t1"}]
	j.cancel()
	awaitAttempt(f, j)
	if err := f.e.collect(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	addExecutionGoal(t, f, "other", controlTasks("t2"), nil)
	setSchedulingPriority(t, f, []string{"other"})
	f.e.deps.Limits.MaxParallelTasks = 1
	entered, _ := holdVacant(f, "t1")
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	b := reviewTask(f, "other", "t2")
	if b.Status != graph.ReadyStatus || b.Attempt != 0 {
		t.Fatalf("jobless claim bypassed: %+v", b)
	}
	checkClaimWait(t, f, b)
	checkContinuedAttempt(t, f, "t1", first)
	if len(f.e.active) != 1 {
		t.Fatalf("jobless resume did not consume exactly one slot: %+v", f.e.active)
	}
}

func caseClaimStartRace(t *testing.T) {
	t.Parallel()
	for _, paused := range []bool{false, true} {
		name := "ready"
		if paused {
			name = "paused"
		}
		t.Run(name, parallelFixtureBubble(func(t *testing.T) {
			f, _ := claimWaitFixture(t)
			addExecutionGoal(t, f, "other", controlTasks("t2"), nil)
			if err := f.e.readControl(f.ctx); err != nil {
				t.Fatal(err)
			}
			ready, err := f.e.dependencyReady(f.ctx)
			if err != nil {
				t.Fatal(err)
			}
			b := reviewTask(f, "other", "t2")
			if paused {
				if err := f.e.transition(f.ctx, b, graph.Event{Kind: graph.AttemptStarted}); err != nil {
					t.Fatal(err)
				}
				b = reviewTask(f, "other", "t2")
				if err := f.e.transition(f.ctx, b, graph.Event{Kind: graph.UserStopped}); err != nil {
					t.Fatal(err)
				}
				b = reviewTask(f, "other", "t2")
			}
			running, err := f.db.RunningTasks(f.ctx)
			if err != nil {
				t.Fatal(err)
			}
			if got := graph.Startable(ready, running, nil); len(got) != 1 || got[0].GoalID != "other" || got[0].ID != "t2" {
				t.Fatalf("old admission did not select B: %+v", got)
			}
			claimWaitPath(t, f)
			if err := f.e.start(f.ctx, ref(b)); err != nil {
				t.Fatal("claim race should defer start, not fail tick:", err)
			}
			checkClaimNotStarted(t, f, b)
			f.tick()
			checkClaimWait(t, f, b)
		}))
	}
}

func claimWaitFixture(t *testing.T) (*fixture, chan<- struct{}) {
	f := newFixture(t, oneTask(), nil)
	entered, release := holdVacant(f, "t1")
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	return f, release
}

func claimWaitPath(t *testing.T, f *fixture) {
	t.Helper()
	runs := runsAt(f.runs("t1"), "implement")
	holders, err := f.db.ClaimPaths(f.ctx, runs[len(runs)-1].ID, []string{"t2.txt"}, nil, f.clock.Now())
	if err != nil || len(holders) != 0 {
		t.Fatalf("uncontested claim: holders=%+v err=%v", holders, err)
	}
}

func checkClaimNotStarted(t *testing.T, f *fixture, before graph.Task) {
	t.Helper()
	r := ref(before)
	after := reviewTask(f, r.GoalID, r.ID)
	runs, err := f.db.Runs(context.Background(), r, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) || len(runs) != 0 || f.e.active[taskKey{r.GoalID, r.ID}] != nil {
		t.Fatalf("claim race changed candidate: before=%+v after=%+v runs=%+v", before, after, runs)
	}
}

func checkClaimWait(t *testing.T, f *fixture, before graph.Task) {
	t.Helper()
	checkClaimNotStarted(t, f, before)
	if got := readState(t, f).TouchWaits["other/t2"]; !reflect.DeepEqual(got, []string{"g1/t1"}) {
		t.Fatalf("claim owner missing in run.state touch_waits: %+v", got)
	}
}
