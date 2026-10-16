package engine

import (
	"context"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestTellFailureLimit(t *testing.T) {
	// Sequential: Failures and restart share the original tell note; only a new note resets its limit.
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	triggerRun := blockForMaestro(f, "t1")
	r := graph.TaskRef{GoalID: "g1", ID: "t1"}
	if err := f.db.Tell(f.ctx, r, "Please explain", "human"); err != nil {
		t.Fatal(err)
	}
	f.provider.set("t1/maestro", func(context.Context, codex.Request, int) (codex.Response, error) {
		return codex.Response{Status: "failed", ErrorCode: "context_length_exceeded", Error: "Too large"}, nil
	})
	f.until(func() bool {
		seq, err := f.db.MaestroLimitSeq(f.ctx, r)
		if err != nil {
			t.Fatal(err)
		}
		return seq > 0
	})
	f.waitJobs()
	f.until(func() bool {
		runs := runsAt(f.runs("t1"), "maestro")
		return len(runs) == 13 && runs[12].Status == "failed"
	})
	f.waitJobs()
	f.tick()
	checkTellLimit(t, f, triggerRun)
	// A process replacement must not reset the failure count for this note.
	f.e = New(f.deps)
	f.tick()
	if f.provider.count("t1/maestro") != 13 {
		t.Fatal("restart retriggered exhausted tell")
	}
	f.provider.set("t1/maestro", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("reply", map[string]any{"text": "New message answered"})), nil
	})
	if err := f.db.Tell(f.ctx, r, "New message", "human"); err != nil {
		t.Fatal(err)
	}
	f.until(func() bool {
		runs := runsAt(f.runs("t1"), "maestro")
		return len(runs) == 14 && runs[13].Status == "succeeded"
	})
	f.waitJobs()
	for i := 0; i < 3; i++ {
		f.tick()
	}
	if f.provider.count("t1/maestro") != 14 {
		t.Fatal("succeeded tell retriggered")
	}
}

func checkTellLimit(t *testing.T, f *fixture, triggerRun int64) {
	runs := runsAt(f.runs("t1"), "maestro")
	// Three tell failures plus ten automatic failures; the tell cap stays three.
	if len(runs) != 13 || f.provider.count("t1/maestro") != 13 {
		t.Fatalf("tell limit: %+v", runs)
	}
	for _, run := range runs {
		if run.Failure != graph.BudgetExhausted {
			t.Fatalf("failure: %+v", run)
		}
	}
	events, err := f.db.Events(f.ctx, triggerRun)
	if err != nil || len(events) != 3 || events[1].Payload != `{"maestro":"limit reached"}` || events[2].Payload != `{"maestro":"limit reached"}` {
		t.Fatalf("limit on trigger: %+v %v", events, err)
	}
	lastEvents, err := f.db.Events(f.ctx, runs[2].ID)
	if err != nil || len(lastEvents) == 0 || events[1].Seq <= lastEvents[len(lastEvents)-1].Seq {
		t.Fatalf("limit event order: %+v %v", lastEvents, err)
	}
	automaticEvents, err := f.db.Events(f.ctx, runs[12].ID)
	if err != nil || events[2].Seq <= automaticEvents[len(automaticEvents)-1].Seq {
		t.Fatalf("automatic limit event order: %+v %v", automaticEvents, err)
	}
}

func TestTellCompactionFailureLimit(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	triggerRun := blockForMaestro(f, "t1")
	r := graph.TaskRef{GoalID: "g1", ID: "t1"}
	if err := f.db.Tell(f.ctx, r, "Please explain", "human"); err != nil {
		t.Fatal(err)
	}
	// A measured response makes the protected packet exceed the 100-token low-water.
	f.deps.Roles.Maestro.ContextTokens = 100
	f.e = New(f.deps)
	f.provider.set("t1/maestro", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		resp := response(toolCall("list_dir", map[string]any{"path": "."}))
		resp.Usage.Input = 80
		resp.Usage.CachedInput = 80
		return resp, nil
	})
	f.until(func() bool {
		seq, err := f.db.MaestroLimitSeq(f.ctx, r)
		if err != nil {
			t.Fatal(err)
		}
		return seq > 0
	})
	f.waitJobs()
	f.until(func() bool {
		runs := runsAt(f.runs("t1"), "maestro")
		return len(runs) == 13 && runs[12].Status == "failed"
	})
	f.waitJobs()
	f.tick()
	runs := runsAt(f.runs("t1"), "maestro")
	if len(runs) != 13 {
		t.Fatalf("compaction runs: %+v", runs)
	}
	for _, run := range runs {
		if run.Status != "failed" || run.Failure != graph.CompactionFailed {
			t.Fatalf("compaction run: %+v", run)
		}
	}
	events, err := f.db.Events(f.ctx, triggerRun)
	if err != nil || len(events) != 3 || events[1].Payload != `{"maestro":"limit reached"}` || events[2].Payload != `{"maestro":"limit reached"}` {
		t.Fatalf("limit notes: %+v %v", events, err)
	}
	f.e = New(f.deps)
	f.tick()
	if len(runsAt(f.runs("t1"), "maestro")) != 13 {
		t.Fatal("restart retriggered compaction failures")
	}
}

func TestMessageMaestroSelection(t *testing.T) {
	t.Parallel()
	message := store.Event{Seq: 2, RunID: 1}
	runs := []store.Run{{ID: 1, Stage: "implement"}}
	for _, kind := range []graph.Failure{graph.ProviderUnavailable, graph.ProviderRejected, graph.Interrupted} {
		runs = append(runs, store.Run{ID: int64(len(runs) + 1), Stage: "maestro", Failure: kind})
	}
	for _, status := range []graph.Status{graph.Running, graph.Blocked, graph.ReadyStatus, graph.Done, graph.Pending} {
		c := messageMaestro(graph.Task{Status: status}, runs, []store.Event{message})
		if c == nil || c.counted != 0 || c.round != 4 {
			t.Fatalf("%s: %+v", status, c)
		}
	}
	for _, kind := range []graph.Failure{graph.BudgetExhausted, graph.NoProgress, graph.ToolDenied, graph.InternalError, graph.CompactionFailed} {
		runs = append(runs, store.Run{ID: int64(len(runs) + 1), Stage: "maestro", Failure: kind})
	}
	if c := messageMaestro(graph.Task{}, runs, []store.Event{message}); c.counted != 5 {
		t.Fatalf("failures: %+v", c)
	}
	runs = append(runs, store.Run{ID: 10, Stage: "maestro", Status: "succeeded"})
	if c := messageMaestro(graph.Task{}, runs, []store.Event{message}); c != nil {
		t.Fatalf("answered note: %+v", c)
	}
	advanced := []store.Run{{ID: 1, Stage: "implement"}, {ID: 2, Stage: "review"}}
	if c := messageMaestro(graph.Task{}, advanced, []store.Event{message}); c != nil {
		t.Fatalf("older run's note selected: %+v", c)
	}
	// A message arriving during an existing Maestro run needs a new packet.
	newMessage := store.Event{Seq: 30, RunID: 10}
	if c := messageMaestro(graph.Task{}, runs, []store.Event{newMessage, message}); c == nil || c.message.Seq != 30 || c.counted != 0 {
		t.Fatalf("new note: %+v", c)
	}
}
