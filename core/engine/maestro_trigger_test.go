package engine

import (
	"context"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestTellRepliesDoNotConsumeAutomaticMaestroLimit(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	r := ref(f.task("t1"))
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: r.GoalID, TaskID: r.ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	f.provider.set("t1/maestro", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("reply", map[string]any{"text": "Answer"})), nil
	})
	for i := 0; i < 5; i++ {
		if err := f.db.Tell(f.ctx, r, "Please explain", "human"); err != nil {
			t.Fatal(err)
		}
		if err := f.e.startMaestro(f.ctx); err != nil {
			t.Fatal(err)
		}
		f.waitJobs()
		if err := collectBackground(&f.e.maestro); err != nil {
			t.Fatal(err)
		}
	}
	if count, err := f.db.CountAutomaticMaestroRuns(f.ctx, r); err != nil || count != 0 {
		t.Fatalf("tell consumed automatic runs: %d %v", count, err)
	}
	// A new blocking event occurs after all five successful tell replies.
	blocked, err := f.db.StartRun(f.ctx, store.Run{GoalID: r.GoalID, TaskID: r.ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	for _, run := range []int64{id, blocked} {
		if err := f.db.FinishRun(f.ctx, run, "failed", graph.NeedsInput, `{"question":"Choose"}`, store.Usage{}, f.clock.Now()); err != nil {
			t.Fatal(err)
		}
	}
	f.transition("t1", graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: "Choose", MaxAttempts: 1})
	f.e = New(f.deps)
	if err := f.e.startMaestro(f.ctx); err != nil || f.e.maestro == nil {
		t.Fatalf("automatic blocked by tell history: %v", err)
	}
	f.waitJobs()
	if count, err := f.db.CountAutomaticMaestroRuns(f.ctx, r); err != nil || count != 1 {
		t.Fatalf("automatic trigger not persisted: %d %v", count, err)
	}
}

func TestAutomaticMaestroLimitAfterNewBlockingRun(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	blockForMaestro(f, "t1")
	r := ref(f.task("t1"))
	var lastMaestro int64
	for i := 0; i < 10; i++ {
		id, err := f.db.StartRun(f.ctx, store.Run{GoalID: r.GoalID, TaskID: r.ID, Attempt: 1, Round: i + 1, Stage: "maestro", StartedAt: f.clock.Now()})
		if err != nil {
			t.Fatal(err)
		}
		if err := f.db.RecordMaestroTrigger(f.ctx, id, "automatic", 0, f.clock.Now()); err != nil {
			t.Fatal(err)
		}
		if err := f.db.FinishRun(f.ctx, id, "succeeded", "", `{"action":"answer","text":"Choose"}`, store.Usage{}, f.clock.Now()); err != nil {
			t.Fatal(err)
		}
		lastMaestro = id
	}
	blocked, err := f.db.StartRun(f.ctx, store.Run{GoalID: r.GoalID, TaskID: r.ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, blocked, "failed", graph.NeedsInput, `{"question":"Choose again"}`, store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	for _, phase := range []string{"ticks", "fresh engine", "startup reset"} {
		if phase != "ticks" {
			f.e = New(f.deps)
		}
		if phase == "startup reset" {
			if err := f.e.Reset(f.ctx); err != nil {
				t.Fatal(err)
			}
		}
		for i := 0; i < 3; i++ {
			f.tick()
		}
		checkAutomaticMaestroLimit(t, f, blocked, lastMaestro, phase)
	}
}

func checkAutomaticMaestroLimit(t *testing.T, f *fixture, blocked, lastMaestro int64, phase string) {
	events, err := f.db.Events(f.ctx, blocked)
	if err != nil || len(events) != 1 || events[0].Payload != `{"maestro":"limit reached"}` {
		t.Fatalf("%s limit notes: %+v %v", phase, events, err)
	}
	prior, err := f.db.Events(f.ctx, lastMaestro)
	if err != nil || len(prior) == 0 || events[0].Seq <= prior[len(prior)-1].Seq {
		t.Fatalf("%s limit no longer visible after latest Maestro: %+v %v", phase, prior, err)
	}
	if len(runsAt(f.runs("t1"), "maestro")) != 10 {
		t.Fatalf("%s started an exhausted automatic run", phase)
	}
}
