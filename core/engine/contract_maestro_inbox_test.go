package engine

import (
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"testing"
)

func TestTaskHandedOver(t *testing.T) {
	t.Parallel()
	f := newFixture(t, inboxTasks(), nil)
	checkEscalateHandover(t, f)
	checkNotHanded(t, f)
	checkLimitHandover(t, f)
	checkMergeLimitHandover(t, f)
}

func inboxTasks() []graph.Task {
	ids := []string{"handed", "early", "open", "shut", "empty", "limit", "merge"}
	tasks := make([]graph.Task, len(ids))
	for i, id := range ids {
		tasks[i] = graph.Task{ID: id, Touches: []string{id + ".txt"}}
	}
	return tasks
}

func checkEscalateHandover(t *testing.T, f *fixture) {
	inboxBlockFailure(f, "handed")
	inboxFailRun(f, "handed", "implement", graph.InternalError)
	inboxMaestro(f, "handed", `{"action":"escalate","reason":"person"}`)
	wantHanded(t, f, "handed", true)
}

func checkNotHanded(t *testing.T, f *fixture) {
	inboxMaestro(f, "early", `{"action":"escalate","reason":"too early"}`)
	inboxBlockFailure(f, "early")
	inboxFailRun(f, "early", "implement", graph.InternalError)
	wantHanded(t, f, "early", false)

	inboxFailRun(f, "open", "implement", graph.InternalError)
	inboxMaestro(f, "open", `{"action":"escalate","reason":"person"}`)
	wantHanded(t, f, "open", false)

	f.transition("shut", graph.Event{Kind: graph.Close, Reason: "stop"})
	inboxFailRun(f, "shut", "implement", graph.InternalError)
	inboxMaestro(f, "shut", `{"action":"escalate","reason":"person"}`)
	wantHanded(t, f, "shut", false)

	inboxBlockFailure(f, "empty")
	wantHanded(t, f, "empty", false)
}

func checkLimitHandover(t *testing.T, f *fixture) {
	inboxBlockFailure(f, "limit")
	id := inboxFailRun(f, "limit", "implement", graph.InternalError)
	if err := f.db.AppendEvent(f.ctx, id, "note", `{"maestro":"limit reached"}`, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	wantHanded(t, f, "limit", true)
}

func checkMergeLimitHandover(t *testing.T, f *fixture) {
	f.transition("merge", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("merge", graph.Event{Kind: graph.AttemptStarted})
	f.transition("merge", graph.Event{Kind: graph.AttemptFailed, Failure: graph.MergedGateFailed, MaxAttempts: 1})
	mergeID := inboxFailRun(f, "merge", "merge", graph.MergedGateFailed)
	gateID := inboxFailRun(f, "merge", "gate", graph.MergedGateFailed)
	wantHanded(t, f, "merge", false)
	if err := f.db.AppendEvent(f.ctx, gateID, "note", `{"maestro":"limit reached"}`, f.clock.Now()); err != nil {
		t.Fatal(err)
	}

	wantHanded(t, f, "merge", true)
	if err := f.db.AppendEvent(f.ctx, mergeID, "note", `{"maestro":"limit reached"}`, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	wantHanded(t, f, "merge", true)
}

func inboxBlockFailure(f *fixture, id string) {
	f.transition(id, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition(id, graph.Event{Kind: graph.AttemptStarted})
	f.transition(id, graph.Event{Kind: graph.AttemptFailed, Failure: graph.InternalError, MaxAttempts: 1})
}

func inboxFailRun(f *fixture, id, stage string, failure graph.Failure) int64 {
	runID, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: id, Stage: stage, Attempt: 1, Round: 1, StartedAt: f.clock.Now()})
	if err != nil {
		f.t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, runID, "failed", failure, `{}`, store.Usage{}, f.clock.Now()); err != nil {
		f.t.Fatal(err)
	}
	return runID
}

func inboxMaestro(f *fixture, id, result string) int64 {
	runID, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: id, Stage: "maestro", Attempt: 1, Round: 1, StartedAt: f.clock.Now()})
	if err != nil {
		f.t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, runID, "succeeded", "", result, store.Usage{}, f.clock.Now()); err != nil {
		f.t.Fatal(err)
	}
	return runID
}

func wantHanded(t *testing.T, f *fixture, id string, want bool) {
	got, err := TaskHandedOver(f.ctx, f.db, f.task(id))
	if err != nil || got != want {
		t.Fatalf("%s handed = %v, %v; want %v", id, got, err, want)
	}
}
