package engine

import (
	"context"
	"reflect"
	"testing"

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
