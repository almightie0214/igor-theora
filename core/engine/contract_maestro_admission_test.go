package engine

import (
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func blockForMaestro(f *fixture, id string, kind graph.Failure) int64 {
	f.transition(id, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition(id, graph.Event{Kind: graph.AttemptStarted})
	task := f.task(id)
	run, err := f.db.StartRun(f.ctx, store.Run{GoalID: task.GoalID, TaskID: id, Attempt: task.Attempt, Round: 1, Stage: "implement", StartedAt: f.clock.Now()})
	if err != nil {
		f.t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, run, "failed", kind, `{"question":"Choose"}`, store.Usage{}, f.clock.Now()); err != nil {
		f.t.Fatal(err)
	}
	f.transition(id, graph.Event{Kind: graph.AttemptFailed, Failure: kind, Question: "Choose", MaxAttempts: 1})
	return run
}
